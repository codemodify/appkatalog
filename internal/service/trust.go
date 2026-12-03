package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/sign"
	httpclient "goframework.io/networking-http-client"
)

// keyChanged is the warning of a publisher key change without a signed
// rotation (spec 3.3).
const keyChanged = "The publisher's key changed without a signed rotation. This can mean the publisher lost its key, or that someone else took over its proof location."

// fetchProof reads a publisher's proof file at its proof location, over
// HTTPS, its certificate checked, 1 MiB at most.
func (thisRef *Service) fetchProof(ctx context.Context, publisher string) (format.Proof, error) {
	location, err := format.ProofURL(publisher)
	if err != nil {
		return format.Proof{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	data, _, err := httpclient.Get(ctx, thisRef.options.HTTP, location, format.MaxProof)
	if err != nil {
		return format.Proof{}, fmt.Errorf("the proof file at %s: %w", location, err)
	}
	proof, err := format.ParseProof(data, publisher)
	if err != nil {
		return format.Proof{}, fmt.Errorf("the proof file at %s: %w", location, proofInvalid{err})
	}
	return proof, nil
}

// proofInvalid is a proof file that was read but does not parse.
type proofInvalid struct{ err error }

func (thisRef proofInvalid) Error() string { return thisRef.err.Error() }
func (thisRef proofInvalid) Unwrap() error { return thisRef.err }

// proofProblem is why the proof location could not be used, in a few
// technical words (the owner, 2026-11-22): "proof file missing (HTTP
// 404)", "proof file: HTTP 503", "proof file invalid: <why>", "proof host
// unreachable: <why>"; "" for none.
func proofProblem(err error) string {
	if err == nil {
		return ""
	}
	var status *httpclient.StatusError
	if errors.As(err, &status) && status.Response != nil {
		if status.Response.StatusCode == http.StatusNotFound {
			return "proof file missing (HTTP 404)"
		}
		return fmt.Sprintf("proof file: HTTP %d", status.Response.StatusCode)
	}
	var invalid proofInvalid
	if errors.As(err, &invalid) {
		return "proof file invalid: " + shortError(invalid.err)
	}
	return "proof host unreachable: " + shortError(err)
}

// proofCheck is a read of a publisher's proof location, and its further
// places' checks.
type proofCheck struct {
	checked, problem string
	places           []placeCheck
}

// checkProofLater reads a publisher's proof location in the background
// when it was never tried, or last tried a day ago or more (proofAge; a
// publisher not pinned yet: once a run), with fetchProof's own timeout:
// the details never wait for it. The result goes to the pin (trust.json)
// or to proofChecks, its further places are read after it
// (checkPlacesLater), and the catalogue's change tells the UIs to ask
// again. Under the lock.
func (thisRef *Service) checkProofLater(publisher string) {
	if publisher == "" {
		return
	}
	pin := thisRef.trust.Publishers[publisher]
	if pin != nil && pin.Tried != "" {
		if tried, err := time.Parse(time.RFC3339, pin.Tried); err == nil && thisRef.now().Sub(tried) < proofAge {
			return
		}
	}
	if _, done := thisRef.proofChecks[publisher]; pin == nil && done {
		return
	}
	if thisRef.proofChecking == nil {
		thisRef.proofChecking = map[string]bool{}
	}
	if thisRef.proofChecking[publisher] {
		return
	}
	thisRef.proofChecking[publisher] = true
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
		proof, err := thisRef.fetchProof(ctx, publisher)
		thisRef.lock.Lock()
		defer thisRef.lock.Unlock()
		delete(thisRef.proofChecking, publisher)
		select {
		case <-thisRef.closed:
			return
		default:
		}
		problem := proofProblem(err)
		if pin := thisRef.trust.Publishers[publisher]; pin != nil {
			pin.ProofError, pin.Tried = problem, thisRef.stamp()
			if err == nil {
				pin.Checked = thisRef.stamp()
				pin.KeyMissing = !anyKeyIn(pin.Keys, proof.Keys)
			}
			thisRef.save("trust.json")
		} else {
			if thisRef.proofChecks == nil {
				thisRef.proofChecks = map[string]*proofCheck{}
			}
			check := thisRef.proofChecks[publisher]
			if check == nil {
				check = &proofCheck{}
				thisRef.proofChecks[publisher] = check
			}
			check.problem = problem
			if err == nil {
				check.checked = thisRef.stamp()
			}
		}
		if err == nil {
			thisRef.checkPlacesLater(publisher, proof)
		}
		thisRef.changed()
	}()
}

// anyKeyIn is whether a proof lists one of the pinned keys (not retired).
func anyKeyIn(pinned, listed []format.ProofKey) bool {
	for _, key := range pinned {
		if key.Retired != "" {
			continue
		}
		if found, ok := findKey(listed, key.ID); ok && found.Public == key.Public {
			return true
		}
	}
	return false
}

// trustedKey is the publisher key that may verify a release signed by
// keyID that this registry first saw at seen (spec 3.2, 3.3): the pin
// decides; at first install (no pin) the proof location is read and its
// keys pinned; a key the pin does not hold sends the daemon to the proof
// location, where signed rotations from a pinned key are followed
// silently, and a key no rotation reaches stops the publisher's updates
// until the user accepts it. When the proof location cannot be read (an
// air-gapped registry), the keys and rotations the registry's index
// vouches for take its place (owner, after M1), unless the policy
// switched vouching off (Settings.Vouched "off": a brand's or a fleet's). A key revoked (by the
// publisher, or in the registry's index) is refused for releases seen at
// or after the time it was compromised; a retired key for releases seen
// after it retired.
func (thisRef *Service) trustedKey(ctx context.Context, publisher, keyID string, seen time.Time, body format.IndexBody) (sign.Public, []string, error) {
	index := body.Revoked.Keys
	var notes []string
	thisRef.lock.Lock()
	pin := thisRef.trust.Publishers[publisher]
	var known bool
	if pin != nil {
		_, known = findKey(pin.Keys, keyID)
	}
	thisRef.lock.Unlock()

	if pin == nil || !known {
		proof, err := thisRef.fetchProof(ctx, publisher)
		proofErr := err
		vouchedBy, vouchedChecked := "", ""
		vouching := thisRef.vouching() // the user's setting, and the fleet's

		if err != nil && vouching {
			if entry, listed := vouched(body, publisher); listed {
				notes = append(notes, fmt.Sprintf("%v; the keys the registry %s vouches for (checked %s) are used", err, body.Registry.ID, entry.Checked))
				proof = format.Proof{Kind: format.KindProof, Schema: format.Schema, Publisher: publisher, Keys: entry.Keys, Rotations: entry.Rotations}
				vouchedBy, vouchedChecked, err = body.Registry.ID, entry.Checked, nil
			}
		}
		thisRef.lock.Lock()
		pin = thisRef.trust.Publishers[publisher]
		switch {
		case err != nil && pin == nil && !vouching:
			thisRef.lock.Unlock()
			return sign.Public{}, nil, refused("%s: the publisher's keys are not pinned, %v, and the policy takes no registry's word for a publisher's keys (vouched: off); pin its key: appkatalog trust accept %s <id>:ed25519:<key>", publisher, err, publisher)
		case err != nil && pin == nil:
			thisRef.lock.Unlock()
			return sign.Public{}, nil, refused("%s: the publisher's keys are not pinned, the registry vouches for none, and %v; to trust it without its proof location, pin its key: appkatalog trust accept %s <id>:ed25519:<key>", publisher, err, publisher)
		case err != nil:
			thisRef.lock.Unlock()
			return sign.Public{}, nil, refused("%s: the release is signed by %s, a key not pinned, and %v", publisher, keyID, err)
		case pin == nil:
			pin = &pinnedPublisher{Pinned: thisRef.stamp(), Vouched: vouchedBy}
			for _, key := range proof.Keys {
				pin.Keys = append(pin.Keys, key)
			}
			thisRef.trust.Publishers[publisher] = pin
			if vouchedBy != "" {
				notes = append(notes, fmt.Sprintf("pinned %s's keys (%s) at first install, as the registry %s vouches for them", publisher, keyIDs(pin.Keys), vouchedBy))
			} else {
				notes = append(notes, fmt.Sprintf("pinned %s's keys (%s) at first install, from its proof location", publisher, keyIDs(pin.Keys)))
			}
		default:
			followed := follow(pin, proof)
			for _, id := range followed {
				notes = append(notes, fmt.Sprintf("%s rotated its key to %s (a signed rotation): followed", publisher, id))
			}
		}
		if vouchedBy == "" {
			pin.Checked = thisRef.stamp()
			pin.Revoked = proof.Revoked
		} else if pin.Vouched == vouchedBy {
			pin.VouchedChecked = vouchedChecked
		}
		pin.ProofError, pin.Tried = proofProblem(proofErr), thisRef.stamp()
		if proofErr == nil {
			pin.KeyMissing = !anyKeyIn(pin.Keys, proof.Keys)
			thisRef.checkPlacesLater(publisher, proof)
		}
		retire(pin, proof)
		if _, ok := findKey(pin.Keys, keyID); !ok {
			if key, listed := findKey(proof.Keys, keyID); listed {
				pin.Changed = &key
				thisRef.save("trust.json")
				thisRef.lock.Unlock()
				thisRef.options.Log("warning", publisher+": "+keyChanged)
				return sign.Public{}, notes, refused("%s: %s Updates from it stop until you accept the key %s: appkatalog trust accept %s %s", publisher, keyChanged, keyID, publisher, keyID)
			}
			thisRef.save("trust.json")
			thisRef.lock.Unlock()
			return sign.Public{}, notes, refused("%s: the release is signed by %s, a key the publisher does not list", publisher, keyID)
		}
		if err := thisRef.save("trust.json"); err != nil {
			thisRef.lock.Unlock()
			return sign.Public{}, notes, err
		}
		thisRef.lock.Unlock()
	}

	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	pin = thisRef.trust.Publishers[publisher]
	key, _ := findKey(pin.Keys, keyID)
	public, err := sign.ParseIDPublic(key.ID + ":" + key.Public)
	if err != nil {
		return sign.Public{}, notes, refused("%s: the pinned key %s: %v", publisher, keyID, err)
	}
	if key.Retired != "" {
		if retired, err := format.ParseTime("retired", key.Retired); err == nil && !seen.Before(retired) {
			return sign.Public{}, notes, refused("%s: the release was first seen %s, after its key %s retired (%s)", publisher, seen.Format(time.RFC3339), keyID, key.Retired)
		}
	}
	for _, revoked := range pin.Revoked {
		if revoked.ID == keyID {
			if since, err := format.ParseTime("since", revoked.CompromisedSince); err == nil && !seen.Before(since) {
				return sign.Public{}, notes, refused("%s: the release is signed by %s, a key the publisher revoked (compromised since %s)", publisher, keyID, revoked.CompromisedSince)
			}
		}
	}
	for _, revoked := range index {
		if revoked.Publisher == publisher && revoked.Key == keyID {
			if since, err := format.ParseTime("since", revoked.CompromisedSince); err == nil && !seen.Before(since) {
				return sign.Public{}, notes, refused("%s: the release is signed by %s, a key the registry lists as revoked (compromised since %s)", publisher, keyID, revoked.CompromisedSince)
			}
		}
	}
	return public, notes, nil
}

// shortError is the last part of a proof location's error ("no such
// host", "connection refused"), "" for none.
func shortError(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if at := strings.LastIndex(text, ": "); at >= 0 && at+2 < len(text) {
		text = text[at+2:]
	}
	return text
}

// vouched is the index's entry of a publisher: the keys the registry
// checked at its proof location.
func vouched(body format.IndexBody, publisher string) (format.IndexPublisher, bool) {
	for _, entry := range body.Publishers {
		if entry.ID == publisher {
			return entry, true
		}
	}
	return format.IndexPublisher{}, false
}

// follow adds to the pin every key a chain of signed rotations from a
// pinned key reaches, and returns their IDs.
func follow(pin *pinnedPublisher, proof format.Proof) []string {
	var added []string
	for progress := true; progress; {
		progress = false
		for _, statement := range proof.Rotations {
			body, err := format.ParseRotation(statement, proof.Publisher)
			if err != nil {
				continue
			}
			from, ok := findKey(pin.Keys, body.From)
			if !ok {
				continue
			}
			if _, have := findKey(pin.Keys, body.To); have {
				continue
			}
			public, err := sign.ParseIDPublic(from.ID + ":" + from.Public)
			if err != nil || statement.Signature.Key != from.ID || sign.Verify(public, sign.Rotation, statement.Signed, statement.Signature) != nil {
				continue
			}
			key := format.ProofKey{ID: body.To, Public: body.ToPublic, Added: body.At}
			if listed, ok := findKey(proof.Keys, body.To); ok {
				key = listed
			}
			pin.Keys = append(pin.Keys, key)
			added = append(added, body.To)
			progress = true
		}
	}
	return added
}

// retire copies the proof's retirements onto the pinned keys.
func retire(pin *pinnedPublisher, proof format.Proof) {
	for i, key := range pin.Keys {
		if listed, ok := findKey(proof.Keys, key.ID); ok && listed.Public == key.Public && listed.Retired != "" {
			pin.Keys[i].Retired = listed.Retired
		}
	}
}

func findKey(keys []format.ProofKey, id string) (format.ProofKey, bool) {
	for _, key := range keys {
		if key.ID == id {
			return key, true
		}
	}
	return format.ProofKey{}, false
}

func keyIDs(keys []format.ProofKey) string {
	var ids []string
	for _, key := range keys {
		ids = append(ids, key.ID)
	}
	return strings.Join(ids, ", ")
}

// Trust is the pinned publisher keys.
func (thisRef *Service) Trust(context.Context) ([]akapi.Publisher, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	// App Katalog's own publisher (appkatalog.net: the platform, not a publisher; the owner,
	// 2026-12-03) is not listed, unless its key needs the person (changed, missing)
	self, _, _ := format.SplitAppID(thisRef.options.SelfApp)
	rows := []akapi.Publisher{}
	for _, row := range thisRef.publisherRows() {
		if row.ID == self && self != "" && row.Changed == nil && !row.KeyMissing {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (thisRef *Service) publisherRows() []akapi.Publisher {
	rows := []akapi.Publisher{}
	for id, pin := range thisRef.trust.Publishers {
		rows = append(rows, publisherRow(id, pin))
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return rows
}

func publisherRow(id string, pin *pinnedPublisher) akapi.Publisher {
	row := akapi.Publisher{ID: id, Pinned: pin.Pinned, Vouched: pin.Vouched, Keys: []akapi.Key{},
		Checked: pin.Checked, ProofError: pin.ProofError, VouchedChecked: pin.VouchedChecked, KeyMissing: pin.KeyMissing}
	row.Proof, _ = format.ProofURL(id)
	for _, key := range pin.Keys {
		shown := akapi.Key{ID: key.ID, Public: key.Public, Retired: key.Retired}
		for _, revoked := range pin.Revoked {
			if revoked.ID == key.ID {
				shown.Revoked = revoked.CompromisedSince
			}
		}
		row.Keys = append(row.Keys, shown)
	}
	if pin.Changed != nil {
		row.Changed = &akapi.Key{ID: pin.Changed.ID, Public: pin.Changed.Public}
	}
	row.Level, row.Proven, row.Places = placeRows(id, pin.Places, provenPin(pin))
	return row
}

// AcceptKey accepts a publisher's key: the one a key change showed (by its
// ID), or one given whole ("<id>:ed25519:<key>"), pinned at once (how a
// publisher is trusted without its proof location: air-gapped, or before
// its first install).
func (thisRef *Service) AcceptKey(_ context.Context, request akapi.AcceptRequest) (akapi.Publisher, error) {
	if err := format.CheckPublisherID(request.Publisher); err != nil {
		return akapi.Publisher{}, err
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	pin := thisRef.trust.Publishers[request.Publisher]
	var key format.ProofKey
	if strings.Contains(request.Key, ":") {
		public, err := sign.ParseIDPublic(request.Key)
		if err != nil {
			return akapi.Publisher{}, err
		}
		key = format.ProofKey{ID: public.ID, Public: sign.FormatPublic(public.Key), Added: thisRef.stamp()}
	} else {
		if pin == nil || pin.Changed == nil || pin.Changed.ID != request.Key {
			return akapi.Publisher{}, fmt.Errorf("%s: no key change to %s to accept (give the key whole: <id>:ed25519:<key>)", request.Publisher, request.Key)
		}
		key = *pin.Changed
	}
	if pin != nil && len(pin.Keys) > 0 && thisRef.settings.KeyChange == "refuse" {
		if _, have := findKey(pin.Keys, key.ID); !have {
			return akapi.Publisher{}, refused("%s: accepting a changed key is not allowed here (key_change: refuse)", request.Publisher)
		}
	}
	if pin == nil {
		pin = &pinnedPublisher{Pinned: thisRef.stamp()}
		thisRef.trust.Publishers[request.Publisher] = pin
	}
	if _, have := findKey(pin.Keys, key.ID); !have {
		pin.Keys = append(pin.Keys, key)
	}
	if pin.Changed != nil && pin.Changed.ID == key.ID {
		pin.Changed = nil
	}
	return publisherRow(request.Publisher, pin), thisRef.save("trust.json")
}

// ForgetPublisher forgets a publisher's pinned keys (the next install reads
// its proof location again).
func (thisRef *Service) ForgetPublisher(_ context.Context, publisher string) ([]akapi.Publisher, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if _, ok := thisRef.trust.Publishers[publisher]; !ok {
		return nil, fmt.Errorf("no pinned keys for %s", publisher)
	}
	delete(thisRef.trust.Publishers, publisher)
	return thisRef.publisherRows(), thisRef.save("trust.json")
}

// keyState is the app's publisher key state for the details.
func (thisRef *Service) keyState(publisher string) string {
	pin := thisRef.trust.Publishers[publisher]
	switch {
	case pin == nil:
		return "first-install"
	case pin.Changed != nil:
		return "changed"
	}
	return "pinned"
}
