package rules

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// testdata/withdraw.json is the rule's cases; the web's copy in public/sw.js (web/src/lib/withdraw.test.ts)
// checks itself against the same file.
func TestWithdrawn(t *testing.T) {
	b, err := os.ReadFile("testdata/withdraw.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string       `json:"name"`
		Shown    []Shown      `json:"shown"`
		Withdraw []Withdrawal `json:"withdraw"`
		Remove   []int        `json:"remove"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if got := Withdrawn(c.Shown, c.Withdraw); !slices.Equal(got, c.Remove) {
			t.Errorf("%s: got %v, want %v", c.Name, got, c.Remove)
		}
	}
}
