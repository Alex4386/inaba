// Package geoiptest writes small MMDB files for tests, laid out as GeoIP2 City databases are.
package geoiptest

import (
	"bytes"
	"net"
	"testing"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
)

// Seoul is where 1.1.1.0/24 is in the database City writes, with Korean names; London is where
// 81.2.69.0/24 is, in English alone.
const (
	SeoulIP  = "1.1.1.1"
	LondonIP = "81.2.69.142"
)

func names(kv ...string) mmdbtype.Map {
	m := mmdbtype.Map{}
	for i := 0; i < len(kv); i += 2 {
		m[mmdbtype.String(kv[i])] = mmdbtype.String(kv[i+1])
	}
	return mmdbtype.Map{"names": m}
}

// City is a database of type dbType holding the two places above.
func City(t testing.TB, dbType string) []byte {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{DatabaseType: dbType, RecordSize: 24})
	if err != nil {
		t.Fatal(err)
	}
	for cidr, rec := range map[string]mmdbtype.Map{
		"1.1.1.0/24": {
			"city":         names("en", "Seoul", "ko", "서울"),
			"subdivisions": mmdbtype.Slice{names("en", "Seoul", "ko", "서울")},
			"country":      names("en", "South Korea", "ko", "대한민국"),
		},
		"81.2.69.0/24": {
			"city":         names("en", "London"),
			"subdivisions": mmdbtype.Slice{names("en", "England")},
			"country":      names("en", "United Kingdom"),
		},
	} {
		_, network, _ := net.ParseCIDR(cidr)
		if err := tree.Insert(network, rec); err != nil {
			t.Fatal(err)
		}
	}
	var b bytes.Buffer
	if _, err := tree.WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// ASN is a valid MMDB with no places in it, as an ASN database is.
func ASN(t testing.TB) []byte {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{DatabaseType: "Test-ASN", RecordSize: 24})
	if err != nil {
		t.Fatal(err)
	}
	_, network, _ := net.ParseCIDR("1.1.1.0/24")
	if err := tree.Insert(network, mmdbtype.Map{"autonomous_system_number": mmdbtype.Uint32(13335)}); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if _, err := tree.WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
