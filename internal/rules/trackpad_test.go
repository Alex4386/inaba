package rules

import (
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"testing"
)

var update = flag.Bool("update", false, "write testdata/trackpad.json's acts from the code, to be read over before committing")

// testdata/trackpad.json is what a run of touches makes; the web's copy (web/src/lib/trackpad.test.ts) checks
// itself against the same file.
func TestTrackpad(t *testing.T) {
	const file = "testdata/trackpad.json"
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string       `json:"name"`
		Events []TouchEvent `json:"events"`
		Acts   []PointerAct `json:"acts"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		var p Trackpad
		got := []PointerAct{}
		for _, e := range c.Events {
			got = append(got, p.Feed(e)...)
		}
		if *update {
			cases[i].Acts = got
		} else if !reflect.DeepEqual(got, append([]PointerAct{}, c.Acts...)) {
			t.Errorf("%s: got %+v, want %+v", c.Name, got, c.Acts)
		}
	}
	if *update {
		b, _ := json.MarshalIndent(cases, "", "  ")
		if err := os.WriteFile(file, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGain(t *testing.T) {
	for _, c := range []struct{ dist, dt, want float64 }{{10, 0.1, 1}, {55, 0.1, 2}, {1000, 0.1, MaxGain}, {5, 0, 1}} {
		if got := Gain(c.dist, c.dt); got != c.want {
			t.Errorf("Gain(%v, %v) = %v, want %v", c.dist, c.dt, got, c.want)
		}
	}
}
