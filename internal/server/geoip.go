package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"golang.org/x/text/language"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/geoip"
	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/store"
)

// GeoIP is off until an administrator turns it on (SetGeoIp); its settings are kept in the
// store, under geoSettingKey, apart from the configuration file the server starts with. A MaxMind
// account is the one thing that comes from that file (Config.MaxMind): its licence key is a secret
// the store and the API never hold.
const geoSettingKey = "geoip"

type geoSettings struct {
	Enabled bool                `json:"enabled"`
	Source  inabav1.GeoIpSource `json:"source"`
	Path    string              `json:"path,omitempty"`
}

const (
	// geoCacheFor is how long a place found for an address is kept, so a list of sign-ins does not
	// look the same address up again on each request; geoCacheMax how many are, at most.
	geoCacheFor = 10 * time.Minute
	geoCacheMax = 10000
	// geoCheckEvery is how often DB-IP is asked whether the month's database is out, MaxMind
	// whether it has a new release (it publishes twice a week), and a file the
	// administrator named is opened again if it changed.
	geoCheckEvery = 24 * time.Hour
)

// geo is the server's GeoIP: the database in use, kept up to date.
type geo struct {
	store *store.Store
	// dir holds the downloaded and uploaded databases, beside the server's own.
	dir     string
	client  *http.Client
	dbipURL string
	// maxmind is the MaxMind account the configuration file names, its Edition "" for none;
	// mmClient downloads with it, following MaxMind's redirect to its storage.
	maxmind  geoip.MaxMind
	mmClient *http.Client
	// wake asks keep to apply the settings now.
	wake chan struct{}
	// work is held by whatever changes which file is in use: applying the settings, an upload.
	work sync.Mutex

	mu      sync.Mutex
	db      *geoip.DB
	path    string
	modTime time.Time
	source  inabav1.GeoIpSource
	lastErr string
	// updating is set while a download is under way.
	updating bool
	cache    map[string]located
}

type located struct {
	place string
	at    time.Time
}

func newGeo(st *store.Store, dataPath string, maxmind geoip.MaxMind) *geo {
	return &geo{
		store: st, dir: filepath.Join(filepath.Dir(dataPath), "geoip"), wake: make(chan struct{}, 1),
		client: &http.Client{Timeout: 10 * time.Minute, CheckRedirect: geoip.Redirects()}, dbipURL: geoip.DBIPURL,
		maxmind: maxmind, mmClient: &http.Client{Timeout: 10 * time.Minute, CheckRedirect: geoip.Redirects(geoip.MaxMindHosts...)},
	}
}

func (g *geo) uploaded() string { return filepath.Join(g.dir, "uploaded.mmdb") }

// maxmindFile is where MaxMind's database is kept, one file per edition, replaced by each release
// (MaxMind's licence asks that an old one not be kept past 30 days after the next).
func (g *geo) maxmindFile() string {
	return filepath.Join(g.dir, "maxmind-"+g.maxmind.Edition+".mmdb")
}

// release closes the database in use when it is the one at path, so the file can be replaced:
// Windows does not replace a file that is open.
func (g *geo) release(path string) func() {
	return func() {
		g.mu.Lock()
		open := g.path == path
		g.mu.Unlock()
		if open {
			g.use(nil, "", 0)
		}
	}
}

// KeepGeoIP applies the GeoIP settings, and again each day or when they change, until ctx ends.
func (s *Server) KeepGeoIP(ctx context.Context) {
	tick := time.NewTicker(geoCheckEvery)
	defer tick.Stop()
	defer s.geo.use(nil, "", 0)
	for {
		s.geo.apply(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.geo.wake:
		}
	}
}

// apply opens the database the settings say, downloading DB-IP's when it is the source and a newer
// month's is out.
func (g *geo) apply(ctx context.Context) {
	g.work.Lock()
	defer g.work.Unlock()
	var set geoSettings
	if err := g.store.Setting(geoSettingKey, &set); err != nil {
		g.failed(err)
		return
	}
	// MaxMind's licence asks that an old release not be kept past 30 days after the next: a
	// release no longer kept up to date, another edition's or one no longer used, is removed; never
	// the file the administrator chose as their own.
	if !set.Enabled || set.Source != inabav1.GeoIpSource_GEO_IP_SOURCE_MAXMIND || g.maxmind.Edition == "" {
		g.dropBut("maxmind-", set.Path)
	} else {
		g.dropBut("maxmind-", g.maxmindFile(), set.Path)
	}
	if !set.Enabled {
		g.use(nil, "", 0)
		g.failed(nil)
		return
	}
	var path string
	var fetchErr error
	switch set.Source {
	case inabav1.GeoIpSource_GEO_IP_SOURCE_DB_IP_LITE:
		path = g.latestDBIP()
		g.setUpdating(true)
		fetched, d, err := geoip.FetchDBIP(ctx, g.client, g.dbipURL, g.dir, time.Now(), geoip.DBIPMonth(path))
		g.setUpdating(false)
		if d != nil {
			g.use(d, fetched, set.Source)
			g.failed(nil)
			g.dropBut("dbip-city-lite-", fetched, set.Path)
			return
		}
		// What failed is said, and the month before stays in use.
		fetchErr = err
	case inabav1.GeoIpSource_GEO_IP_SOURCE_MAXMIND:
		if g.maxmind.Edition == "" {
			fetchErr = errNoMaxMind
			break
		}
		path = g.maxmindFile()
		g.setUpdating(true)
		d, err := geoip.FetchMaxMind(ctx, g.mmClient, g.maxmind, path, g.release(path))
		g.setUpdating(false)
		if d != nil {
			g.use(d, path, set.Source)
			g.failed(nil)
			return
		}
		// What failed is said, and the release before stays in use.
		fetchErr = err
	case inabav1.GeoIpSource_GEO_IP_SOURCE_UPLOADED:
		path = g.uploaded()
	case inabav1.GeoIpSource_GEO_IP_SOURCE_FILE:
		path = set.Path
	}
	err := g.open(path, set.Source)
	g.failed(errors.Join(fetchErr, err))
}

// open uses the database at path, unless it is the one in use and unchanged.
func (g *geo) open(path string, source inabav1.GeoIpSource) error {
	if path == "" {
		g.use(nil, "", 0)
		return errors.New("there is no database yet")
	}
	info, err := os.Stat(path)
	if err != nil {
		g.use(nil, "", 0)
		return err
	}
	g.mu.Lock()
	same := g.db != nil && g.path == path && g.modTime.Equal(info.ModTime())
	g.mu.Unlock()
	if same {
		return nil
	}
	d, err := geoip.Open(path)
	if err != nil {
		g.use(nil, "", 0)
		return err
	}
	g.use(d, path, source)
	return nil
}

// use puts d (opened from path) in use in place of the one before, which it closes; nil for none.
func (g *geo) use(d *geoip.DB, path string, source inabav1.GeoIpSource) {
	var modTime time.Time
	if info, err := os.Stat(path); err == nil && d != nil {
		modTime = info.ModTime()
	}
	g.mu.Lock()
	old := g.db
	g.db, g.path, g.modTime, g.source, g.cache = d, path, modTime, source, nil
	g.mu.Unlock()
	// Lookups are made under mu, so none is still reading the old one.
	if old != nil && old != d {
		_ = old.Close()
	}
}

func (g *geo) failed(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.lastErr = ""
	if err != nil {
		g.lastErr = err.Error()
		slog.Warn("GeoIP", "error", err)
	}
}

func (g *geo) setUpdating(on bool) {
	g.mu.Lock()
	g.updating = on
	g.mu.Unlock()
}

// latestDBIP is the newest DB-IP database downloaded, "" for none.
func (g *geo) latestDBIP() string {
	files, _ := filepath.Glob(filepath.Join(g.dir, "dbip-city-lite-*.mmdb"))
	latest := ""
	for _, f := range files {
		if geoip.DBIPMonth(f) > geoip.DBIPMonth(latest) {
			latest = f
		}
	}
	return latest
}

// dropBut removes the databases downloaded from one source (files named prefix*.mmdb) other than
// those in keep: the one that replaced them, and the administrator's own file, however its path is
// written.
func (g *geo) dropBut(prefix string, keep ...string) {
	var kept []os.FileInfo
	for _, k := range keep {
		if info, err := os.Stat(k); err == nil {
			kept = append(kept, info)
		}
	}
	files, _ := filepath.Glob(filepath.Join(g.dir, prefix+"*.mmdb"))
files:
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		for _, k := range kept {
			if os.SameFile(info, k) {
				continue files
			}
		}
		_ = os.Remove(f)
	}
}

// locate names where ip is in the first of langs the database has, or says it is inside a
// network; neither while GeoIP is off.
func (g *geo) locate(ip string, langs []string) (place string, local bool) {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return "", false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.db == nil {
		return "", false
	}
	if push.Internal(addr) {
		return "", true
	}
	key := addr.String() + " " + strings.Join(langs, ",")
	if c, ok := g.cache[key]; ok && time.Since(c.at) < geoCacheFor {
		return c.place, false
	}
	place, err = g.db.Lookup(addr, langs)
	if err != nil {
		slog.Debug("GeoIP lookup", "error", err)
	}
	if g.cache == nil || len(g.cache) >= geoCacheMax {
		g.cache = map[string]located{}
	}
	g.cache[key] = located{place: place, at: time.Now()}
	return place, false
}

var errNoMaxMind = errors.New("the server's configuration file sets up no MaxMind account (geoip.maxmind.account_id and license_key)")

// credit is whom to credit for the locations given now, nil when none is asked.
func (g *geo) credit() *inabav1.LocationCredit {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case g.db == nil:
		return nil
	case g.source == inabav1.GeoIpSource_GEO_IP_SOURCE_DB_IP_LITE:
		return &inabav1.LocationCredit{Text: geoip.Attribution, Url: geoip.AttributionURL}
	// GeoLite's licence asks for its credit however the file came, downloaded or brought.
	case strings.HasPrefix(g.db.Type(), "GeoLite"):
		return &inabav1.LocationCredit{Text: geoip.MaxMindAttribution, Url: geoip.MaxMindAttributionURL}
	}
	return nil
}

func (g *geo) status() *inabav1.GeoIpStatus {
	g.mu.Lock()
	st := &inabav1.GeoIpStatus{Loaded: g.db != nil, LastError: g.lastErr, Updating: g.updating, MaxmindEdition: g.maxmind.Edition}
	if g.db != nil {
		st.DatabaseType, st.BuiltAt = g.db.Type(), timestamppb.New(g.db.Built())
		if info, err := os.Stat(g.path); err == nil {
			st.FileBytes, st.UpdatedAt = uint64(info.Size()), timestamppb.New(info.ModTime())
		}
	}
	g.mu.Unlock()
	st.Credit = g.credit()
	_, err := os.Stat(g.uploaded())
	st.HasUpload = err == nil
	return st
}

// languages are the names a location database may have for the languages the caller asked for.
func languages(ctx context.Context) []string {
	info, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return nil
	}
	tags, _, _ := language.ParseAcceptLanguage(info.RequestHeader().Get("Accept-Language"))
	names := make([]string, len(tags))
	for i, t := range tags {
		names[i] = t.String()
	}
	return geoip.Languages(names)
}

func (a admin) geoIP() (*inabav1.GeoIp, error) {
	var set geoSettings
	if err := a.s.store.Setting(geoSettingKey, &set); err != nil {
		return nil, internal("could not read the settings", err)
	}
	return &inabav1.GeoIp{Settings: &inabav1.GeoIpSettings{Enabled: set.Enabled, Source: set.Source, Path: set.Path}, Status: a.s.geo.status()}, nil
}

func (a admin) GetGeoIp(ctx context.Context, _ *inabav1.GetGeoIpRequest) (*inabav1.GeoIp, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	return a.geoIP()
}

func (a admin) SetGeoIp(ctx context.Context, req *inabav1.GeoIpSettings) (*inabav1.GeoIp, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	set := geoSettings{Enabled: req.Enabled, Source: req.Source}
	switch req.Source {
	case inabav1.GeoIpSource_GEO_IP_SOURCE_DB_IP_LITE, inabav1.GeoIpSource_GEO_IP_SOURCE_UPLOADED:
	case inabav1.GeoIpSource_GEO_IP_SOURCE_MAXMIND:
		if a.s.geo.maxmind.Edition == "" {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errNoMaxMind.Error())
		}
	case inabav1.GeoIpSource_GEO_IP_SOURCE_FILE:
		if !filepath.IsAbs(req.Path) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "give the database's absolute path on the server")
		}
		// Checked before it is saved, so a wrong path is said now rather than in the status later.
		d, err := geoip.Open(req.Path)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, req.Path+": "+err.Error())
		}
		_ = d.Close()
		set.Path = req.Path
	default:
		if req.Enabled {
			return nil, connect.NewError(connect.CodeInvalidArgument, "choose where the database comes from")
		}
	}
	if err := a.s.store.SetSetting(geoSettingKey, set); err != nil {
		return nil, internal("could not save the settings", err)
	}
	select {
	case a.s.geo.wake <- struct{}{}:
	default:
	}
	return a.geoIP()
}

func (a admin) LookupGeoIp(ctx context.Context, req *inabav1.LookupGeoIpRequest) (*inabav1.LookupGeoIpResponse, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	if _, err := netip.ParseAddr(req.Ip); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "not an IP address: "+req.Ip)
	}
	if !a.s.geo.status().Loaded {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "GeoIP has no database open")
	}
	place, local := a.s.geo.locate(req.Ip, languages(ctx))
	return &inabav1.LookupGeoIpResponse{Location: place, LocalNetwork: local}, nil
}

// serveGeoIPUpload takes an administrator's own database, the MMDB file as the request's body, at
// PUT /v1/geoip/database: streamed to disk, and in use only once it opens as one.
func (s *Server) serveGeoIPUpload(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r.Context()); err != nil {
		writeError(w, http.StatusForbidden, "permission_denied", "only an administrator can manage the server")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, geoip.MaxBytes)
	g := s.geo
	g.work.Lock()
	path := g.uploaded()
	d, err := geoip.Save(r.Body, path, g.release(path))
	if d != nil {
		_ = d.Close()
	}
	// In use at once when it is the source, the new file or, when it did not take, the old one.
	var set geoSettings
	if serr := s.store.Setting(geoSettingKey, &set); serr == nil && set.Enabled && set.Source == inabav1.GeoIpSource_GEO_IP_SOURCE_UPLOADED {
		g.failed(g.open(path, set.Source))
	}
	g.work.Unlock()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_argument", "that is not a database GeoIP can use: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
