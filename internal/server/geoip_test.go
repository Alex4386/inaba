package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/geoip"
	"github.com/Alex4386/inaba/internal/geoip/geoiptest"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
)

func newGeoServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.geo.use(nil, "", 0) })
	handler, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return s, srv
}

// GeoIP's settings and its test lookup are an administrator's; others are refused.
func TestGeoIPIsForAdministrators(t *testing.T) {
	s, srv := newGeoServer(t)
	a := admin{s}
	u, _ := s.store.AddLocalUser("ann", "pw", false, nil)
	_, secret, _ := s.store.NewToken(store.KindAPI, u.ID, "ci", 0)
	member := withUser(s, u, secret)
	if _, err := a.GetGeoIp(member, &inabav1.GetGeoIpRequest{}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("get: %v", err)
	}
	if _, err := a.SetGeoIp(member, &inabav1.GeoIpSettings{Enabled: true, Source: inabav1.GeoIpSource_GEO_IP_SOURCE_UPLOADED}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("set: %v", err)
	}
	if _, err := a.LookupGeoIp(member, &inabav1.LookupGeoIpRequest{Ip: geoiptest.SeoulIP}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("lookup: %v", err)
	}
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/v1/geoip/database", bytes.NewReader(geoiptest.City(t, "Test-City")))
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("upload: %d", res.StatusCode)
	}
	if _, err := os.Stat(s.geo.uploaded()); !os.IsNotExist(err) {
		t.Fatalf("a refused upload was kept: %v", err)
	}
	// Off by default: nothing open, nothing to credit.
	if got, err := a.GetGeoIp(trusted, &inabav1.GetGeoIpRequest{}); err != nil || got.Settings.Enabled || got.Status.Loaded || got.Status.Credit != nil {
		t.Fatalf("by default: %v %v", got, err)
	}
}

// An uploaded database is checked, then used once GeoIP is on with it (GeoLite credited, as its
// licence asks however it came): sign-ins are named where
// they were used, an address inside a network is said to be, and nothing is while it is off.
func TestGeoIPFromAnUploadedDatabase(t *testing.T) {
	s, srv := newGeoServer(t)
	a := admin{s}
	u, _ := s.store.AddLocalUser("root", "pw", true, nil)
	_, secret, _ := s.store.NewToken(store.KindAPI, u.ID, "ci", 0)
	upload := func(body []byte) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/v1/geoip/database", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+secret)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := upload([]byte("not a database")); code != http.StatusBadRequest {
		t.Fatalf("a bad upload: %d", code)
	}
	if code := upload(geoiptest.City(t, "GeoLite2-City")); code != http.StatusNoContent {
		t.Fatalf("upload: %d", code)
	}
	if place, local := s.locate(geoiptest.SeoulIP, nil); place != "" || local {
		t.Fatalf("looked up while off: %q %v", place, local)
	}
	got, err := a.SetGeoIp(trusted, &inabav1.GeoIpSettings{Enabled: true, Source: inabav1.GeoIpSource_GEO_IP_SOURCE_UPLOADED})
	if err != nil || !got.Settings.Enabled || !got.Status.HasUpload {
		t.Fatalf("set: %v %v", got, err)
	}
	s.geo.apply(context.Background())
	got, _ = a.GetGeoIp(trusted, &inabav1.GetGeoIpRequest{})
	if !got.Status.Loaded || got.Status.DatabaseType != "GeoLite2-City" || got.Status.FileBytes == 0 || got.Status.LastError != "" || got.Status.Credit.GetText() != geoip.MaxMindAttribution {
		t.Fatalf("status: %v", got.Status)
	}
	if res, err := a.LookupGeoIp(trusted, &inabav1.LookupGeoIpRequest{Ip: geoiptest.LondonIP}); err != nil || res.Location != "London, England, United Kingdom" {
		t.Fatalf("lookup: %v %v", res, err)
	}
	if res, err := a.LookupGeoIp(trusted, &inabav1.LookupGeoIpRequest{Ip: "100.64.1.2"}); err != nil || res.Location != "" || !res.LocalNetwork {
		t.Fatalf("CGNAT: %v %v", res, err)
	}
	if _, err := a.LookupGeoIp(trusted, &inabav1.LookupGeoIpRequest{Ip: "nowhere"}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("not an address: %v", err)
	}

	// A sign-in used from Seoul says so, in Korean to a Korean reader.
	ctx := context.WithValue(context.Background(), clientIPKey{}, mustAddr(geoiptest.SeoulIP))
	safari := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15"
	cookie, err := s.startSession(ctx, u, safari)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		req.AddCookie(cookie)
		req.Header.Set("Accept-Language", "ko-KR,ko;q=0.9")
		req.Header.Set("User-Agent", safari)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = jsonDecode(res, &out)
		return out
	}
	// Listed from loopback, a new address written at once: inside a network, not looked up.
	sessions, _ := get("/v1/me/sessions")["sessions"].([]any)
	if len(sessions) != 1 {
		t.Fatalf("sessions: %v", sessions)
	}
	if one := sessions[0].(map[string]any); one["lastIp"] != "127.0.0.1" || one["localNetwork"] != true || one["location"] != "" || one["device"] != "Safari · macOS" {
		t.Fatalf("a session used from loopback: %v", one)
	}
	addresses, _ := get("/v1/me/sessions/" + s.mustToken(t, cookie.Value) + "/addresses")["addresses"].([]any)
	if len(addresses) != 2 || addresses[1].(map[string]any)["ip"] != geoiptest.SeoulIP || addresses[1].(map[string]any)["location"] != "서울, 대한민국" {
		t.Fatalf("history: %v", addresses)
	}

	// A path on the server is checked before it is saved.
	if _, err := a.SetGeoIp(trusted, &inabav1.GeoIpSettings{Enabled: true, Source: inabav1.GeoIpSource_GEO_IP_SOURCE_FILE, Path: "relative.mmdb"}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("a relative path: %v", err)
	}
	bad := filepath.Join(testdir.New(t), "asn.mmdb")
	_ = os.WriteFile(bad, geoiptest.ASN(t), 0o600)
	if _, err := a.SetGeoIp(trusted, &inabav1.GeoIpSettings{Enabled: true, Source: inabav1.GeoIpSource_GEO_IP_SOURCE_FILE, Path: bad}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("an ASN database: %v", err)
	}

	// Off again: closed, and nothing is looked up.
	if _, err := a.SetGeoIp(trusted, &inabav1.GeoIpSettings{}); err != nil {
		t.Fatal(err)
	}
	s.geo.apply(context.Background())
	if place, local := s.locate(geoiptest.SeoulIP, nil); place != "" || local {
		t.Fatalf("looked up once off: %q %v", place, local)
	}
}

// With DB-IP, the server downloads the month's database (here from a stand-in for db-ip.com), uses
// it, and credits DB-IP wherever its locations are shown.
func TestGeoIPFromDBIP(t *testing.T) {
	s, srv := newGeoServer(t)
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_, _ = z.Write(geoiptest.City(t, "DBIP-City-Lite"))
	_ = z.Close()
	month := time.Now().UTC().Format("2006-01")
	dbip := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dbip-city-lite-"+month+".mmdb.gz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b.Bytes())
	}))
	defer dbip.Close()
	s.geo.dbipURL, s.geo.client = dbip.URL+"/dbip-city-lite-%s.mmdb.gz", dbip.Client()
	// An older month's, left from before, goes once the new one is in.
	_ = os.MkdirAll(s.geo.dir, 0o700)
	_ = os.WriteFile(filepath.Join(s.geo.dir, "dbip-city-lite-2000-01.mmdb"), geoiptest.City(t, "DBIP-City-Lite"), 0o600)

	if _, err := (admin{s}).SetGeoIp(trusted, &inabav1.GeoIpSettings{Enabled: true, Source: inabav1.GeoIpSource_GEO_IP_SOURCE_DB_IP_LITE}); err != nil {
		t.Fatal(err)
	}
	s.geo.apply(context.Background())
	st := s.geo.status()
	if !st.Loaded || st.DatabaseType != "DBIP-City-Lite" || st.LastError != "" || st.Credit.GetText() != geoip.Attribution || st.Credit.GetUrl() != geoip.AttributionURL {
		t.Fatalf("status: %v", st)
	}
	if files, _ := filepath.Glob(filepath.Join(s.geo.dir, "dbip-*")); len(files) != 1 || geoip.DBIPMonth(files[0]) != month {
		t.Fatalf("files: %v", files)
	}

	u, _ := s.store.AddLocalUser("root", "pw", true, nil)
	_, secret, _ := s.store.NewToken(store.KindAPI, u.ID, "ci", 0)
	code, listed := getJSON(t, srv.URL+"/v1/me/apps", secret)
	if credit, _ := listed["locationCredit"].(map[string]any); code != 200 || credit["text"] != geoip.Attribution || credit["url"] != geoip.AttributionURL {
		t.Fatalf("the list's credit: %d %v", code, listed)
	}

	// DB-IP out of reach: the month's database stays in use, and the error is said.
	dbip.Close()
	_ = os.Rename(filepath.Join(s.geo.dir, "dbip-city-lite-"+month+".mmdb"), filepath.Join(s.geo.dir, "dbip-city-lite-2000-02.mmdb"))
	s.geo.apply(context.Background())
	if st := s.geo.status(); !st.Loaded || st.LastError == "" {
		t.Fatalf("with DB-IP away: %v", st)
	}
}

func mustAddr(s string) netip.Addr { return netip.MustParseAddr(s) }

// MaxMind is offered only when the configuration file sets up an account; then the server downloads
// with it, credits GeoLite, and says which edition, never the licence key.
func TestGeoIPFromMaxMind(t *testing.T) {
	s, srv := newGeoServer(t)
	set := &inabav1.GeoIpSettings{Enabled: true, Source: inabav1.GeoIpSource_GEO_IP_SOURCE_MAXMIND}
	if _, err := (admin{s}).SetGeoIp(trusted, set); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("chosen with no account: %v", err)
	}

	const key = "s3cr3t-licence_mmk"
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	city := geoiptest.City(t, "GeoLite2-City")
	_ = w.WriteHeader(&tar.Header{Name: "GeoLite2-City_20261208/GeoLite2-City.mmdb", Mode: 0o644, Size: int64(len(city)), Typeflag: tar.TypeReg})
	_, _ = w.Write(city)
	_ = w.Close()
	_ = z.Close()
	up := true
	mm := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, k, _ := r.BasicAuth(); !up || id != "42" || k != key {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write(b.Bytes())
	}))
	defer mm.Close()
	s.geo.maxmind = geoip.MaxMind{AccountID: "42", LicenseKey: key, Edition: "GeoLite2-City", URL: mm.URL + "/download"}
	s.geo.mmClient = mm.Client()

	if _, err := (admin{s}).SetGeoIp(trusted, set); err != nil {
		t.Fatal(err)
	}
	s.geo.apply(context.Background())
	st := s.geo.status()
	if !st.Loaded || st.DatabaseType != "GeoLite2-City" || st.LastError != "" || st.MaxmindEdition != "GeoLite2-City" || st.Credit.GetText() != geoip.MaxMindAttribution {
		t.Fatalf("status: %v", st)
	}

	// MaxMind refusing: the database stays in use, the error is said, and nowhere is the key.
	up = false
	_ = os.Chtimes(s.geo.maxmindFile(), time.Unix(0, 0), time.Unix(0, 0))
	s.geo.apply(context.Background())
	if st := s.geo.status(); !st.Loaded || st.LastError == "" {
		t.Fatalf("with MaxMind refusing: %v", st)
	}
	u, _ := s.store.AddLocalUser("root", "pw", true, nil)
	_, secret, _ := s.store.NewToken(store.KindAPI, u.ID, "ci", 0)
	req, _ := http.NewRequest("GET", srv.URL+"/v1/geoip", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Contains(body, []byte("GeoLite2-City")) || bytes.Contains(body, []byte(key)) {
		t.Fatalf("GET /v1/geoip: %d %s", res.StatusCode, body)
	}
	// Turned off, the release is not kept, as MaxMind's licence asks of one no longer updated.
	if _, err := (admin{s}).SetGeoIp(trusted, &inabav1.GeoIpSettings{}); err != nil {
		t.Fatal(err)
	}
	s.geo.apply(context.Background())
	if _, err := os.Stat(s.geo.maxmindFile()); !os.IsNotExist(err) {
		t.Fatalf("the MaxMind file is kept: %v", err)
	}
}

// The administrator's own file is never taken for an old MaxMind or DB-IP release, even when it
// sits in the GeoIP folder under such a name.
func TestGeoIPKeepsTheAdministratorsFile(t *testing.T) {
	s, _ := newGeoServer(t)
	_ = os.MkdirAll(s.geo.dir, 0o700)
	for _, name := range []string{"maxmind-GeoLite2-City.mmdb", "dbip-city-lite-2000-01.mmdb"} {
		own := filepath.Join(s.geo.dir, name)
		if err := os.WriteFile(own, geoiptest.City(t, "GeoLite2-City"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := (admin{s}).SetGeoIp(trusted, &inabav1.GeoIpSettings{Enabled: true, Source: inabav1.GeoIpSource_GEO_IP_SOURCE_FILE, Path: own}); err != nil {
			t.Fatal(err)
		}
		s.geo.apply(context.Background())
		// DB-IP's cleanup runs after a download; the file is spared there too.
		s.geo.dropBut("dbip-city-lite-", "", own)
		if st := s.geo.status(); !st.Loaded || st.LastError != "" {
			t.Fatalf("%s: status %v", name, st)
		}
		if _, err := os.Stat(own); err != nil {
			t.Fatalf("%s was removed: %v", name, err)
		}
	}
}
