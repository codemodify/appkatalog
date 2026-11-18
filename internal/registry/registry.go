// Package registry reads a static registry as every client does (spec
// 2, 3.5): index.json's chain of trust (the keyring signed by the pinned
// root, not expired; the index signed by a keyring's index key, not
// expired, its serial never lower than the last accepted, its registry
// the one configured), then the listing and the manifests, each pinned by
// the index's SHA-256 and size. Used by appkatalogd and by
// appkatalog-packager's "registry check".
package registry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/sign"
	httpclient "goframework.io/networking-http-client"
)

var (
	// ErrTrust is a registry whose chain of trust fails.
	ErrTrust = errors.New("the registry is not trusted")
	// ErrExpired is an expired index or keyring.
	ErrExpired = errors.New("expired")
	// ErrRollback is an index older than one accepted before.
	ErrRollback = errors.New("an older index than one accepted before (rollback)")
	// ErrHash is a file that is not the one the index pins.
	ErrHash = errors.New("not the file the index names (its SHA-256 or size differ)")
)

// Fetcher reads a registry's files.
type Fetcher interface {
	// Base is the registry's base URL.
	Base() *url.URL
	// Fetch reads the file at path (relative to the base), at most limit
	// bytes.
	Fetch(ctx context.Context, path string, limit int64) ([]byte, error)
}

// Open is the fetcher for a registry's URL: https:// through client
// (networking-http-client, a limit on every body), or file:// read from
// this machine's disk.
func Open(raw string, client *http.Client) (Fetcher, error) {
	base, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("the registry's URL %q: %w", raw, err)
	}
	if !strings.HasSuffix(base.Path, "/") {
		base.Path += "/"
	}
	switch base.Scheme {
	case "https":
		if base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
			return nil, fmt.Errorf("the registry's URL %q: https://host/path/ only", raw)
		}
		return &remote{base: base, client: client}, nil
	case "file":
		if base.Host != "" && base.Host != "localhost" || base.RawQuery != "" {
			return nil, fmt.Errorf("the registry's URL %q: a file:// URL on this machine", raw)
		}
		return &local{base: base}, nil
	}
	return nil, fmt.Errorf("the registry's URL %q: https:// or file:// only", raw)
}

// FileURL is the file:// URL of a folder.
func FileURL(folder string) (string, error) {
	absolute, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	path := filepath.ToSlash(absolute)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // C:/x -> /C:/x
	}
	return (&url.URL{Scheme: "file", Path: path + "/"}).String(), nil
}

type remote struct {
	base   *url.URL
	client *http.Client
}

func (thisRef *remote) Base() *url.URL { return thisRef.base }

func (thisRef *remote) Fetch(ctx context.Context, path string, limit int64) ([]byte, error) {
	if err := format.CheckSafePath("path", path); err != nil {
		return nil, err
	}
	target := thisRef.base.ResolveReference(&url.URL{Path: path})
	data, _, err := httpclient.Get(ctx, thisRef.client, target.String(), limit)
	return data, err
}

type local struct{ base *url.URL }

func (thisRef *local) Base() *url.URL { return thisRef.base }

// LocalPath is the file a file:// URL names.
func LocalPath(location *url.URL) string {
	path := location.Path
	if len(path) > 2 && path[0] == '/' && path[2] == ':' { // /C:/x on Windows
		path = path[1:]
	}
	return filepath.FromSlash(path)
}

func (thisRef *local) Fetch(ctx context.Context, path string, limit int64) ([]byte, error) {
	if err := format.CheckSafePath("path", path); err != nil {
		return nil, err
	}
	file, err := os.Open(filepath.Join(LocalPath(thisRef.base), filepath.FromSlash(path)))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: larger than %d bytes", path, limit)
	}
	return data, nil
}

// Expect is what a client knows of a registry before reading its index.
type Expect struct {
	// ID is the registry's ID, "" before the first index is accepted.
	ID string
	// Root is the pinned root key; zero to pin the index's at first use
	// (TOFU, with a warning).
	Root sign.Public
	// Serial is the last serial accepted, 0 for none.
	Serial int64
	// Now is the time to judge expiry by.
	Now time.Time
}

// Verified is an index whose chain of trust holds.
type Verified struct {
	Index   format.Index
	Body    format.IndexBody
	Keyring format.KeyringBody
	// Root is the keyring's root (pinned now when Expect.Root was zero).
	Root sign.Public
	// FirstUse says the root was not pinned before.
	FirstUse bool
	// Data is index.json's bytes.
	Data []byte
}

// VerifyIndex checks index.json's chain of trust (spec 3.5): the
// keyring's signature by the pinned root; the keyring not expired; the
// index signed by a keyring index key; not expired; its serial not lower
// than the last accepted; its registry the one configured.
func VerifyIndex(data []byte, expect Expect) (Verified, error) {
	index, body, err := format.ParseIndex(data)
	if err != nil {
		return Verified{}, err
	}
	keyring, err := format.ParseKeyring(index.Keyring)
	if err != nil {
		return Verified{}, err
	}
	verified := Verified{Index: index, Body: body, Keyring: keyring, Data: data}
	root, err := sign.ParseIDPublic(keyring.Root.ID + ":" + keyring.Root.Public)
	if err != nil {
		return verified, err
	}
	if expect.Root.Key == nil {
		verified.FirstUse = true
	} else if root.ID != expect.Root.ID || !root.Key.Equal(expect.Root.Key) {
		return verified, fmt.Errorf("%w: its keyring's root is %s, the pinned root is %s", ErrTrust, root.ID, expect.Root.ID)
	}
	verified.Root = root
	if !anySignature(root, sign.RegistryKeys, index.Keyring.Signed, index.Keyring.Signatures) {
		return verified, fmt.Errorf("%w: the keyring is not signed by the root %s", ErrTrust, root.ID)
	}
	now := expect.Now
	if now.IsZero() {
		now = time.Now()
	}
	if expires, _ := format.ParseTime("keyring.expires", keyring.Expires); !now.Before(expires) {
		return verified, fmt.Errorf("%w: the keyring expired at %s", ErrExpired, keyring.Expires)
	}
	if keyring.Registry != body.Registry.ID {
		return verified, fmt.Errorf("%w: the keyring is %s's, the index %s's", ErrTrust, keyring.Registry, body.Registry.ID)
	}
	signed := false
	for _, ref := range keyring.Index {
		key, _ := sign.ParseIDPublic(ref.ID + ":" + ref.Public)
		if anySignature(key, sign.Index, index.Signed, index.Signatures) {
			signed = true
			break
		}
	}
	if !signed {
		return verified, fmt.Errorf("%w: the index is not signed by an index key of its keyring", ErrTrust)
	}
	if expires, _ := format.ParseTime("index.expires", body.Expires); !now.Before(expires) {
		return verified, fmt.Errorf("%w: the index expired at %s", ErrExpired, body.Expires)
	}
	if body.Serial < expect.Serial {
		return verified, fmt.Errorf("%w: serial %d, %d accepted before", ErrRollback, body.Serial, expect.Serial)
	}
	if expect.ID != "" && body.Registry.ID != expect.ID {
		return verified, fmt.Errorf("%w: the index is %s's, this registry is %s", ErrTrust, body.Registry.ID, expect.ID)
	}
	return verified, nil
}

func anySignature(key sign.Public, purpose string, signed []byte, signatures []sign.Signature) bool {
	for _, signature := range signatures {
		if signature.Key == key.ID && sign.Verify(key, purpose, signed, signature) == nil {
			return true
		}
	}
	return false
}

// CheckPinned checks that data is the file ref pins.
func CheckPinned(data []byte, ref format.FileRef) error {
	sum := sha256.Sum256(data)
	if int64(len(data)) != ref.Size || hex.EncodeToString(sum[:]) != ref.SHA256 {
		return fmt.Errorf("%s: %w", ref.Path, ErrHash)
	}
	return nil
}

// FetchPinned reads the file ref pins and checks it.
func FetchPinned(ctx context.Context, fetcher Fetcher, ref format.FileRef, limit int64) ([]byte, error) {
	if ref.Size > limit {
		return nil, fmt.Errorf("%s: %d bytes, more than %d", ref.Path, ref.Size, limit)
	}
	data, err := fetcher.Fetch(ctx, ref.Path, ref.Size)
	if err != nil {
		return nil, err
	}
	return data, CheckPinned(data, ref)
}

// ApprovalKeys are the keyring's approval keys.
func ApprovalKeys(keyring format.KeyringBody) []sign.Public {
	var keys []sign.Public
	for _, ref := range keyring.Approval {
		if key, err := sign.ParseIDPublic(ref.ID + ":" + ref.Public); err == nil {
			keys = append(keys, key)
		}
	}
	return keys
}

// Approved is whether one of version's approvals is a valid approval of
// release by one of keys, for the registry registryID.
func Approved(version format.Version, release format.Release, registryID string, keys []sign.Public) bool {
	digest, err := sign.Digest(version.Release)
	if err != nil {
		return false
	}
	for _, approval := range version.Approvals {
		body, err := format.ParseApproval(approval)
		if err != nil || body.Registry != registryID || body.App != release.App || body.Version != release.Version || body.ReleaseSHA256 != digest {
			continue
		}
		for _, key := range keys {
			if approval.Signature.Key == key.ID && sign.Verify(key, sign.Approval, approval.Signed, approval.Signature) == nil {
				return true
			}
		}
	}
	return false
}

// Same is whether two byte slices are equal (for callers comparing a
// cached copy).
func Same(a, b []byte) bool { return bytes.Equal(a, b) }
