package geoip

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Alex4386/inaba/internal/geoip/geoiptest"
	"github.com/Alex4386/inaba/internal/testdir"
)

func TestLookupNamesThePlaceInTheAskedLanguage(t *testing.T) {
	dir := testdir.New(t)
	d, err := Save(bytes.NewReader(geoiptest.City(t, "GeoLite2-City")), filepath.Join(dir, "city.mmdb"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if d.Type() != "GeoLite2-City" || d.Built().IsZero() {
		t.Fatalf("metadata: %q %v", d.Type(), d.Built())
	}
	for _, c := range []struct {
		ip    string
		langs []string
		want  string
	}{
		{geoiptest.SeoulIP, nil, "Seoul, South Korea"},
		{geoiptest.SeoulIP, Languages([]string{"ko-KR", "en"}), "서울, 대한민국"},
		{geoiptest.LondonIP, Languages([]string{"ko-KR"}), "London, England, United Kingdom"},
		{"9.9.9.9", nil, ""},
		{"::ffff:1.1.1.1", nil, "Seoul, South Korea"},
	} {
		if got, err := d.Lookup(netip.MustParseAddr(c.ip), c.langs); err != nil || got != c.want {
			t.Errorf("%s %v: %q %v, want %q", c.ip, c.langs, got, err, c.want)
		}
	}
}

func TestLanguages(t *testing.T) {
	if got := strings.Join(Languages([]string{"zh-Hant", "ja"}), " "); got != "zh-Hant zh zh-CN ja ja" {
		t.Fatalf("got %q", got)
	}
}

// Only a database with places in it is taken; a refused one leaves the file there as it was.
func TestSaveRefusesWhatIsNotACityDatabase(t *testing.T) {
	path := filepath.Join(testdir.New(t), "uploaded.mmdb")
	good := geoiptest.City(t, "Test-City")
	if err := os.WriteFile(path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"text": []byte("not a database"), "asn": geoiptest.ASN(t), "empty": nil} {
		released := false
		if _, err := Save(bytes.NewReader(body), path, func() { released = true }); err == nil || released {
			t.Errorf("%s: taken (released %v)", name, released)
		}
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, good) {
		t.Fatal("a refused file replaced the good one")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".download-*")); len(left) > 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func gz(t *testing.T, b []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(b)
	_ = w.Close()
	return out.Bytes()
}

// DB-IP's month is fetched, or the month before while it is not out, gunzipped into place; a
// month already there is not fetched again, and a bad file is refused.
func TestFetchDBIP(t *testing.T) {
	city := gz(t, geoiptest.City(t, "DBIP-City-Lite"))
	served := map[string][]byte{"/dbip-city-lite-2026-11.mmdb.gz": city}
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		b, ok := served[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	format := srv.URL + "/dbip-city-lite-%s.mmdb.gz"
	dir := testdir.New(t)
	now := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	ctx := context.Background()

	// December is not out: November's.
	path, d, err := FetchDBIP(ctx, srv.Client(), format, dir, now, "")
	if err != nil || d == nil || filepath.Base(path) != "dbip-city-lite-2026-11.mmdb" || DBIPMonth(path) != "2026-11" {
		t.Fatalf("got %q %v %v", path, d, err)
	}
	if got, _ := d.Lookup(netip.MustParseAddr(geoiptest.SeoulIP), nil); got != "Seoul, South Korea" {
		t.Fatalf("lookup: %q", got)
	}
	_ = d.Close()

	// Having November, only December is asked for, until it is out.
	asked = nil
	if path, d, err := FetchDBIP(ctx, srv.Client(), format, dir, now, "2026-11"); path != "" || d != nil || err != nil || len(asked) != 1 {
		t.Fatalf("again: %q %v %v, asked %v", path, d, err, asked)
	}
	served["/dbip-city-lite-2026-12.mmdb.gz"] = city
	if path, d, err := FetchDBIP(ctx, srv.Client(), format, dir, now, "2026-11"); err != nil || d == nil || DBIPMonth(path) != "2026-12" {
		t.Fatalf("December: %q %v %v", path, d, err)
	} else {
		_ = d.Close()
	}

	// A file that is not gzip, or not a database inside, is refused, and nothing is left of it.
	served["/dbip-city-lite-2027-01.mmdb.gz"] = []byte("<html>busy</html>")
	if _, _, err := FetchDBIP(ctx, srv.Client(), format, dir, now.AddDate(0, 1, 0), "2026-12"); err == nil {
		t.Fatal("a page taken for a database")
	}
	served["/dbip-city-lite-2027-01.mmdb.gz"] = gz(t, []byte("not a database"))
	if _, _, err := FetchDBIP(ctx, srv.Client(), format, dir, now.AddDate(0, 1, 0), "2026-12"); err == nil {
		t.Fatal("a bad file taken for a database")
	}
	if _, err := os.Stat(filepath.Join(dir, "dbip-city-lite-2027-01.mmdb")); !os.IsNotExist(err) {
		t.Fatalf("a bad file was saved: %v", err)
	}

	// Neither month out, with nothing there: said so.
	if _, _, err := FetchDBIP(ctx, srv.Client(), format, testdir.New(t), now.AddDate(1, 0, 0), ""); err == nil {
		t.Fatal("no error with no database")
	}
}

// tgz is a gzipped tar holding files by name, as MaxMind packs its databases.
func tgz(t *testing.T, files map[string][]byte) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for name, body := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(body)
	}
	_ = w.Close()
	_ = z.Close()
	return b.Bytes()
}

// MaxMind's download is asked with the account, followed to its storage (and only there, without
// the account), unpacked into place, and not fetched again until a newer release; what goes wrong
// is said without the licence key.
func TestFetchMaxMind(t *testing.T) {
	const key = "s3cr3t-licence_mmk"
	archive := tgz(t, map[string][]byte{"GeoLite2-City_20261208/LICENSE.txt": []byte("licence"), "GeoLite2-City_20261208/GeoLite2-City.mmdb": geoiptest.City(t, "GeoLite2-City")})
	storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the account was sent on to the storage")
		}
		_, _ = w.Write(archive)
	}))
	defer storage.Close()
	released := time.Now().Add(-time.Hour)
	gets := 0
	maxmind := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, k, ok := r.BasicAuth(); !ok || id != "1234" || k != key {
			http.Error(w, "Invalid account ID or license key", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/geoip/databases/GeoLite2-City/download" || r.URL.Query().Get("suffix") != "tar.gz" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Last-Modified", released.UTC().Format(http.TimeFormat))
		if r.Method == http.MethodGet {
			gets++
			http.Redirect(w, r, storage.URL+"/presigned?X-Amz-Signature=x", http.StatusFound)
		}
	}))
	defer maxmind.Close()
	storageHost := strings.TrimPrefix(storage.URL, "https://")
	// Both stand-ins share httptest's certificate, so one client trusts the two.
	client := maxmind.Client()
	client.CheckRedirect = Redirects(storageHost)
	m := MaxMind{AccountID: "1234", LicenseKey: key, Edition: "GeoLite2-City", URL: maxmind.URL + "/geoip/databases/GeoLite2-City/download?suffix=tar.gz"}
	dir := testdir.New(t)
	path := filepath.Join(dir, "maxmind-GeoLite2-City.mmdb")
	ctx := context.Background()
	noKey := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: no error", what)
		}
		if strings.Contains(err.Error(), key) {
			t.Fatalf("%s: the key is in %q", what, err)
		}
	}

	d, err := FetchMaxMind(ctx, client, m, path, nil)
	if err != nil || d == nil || d.Type() != "GeoLite2-City" {
		t.Fatalf("got %v %v", d, err)
	}
	_ = d.Close()
	// Nothing newer: asked with HEAD only.
	if d, err := FetchMaxMind(ctx, client, m, path, nil); d != nil || err != nil || gets != 1 {
		t.Fatalf("again: %v %v, %d downloads", d, err, gets)
	}
	// A new release is downloaded.
	released = time.Now().Add(time.Hour)
	if d, err := FetchMaxMind(ctx, client, m, path, nil); d == nil || err != nil || gets != 2 {
		t.Fatalf("newer: %v %v, %d downloads", d, err, gets)
	} else {
		_ = d.Close()
	}
	released = time.Now().Add(2 * time.Hour)

	// A redirect anywhere else is refused.
	other := maxmind.Client()
	other.CheckRedirect = Redirects(MaxMindHosts...)
	_, err = FetchMaxMind(ctx, other, m, path, nil)
	noKey("redirect elsewhere", err)
	// A wrong key is said, without the key.
	bad := m
	bad.LicenseKey = "wrong-" + key
	_, err = FetchMaxMind(ctx, client, bad, path, nil)
	noKey("wrong key", err)
	if strings.Contains(err.Error(), bad.LicenseKey) {
		t.Fatalf("the wrong key is in %q", err)
	}

	// An archive whose database would leave its folder, or is not a database, is refused, and the
	// one there stays.
	good, _ := os.ReadFile(path)
	for name, files := range map[string]map[string][]byte{
		"traversal": {"../GeoLite2-City.mmdb": geoiptest.City(t, "GeoLite2-City"), "/GeoLite2-City.mmdb": geoiptest.City(t, "GeoLite2-City")},
		"bad file":  {"GeoLite2-City_20261208/GeoLite2-City.mmdb": []byte("not a database")},
	} {
		archive = tgz(t, files)
		_, err := FetchMaxMind(ctx, client, m, path, nil)
		noKey(name, err)
		if b, _ := os.ReadFile(path); !bytes.Equal(b, good) {
			t.Fatalf("%s: the database there was replaced", name)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "GeoLite2-City.mmdb")); !os.IsNotExist(err) {
		t.Fatalf("written outside its folder: %v", err)
	}
}

func TestRedirects(t *testing.T) {
	from, _ := http.NewRequest("GET", "https://download.maxmind.com/geoip/databases/GeoLite2-City/download", nil)
	for to, ok := range map[string]bool{
		"https://download.maxmind.com/elsewhere":         true,
		"https://" + MaxMindHosts[0] + "/x":              true,
		"http://" + MaxMindHosts[0] + "/x":               false,
		"https://evil.example/x":                         false,
		"https://" + MaxMindHosts[0] + ".evil.example/x": false,
	} {
		req, _ := http.NewRequest("GET", to, nil)
		req.SetBasicAuth("id", "key")
		err := Redirects(MaxMindHosts...)(req, []*http.Request{from})
		if (err == nil) != ok {
			t.Errorf("%s: %v", to, err)
		}
		if err == nil && req.URL.Host != from.URL.Host && req.Header.Get("Authorization") != "" {
			t.Errorf("%s: the account goes along", to)
		}
	}
}
