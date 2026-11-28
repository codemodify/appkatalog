package pack

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/sign"
	httpclient "goframework.io/networking-http-client"
	signatures "goframework.io/networking-http-signatures"
	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// The store's API (spec 9.1): the signature is the login. Every request
// is signed (RFC 9421, ed25519) by a key of the publisher's proof file,
// covering the method, the authority, the path and the body's digest,
// with when it was made and a nonce never used before.

// StorePaths are the store's API paths.
const (
	StoreUploads = "/api/v1/uploads"
	StoreYank    = "/api/v1/yank"
	// StoreDirectory lists a registry in the store's directory (spec
	// 2.4): {url}; no signature, the check is by keys and domain.
	StoreDirectory = "/api/v1/directory"
)

// StoreDirectoryRequest asks a store to list a registry.
type StoreDirectoryRequest struct {
	URL string `json:"url"`
}

// Covered are the components a store request's signature covers.
var Covered = []string{"@method", "@authority", "@path", "content-digest"}

// UploadState is what the store says of an upload.
type UploadState struct {
	ID        string `json:"id"`
	Publisher string `json:"publisher"`
	App       string `json:"app"`
	Version   string `json:"version"`
	// State: "waiting" (a curator's OK, a new publisher's first publish),
	// "live" (in the next index), "rejected" (Reason says why).
	State   string       `json:"state"`
	Reason  string       `json:"reason,omitempty"`
	Checks  []StoreCheck `json:"checks"`
	Created string       `json:"created"`
	Decided string       `json:"decided,omitempty"`
}

// StoreCheck is one of the checks a store runs on an upload (spec 9.2).
type StoreCheck struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Text string `json:"text,omitempty"`
}

// StoreYankRequest is a publisher withdrawing a version of theirs.
type StoreYankRequest struct {
	App     string      `json:"app"`
	Version string      `json:"version"`
	Reason  format.Text `json:"reason"`
}

// StoreError is the store's refusal: its status and why.
type StoreError struct {
	Status int
	Why    string
}

func (thisRef *StoreError) Error() string {
	return fmt.Sprintf("the store answered %d: %s", thisRef.Status, thisRef.Why)
}

// Store is a client of a store (appkatalog-registry) for a publisher.
type Store struct {
	// Base is the store's address, https:// (http:// on the loopback
	// interface only, for tests and tunnels).
	Base string
	// Key is the publisher's secret key.
	Key sign.Secret
	// HTTP sends the requests: never retried (a signature's nonce is used
	// once); nil is a client of 2 minutes.
	HTTP *http.Client
}

func (thisRef Store) do(ctx context.Context, method, path string, body []byte, answer any) error {
	base, err := url.Parse(thisRef.Base)
	if err != nil {
		return err
	}
	if base.Scheme != "https" && !(base.Scheme == "http" && loopback(base.Hostname())) {
		return fmt.Errorf("the store's address %q: https:// (http:// on the loopback interface only)", thisRef.Base)
	}
	target := base.ResolveReference(&url.URL{Path: path})
	request, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if thisRef.Key.Key != nil { // a directory listing is asked unsigned
		if err := signatures.SetContentDigest(request); err != nil {
			return err
		}
		nonce := make([]byte, 16)
		rand.Read(nonce)
		key := signatures.Key{ID: thisRef.Key.ID, Algorithm: signatures.Ed25519, Private: thisRef.Key.Key}
		if err := signatures.SignRequest(request, key, signatures.Params{Components: Covered, Nonce: hex.EncodeToString(nonce)}); err != nil {
			return err
		}
	}
	client := thisRef.HTTP
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	data, _, err := httpclient.Do(client, request, 4<<20)
	if err != nil {
		var status *httpclient.StatusError
		if errors.As(err, &status) {
			why, _ := io.ReadAll(status.Response.Body)
			return &StoreError{Status: status.Response.StatusCode, Why: strings.TrimSpace(string(why))}
		}
		return err
	}
	if answer == nil {
		return nil
	}
	return json.Unmarshal(data, answer)
}

func loopback(host string) bool {
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

// UploadOf makes the signed upload of a signed build (out/<version>):
// the app and release records as the publisher signed them, the URLs
// of urls.json, signed (purpose upload) by key.
func UploadOf(built string, key sign.Secret, now time.Time) ([]byte, error) {
	ctx := context.Background()
	buildFS, err := disk.Open(built)
	if err != nil {
		return nil, err
	}
	defer buildFS.Close()
	build, err := readBuilt(ctx, buildFS)
	if err != nil {
		return nil, err
	}
	if build.releaseSignature.Key != key.ID || build.appSignature.Key != key.ID {
		return nil, fmt.Errorf("%s is signed by %s, not by the key given (%s): publish with the key that signed it", built, build.releaseSignature.Key, key.ID)
	}
	urls := map[string][]string{}
	if data, err := vfs.ReadFile(ctx, buildFS, URLsFile, vfs.Limit(format.MaxManifest)); err == nil {
		if err := format.Decode(URLsFile, data, &urls); err != nil {
			return nil, err
		}
	}
	body := format.UploadBody{Kind: format.KindUpload, Publisher: build.app.Publisher.ID,
		App:     format.SignedDoc{Signed: build.appData, Signature: build.appSignature},
		Release: format.SignedDoc{Signed: build.releaseData, Signature: build.releaseSignature},
		URLs:    urls, Created: stamp(nowOr(now))}
	signed, signature, err := sign.SignValue(key, sign.Upload, body)
	if err != nil {
		return nil, err
	}
	data, err := format.Encode(format.Upload{Signed: signed, Signature: signature})
	if err != nil {
		return nil, err
	}
	if _, _, _, _, err := format.ParseUpload(data); err != nil {
		return nil, fmt.Errorf("%s: %w (every file needs a URL: urls in %s; the store hosts no files yet)", built, err, SourceFile)
	}
	return data, nil
}

// Publish uploads a signed build to the store (spec 9.1).
func (thisRef Store) Publish(ctx context.Context, built string) (UploadState, error) {
	data, err := UploadOf(built, thisRef.Key, time.Time{})
	if err != nil {
		return UploadState{}, err
	}
	var state UploadState
	return state, thisRef.do(ctx, http.MethodPost, StoreUploads, data, &state)
}

// Status is an upload's state.
func (thisRef Store) Status(ctx context.Context, id string) (UploadState, error) {
	var state UploadState
	return state, thisRef.do(ctx, http.MethodGet, StoreUploads+"/"+url.PathEscape(id), nil, &state)
}

// Yank withdraws a version of the publisher's own from new installs.
func (thisRef Store) Yank(ctx context.Context, request StoreYankRequest) error {
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	return thisRef.do(ctx, http.MethodPost, StoreYank, data, nil)
}

// Submit asks the store to list the registry at url in its directory
// (spec 2.4); the store checks it by keys and domain. No key is needed.
func (thisRef Store) Submit(ctx context.Context, url string) (format.DirectoryEntry, error) {
	data, err := json.Marshal(StoreDirectoryRequest{URL: url})
	if err != nil {
		return format.DirectoryEntry{}, err
	}
	var entry format.DirectoryEntry
	return entry, thisRef.do(ctx, http.MethodPost, StoreDirectory, data, &entry)
}
