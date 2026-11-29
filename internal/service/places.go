package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	httpclient "goframework.io/networking-http-client"
)

// proofAge is how long a read of a proof location holds: it is tried
// again after it (spec 3.2: at most daily), its further places with it.
const proofAge = 24 * time.Hour

// placeMismatch is a further place's proof file that was read and parses
// but does not prove the publisher: another publisher, another key.
type placeMismatch struct{ err error }

func (thisRef placeMismatch) Error() string { return thisRef.err.Error() }
func (thisRef placeMismatch) Unwrap() error { return thisRef.err }

// fetchPlace reads a further place's proof file with fetchProof's limits
// (HTTPS, its certificate checked, 1 MiB, a minute) and checks it against
// the publisher's own proof file, main (spec 3.2a).
func (thisRef *Service) fetchPlace(ctx context.Context, place string, main format.Proof) error {
	location, err := format.ProofURL(place)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	data, _, err := httpclient.Get(ctx, thisRef.options.HTTP, location, format.MaxProof)
	if err != nil {
		return fmt.Errorf("the proof file at %s: %w", location, err)
	}
	if err := format.CheckPlace(data, main); err != nil {
		if errors.Is(err, format.ErrPlaceKey) || errors.Is(err, format.ErrPlacePublisher) {
			return placeMismatch{err}
		}
		return fmt.Errorf("the proof file at %s: %w", location, proofInvalid{err})
	}
	return nil
}

// placeProblem is why a further place does not count, in a few words:
// "different key", "names another publisher (x)", or proofProblem's.
func placeProblem(err error) string {
	var mismatch placeMismatch
	switch {
	case err == nil:
		return ""
	case errors.As(err, &mismatch) && errors.Is(err, format.ErrPlaceKey):
		return "different key"
	case errors.As(err, &mismatch):
		return mismatch.Error()
	}
	return proofProblem(err)
}

// placesOf is the list a pin or a read of an unpinned publisher keeps.
func (thisRef *Service) placesOf(publisher string) *[]placeCheck {
	if pin := thisRef.trust.Publishers[publisher]; pin != nil {
		return &pin.Places
	}
	if check, ok := thisRef.proofChecks[publisher]; ok {
		return &check.places
	}
	return nil
}

// checkPlacesLater takes the further places a proof file just read lists
// (spec 3.2a), keeping the last result of each still listed, and reads
// them in the background, each with fetchPlace's own limits: the details
// never wait for them. The results go where the main read's went (the pin
// in trust.json, or proofChecks), and the catalogue's change tells the
// UIs to ask again. Under the lock, after the main read was recorded.
func (thisRef *Service) checkPlacesLater(publisher string, main format.Proof) {
	kept := thisRef.placesOf(publisher)
	if kept == nil {
		return
	}
	last := map[string]placeCheck{}
	for _, check := range *kept {
		last[check.Place] = check
	}
	listed := []placeCheck{}
	for _, place := range main.Also {
		check, ok := last[place]
		if !ok {
			check = placeCheck{Place: place}
		}
		listed = append(listed, check)
	}
	if len(listed) == 0 {
		listed = nil
	}
	*kept = listed
	if len(main.Also) == 0 {
		return
	}
	if thisRef.placesChecking == nil {
		thisRef.placesChecking = map[string]bool{}
	}
	if thisRef.placesChecking[publisher] {
		return
	}
	thisRef.placesChecking[publisher] = true
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-thisRef.closed:
				cancel()
			case <-ctx.Done():
			}
		}()
		results := make([]error, len(main.Also))
		var wait sync.WaitGroup
		for i, place := range main.Also {
			wait.Go(func() { results[i] = thisRef.fetchPlace(ctx, place, main) })
		}
		wait.Wait()
		thisRef.lock.Lock()
		defer thisRef.lock.Unlock()
		delete(thisRef.placesChecking, publisher)
		select {
		case <-thisRef.closed:
			return
		default:
		}
		kept := thisRef.placesOf(publisher)
		if kept == nil {
			return
		}
		at := thisRef.stamp()
		for i, place := range main.Also {
			for j := range *kept {
				if (*kept)[j].Place != place {
					continue
				}
				if problem := placeProblem(results[i]); problem != "" {
					(*kept)[j].Problem = problem
				} else {
					(*kept)[j].Problem, (*kept)[j].Checked = "", at
				}
			}
		}
		if thisRef.trust.Publishers[publisher] != nil {
			thisRef.save("trust.json")
		}
		thisRef.changed()
	}()
}

// placeRows are the further places as the details show them, and the
// level: the publisher's proof location counts as one owner when proven
// (it proves the pinned keys), and each place proven adds its owner once
// (format.Controller); a failed place or one not checked adds none.
func placeRows(publisher string, checks []placeCheck, proven bool) (string, int, []akapi.Place) {
	var rows []akapi.Place
	owners := map[string]string{format.Controller(publisher): publisher}
	for _, check := range checks {
		row := akapi.Place{Place: check.Place, Checked: check.Checked, Problem: check.Problem}
		row.URL, _ = format.ProofURL(check.Place)
		switch {
		case check.Problem != "":
			row.State = "failed"
		case check.Checked == "":
			row.State = "not checked"
		default:
			controller := format.Controller(check.Place)
			if owner, seen := owners[controller]; seen {
				row.State, row.SameAs = "same owner", owner
			} else {
				row.State = "proven"
				owners[controller] = check.Place
			}
		}
		rows = append(rows, row)
	}
	if !proven {
		return "", 0, rows
	}
	return format.Level(len(owners)), len(owners), rows
}

// provenPin is whether the proof location, last read, proves the pinned
// keys: read without a problem, listing a pinned key, no change waiting,
// no key revoked (the UIs' "proven").
func provenPin(pin *pinnedPublisher) bool {
	if pin.Checked == "" || pin.ProofError != "" || pin.KeyMissing || pin.Changed != nil {
		return false
	}
	for _, revoked := range pin.Revoked {
		if _, ok := findKey(pin.Keys, revoked.ID); ok {
			return false
		}
	}
	return true
}
