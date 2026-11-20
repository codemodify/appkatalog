// Package store is appkatalog-registry's core (spec 9): the store
// operator's service. The signature is the login: an upload is taken when
// it is signed (the HTTP request and the upload record) by a key at the
// publisher's proof location; a new publisher's first publish waits for a
// curator's OK in the review page; curators approve (the store's approval
// signature, a badge), reject with a reason, and take down (yank, revoke
// a version or a key, remove a publisher), each logged with their name.
// The store writes the same static registry a company makes with the
// packager (internal/pack's registry folder), signs the index with the
// online index key, re-signs it before half its expiry, and serves it.
// Files stay at the publishers' URLs (spec 9.6: hosting later): the store
// fetches each once to check it, then keeps only the records.
package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/sign"
	httpclient "goframework.io/networking-http-client"
	"goframework.io/resilience"
	disk "goframework.io/vfs-source-disk"
	statefile "goframework.io/vfs-statefile"
)

// Config is what a store needs.
type Config struct {
	// Folder is the registry folder (appkatalog-packager registry init and
	// registry keyring made it); State the store's own folder (uploads
	// waiting, publishers known, nonces, the log), made 0700.
	Folder, State string
	// IndexKey signs the index (an index key of the keyring);
	// ApprovalKey the curators' approvals (an approval key of it).
	IndexKey, ApprovalKey sign.Secret
	// Curators are the curators' tokens' SHA-256 (hex) by their names.
	Curators map[string]string
	// Proofs are proof files the operator gives for publishers whose
	// proof location the store cannot read (an air-gapped store, tests):
	// by publisher ID. Others are read at their proof location.
	Proofs map[string][]byte
	// HTTP reads proof files and the releases' files; nil is
	// networking-http-client's with timeouts.
	HTTP *http.Client
	// AddressRate and AddressBurst limit each address's API requests (a
	// second's worth, and at once: 5, 30 by default); PublisherRate and
	// PublisherBurst each publisher's signed requests (0.2, 20).
	AddressRate, PublisherRate   float64
	AddressBurst, PublisherBurst int
	// Now is the clock.
	Now func() time.Time
	// Log hears what the store does.
	Log func(format string, v ...any)
}

// Store is a running store.
type Store struct {
	config Config
	saver  *statefile.Saver

	lock  sync.Mutex
	state persisted
	// work serialises changes to the registry folder and index builds.
	work sync.Mutex
	// publishers limits each publisher's API requests (an address's are
	// the server's: Handler).
	publishers *resilience.KeyedLimiter
}

// persisted is state.json.
type persisted struct {
	Uploads []*upload `json:"uploads"`
	// Known are the publishers a curator let in, and when.
	Known map[string]string `json:"known"`
	// Nonces are the request signatures' nonces seen, and when.
	Nonces map[string]string `json:"nonces"`
	Log    []Event           `json:"log"`
	Next   int               `json:"next"`
	// KeyChanges are the publishers whose uploads were refused for a key
	// the store did not pin and no rotation reaches: the key, and when.
	KeyChanges map[string]KeyChange `json:"key_changes,omitempty"`
}

// KeyChange is a publisher's upload refused for a new key.
type KeyChange struct {
	Key  string `json:"key"`
	Seen string `json:"seen"`
}

type upload struct {
	pack.UploadState
	// Diff is the release record's changes against the version before.
	Diff  string   `json:"diff,omitempty"`
	Files []string `json:"files,omitempty"`
	// Proof is the proof file read at the upload, for a waiting one.
	Proof []byte `json:"proof,omitempty"`
}

// Event is a line of the store's log: who did what, why.
type Event struct {
	At      string `json:"at"`
	Who     string `json:"who"`
	Action  string `json:"action"`
	Subject string `json:"subject"`
	Reason  string `json:"reason,omitempty"`
}

// New opens a store: the registry folder must have its keyring; the state
// is read (a damaged file moved aside).
func New(ctx context.Context, config Config) (*Store, error) {
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.Log == nil {
		config.Log = func(string, ...any) {}
	}
	if config.AddressRate <= 0 || config.AddressBurst <= 0 {
		config.AddressRate, config.AddressBurst = 5, 30
	}
	if config.PublisherRate <= 0 || config.PublisherBurst <= 0 {
		config.PublisherRate, config.PublisherBurst = 0.2, 20
	}
	if config.HTTP == nil {
		config.HTTP = httpclient.Client(httpclient.AttemptTimeout(30*time.Second), httpclient.Timeout(5*time.Minute))
	}
	if config.IndexKey.Key == nil {
		return nil, errors.New("store: no index key")
	}
	if _, err := os.Stat(filepath.Join(config.Folder, pack.RegistryFile)); err != nil {
		return nil, fmt.Errorf("store: %s is not a registry folder (appkatalog-packager registry init, registry keyring): %w", config.Folder, err)
	}
	if err := os.MkdirAll(filepath.Join(config.State, "uploads"), 0o700); err != nil {
		return nil, err
	}
	folder, err := disk.Create(config.State, 0o700)
	if err != nil {
		return nil, err
	}
	saved, err := statefile.Load[persisted](ctx, folder, "state.json")
	if errors.Is(err, statefile.ErrDamaged) {
		config.Log("%v", err)
	} else if err != nil {
		return nil, err
	}
	if saved.Known == nil {
		saved.Known = map[string]string{}
	}
	if saved.Nonces == nil {
		saved.Nonces = map[string]string{}
	}
	if saved.KeyChanges == nil {
		saved.KeyChanges = map[string]KeyChange{}
	}
	thisRef := &Store{config: config, state: saved, publishers: perPublisher(config)}
	thisRef.saver = statefile.NewSaver(folder, "state.json", thisRef.snapshot, statefile.Delay(100*time.Millisecond), statefile.Indent("\t"))
	return thisRef, nil
}

func (thisRef *Store) snapshot() persisted {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	copied := thisRef.state
	// each upload copied too: the Saver encodes the snapshot outside the
	// lock, while Approve and the others change an upload under it
	copied.Uploads = make([]*upload, len(thisRef.state.Uploads))
	for i, each := range thisRef.state.Uploads {
		one := *each
		copied.Uploads[i] = &one
	}
	copied.Log = append([]Event(nil), thisRef.state.Log...)
	copied.Known = map[string]string{}
	for key, value := range thisRef.state.Known {
		copied.Known[key] = value
	}
	copied.Nonces = map[string]string{}
	for key, value := range thisRef.state.Nonces {
		copied.Nonces[key] = value
	}
	copied.KeyChanges = map[string]KeyChange{}
	for key, value := range thisRef.state.KeyChanges {
		copied.KeyChanges[key] = value
	}
	return copied
}

// Close writes what changed last.
func (thisRef *Store) Close(ctx context.Context) error { return thisRef.saver.Close(ctx) }

// Flush writes the state now (tests).
func (thisRef *Store) Flush(ctx context.Context) error { return thisRef.saver.Flush(ctx) }

func (thisRef *Store) now() time.Time { return thisRef.config.Now().UTC().Truncate(time.Second) }

func (thisRef *Store) stamp() string { return thisRef.now().Format(time.RFC3339) }

// logEvent records an action; under the lock.
func (thisRef *Store) logEvent(who, action, subject, reason string) {
	thisRef.state.Log = append(thisRef.state.Log, Event{At: thisRef.stamp(), Who: who, Action: action, Subject: subject, Reason: reason})
	thisRef.config.Log("%s: %s %s %s", who, action, subject, reason)
	thisRef.saver.Changed()
}

// Curator is the curator a token signs in, "" for none: compared by its
// SHA-256 in constant time against every curator's.
func (thisRef *Store) Curator(token string) string {
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(token))
	given := hex.EncodeToString(sum[:])
	found := ""
	names := make([]string, 0, len(thisRef.config.Curators))
	for name := range thisRef.config.Curators {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if constantEqual(given, thisRef.config.Curators[name]) && found == "" {
			found = name
		}
	}
	return found
}

func constantEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var differ byte
	for i := range len(a) {
		differ |= a[i] ^ b[i]
	}
	return differ == 0
}

// TokenDigest is a curator token's digest, as Config.Curators holds it.
func TokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Uploads are the uploads, newest first.
func (thisRef *Store) Uploads() []pack.UploadState {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	list := make([]pack.UploadState, 0, len(thisRef.state.Uploads))
	for i := len(thisRef.state.Uploads) - 1; i >= 0; i-- {
		list = append(list, thisRef.state.Uploads[i].UploadState)
	}
	return list
}

// Log is the store's log, newest first.
func (thisRef *Store) Log() []Event {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	list := make([]Event, 0, len(thisRef.state.Log))
	for i := len(thisRef.state.Log) - 1; i >= 0; i-- {
		list = append(list, thisRef.state.Log[i])
	}
	return list
}

// find is an upload by its ID; under the lock.
func (thisRef *Store) find(id string) *upload {
	for _, each := range thisRef.state.Uploads {
		if each.ID == id {
			return each
		}
	}
	return nil
}

func (thisRef *Store) nextID() string {
	thisRef.state.Next++
	return strconv.Itoa(thisRef.state.Next)
}

// Build signs a new index (the serial grows): after each change, and
// before half the expiry has passed (Resign).
func (thisRef *Store) Build() error {
	thisRef.work.Lock()
	defer thisRef.work.Unlock()
	return thisRef.buildLocked()
}

func (thisRef *Store) buildLocked() error {
	err := pack.BuildIndex(thisRef.config.Folder, thisRef.config.IndexKey, pack.IndexOptions{Now: thisRef.config.Now()})
	if err != nil {
		thisRef.config.Log("building the index: %v", err)
	}
	return err
}

// Resign builds the index again when half its validity has passed (spec
// 9.5), and forgets nonces older than a signature may be.
func (thisRef *Store) Resign() error {
	thisRef.lock.Lock()
	for nonce, at := range thisRef.state.Nonces {
		if when, err := time.Parse(time.RFC3339, at); err != nil || thisRef.now().Sub(when) > 2*signatureAge {
			delete(thisRef.state.Nonces, nonce)
		}
	}
	thisRef.lock.Unlock()
	data, err := os.ReadFile(filepath.Join(thisRef.config.Folder, pack.IndexFile))
	if err != nil {
		return thisRef.Build()
	}
	_, body, err := format.ParseIndex(data)
	if err != nil {
		return thisRef.Build()
	}
	issued, errIssued := format.ParseTime("issued", body.Issued)
	expires, errExpires := format.ParseTime("expires", body.Expires)
	if errIssued != nil || errExpires != nil || thisRef.now().After(issued.Add(expires.Sub(issued)/2)) {
		return thisRef.Build()
	}
	return nil
}

// Run re-signs the index on time until ctx ends.
func (thisRef *Store) Run(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		thisRef.Resign()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
