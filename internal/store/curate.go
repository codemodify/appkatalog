package store

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/pack"
)

// The curators' decisions (spec 9.3, 9.4), each logged with the curator's
// name; and a publisher's yank of their own versions.

// Approve lets a waiting upload in: its publisher known from now on (a
// new publisher's first publish, spec 9.1), the version live.
func (thisRef *Store) Approve(id, curator string) error {
	thisRef.lock.Lock()
	made := thisRef.find(id)
	if made == nil || made.State != "waiting" {
		thisRef.lock.Unlock()
		return fmt.Errorf("no upload %s waiting", id)
	}
	proof := made.Proof
	thisRef.state.Known[made.Publisher] = thisRef.stamp()
	thisRef.logEvent(curator, "let in the publisher", made.Publisher, "")
	thisRef.lock.Unlock()
	if err := thisRef.goLive(made, filepath.Join(thisRef.config.State, "uploads", id), proof); err != nil {
		thisRef.decide(made, "rejected", err.Error(), curator)
		return err
	}
	return nil
}

// Reject refuses a waiting upload, with a reason the publisher reads in
// its state.
func (thisRef *Store) Reject(id, curator, reason string) error {
	if reason == "" {
		return fmt.Errorf("a rejection says why")
	}
	thisRef.lock.Lock()
	made := thisRef.find(id)
	if made == nil || made.State != "waiting" {
		thisRef.lock.Unlock()
		return fmt.Errorf("no upload %s waiting", id)
	}
	thisRef.lock.Unlock()
	os.RemoveAll(filepath.Join(thisRef.config.State, "uploads", id))
	thisRef.decide(made, "rejected", reason, curator)
	return nil
}

// change runs a change of the registry folder, then builds the index, and
// logs it.
func (thisRef *Store) change(curator, action, subject, reason string, do func() error) error {
	thisRef.work.Lock()
	defer thisRef.work.Unlock()
	if err := do(); err != nil {
		return err
	}
	if err := thisRef.buildLocked(); err != nil {
		return err
	}
	thisRef.lock.Lock()
	thisRef.logEvent(curator, action, subject, reason)
	thisRef.lock.Unlock()
	return nil
}

func text(reason string) format.Text { return format.Text{"en": reason} }

// Badge adds the store's approval signature to a live version (spec 9.3:
// the Approved badge).
func (thisRef *Store) Badge(app, version, curator string) error {
	if thisRef.config.ApprovalKey.Key == nil {
		return fmt.Errorf("the store has no approval key")
	}
	return thisRef.change(curator, "approved (badge)", app+"@"+version, "", func() error {
		return pack.Approve(thisRef.config.Folder, app, version, thisRef.config.ApprovalKey, thisRef.config.Now())
	})
}

// Yank hides a version from new installs (spec 9.4).
func (thisRef *Store) Yank(app, version, curator, reason string) error {
	return thisRef.change(curator, "yanked", app+"@"+version, reason, func() error {
		return pack.Yank(thisRef.config.Folder, app, version, text(reason), thisRef.config.Now())
	})
}

// RevokeVersion marks a version dangerous: clients warn and offer its
// removal.
func (thisRef *Store) RevokeVersion(app, version, curator, reason string) error {
	return thisRef.change(curator, "revoked", app+"@"+version, reason, func() error {
		return pack.RevokeVersion(thisRef.config.Folder, app, version, text(reason), thisRef.config.Now())
	})
}

// RevokeKey marks a publisher's key compromised since a time.
func (thisRef *Store) RevokeKey(publisher, key string, since time.Time, curator, reason string) error {
	return thisRef.change(curator, "revoked the key", publisher+" "+key, reason, func() error {
		return pack.RevokeKey(thisRef.config.Folder, publisher, key, since, text(reason))
	})
}

// RemovePublisher drops a publisher and their apps from the index; their
// next upload waits for a curator again.
func (thisRef *Store) RemovePublisher(publisher, curator, reason string) error {
	if reason == "" {
		return fmt.Errorf("a removal says why")
	}
	err := thisRef.change(curator, "removed the publisher", publisher, reason, func() error {
		_, err := pack.RemovePublisher(thisRef.config.Folder, publisher)
		return err
	})
	if err == nil {
		thisRef.lock.Lock()
		delete(thisRef.state.Known, publisher)
		thisRef.saver.Changed()
		thisRef.lock.Unlock()
	}
	return err
}

// AcceptKey takes a publisher's proof file as its location says it now
// in place of the one the store pinned: the new key a publisher who lost
// theirs could not rotate to (the owner, 2026-11-19). The curator checked
// the proof location; it is logged with how; users see the key change
// as usual (the index's keys change).
func (thisRef *Store) AcceptKey(ctx context.Context, publisher, curator, reason string) error {
	if reason == "" {
		return fmt.Errorf("say how the new key was checked")
	}
	data, proof, err := thisRef.proof(ctx, publisher)
	if err != nil {
		return fmt.Errorf("%s's proof location: %w", publisher, err)
	}
	var keys []string
	for _, key := range proof.Keys {
		keys = append(keys, key.ID)
	}
	err = thisRef.change(curator, "accepted a new key (no signed rotation)", publisher+" "+strings.Join(keys, ","), reason, func() error {
		return pack.ReplaceProof(thisRef.config.Folder, publisher, data, thisRef.config.Now())
	})
	if err == nil {
		thisRef.lock.Lock()
		delete(thisRef.state.KeyChanges, publisher)
		thisRef.saver.Changed()
		thisRef.lock.Unlock()
	}
	return err
}

// KeyChanges are the publishers whose uploads were refused for a new key.
func (thisRef *Store) KeyChanges() map[string]KeyChange {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	copied := map[string]KeyChange{}
	for key, value := range thisRef.state.KeyChanges {
		copied[key] = value
	}
	return copied
}

// Publishers are the publishers a curator let in, and when.
func (thisRef *Store) Publishers() map[string]string {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	known := map[string]string{}
	for key, value := range thisRef.state.Known {
		known[key] = value
	}
	return known
}

// Item is an upload with what a curator reviews.
type Item struct {
	pack.UploadState
	Diff  string
	Files []string
	Proof string
}

// Review is an upload's review item.
func (thisRef *Store) Review(id string) (Item, bool) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	made := thisRef.find(id)
	if made == nil {
		return Item{}, false
	}
	location, _ := format.ProofURL(made.Publisher)
	return Item{UploadState: made.UploadState, Diff: made.Diff, Files: made.Files, Proof: location}, true
}

// Status is an upload's state for its publisher: asked with a request
// signed by a key of the publisher's proof file.
func (thisRef *Store) Status(ctx context.Context, request *http.Request, id string) (pack.UploadState, error) {
	thisRef.lock.Lock()
	made := thisRef.find(id)
	thisRef.lock.Unlock()
	if made == nil {
		return pack.UploadState{}, refuse(http.StatusNotFound, "no upload %s", id)
	}
	if err := thisRef.publisherRequest(ctx, request, nil, made.Publisher); err != nil {
		return pack.UploadState{}, err
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return made.UploadState, nil
}

// publisherRequest authenticates a publisher's request by the keys of the
// proof file the store keeps (or, for a publisher with uploads waiting,
// the one read at its upload).
func (thisRef *Store) publisherRequest(ctx context.Context, request *http.Request, body []byte, publisher string) error {
	data, err := pack.Proof(thisRef.config.Folder, publisher)
	if err != nil {
		return err
	}
	if data == nil {
		thisRef.lock.Lock()
		for _, each := range thisRef.state.Uploads {
			if each.Publisher == publisher && each.Proof != nil {
				data = each.Proof
			}
		}
		thisRef.lock.Unlock()
	}
	if data == nil {
		return refuse(http.StatusForbidden, "%s publishes nothing here", publisher)
	}
	proof, err := format.ParseProof(data, publisher)
	if err != nil {
		return err
	}
	_, err = thisRef.authenticate(request, body, proof)
	return err
}

// PublisherYank is a publisher withdrawing a version of their own (spec
// 9.1), signed as an upload is.
func (thisRef *Store) PublisherYank(ctx context.Context, request *http.Request) error {
	data, err := io.ReadAll(io.LimitReader(request.Body, 64<<10))
	if err != nil {
		return err
	}
	var asked pack.StoreYankRequest
	if err := json.Unmarshal(data, &asked); err != nil {
		return refuse(http.StatusBadRequest, "a yank: {app, version, reason}")
	}
	publisher, _, err := format.SplitAppID(asked.App)
	if err != nil {
		return refuse(http.StatusBadRequest, "%v", err)
	}
	if err := format.CheckText("reason", asked.Reason, 500, true); err != nil {
		return refuse(http.StatusBadRequest, "%v", err)
	}
	if err := thisRef.publisherRequest(ctx, request, data, publisher); err != nil {
		return err
	}
	return thisRef.change(publisher, "yanked (by its publisher)", asked.App+"@"+asked.Version, asked.Reason.In("en"), func() error {
		return pack.Yank(thisRef.config.Folder, asked.App, asked.Version, asked.Reason, thisRef.config.Now())
	})
}

// ListRegistry lists a registry in the store's directory (spec 2.4):
// asked by anyone (pack.StoreDirectory), checked by keys and domain
// (pack.CheckListing: the operator's proof files first, Config.Proofs),
// then signed into a new index.
func (thisRef *Store) ListRegistry(ctx context.Context, request *http.Request) (format.DirectoryEntry, error) {
	data, err := io.ReadAll(io.LimitReader(request.Body, 8<<10))
	if err != nil {
		return format.DirectoryEntry{}, err
	}
	var asked pack.StoreDirectoryRequest
	if err := json.Unmarshal(data, &asked); err != nil || asked.URL == "" {
		return format.DirectoryEntry{}, refuse(http.StatusBadRequest, "a listing: {url}")
	}
	var entry format.DirectoryEntry
	err = thisRef.change("directory", "listed", asked.URL, "", func() error {
		var listErr error
		entry, listErr = pack.ListRegistry(ctx, thisRef.config.Folder, asked.URL,
			pack.ListOptions{Proofs: thisRef.config.Proofs, HTTP: thisRef.config.HTTP, Now: thisRef.config.Now()})
		if listErr != nil {
			return refuse(http.StatusUnprocessableEntity, "%v", listErr)
		}
		return nil
	})
	return entry, err
}
