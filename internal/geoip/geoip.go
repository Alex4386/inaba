// Package geoip names the place an address is in, from a MaxMind DB file (MMDB) on the server's
// disk: DB-IP's free city database or MaxMind's with the server's account, which it downloads, or
// one the administrator brings
// (MaxMind's GeoLite2 or GeoIP2 City or Country, DB-IP's, IP2Location's MMDB). Lookups are made
// here, against the file; no address leaves the server.
package geoip

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
)

// MaxBytes is the largest database taken, downloaded, unpacked or uploaded. The largest city
// databases sold (DB-IP's and IP2Location's full ones) are some hundreds of megabytes; DB-IP's free
// one is about 130. Past this a file is refused, so a bad one cannot fill the disk.
const MaxBytes = 1 << 30

// DB is an open database with city or country data. It is safe for concurrent lookups.
type DB struct {
	r *maxminddb.Reader
}

// probes are addresses every city or country database places, to tell one from another kind of
// MMDB (such as an ASN database) as it is opened.
var probes = []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("2606:4700:4700::1111")}

// Open opens the MMDB at path, refusing one that is not an MMDB or places none of the probes
// in a city or a country.
func Open(path string) (*DB, error) {
	r, err := maxminddb.Open(path)
	if err != nil {
		return nil, fmt.Errorf("not a MaxMind DB file: %w", err)
	}
	d := &DB{r: r}
	for _, ip := range probes {
		var rec record
		if err := r.Lookup(ip).Decode(&rec); err != nil {
			_ = r.Close()
			return nil, fmt.Errorf("its records cannot be read as places: %w", err)
		}
		if len(rec.City.Names)+len(rec.Country.Names) > 0 {
			return d, nil
		}
	}
	_ = r.Close()
	return nil, errors.New("it has no city or country data")
}

// Close closes the file; the DB is not used after.
func (d *DB) Close() error { return d.r.Close() }

// Type is what the database says it is, such as "DBIP-City-Lite" or "GeoLite2-City".
func (d *DB) Type() string { return d.r.Metadata.DatabaseType }

// Built is when the database was built.
func (d *DB) Built() time.Time { return d.r.Metadata.BuildTime() }

// names are a place's names by language, as GeoIP2 databases have them ("en", "ja", "zh-CN", …).
type names map[string]string

// record is the part of a GeoIP2 City or Country record a place is named from. DB-IP's and
// IP2Location's MMDBs are laid out the same way.
type record struct {
	City struct {
		Names names `maxminddb:"names"`
	} `maxminddb:"city"`
	Subdivisions []struct {
		Names names `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	Country struct {
		Names names `maxminddb:"names"`
	} `maxminddb:"country"`
}

// in is the name in the first of langs it has, else in English.
func (n names) in(langs []string) string {
	for _, l := range append(langs, "en") {
		if v := n[l]; v != "" {
			return v
		}
	}
	return ""
}

// place is "City, Region, Country", leaving out what is missing and a region named as its city.
func (r *record) place(langs []string) string {
	var parts []string
	add := func(s string) {
		if s != "" && (len(parts) == 0 || parts[len(parts)-1] != s) {
			parts = append(parts, s)
		}
	}
	add(r.City.Names.in(langs))
	if len(r.Subdivisions) > 0 {
		add(r.Subdivisions[0].Names.in(langs))
	}
	add(r.Country.Names.in(langs))
	return strings.Join(parts, ", ")
}

// Lookup names where ip is, in the first of langs the database has a name in, else in English;
// "" when the database does not place it.
func (d *DB) Lookup(ip netip.Addr, langs []string) (string, error) {
	var rec record
	if err := d.r.Lookup(ip.Unmap()).Decode(&rec); err != nil {
		return "", err
	}
	return rec.place(langs), nil
}

// Languages are the database's names for the languages of an Accept-Language list, best first:
// each tag as it is, then its language alone; Chinese is "zh-CN" in GeoIP2 databases.
func Languages(tags []string) []string {
	var out []string
	for _, t := range tags {
		base, _, _ := strings.Cut(t, "-")
		out = append(out, t, base)
		if base == "zh" {
			out = append(out, "zh-CN")
		}
	}
	return out
}

// Save writes what r holds, up to MaxBytes, to path as a database: into a file beside it first,
// opened to check it, then moved into place at once, so path is never half written nor a bad file.
// release, when given, is called just before the move, to close a database open at path: Windows
// does not replace a file that is open. It answers the database, open.
func Save(r io.Reader, path string, release func()) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".download-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	n, err := io.Copy(tmp, io.LimitReader(r, MaxBytes+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	if n > MaxBytes {
		return nil, fmt.Errorf("the database is larger than %d MiB", MaxBytes>>20)
	}
	d, err := Open(tmp.Name())
	if err != nil {
		return nil, err
	}
	_ = d.Close()
	if release != nil {
		release()
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return nil, err
	}
	return Open(path)
}

// DBIPURL is where DB-IP publishes its free "IP to City Lite" database for a month (2006-01),
// gzipped, under CC BY 4.0, which asks that a place found with it credit DB-IP (Attribution).
const DBIPURL = "https://download.db-ip.com/free/dbip-city-lite-%s.mmdb.gz"

// DB-IP's credit, as its licence asks it be shown wherever its data is.
const (
	Attribution    = "IP Geolocation by DB-IP"
	AttributionURL = "https://db-ip.com"
)

// errUnpublished is a month DB-IP has not published yet.
var errUnpublished = errors.New("not published yet")

// FetchDBIP downloads DB-IP's database for now's month into dir as dbip-city-lite-2006-01.mmdb, or,
// before that is out, the previous month's; urlFormat is DBIPURL. A month no newer than have (the
// one there already, "" for none) is not fetched again. It answers the file's path and the
// database, or "" and nil when there is nothing newer.
func FetchDBIP(ctx context.Context, client *http.Client, urlFormat, dir string, now time.Time, have string) (string, *DB, error) {
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, m := range []string{month.Format("2006-01"), month.AddDate(0, -1, 0).Format("2006-01")} {
		if m <= have {
			return "", nil, nil
		}
		path := filepath.Join(dir, "dbip-city-lite-"+m+".mmdb")
		d, err := fetch(ctx, client, fmt.Sprintf(urlFormat, m), path)
		if !errors.Is(err, errUnpublished) {
			if err != nil {
				return "", nil, err
			}
			return path, d, nil
		}
	}
	return "", nil, fmt.Errorf("DB-IP has published no database for %s or the month before", month.Format("2006-01"))
}

// DBIPMonth is the month of a file FetchDBIP saved, "" for another file.
func DBIPMonth(path string) string {
	m, ok := strings.CutPrefix(filepath.Base(path), "dbip-city-lite-")
	m, ok2 := strings.CutSuffix(m, ".mmdb")
	if !ok || !ok2 {
		return ""
	}
	return m
}

func fetch(ctx context.Context, client *http.Client, url, path string) (*DB, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, errUnpublished
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	z, err := gzip.NewReader(io.LimitReader(res.Body, MaxBytes))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	d, err := Save(z, path, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	return d, nil
}

// Redirects lets a download follow a redirect only over HTTPS, to the host it started at or to one
// of hosts, so where sign-ins came from is not read from a database anyone on the way could hand
// over. Credentials sent to the first host are not sent on to another.
func Redirects(hosts ...string) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		ok := req.URL.Scheme == "https" && (req.URL.Host == via[0].URL.Host || slices.Contains(hosts, req.URL.Host))
		if !ok {
			return fmt.Errorf("refused redirect to %s://%s", req.URL.Scheme, req.URL.Host)
		}
		if req.URL.Host != via[0].URL.Host {
			req.Header.Del("Authorization")
		}
		return nil
	}
}

// MaxMind is an account's access to MaxMind's databases, from the server's configuration file.
// LicenseKey is a secret: it is sent to MaxMind and nowhere else, and no error says it.
type MaxMind struct {
	AccountID, LicenseKey string
	// Edition is the database, such as "GeoLite2-City" or "GeoIP2-City".
	Edition string
	// URL, when set, is downloaded in place of MaxMindURL's, for a mirror or a test.
	URL string
}

// MaxMindURL is MaxMind's documented download for an edition (%s), a .tar.gz holding its .mmdb,
// asked with HTTP basic authentication (account ID and licence key).
const MaxMindURL = "https://download.maxmind.com/geoip/databases/%s/download?suffix=tar.gz"

// MaxMindHosts are where MaxMind documents its downloads redirect to (Cloudflare R2, since January
// 2024), the only hosts besides the first that a MaxMind download follows.
var MaxMindHosts = []string{"mm-prod-geoip-databases.a2649acb697e2c09b632799562c076f2.r2.cloudflarestorage.com"}

// The credit MaxMind's GeoLite EULA (section 3) asks of whoever uses GeoLite data. GeoIP2, which is
// sold, asks none.
const (
	MaxMindAttribution    = "This product includes GeoLite Data created by MaxMind, available from https://www.maxmind.com."
	MaxMindAttributionURL = "https://www.maxmind.com"
)

func (m MaxMind) url() string {
	if m.URL != "" {
		return m.URL
	}
	return fmt.Sprintf(MaxMindURL, m.Edition)
}

// FetchMaxMind downloads m's database to path when MaxMind has one newer than the file there,
// which a HEAD request (not counted against the account's downloads) tells by its Last-Modified.
// The database is unpacked, opened to check it and moved into place at once, release called just
// before (as Save's). It answers the database, or nil when there is nothing newer.
func FetchMaxMind(ctx context.Context, client *http.Client, m MaxMind, path string, release func()) (*DB, error) {
	if info, err := os.Stat(path); err == nil {
		res, err := m.get(ctx, client, http.MethodHead)
		if err != nil {
			return nil, err
		}
		res.Body.Close()
		// The file's time is when it was downloaded, after the release it holds was out.
		if at, err := http.ParseTime(res.Header.Get("Last-Modified")); err == nil && !at.After(info.ModTime()) {
			return nil, nil
		}
	}
	res, err := m.get(ctx, client, http.MethodGet)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	d, err := unpack(io.LimitReader(res.Body, MaxBytes), m.Edition+".mmdb", path, release)
	if err != nil {
		return nil, fmt.Errorf("MaxMind %s: %w", m.Edition, err)
	}
	return d, nil
}

// get asks MaxMind for m's database; its errors name the edition, never the licence key.
func (m MaxMind) get(ctx context.Context, client *http.Client, method string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, m.url(), nil)
	if err != nil {
		return nil, fmt.Errorf("MaxMind %s: the download URL is not one", m.Edition)
	}
	req.SetBasicAuth(m.AccountID, m.LicenseKey)
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("MaxMind %s: %w", m.Edition, err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		if res.StatusCode == http.StatusUnauthorized {
			return nil, fmt.Errorf("MaxMind %s: %s: check geoip.maxmind.account_id and license_key, and that the account may download it", m.Edition, res.Status)
		}
		return nil, fmt.Errorf("MaxMind %s: %s", m.Edition, res.Status)
	}
	return res, nil
}

// unpack saves the regular file called name in the gzipped tar r (MaxMind's are
// "GeoLite2-City_20060102/GeoLite2-City.mmdb") to path. Nothing is written where the archive
// says: an entry that would leave its folder is not taken.
func unpack(r io.Reader, name, path string, release func()) (*DB, error) {
	z, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	t := tar.NewReader(z)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("the archive has no %s", name)
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && filepath.IsLocal(h.Name) && filepath.Base(h.Name) == name {
			return Save(t, path, release)
		}
	}
}
