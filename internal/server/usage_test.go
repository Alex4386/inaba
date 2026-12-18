package server

import (
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

func summaryOf(currency string, cost float64, tokens uint64, provider string) *inabav1.UsageSummary {
	t := func() *inabav1.UsageTotals { return &inabav1.UsageTotals{Cost: cost, TotalTokens: tokens, Turns: 1} }
	return &inabav1.UsageSummary{
		Currency:  currency,
		Totals:    t(),
		Days:      []*inabav1.UsageSummary_Day{{Date: "2026-12-17", Totals: t()}},
		Providers: []*inabav1.UsageSummary_Group{{Id: provider, Totals: t()}},
	}
}

func TestUsageAcross(t *testing.T) {
	u := usageAcross([]hostUsage{{"a", summaryOf("USD", 1, 10, "claude")}, {"b", summaryOf("USD", 3, 5, "claude")}})
	if u.Currency != "USD" || u.Totals.Cost != 4 || u.Totals.TotalTokens != 15 || u.Totals.Turns != 2 {
		t.Fatalf("totals: %v %v", u.Currency, u.Totals)
	}
	if u.Hosts[0].Id != "b" || u.Hosts[1].Id != "a" {
		t.Fatalf("hosts not most first: %v", u.Hosts)
	}
	if len(u.Days) != 1 || len(u.Days[0].Providers) != 2 || u.Days[0].Providers[0].Id != "a" || u.Days[0].Totals.Cost != 4 {
		t.Fatalf("days: %v", u.Days)
	}
	if len(u.Providers) != 1 || u.Providers[0].Totals.Cost != 4 {
		t.Fatalf("providers: %v", u.Providers)
	}
	// The hosts' own totals are copies: summing did not change them.
	if u.Hosts[1].Totals.Cost != 1 {
		t.Fatalf("host a's totals changed: %v", u.Hosts[1].Totals)
	}
	if mixed := usageAcross([]hostUsage{{"a", summaryOf("USD", 1, 1, "x")}, {"b", summaryOf("EUR", 1, 1, "x")}}); mixed.Currency != "" {
		t.Fatalf("mixed currencies gave %q", mixed.Currency)
	}
}
