package server

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// GetUsageAcrossHosts asks every host the caller uses for its usage, as the caller, and adds them up. A host
// counts everyone's turns on it. Hosts that are offline or do not answer are left out and named.
func (s *Server) GetUsageAcrossHosts(ctx context.Context, req *inabav1.GetUsageAcrossHostsRequest) (*inabav1.UsageAcrossHosts, error) {
	p := currentUser(ctx)
	if p == nil || p.user == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in first")
	}
	hosts, err := s.store.HostsFor(p.user.ID)
	if err != nil {
		return nil, internal("could not read the hosts", err)
	}
	token := ""
	if p.token != nil {
		token = p.token.ID
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		read    []hostUsage
		leftOut []string
	)
	for i := range hosts {
		h := &hosts[i]
		if s.placeOf(ctx, h) == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sum, err := func() (*inabav1.UsageSummary, error) {
				hctx, calls, done, err := s.callHost(ctx, h, p.user.ID, s.grantsOn(ctx, h, p.user), token, nil)
				if err != nil {
					return nil, err
				}
				defer done()
				return calls.usage.GetUsageSummary(hctx, &inabav1.GetUsageSummaryRequest{From: req.GetFrom(), To: req.GetTo()})
			}()
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				leftOut = append(leftOut, h.ID)
				return
			}
			read = append(read, hostUsage{h.ID, sum})
		}()
	}
	wg.Wait()
	out := usageAcross(read)
	slices.Sort(leftOut)
	out.LeftOut = leftOut
	return out, nil
}

type hostUsage struct {
	hostID  string
	summary *inabav1.UsageSummary
}

func addUsage(a, b *inabav1.UsageTotals) *inabav1.UsageTotals {
	if b == nil {
		return a
	}
	a.Cost += b.Cost
	a.InputTokens += b.InputTokens
	a.OutputTokens += b.OutputTokens
	a.CachedReadTokens += b.CachedReadTokens
	a.CachedWriteTokens += b.CachedWriteTokens
	a.ThoughtTokens += b.ThoughtTokens
	a.TotalTokens += b.TotalTokens
	a.Turns += b.Turns
	a.Threads += b.Threads
	return a
}

// mostFirst orders groups by cost, then tokens, then id, so the same usage reads the same each time.
func mostFirst(groups []*inabav1.UsageSummary_Group) []*inabav1.UsageSummary_Group {
	slices.SortFunc(groups, func(x, y *inabav1.UsageSummary_Group) int {
		return cmp.Or(cmp.Compare(y.GetTotals().GetCost(), x.GetTotals().GetCost()), cmp.Compare(y.GetTotals().GetTotalTokens(), x.GetTotals().GetTotalTokens()), cmp.Compare(x.Id, y.Id))
	})
	return groups
}

// usageAcross adds up hosts' summaries: totals, each day stacked by host (matched by date, each host's own local
// date), each host's totals and the providers merged. The window is the first host's, as all were asked the same.
func usageAcross(read []hostUsage) *inabav1.UsageAcrossHosts {
	slices.SortFunc(read, func(a, b hostUsage) int { return cmp.Compare(a.hostID, b.hostID) })
	out := &inabav1.UsageAcrossHosts{Totals: &inabav1.UsageTotals{}}
	currencies := map[string]bool{}
	days := map[string]*inabav1.UsageSummary_Day{}
	providers := map[string]*inabav1.UsageTotals{}
	for _, r := range read {
		if out.From == nil {
			out.From, out.To = r.summary.From, r.summary.To
		}
		if r.summary.Currency != "" {
			currencies[r.summary.Currency] = true
		}
		addUsage(out.Totals, r.summary.Totals)
		out.Hosts = append(out.Hosts, &inabav1.UsageSummary_Group{Id: r.hostID, Totals: addUsage(&inabav1.UsageTotals{}, r.summary.Totals)})
		for _, d := range r.summary.Days {
			day := days[d.Date]
			if day == nil {
				day = &inabav1.UsageSummary_Day{Date: d.Date, Totals: &inabav1.UsageTotals{}}
				days[d.Date] = day
			}
			addUsage(day.Totals, d.Totals)
			day.Providers = append(day.Providers, &inabav1.UsageSummary_Group{Id: r.hostID, Totals: addUsage(&inabav1.UsageTotals{}, d.Totals)})
		}
		for _, g := range r.summary.Providers {
			if providers[g.Id] == nil {
				providers[g.Id] = &inabav1.UsageTotals{}
			}
			addUsage(providers[g.Id], g.Totals)
		}
	}
	if len(currencies) == 1 {
		for c := range currencies {
			out.Currency = c
		}
	}
	for _, d := range days {
		out.Days = append(out.Days, d)
	}
	slices.SortFunc(out.Days, func(a, b *inabav1.UsageSummary_Day) int { return cmp.Compare(a.Date, b.Date) })
	for id, t := range providers {
		out.Providers = append(out.Providers, &inabav1.UsageSummary_Group{Id: id, Totals: t})
	}
	mostFirst(out.Hosts)
	mostFirst(out.Providers)
	return out
}
