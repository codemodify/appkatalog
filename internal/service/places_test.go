package service

import (
	"errors"
	"fmt"
	"testing"

	"github.com/codemodify/appkatalog/internal/format"
)

// TestPlaceRows: the level counts owners (spec 3.2a): the proof location
// is one, each proven place of another owner one more; a subdomain, a
// second path of one forge account or its pages domain counts once; a
// failed place or one not checked counts none and is named; nothing
// counts while the proof location does not prove the keys.
func TestPlaceRows(t *testing.T) {
	ok := func(place string) placeCheck { return placeCheck{Place: place, Checked: "2026-11-29T00:00:00Z"} }
	for _, each := range []struct {
		checks []placeCheck
		proven bool
		level  string
		owners int
		states []string
	}{
		{nil, true, format.LevelGreen, 1, nil},
		{nil, false, "", 0, nil},
		{[]placeCheck{ok("github.com/ana")}, true, format.LevelGold, 2, []string{"proven"}},
		{[]placeCheck{ok("github.com/ana")}, false, "", 0, []string{"proven"}},
		{[]placeCheck{ok("www.example.com"), ok("example.net"), ok("ana.github.io"), ok("github.com/ana")}, true, format.LevelPlatinum, 3,
			[]string{"same owner", "proven", "proven", "same owner"}},
		{[]placeCheck{{Place: "example.net", Problem: "different key"}, {Place: "codeberg.org/ana"}, ok("gitlab.com/acme/a"), ok("gitlab.com/acme/b")}, true, format.LevelGold, 2,
			[]string{"failed", "not checked", "proven", "same owner"}},
	} {
		level, owners, rows := placeRows("example.com", each.checks, each.proven)
		var states []string
		for _, row := range rows {
			states = append(states, row.State)
		}
		if level != each.level || owners != each.owners || fmt.Sprint(states) != fmt.Sprint(each.states) {
			t.Errorf("%v: %q %d %v", each.checks, level, owners, states)
		}
	}
	_, _, rows := placeRows("example.com", []placeCheck{ok("www.example.com"), ok("github.com/ana")}, true)
	if rows[0].SameAs != "example.com" || rows[1].URL != "https://raw.githubusercontent.com/ana/wellknown/HEAD/appkatalog.json" {
		t.Errorf("the rows: %+v", rows)
	}
}

func TestPlaceProblem(t *testing.T) {
	for err, want := range map[error]string{
		nil: "",
		placeMismatch{fmt.Errorf("%w (no f875f772645903f7)", format.ErrPlaceKey)}:      "different key",
		placeMismatch{fmt.Errorf("%w (example.org)", format.ErrPlacePublisher)}:        "names another publisher (example.org)",
		fmt.Errorf("the proof file at x: %w", proofInvalid{errors.New("a: not JSON")}): "proof file invalid: not JSON",
		errors.New("dial tcp: lookup example.org: no such host"):                       "proof host unreachable: no such host",
	} {
		if got := placeProblem(err); got != want {
			t.Errorf("%v: %q", err, got)
		}
	}
}

func TestProvenPin(t *testing.T) {
	key := format.ProofKey{ID: "f875f772645903f7", Public: "ed25519:Lzg_yLrsAh3cX9XHnVP0YaSN6PMdhRAqgDUTw8xzfuU"}
	good := pinnedPublisher{Keys: []format.ProofKey{key}, Checked: "2026-11-29T00:00:00Z"}
	if !provenPin(&good) {
		t.Error("a read pin not proven")
	}
	for name, change := range map[string]func(*pinnedPublisher){
		"never read":  func(pin *pinnedPublisher) { pin.Checked = "" },
		"last failed": func(pin *pinnedPublisher) { pin.ProofError = "proof file missing (HTTP 404)" },
		"key missing": func(pin *pinnedPublisher) { pin.KeyMissing = true },
		"key changed": func(pin *pinnedPublisher) { pin.Changed = &key },
		"key revoked": func(pin *pinnedPublisher) { pin.Revoked = []format.RevokedOwn{{ID: key.ID}} },
	} {
		pin := good
		change(&pin)
		if provenPin(&pin) {
			t.Errorf("%s: proven", name)
		}
	}
}
