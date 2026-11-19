package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/sign"
	"github.com/codemodify/appkatalog/internal/unpack"
	webp "goframework.io/codecs-image-webp"
	markdown "goframework.io/codecs-text-markdown"
	diff "goframework.io/dsa-algorithms-diff"
	httpclient "goframework.io/networking-http-client"
	signatures "goframework.io/networking-http-signatures"
)

// signatureAge is how old a request's signature may be (spec 9.1).
const signatureAge = 5 * time.Minute

// Refused is a request the store refuses: its status and why.
type Refused struct {
	Status int
	Why    string
}

func (thisRef *Refused) Error() string { return thisRef.Why }

func refuse(status int, format string, args ...any) error {
	return &Refused{Status: status, Why: fmt.Sprintf(format, args...)}
}

// proof is a publisher's proof file: the operator's (Config.Proofs), else
// read at its proof location over HTTPS (1 MiB, the certificate checked).
func (thisRef *Store) proof(ctx context.Context, publisher string) ([]byte, format.Proof, error) {
	data, ok := thisRef.config.Proofs[publisher]
	if !ok {
		location, err := format.ProofURL(publisher)
		if err != nil {
			return nil, format.Proof{}, err
		}
		fetch, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if data, _, err = httpclient.Get(fetch, thisRef.config.HTTP, location, format.MaxProof); err != nil {
			return nil, format.Proof{}, fmt.Errorf("the proof file at %s: %w", location, err)
		}
	}
	proof, err := format.ParseProof(data, publisher)
	return data, proof, err
}

// usable is whether a publisher's key may sign now: in the proof, not
// retired, not revoked by the publisher.
func usable(proof format.Proof, id string) (sign.Public, error) {
	for _, own := range proof.Revoked {
		if own.ID == id {
			return sign.Public{}, fmt.Errorf("the key %s is revoked by its publisher", id)
		}
	}
	for _, key := range proof.Keys {
		if key.ID == id {
			if key.Retired != "" {
				return sign.Public{}, fmt.Errorf("the key %s retired at %s", id, key.Retired)
			}
			return sign.ParseIDPublic(key.ID + ":" + key.Public)
		}
	}
	return sign.Public{}, fmt.Errorf("the key %s is not in %s's proof file", id, proof.Publisher)
}

// continues is whether the key id is one the store's copy of the proof
// holds, or reached from one of them by signed rotations in the proof
// read now (spec 9.1, step 3): a proof location taken over shows a key
// no rotation reaches.
func continues(kept, now format.Proof, id string) bool {
	known := map[string]format.ProofKey{}
	for _, key := range kept.Keys {
		known[key.ID] = key
	}
	if _, ok := known[id]; ok {
		return true
	}
	for progress := true; progress; {
		progress = false
		for _, statement := range now.Rotations {
			body, err := format.ParseRotation(statement, now.Publisher)
			if err != nil {
				continue
			}
			from, ok := known[body.From]
			if _, have := known[body.To]; !ok || have {
				continue
			}
			public, err := sign.ParseIDPublic(from.ID + ":" + from.Public)
			if err != nil || statement.Signature.Key != from.ID || sign.Verify(public, sign.Rotation, statement.Signed, statement.Signature) != nil {
				continue
			}
			known[body.To] = format.ProofKey{ID: body.To, Public: body.ToPublic}
			progress = true
		}
	}
	_, ok := known[id]
	return ok
}

// authenticate checks a publisher's request (spec 9.1: the signature is
// the login): its RFC 9421 signature by a usable key of proof, covering
// the method, the authority, the path and the body's digest, at most 5
// minutes old, its nonce never seen; it returns the key's ID.
func (thisRef *Store) authenticate(request *http.Request, body []byte, proof format.Proof) (string, error) {
	verifier := signatures.Verifier{
		Keys: func(id string) (signatures.Key, error) {
			public, err := usable(proof, id)
			if err != nil {
				return signatures.Key{}, err
			}
			return signatures.Key{ID: id, Algorithm: signatures.Ed25519, Public: public.Key}, nil
		},
		Required: pack.Covered, MaxAge: signatureAge, Now: thisRef.config.Now,
	}
	verified, err := verifier.Request(request)
	if err != nil {
		return "", refuse(http.StatusUnauthorized, "the request's signature: %v", err)
	}
	if err := signatures.CheckContentDigest(request.Header.Get("Content-Digest"), body); err != nil {
		return "", refuse(http.StatusUnauthorized, "the body's digest: %v", err)
	}
	if verified.Created.IsZero() || verified.Nonce == "" || len(verified.Nonce) > 128 {
		return "", refuse(http.StatusUnauthorized, "the signature needs its created time and a nonce")
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if _, seen := thisRef.state.Nonces[verified.Nonce]; seen {
		return "", refuse(http.StatusUnauthorized, "the signature's nonce was used before (a replay)")
	}
	thisRef.state.Nonces[verified.Nonce] = thisRef.stamp()
	thisRef.saver.Changed()
	return verified.KeyID, nil
}

// Upload takes a publisher's upload (spec 9.1, 9.2).
func (thisRef *Store) Upload(ctx context.Context, request *http.Request) (pack.UploadState, error) {
	data, err := io.ReadAll(io.LimitReader(request.Body, format.MaxUpload+1))
	if err != nil {
		return pack.UploadState{}, err
	}
	if len(data) > format.MaxUpload {
		return pack.UploadState{}, refuse(http.StatusRequestEntityTooLarge, "an upload is at most %d bytes: records only", format.MaxUpload)
	}
	uploaded, body, app, release, err := format.ParseUpload(data)
	if err != nil {
		return pack.UploadState{}, refuse(http.StatusBadRequest, "%v", err)
	}
	proofData, proof, err := thisRef.proof(ctx, body.Publisher)
	if err != nil {
		return pack.UploadState{}, refuse(http.StatusForbidden, "%s: %v", body.Publisher, err)
	}
	keyID, err := thisRef.authenticate(request, data, proof)
	if err != nil {
		return pack.UploadState{}, err
	}
	if !thisRef.publishers.Allow(body.Publisher) {
		return pack.UploadState{}, refuse(http.StatusTooManyRequests, "%s: too many uploads: wait and try again", body.Publisher)
	}
	if uploaded.Signature.Key != keyID {
		return pack.UploadState{}, refuse(http.StatusUnauthorized, "the upload is signed by %s, the request by %s: one key signs both", uploaded.Signature.Key, keyID)
	}
	public, _ := usable(proof, keyID)
	if err := sign.Verify(public, sign.Upload, uploaded.Signed, uploaded.Signature); err != nil {
		return pack.UploadState{}, refuse(http.StatusUnauthorized, "the upload's signature: %v", err)
	}
	if keptData, err := pack.Proof(thisRef.config.Folder, body.Publisher); err == nil && keptData != nil {
		if kept, err := format.ParseProof(keptData, body.Publisher); err == nil && !continues(kept, proof, keyID) {
			thisRef.lock.Lock()
			if thisRef.state.KeyChanges[body.Publisher].Key != keyID {
				thisRef.state.KeyChanges[body.Publisher] = KeyChange{Key: keyID, Seen: thisRef.stamp()}
				thisRef.logEvent(body.Publisher, "upload refused: a new key with no signed rotation", keyID, "")
			}
			thisRef.lock.Unlock()
			return pack.UploadState{}, refuse(http.StatusForbidden, "%s: the key %s is not one the store pinned, nor reached from one by a signed rotation: the publisher's key changed. A store curator can accept it after checking your proof location", body.Publisher, keyID)
		}
	}

	thisRef.lock.Lock()
	made := &upload{UploadState: pack.UploadState{ID: thisRef.nextID(), Publisher: body.Publisher, App: app.ID, Version: release.Version,
		State: "checking", Checks: []pack.StoreCheck{}, Created: thisRef.stamp()}}
	thisRef.state.Uploads = append(thisRef.state.Uploads, made)
	thisRef.saver.Changed()
	thisRef.lock.Unlock()

	out := filepath.Join(thisRef.config.State, "uploads", made.ID)
	checks, files, previous := thisRef.check(ctx, out, body, app, release)
	thisRef.lock.Lock()
	made.Checks, made.Files, made.Diff = checks, files, previous
	failed := ""
	for _, each := range checks {
		if !each.OK && failed == "" {
			failed = each.Name + ": " + each.Text
		}
	}
	known := thisRef.state.Known[body.Publisher] != ""
	thisRef.lock.Unlock()
	switch {
	case failed != "":
		os.RemoveAll(out)
		thisRef.decide(made, "rejected", failed, "the store's checks")
	case known:
		if err := thisRef.goLive(made, out, proofData); err != nil {
			thisRef.decide(made, "rejected", err.Error(), "the store")
		}
	default:
		thisRef.lock.Lock()
		made.State, made.Proof = "waiting", proofData
		thisRef.logEvent(body.Publisher, "uploaded (a new publisher: waiting for a curator)", app.ID+"@"+release.Version, "")
		thisRef.lock.Unlock()
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return made.UploadState, nil
}

// decide ends an upload: live or rejected.
func (thisRef *Store) decide(made *upload, state, reason, who string) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	made.State, made.Reason, made.Decided, made.Proof = state, reason, thisRef.stamp(), nil
	thisRef.logEvent(who, state, made.App+"@"+made.Version, reason)
}

// goLive adds a checked upload to the registry folder and builds the
// index.
func (thisRef *Store) goLive(made *upload, out string, proof []byte) error {
	thisRef.work.Lock()
	defer thisRef.work.Unlock()
	defer os.RemoveAll(out)
	if err := pack.Add(thisRef.config.Folder, out, pack.AddOptions{Proof: proof, Now: thisRef.config.Now()}); err != nil {
		return err
	}
	if err := thisRef.buildLocked(); err != nil {
		return err
	}
	thisRef.lock.Lock()
	made.State, made.Decided, made.Proof = "live", thisRef.stamp(), nil
	thisRef.logEvent(made.Publisher, "published", made.App+"@"+made.Version, "")
	thisRef.lock.Unlock()
	return nil
}

// check runs the checks of spec 9.2 and writes the upload as a signed
// build (out/<version>) into out for pack.Add: the records, their
// signatures, the URLs and every file fetched from its URLs. It returns
// the checks, the files' listings and the release record's diff against
// the version before.
func (thisRef *Store) check(ctx context.Context, out string, body format.UploadBody, app format.AppRecord, release format.Release) ([]pack.StoreCheck, []string, string) {
	var checks []pack.StoreCheck
	add := func(name string, err error, text string) bool {
		check := pack.StoreCheck{Name: name, OK: err == nil, Text: text}
		if err != nil {
			check.Text = err.Error()
		}
		checks = append(checks, check)
		return err == nil
	}
	add("records", nil, fmt.Sprintf("%s %s (seq %d), the app record and the release record valid and signed by %s", app.ID, release.Version, release.Seq, body.Release.Signature.Key))
	previous := ""
	err := func() error {
		parsed, found, err := pack.Manifest(thisRef.config.Folder, app.ID)
		if err != nil || !found {
			return err
		}
		last := parsed.Releases[len(parsed.Releases)-1]
		for _, each := range parsed.Releases {
			if strings.EqualFold(each.Version, release.Version) {
				return fmt.Errorf("%s %s is published already (a version's bytes never change)", app.ID, each.Version)
			}
		}
		if release.Seq <= last.Seq {
			return fmt.Errorf("seq %d is not higher than %s's %d", release.Seq, last.Version, last.Seq)
		}
		previous = recordDiff(parsed.Manifest.Versions[len(parsed.Manifest.Versions)-1].Release, body.Release.Signed, last.Version, release.Version)
		return nil
	}()
	add("sequence", err, "a new version, its seq higher than every earlier one")
	if err := os.MkdirAll(out, 0o700); err != nil {
		add("files", err, "")
		return checks, nil, previous
	}
	for name, value := range map[string]any{pack.ReleaseFile: json.RawMessage(body.Release.Signed), pack.ReleaseSigFile: body.Release.Signature,
		pack.AppFile: json.RawMessage(body.App.Signed), pack.AppSigFile: body.App.Signature, pack.URLsFile: body.URLs} {
		var data []byte
		if raw, ok := value.(json.RawMessage); ok {
			data = raw
		} else {
			data, _ = json.Marshal(value)
		}
		if err := os.WriteFile(filepath.Join(out, name), data, 0o600); err != nil {
			add("files", err, "")
			return checks, nil, previous
		}
	}
	base, err := thisRef.registryURL()
	if err != nil {
		add("files", err, "")
		return checks, nil, previous
	}
	type file struct {
		name, kind string
		size       int64
		sum        string
	}
	var wanted []file
	for _, platform := range sortedKeys(release.Platforms) {
		build := release.Platforms[platform]
		wanted = append(wanted, file{build.File.Name, "archive " + platform, build.File.Size, build.File.SHA256})
	}
	if icon := release.Media.Icon; icon != nil {
		wanted = append(wanted, file{icon.Name, icon.Type, icon.Size, icon.SHA256})
	}
	for _, shot := range release.Media.Screenshots {
		wanted = append(wanted, file{shot.File.Name, shot.File.Type, shot.File.Size, shot.File.SHA256})
	}
	var listings []string
	allFetched := true
	for _, each := range wanted {
		err := thisRef.fetchEvery(ctx, body.URLs[each.name], format.URLContext{Base: base}, filepath.Join(out, each.name), each.size, each.sum)
		if !add("file "+each.name, err, fmt.Sprintf("every URL answers with the %d bytes signed", each.size)) {
			allFetched = false
		}
	}
	if !allFetched {
		return checks, listings, previous
	}
	for _, platform := range sortedKeys(release.Platforms) {
		build := release.Platforms[platform]
		goos, goarch, _ := strings.Cut(platform, "/")
		staging := filepath.Join(out, ".scan-"+strings.ReplaceAll(platform, "/", "-"))
		tree, err := unpack.Archive(ctx, filepath.Join(out, build.File.Name), build.File, release, staging,
			unpack.Options{MaxUnpacked: 16_000_000_000, GOOS: goos, GOARCH: goarch})
		text := "opened within the client's limits: safe names, no links leading out, every command's program present"
		if err == nil {
			count := 0
			filepath.WalkDir(tree, func(path string, entry os.DirEntry, err error) error {
				if err == nil && !entry.IsDir() {
					count++
					if relative, err := filepath.Rel(tree, path); err == nil && len(listings) < 500 {
						listings = append(listings, platform+": "+filepath.ToSlash(relative))
					}
				}
				return nil
			})
			text += fmt.Sprintf(" (%d files)", count)
		}
		add("archive "+platform, err, text)
		os.RemoveAll(staging)
	}
	if icon := release.Media.Icon; icon != nil {
		add("picture "+icon.Name, decodes(filepath.Join(out, icon.Name), icon.Type), "decodes within the limits")
	}
	for _, shot := range release.Media.Screenshots {
		add("picture "+shot.File.Name, decodes(filepath.Join(out, shot.File.Name), shot.File.Type), "decodes within the limits")
	}
	add("description", renders(app.Description), "the markdown renders (as the daemon's safe HTML)")
	var unknown []string
	for _, permission := range release.Permissions {
		if !slices.Contains(Permissions, permission) {
			unknown = append(unknown, permission)
		}
	}
	var permErr error
	if len(unknown) > 0 {
		permErr = fmt.Errorf("unknown permissions %q (known: %s)", unknown, strings.Join(Permissions, ", "))
	}
	add("permissions", permErr, "the permissions are known words")
	return checks, listings, previous
}

// Permissions are the permission words the UIs show in words (spec 2.3).
var Permissions = []string{"network", "files-home", "files-all", "camera", "microphone", "location", "screen", "notifications", "autostart", "devices", "system", "admin"}

// registryURL is the registry's base URL (registry.json's).
func (thisRef *Store) registryURL() (*url.URL, error) {
	data, err := os.ReadFile(filepath.Join(thisRef.config.Folder, pack.RegistryFile))
	if err != nil {
		return nil, err
	}
	var source struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(data, &source); err != nil {
		return nil, err
	}
	return url.Parse(source.URL)
}

// fetchEvery fetches a file from each of its URLs (https only, a mirror's
// http:// refused: the store's policy is the strictest client's) and
// checks its size and SHA-256 each time; the first copy stays at path.
func (thisRef *Store) fetchEvery(ctx context.Context, urls []string, base format.URLContext, path string, size int64, sum string) error {
	want, _ := hex.DecodeString(sum)
	for i, raw := range urls {
		location, err := format.ResolveURL("url", raw, base, i > 0)
		if err != nil {
			return err
		}
		if location.Scheme != "https" {
			return fmt.Errorf("%s: a store's files are at https:// URLs", location.Redacted())
		}
		target := path
		if i > 0 {
			target = path + ".mirror"
		}
		fetch, cancel := context.WithTimeout(ctx, 10*time.Minute)
		err = httpclient.Download(fetch, thisRef.config.HTTP, location.String(), target, httpclient.MaxBytes(size), httpclient.Checksum(sha256.New(), want))
		cancel()
		if err == nil {
			err = sameFile(target, size, sum)
		}
		if i > 0 {
			os.Remove(target)
		}
		if err != nil {
			return fmt.Errorf("%s: %v", location.Redacted(), err)
		}
	}
	return nil
}

func sameFile(path string, size int64, sum string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	if int64(len(data)) != size || hex.EncodeToString(digest[:]) != sum {
		return errors.New("not the bytes the publisher signed (size or SHA-256)")
	}
	return nil
}

// decodes is whether a picture decodes within the client's limits.
func decodes(path, kind string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var width, height int
	switch kind {
	case "image/png":
		config, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return err
		}
		width, height = config.Width, config.Height
	case "image/jpeg":
		config, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return err
		}
		width, height = config.Width, config.Height
	case "image/webp":
		config, err := webp.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return err
		}
		width, height = config.Width, config.Height
	default:
		return fmt.Errorf("the type %q", kind)
	}
	if width < 1 || height < 1 || width > format.MaxPixels || height > format.MaxPixels {
		return fmt.Errorf("%dx%d pixels, at most %dx%d", width, height, format.MaxPixels, format.MaxPixels)
	}
	return nil
}

// renders is whether every language's description renders.
func renders(text format.Text) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("the markdown does not render: %v", recovered)
		}
	}()
	for _, value := range text {
		markdown.HTML(value, markdown.GFM, markdown.HTMLOptions{})
	}
	return nil
}

// recordDiff is the release record's changes from the version before, as
// diff -u shows them, the records indented a member a line.
func recordDiff(before, after []byte, from, to string) string {
	pretty := func(raw []byte) string {
		var value any
		if json.Unmarshal(raw, &value) != nil {
			return string(raw)
		}
		out, _ := json.MarshalIndent(value, "", "  ")
		return string(out) + "\n"
	}
	a, b := diff.SplitLines(pretty(before)), diff.SplitLines(pretty(after))
	edits := diff.Lines(a, b, diff.Options{Algorithm: diff.Histogram})
	var text strings.Builder
	fmt.Fprintf(&text, "--- %s\n+++ %s\n", from, to)
	for _, hunk := range diff.Hunks(edits, 3) {
		for _, edit := range hunk.Edits {
			switch edit.Op {
			case diff.Unchanged:
				for _, line := range a[edit.AFrom:edit.ATo] {
					text.WriteString(" " + line)
				}
			case diff.Removed:
				for _, line := range a[edit.AFrom:edit.ATo] {
					text.WriteString("-" + line)
				}
			case diff.Added:
				for _, line := range b[edit.BFrom:edit.BTo] {
					text.WriteString("+" + line)
				}
			}
		}
		text.WriteString("@@\n")
	}
	return text.String()
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
