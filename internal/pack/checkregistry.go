package pack

import (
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
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/sign"
	httpclient "goframework.io/networking-http-client"
)

// CheckOptions are CheckRegistry's.
type CheckOptions struct {
	// Root is the registry's root key, as a client pins it: required.
	Root sign.Public
	// Files fetches every archive and picture from each of its URLs and
	// checks its size and SHA-256.
	Files bool
	// Proofs are the publishers' proof files by publisher ID; for a
	// folder registry, nil reads its publishers/ folder.
	Proofs map[string][]byte
	// Client fetches https:// registries and files; nil is
	// networking-http-client's default.
	Client *http.Client
	// Now judges expiry; zero is now.
	Now time.Time
}

// ErrCheck is a registry that fails its check.
var ErrCheck = errors.New("the registry fails its check")

// maxProblems is how many problems a check reports before it stops.
const maxProblems = 50

// CheckRegistry checks a registry (a folder, a file:// or an https:// URL)
// as a client would: index.json's chain of trust from Root
// (registry.VerifyIndex), the listing and each manifest pinned by the
// index, every manifest parsed, each app and release signature verified
// with the publisher's proof keys (a release's key not retired or
// revoked when the registry first saw it), each of this registry's
// approvals verified with the keyring's approval keys, each channel's
// latest version present; with Files, every file fetched from each of its
// URLs and its size and SHA-256 checked. Every problem found is reported,
// joined.
func CheckRegistry(ctx context.Context, location string, options CheckOptions) error {
	if options.Root.Key == nil {
		return refuse("--root", "missing: the registry's root key, <id>:ed25519:<key>")
	}
	local := ""
	if !strings.Contains(location, "://") {
		local = location
		var err error
		if location, err = registry.FileURL(location); err != nil {
			return err
		}
	}
	fetcher, err := registry.Open(location, options.Client)
	if err != nil {
		return err
	}
	if fetcher.Base().Scheme == "file" {
		local = registry.LocalPath(fetcher.Base())
	}
	now := options.Now
	if now.IsZero() {
		now = time.Now()
	}
	indexData, err := fetcher.Fetch(ctx, IndexFile, format.MaxIndex)
	if err != nil {
		return err
	}
	verified, err := registry.VerifyIndex(indexData, registry.Expect{Root: options.Root, Now: now})
	if err != nil {
		return err
	}
	checker := &checker{ctx: ctx, options: options, fetcher: fetcher, local: local, body: verified.Body,
		approvalKeys: registry.ApprovalKeys(verified.Keyring), proofs: map[string]*format.Proof{}}
	checker.run()
	if len(checker.problems) > 0 {
		return errors.Join(append([]error{ErrCheck}, checker.problems...)...)
	}
	return nil
}

type checker struct {
	ctx          context.Context
	options      CheckOptions
	fetcher      registry.Fetcher
	local        string
	body         format.IndexBody
	approvalKeys []sign.Public
	proofs       map[string]*format.Proof
	problems     []error
}

func (thisRef *checker) fail(text string, args ...any) bool {
	thisRef.problems = append(thisRef.problems, fmt.Errorf(text, args...))
	return len(thisRef.problems) < maxProblems
}

func (thisRef *checker) run() {
	body := thisRef.body
	data, err := registry.FetchPinned(thisRef.ctx, thisRef.fetcher, body.Listing, format.MaxListing)
	if err != nil {
		thisRef.fail("the listing: %w", err)
	} else if listing, err := format.ParseListing(data); err != nil {
		thisRef.fail("the listing: %w", err)
	} else {
		thisRef.listing(listing)
	}
	for _, app := range body.Apps {
		if !thisRef.app(app) {
			return
		}
	}
}

// listing checks the listing against the index.
func (thisRef *checker) listing(listing format.Listing) {
	if listing.Registry != thisRef.body.Registry.ID || listing.Serial != thisRef.body.Serial {
		thisRef.fail("the listing is %s's serial %d, the index %s's serial %d", listing.Registry, listing.Serial, thisRef.body.Registry.ID, thisRef.body.Serial)
	}
	indexed := map[string]format.IndexApp{}
	for _, app := range thisRef.body.Apps {
		indexed[app.ID] = app
	}
	for _, app := range listing.Apps {
		entry, ok := indexed[app.ID]
		if !ok {
			thisRef.fail("the listing has %s, the index has not", app.ID)
			continue
		}
		delete(indexed, app.ID)
		if len(entry.Latest) != len(app.Latest) {
			thisRef.fail("%s: the listing's latest versions are not the index's", app.ID)
		}
		for channel, latest := range entry.Latest {
			if app.Latest[channel] != latest {
				thisRef.fail("%s: the listing's latest %s is %v, the index's %v", app.ID, channel, app.Latest[channel], latest)
			}
		}
	}
	for id := range indexed {
		thisRef.fail("the index has %s, the listing has not", id)
	}
}

// proof is a publisher's proof file: the one given, else the folder's
// copy.
func (thisRef *checker) proof(publisher string) (*format.Proof, error) {
	if proof, ok := thisRef.proofs[publisher]; ok {
		return proof, nil
	}
	data, ok := thisRef.options.Proofs[publisher]
	if !ok && thisRef.options.Proofs == nil && thisRef.local != "" {
		var err error
		data, err = os.ReadFile(filepath.Join(thisRef.local, filepath.FromSlash(proofPath(publisher))))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		ok = err == nil
	}
	if !ok {
		// No proof file: the keys the registry vouches for, as a client
		// that cannot read the proof location uses them.
		if vouched, listed := thisRef.vouched(publisher); listed {
			proof := format.Proof{Kind: format.KindProof, Schema: format.Schema, Publisher: publisher, Keys: vouched.Keys, Rotations: vouched.Rotations}
			thisRef.proofs[publisher] = &proof
			return &proof, nil
		}
		return nil, fmt.Errorf("no proof file of %s to check its signatures with (--proof), and the index vouches for no keys of it", publisher)
	}
	proof, err := format.ParseProof(data, publisher)
	if err != nil {
		return nil, err
	}
	if vouched, listed := thisRef.vouched(publisher); listed {
		for _, key := range vouched.Keys {
			if own, have := findProofKey(proof.Keys, key.ID); !have || own.Public != key.Public {
				thisRef.fail("the index vouches for %s's key %s, which its proof file does not list", publisher, key.ID)
			}
		}
	} else {
		thisRef.fail("the index vouches for no keys of %s (its publishers[] lacks it)", publisher)
	}
	thisRef.proofs[publisher] = &proof
	return &proof, nil
}

// vouched is the index's entry of a publisher.
func (thisRef *checker) vouched(publisher string) (format.IndexPublisher, bool) {
	for _, entry := range thisRef.body.Publishers {
		if entry.ID == publisher {
			return entry, true
		}
	}
	return format.IndexPublisher{}, false
}

func findProofKey(keys []format.ProofKey, id string) (format.ProofKey, bool) {
	for _, key := range keys {
		if key.ID == id {
			return key, true
		}
	}
	return format.ProofKey{}, false
}

// publisherKey checks that a publisher key may have signed what the
// registry first saw at seen (zero: the app record): in the proof, not
// retired by then, not compromised by then.
func (thisRef *checker) publisherKey(proof *format.Proof, key string, seen time.Time) (sign.Public, error) {
	public, ok := publicOf(*proof, key)
	if !ok {
		return public, fmt.Errorf("signed by %s, which is not in %s's proof file", key, proof.Publisher)
	}
	for _, own := range proof.Keys {
		if own.ID == key && own.Retired != "" && !seen.IsZero() {
			if retired, err := format.ParseTime("retired", own.Retired); err == nil && !seen.Before(retired) {
				return public, fmt.Errorf("signed by %s, retired at %s, and first seen at %s", key, own.Retired, stamp(seen))
			}
		}
	}
	compromised := func(since string) error {
		at, err := format.ParseTime("compromised_since", since)
		if err != nil || seen.IsZero() || !seen.Before(at) {
			return fmt.Errorf("signed by %s, compromised since %s", key, since)
		}
		return nil
	}
	for _, own := range proof.Revoked {
		if own.ID == key {
			if err := compromised(own.CompromisedSince); err != nil {
				return public, err
			}
		}
	}
	for _, listed := range thisRef.body.Revoked.Keys {
		if listed.Publisher == proof.Publisher && listed.Key == key {
			if err := compromised(listed.CompromisedSince); err != nil {
				return public, err
			}
		}
	}
	return public, nil
}

// app checks an app's manifest; false when the check should stop.
func (thisRef *checker) app(entry format.IndexApp) bool {
	data, err := registry.FetchPinned(thisRef.ctx, thisRef.fetcher, entry.Manifest, format.MaxManifest)
	if err != nil {
		return thisRef.fail("%s: %w", entry.ID, err)
	}
	parsed, err := format.ParseManifest(data, entry.ID)
	if err != nil {
		return thisRef.fail("%s: %w", entry.ID, err)
	}
	proof, err := thisRef.proof(parsed.App.Publisher.ID)
	if err != nil {
		return thisRef.fail("%s: %w", entry.ID, err)
	}
	manifest := parsed.Manifest
	if public, err := thisRef.publisherKey(proof, manifest.App.Signature.Key, time.Time{}); err != nil {
		if !thisRef.fail("%s: the app record: %w", entry.ID, err) {
			return false
		}
	} else if err := sign.Verify(public, sign.App, manifest.App.Signed, manifest.App.Signature); err != nil {
		if !thisRef.fail("%s: the app record: %w", entry.ID, err) {
			return false
		}
	}
	for i, version := range manifest.Versions {
		release := parsed.Releases[i]
		name := entry.ID + " " + release.Version
		seen, err := format.ParseTime("registry.seen", version.Registry.Seen)
		if err != nil {
			seen = time.Time{}
			if !thisRef.fail("%s: %w", name, err) {
				return false
			}
		}
		if public, err := thisRef.publisherKey(proof, version.Signature.Key, seen); err != nil {
			if !thisRef.fail("%s: %w", name, err) {
				return false
			}
		} else if err := sign.Verify(public, sign.Release, version.Release, version.Signature); err != nil {
			if !thisRef.fail("%s: %w", name, err) {
				return false
			}
		}
		if !thisRef.approvals(name, version, release) {
			return false
		}
		if thisRef.options.Files && !thisRef.files(name, version, release) {
			return false
		}
	}
	for channel, latest := range entry.Latest {
		found := slices.ContainsFunc(parsed.Releases, func(release format.Release) bool {
			return release.Version == latest.Version && release.Seq == latest.Seq && slices.Contains(release.Channels, channel)
		})
		if !found && !thisRef.fail("%s: the index's latest %s, %s (seq %d), is not in the manifest", entry.ID, channel, latest.Version, latest.Seq) {
			return false
		}
	}
	return true
}

// approvals checks this registry's approvals of a version.
func (thisRef *checker) approvals(name string, version format.Version, release format.Release) bool {
	digest, err := sign.Digest(version.Release)
	if err != nil {
		return thisRef.fail("%s: %w", name, err)
	}
	for j, approval := range version.Approvals {
		body, err := format.ParseApproval(approval)
		if err != nil {
			if !thisRef.fail("%s: approval %d: %w", name, j, err) {
				return false
			}
			continue
		}
		if body.Registry != thisRef.body.Registry.ID {
			continue // another registry's, which this one can't check
		}
		if body.App != release.App || body.Version != release.Version || body.ReleaseSHA256 != digest {
			if !thisRef.fail("%s: approval %d approves %s %s (%s), not this release", name, j, body.App, body.Version, body.ReleaseSHA256) {
				return false
			}
			continue
		}
		if _, err := verifyBy(thisRef.approvalKeys, sign.Approval, approval.Signed, approval.Signature); err != nil {
			if !thisRef.fail("%s: approval %d: %w (the keyring's approval keys)", name, j, err) {
				return false
			}
		}
	}
	return true
}

// files fetches each file of a version from each of its URLs and checks
// its size and SHA-256.
func (thisRef *checker) files(name string, version format.Version, release format.Release) bool {
	context := format.URLContext{Base: thisRef.fetcher.Base()}
	for _, file := range slices.Sorted(func(yield func(string) bool) {
		for each := range releaseFiles(release) {
			if !yield(each) {
				return
			}
		}
	}) {
		want := releaseFiles(release)[file]
		urls := version.URLs[file]
		if len(urls) == 0 && !thisRef.fail("%s: %s has no URL", name, file) {
			return false
		}
		for _, raw := range urls {
			location, err := format.ResolveURL("urls."+file, raw, context, true)
			if err == nil {
				err = thisRef.fetchFile(location, want)
			}
			if err != nil && !thisRef.fail("%s: %s at %s: %w", name, file, raw, err) {
				return false
			}
		}
	}
	return true
}

// fetchFile reads a file from a file:// or https:// URL and checks its
// size and SHA-256.
func (thisRef *checker) fetchFile(location *url.URL, want fileSum) error {
	if location.Scheme == "file" {
		file, err := os.Open(registry.LocalPath(location))
		if err != nil {
			return err
		}
		defer file.Close()
		sum := sha256.New()
		size, err := io.Copy(sum, io.LimitReader(file, want.size+1))
		if err != nil {
			return err
		}
		if size != want.size || hex.EncodeToString(sum.Sum(nil)) != want.sha256 {
			return fmt.Errorf("%w: %d bytes, SHA-256 %s; the release record says %d bytes, %s", registry.ErrHash, size, hex.EncodeToString(sum.Sum(nil)), want.size, want.sha256)
		}
		return nil
	}
	folder, err := os.MkdirTemp("", "appkatalog-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(folder)
	digest, err := hex.DecodeString(want.sha256)
	if err != nil {
		return err
	}
	target := filepath.Join(folder, "file")
	if err := httpclient.Download(thisRef.ctx, thisRef.options.Client, location.String(), target,
		httpclient.MaxBytes(want.size), httpclient.Checksum(sha256.New(), digest)); err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	if info.Size() != want.size {
		return fmt.Errorf("%w: %d bytes, the release record says %d", registry.ErrHash, info.Size(), want.size)
	}
	return nil
}
