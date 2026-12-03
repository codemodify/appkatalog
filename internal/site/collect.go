// Package site makes appkatalog.net's static site (the owner,
// 2026-12-03): the publishers its directory registry lists, each with the
// registry URL a person adds to App Katalog, and their apps. It reads the
// registries exactly as App Katalog does (internal/registry: the
// directory's index chain under its pinned root, each listed registry's
// under the root the directory vouches for, every manifest pinned by the
// index's hash, every app and release record verified with the
// publisher's keys from its proof location, else the keys the registry
// vouches for), works out each publisher's proof level as the daemon does
// (spec 3.2a), and writes plain HTML: no outside file, every registry text
// escaped (publishers are third parties).
package site

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/sign"
	webp "goframework.io/codecs-image-webp"
	markdown "goframework.io/codecs-text-markdown"
	httpclient "goframework.io/networking-http-client"
)

// Options are where the site's data comes from.
type Options struct {
	// Directory is the directory registry's URL
	// (https://appkatalog.net/registry/).
	Directory string
	// Root is the directory's root key, <id>:ed25519:<key>; "" pins the
	// one its keyring shows (trust on first use, a warning).
	Root string
	// Downloads is where App Katalog's own installers and scripts are
	// (https://appkatalog.net/).
	Downloads string
	// From maps URL prefixes to local folders: a URL starting with a
	// prefix is read from the folder (the release's web roots before they
	// are uploaded), the rest over HTTPS. The pages still show the URLs.
	From map[string]string
	// HTTP is the client for https:// (nil: http.DefaultClient).
	HTTP *http.Client
	// Now judges expiry (zero: the clock).
	Now time.Time
	// SelfApp is App Katalog's own app ("appkatalog.net/appkatalog"):
	// its page sends people to the installers.
	SelfApp string
	// Log takes the warnings (nil: none).
	Log func(string)
}

// Catalog is everything the pages show.
type Catalog struct {
	// Directory is the directory registry's ID and URL.
	DirectoryID, DirectoryURL string
	Downloads                 string
	Publishers                []*Publisher
	// Apps are every publisher's apps, by title; Runtimes the runtimes
	// (spec 2.5: no grid shows them, the apps needing them link them).
	Apps, Runtimes []*App
	// Pictures are the icons and screenshots, PNG encoded here, by the
	// path the pages use.
	Pictures map[string][]byte
	// Warnings are what was left out, and why.
	Warnings []string
	Made     time.Time
}

// Publisher is a registry the directory lists, and its publisher (a
// registry's ID is its owner's domain, spec 2.4).
type Publisher struct {
	ID, Name, Home string
	// RegistryURL and Root are what a person gives App Katalog.
	RegistryURL, Root string
	// Checked is when the directory last checked it.
	Checked string
	// Level is green, gold, platinum or "" (spec 3.2a); Proven the
	// owners counted.
	Level  string
	Proven int
	// ProofProblem is why its proof location proves nothing ("" when it
	// does).
	ProofProblem string
	Places       []Place
	Apps         []*App
	Runtimes     []*App
	// Path is its page ("/codemodify.net/").
	Path string
}

// Place is a place a publisher proves itself in: its proof location
// first, then its further places.
type Place struct {
	Name, URL string
	// State is "proven", "same owner" (SameAs), "failed" (Problem).
	State, SameAs, Problem string
}

// App is an app's latest verified release, as the pages show it.
type App struct {
	ID, Name, Title, Summary string
	// ManifestTitle is the title as published, when Title (shown) differs
	// (DisplayTitle).
	ManifestTitle string
	// Description is the publisher's markdown as safe HTML.
	Description string
	Tags        []string
	Category    string
	Version     string
	Published   string
	Platforms   []PlatformInfo
	Libraries   []LibraryNeed
	Requires    []Need
	Runtime     bool
	Icon        *Picture
	Screenshots []Picture
	License     string
	LicenseURL  string
	Links       []Link
	Permissions []string
	// Self is App Katalog's own app (Options.SelfApp).
	Self bool
	// Approved: the release carries its registry's approval.
	Approved  bool
	Publisher *Publisher
	// Path is its page ("/codemodify.net/commander/").
	Path string
}

// PlatformInfo is a platform a release is built for.
type PlatformInfo struct {
	ID, Label string
	Size      int64
}

// LibraryNeed is a system library a release needs on some systems.
type LibraryNeed struct {
	Systems  string
	Name     string
	File     string
	Packages []string
}

// Need is a runtime a release needs.
type Need struct {
	ID, Title, Versions, Systems, Path string
}

// Picture is an icon or a screenshot.
type Picture struct {
	Path          string
	Width, Height int
	Caption       string
}

// Link is a publisher's link of an app.
type Link struct{ Label, URL string }

// DisplayTitle is an app's title as the pages show it: App Katalog's own
// app (self) by its name, a title published all in lower case with each
// word's first letter raised, known run-together names split; any other as
// published.
func DisplayTitle(id, title, self string) string {
	if id == self && self != "" {
		return "App Katalog"
	}
	if title != strings.ToLower(title) {
		return title
	}
	if split, ok := joinedTitles[title]; ok {
		return split
	}
	words := strings.Fields(title)
	for i, word := range words {
		runes := []rune(word)
		runes[0] = unicode.ToUpper(runes[0])
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

// joinedTitles are lower-case titles that are words run together.
var joinedTitles = map[string]string{"secretvault": "Secret Vault", "appkatalog": "App Katalog"}

// Reserved are the site's own top-level names and those the release owns
// on appkatalog.net (its directory, App Katalog's downloads): a publisher
// whose page would land on one is left out.
func Reserved(id string) bool {
	lower := strings.ToLower(id)
	for _, name := range []string{"publishers", "apps", "categories", "store", "registry"} {
		if lower == name {
			return true
		}
	}
	for _, file := range []string{"index.html", "appkatalog.sh", "appkatalog.ps1"} { // and their .sha256, .ed25519
		if lower == file || strings.HasPrefix(lower, file+".") {
			return true
		}
	}
	return strings.HasPrefix(lower, "appkatalog-")
}

// Collect reads the directory and every registry it lists.
func Collect(ctx context.Context, options Options) (*Catalog, error) {
	c := &collector{options: options, proofs: map[string]*proofRead{}}
	if c.options.HTTP == nil {
		c.options.HTTP = http.DefaultClient
	}
	if c.options.Now.IsZero() {
		c.options.Now = time.Now()
	}
	catalog := &Catalog{Downloads: options.Downloads, Pictures: map[string][]byte{}, Made: c.options.Now.UTC()}
	c.catalog = catalog
	directory, err := c.verify(ctx, options.Directory, "", options.Root)
	if err != nil {
		return nil, fmt.Errorf("the directory %s: %w", options.Directory, err)
	}
	if directory.verified.FirstUse {
		c.warn(fmt.Sprintf("the directory's root key %s was taken as it is now (no --key given)", directory.verified.Root))
	}
	catalog.DirectoryID, catalog.DirectoryURL = directory.verified.Body.Registry.ID, directory.fetcher.Base().String()
	// the directory's own apps: a directory may host its own publisher's apps beside its listing
	// (appkatalog.net publishes App Katalog and its CEF runtime there, the owner 2026-12-03: it
	// cannot list a registry of its own ID), so it is that publisher's registry too
	seen := map[string]bool{} // a publisher's page once: a second registry of one ID is left out, said
	if own := (&Publisher{ID: catalog.DirectoryID, Name: directory.verified.Body.Registry.Name.In("en"), RegistryURL: catalog.DirectoryURL,
		Root: directory.verified.Root.String(), Path: "/" + catalog.DirectoryID + "/"}); !Reserved(own.ID) {
		if home := directory.verified.Body.Registry.Home; strings.HasPrefix(home, "https://") {
			own.Home = home
		}
		c.apps(ctx, directory, own)
		if len(own.Apps)+len(own.Runtimes) > 0 {
			seen[own.ID] = true
			c.level(ctx, own, directory.verified.Body)
			catalog.Publishers = append(catalog.Publishers, own)
			catalog.Apps = append(catalog.Apps, own.Apps...)
			catalog.Runtimes = append(catalog.Runtimes, own.Runtimes...)
		}
	}
	for _, entry := range directory.verified.Body.Directory {
		if Reserved(entry.ID) {
			c.warn(fmt.Sprintf("%s: left out, its page would take a name the site keeps", entry.ID))
			continue
		}
		if seen[entry.ID] {
			c.warn(fmt.Sprintf("%s (%s): left out, the publisher %s has its page already", entry.ID, entry.URL, entry.ID))
			continue
		}
		seen[entry.ID] = true
		loaded, err := c.verify(ctx, entry.URL, entry.ID, entry.Root)
		if err != nil {
			c.warn(fmt.Sprintf("%s (%s): left out: %v", entry.ID, entry.URL, err))
			continue
		}
		publisher := &Publisher{ID: entry.ID, Name: entry.Name.In("en"), RegistryURL: loaded.fetcher.Base().String(),
			Root: entry.Root, Checked: entry.Checked, Path: "/" + entry.ID + "/"}
		if publisher.Name == "" {
			publisher.Name = loaded.verified.Body.Registry.Name.In("en")
		}
		if home := loaded.verified.Body.Registry.Home; strings.HasPrefix(home, "https://") {
			publisher.Home = home
		}
		c.apps(ctx, loaded, publisher)
		c.level(ctx, publisher, loaded.verified.Body)
		catalog.Publishers = append(catalog.Publishers, publisher)
		catalog.Apps = append(catalog.Apps, publisher.Apps...)
		catalog.Runtimes = append(catalog.Runtimes, publisher.Runtimes...)
	}
	byID := map[string]*App{}
	for _, app := range append(slices.Clone(catalog.Apps), catalog.Runtimes...) {
		byID[app.ID] = app
	}
	for _, app := range catalog.Apps {
		for i, need := range app.Requires {
			app.Requires[i].Title = need.ID
			if runtime, ok := byID[need.ID]; ok {
				app.Requires[i].Title, app.Requires[i].Path = runtime.Title, runtime.Path
			}
		}
	}
	sort.SliceStable(catalog.Publishers, func(i, j int) bool {
		return strings.ToLower(catalog.Publishers[i].Name) < strings.ToLower(catalog.Publishers[j].Name)
	})
	sort.SliceStable(catalog.Apps, func(i, j int) bool {
		return strings.ToLower(catalog.Apps[i].Title) < strings.ToLower(catalog.Apps[j].Title)
	})
	return catalog, nil
}

type collector struct {
	options Options
	catalog *Catalog
	proofs  map[string]*proofRead
}

type proofRead struct {
	proof format.Proof
	err   error
}

type loaded struct {
	fetcher  registry.Fetcher
	verified registry.Verified
}

func (thisRef *collector) warn(text string) {
	thisRef.catalog.Warnings = append(thisRef.catalog.Warnings, text)
	if thisRef.options.Log != nil {
		thisRef.options.Log(text)
	}
}

// get reads a URL: from a local folder when From maps it, else over
// HTTPS with a limit, a minute at most.
func (thisRef *collector) get(ctx context.Context, raw string, limit int64) ([]byte, error) {
	for prefix, folder := range thisRef.options.From {
		rest, ok := strings.CutPrefix(raw, prefix)
		if !ok {
			continue
		}
		rest, _, _ = strings.Cut(rest, "?")
		if err := format.CheckSafePath("path", rest); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(rest)))
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > limit {
			return nil, fmt.Errorf("%s: larger than %d bytes", raw, limit)
		}
		return data, nil
	}
	location, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if location.Scheme == "file" {
		data, err := os.ReadFile(registry.LocalPath(location))
		if err == nil && int64(len(data)) > limit {
			err = fmt.Errorf("%s: larger than %d bytes", raw, limit)
		}
		return data, err
	}
	if location.Scheme != "https" {
		return nil, fmt.Errorf("%s: https:// only", raw)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	data, _, err := httpclient.Get(ctx, thisRef.options.HTTP, raw, limit)
	return data, err
}

// fetcher is a registry read through get.
type fetcher struct {
	base      *url.URL
	collector *collector
}

func (thisRef *fetcher) Base() *url.URL { return thisRef.base }

func (thisRef *fetcher) Fetch(ctx context.Context, path string, limit int64) ([]byte, error) {
	if err := format.CheckSafePath("path", path); err != nil {
		return nil, err
	}
	return thisRef.collector.get(ctx, thisRef.base.ResolveReference(&url.URL{Path: path}).String(), limit)
}

// verify reads a registry's index and checks its chain (registry.VerifyIndex,
// as App Katalog does), its root the one given.
func (thisRef *collector) verify(ctx context.Context, raw, id, root string) (*loaded, error) {
	opened, err := registry.Open(raw, thisRef.options.HTTP) // the URL's rules, as App Katalog's
	if err != nil {
		return nil, err
	}
	read := &fetcher{base: opened.Base(), collector: thisRef}
	expect := registry.Expect{ID: id, Now: thisRef.options.Now}
	if root != "" {
		if expect.Root, err = sign.ParseIDPublic(root); err != nil {
			return nil, err
		}
	}
	data, err := read.Fetch(ctx, "index.json", format.MaxIndex)
	if err != nil {
		return nil, fmt.Errorf("index.json: %w", err)
	}
	verified, err := registry.VerifyIndex(data, expect)
	if err != nil {
		return nil, err
	}
	return &loaded{fetcher: read, verified: verified}, nil
}

// proof reads a publisher's proof file once.
func (thisRef *collector) proof(ctx context.Context, publisher string) *proofRead {
	if read, ok := thisRef.proofs[publisher]; ok {
		return read
	}
	read := &proofRead{}
	location, err := format.ProofURL(publisher)
	if err == nil {
		var data []byte
		if data, err = thisRef.get(ctx, location, format.MaxProof); err == nil {
			read.proof, err = format.ParseProof(data, publisher)
		}
	}
	read.err = err
	thisRef.proofs[publisher] = read
	return read
}

// keys are a publisher's keys as App Katalog takes them: its proof
// location's; when that cannot be read, those the registry vouches for.
func (thisRef *collector) keys(ctx context.Context, publisher string, body format.IndexBody) ([]format.ProofKey, []format.RevokedOwn, error) {
	read := thisRef.proof(ctx, publisher)
	if read.err == nil {
		return read.proof.Keys, read.proof.Revoked, nil
	}
	for _, entry := range body.Publishers {
		if entry.ID == publisher {
			return entry.Keys, nil, nil
		}
	}
	return nil, nil, fmt.Errorf("its proof location: %v; and the registry vouches for no key of it", read.err)
}

// signedBy checks a signature by one of keys, as the daemon's trustedKey:
// the key listed, not retired before seen, not revoked (by the publisher
// or the registry) since a time not after seen.
func signedBy(publisher string, keys []format.ProofKey, revoked []format.RevokedOwn, body format.IndexBody, purpose string, signed []byte, signature sign.Signature, seen time.Time) error {
	for _, key := range keys {
		if key.ID != signature.Key {
			continue
		}
		public, err := sign.ParseIDPublic(key.ID + ":" + key.Public)
		if err != nil {
			return err
		}
		if key.Retired != "" {
			if retired, err := format.ParseTime("retired", key.Retired); err == nil && !seen.Before(retired) {
				return fmt.Errorf("signed by %s after it retired", key.ID)
			}
		}
		for _, own := range revoked {
			if own.ID == key.ID {
				if since, err := format.ParseTime("since", own.CompromisedSince); err == nil && !seen.Before(since) {
					return fmt.Errorf("signed by %s, revoked by its publisher", key.ID)
				}
			}
		}
		for _, listed := range body.Revoked.Keys {
			if listed.Publisher == publisher && listed.Key == key.ID {
				if since, err := format.ParseTime("since", listed.CompromisedSince); err == nil && !seen.Before(since) {
					return fmt.Errorf("signed by %s, revoked by the registry", key.ID)
				}
			}
		}
		return sign.Verify(public, purpose, signed, signature)
	}
	return fmt.Errorf("signed by %s, a key the publisher does not list", signature.Key)
}

// apps reads a registry's manifests and keeps each app's latest release
// that verifies.
func (thisRef *collector) apps(ctx context.Context, loaded *loaded, publisher *Publisher) {
	body := loaded.verified.Body
	approvals := registry.ApprovalKeys(loaded.verified.Keyring)
	for _, entry := range body.Apps {
		data, err := registry.FetchPinned(ctx, loaded.fetcher, entry.Manifest, format.MaxManifest)
		if err == nil {
			var parsed format.Parsed
			if parsed, err = format.ParseManifest(data, entry.ID); err == nil {
				err = thisRef.app(ctx, loaded, publisher, parsed, approvals)
			}
		}
		if err != nil {
			thisRef.warn(fmt.Sprintf("%s: left out: %v", entry.ID, err))
		}
	}
	sort.SliceStable(publisher.Apps, func(i, j int) bool {
		return strings.ToLower(publisher.Apps[i].Title) < strings.ToLower(publisher.Apps[j].Title)
	})
}

func (thisRef *collector) app(ctx context.Context, loaded *loaded, publisher *Publisher, parsed format.Parsed, approvals []sign.Public) error {
	body := loaded.verified.Body
	record := parsed.App
	owner, name, err := format.SplitAppID(record.ID)
	if err != nil {
		return err
	}
	keys, revoked, err := thisRef.keys(ctx, owner, body)
	if err != nil {
		return err
	}
	seen := thisRef.options.Now
	if err := signedBy(owner, keys, revoked, body, sign.App, parsed.Manifest.App.Signed, parsed.Manifest.App.Signature, seen); err != nil {
		return fmt.Errorf("its app record: %w", err)
	}
	// the newest release on the app's most stable channel that verifies,
	// is not yanked and not revoked (else the newest on any channel)
	pick := -1
	for _, onFirst := range []bool{true, false} {
		for i := len(parsed.Releases) - 1; i >= 0 && pick < 0; i-- {
			release, version := parsed.Releases[i], parsed.Manifest.Versions[i]
			if onFirst && len(record.Channels) > 0 && !slices.Contains(release.Channels, record.Channels[0]) {
				continue
			}
			if withdrawn(body, release) {
				continue
			}
			at := seen
			if version.Registry.Seen != "" {
				at, _ = format.ParseTime("seen", version.Registry.Seen)
			}
			if err := signedBy(owner, keys, revoked, body, sign.Release, version.Release, version.Signature, at); err != nil {
				thisRef.warn(fmt.Sprintf("%s %s: left out: %v", record.ID, release.Version, err))
				continue
			}
			pick = i
		}
	}
	if pick < 0 {
		return errors.New("no release that verifies and is not withdrawn")
	}
	release, version := parsed.Releases[pick], parsed.Manifest.Versions[pick]
	app := &App{ID: record.ID, Name: name, Title: DisplayTitle(record.ID, record.Title.In("en"), thisRef.options.SelfApp), Summary: record.Summary.In("en"),
		Description: describe(record.Description.In("en")), Tags: record.Tags, Version: release.Version,
		Runtime: release.Runtime != nil, Self: record.ID == thisRef.options.SelfApp, Permissions: release.Permissions, Publisher: publisher,
		Approved: registry.Approved(version, release, body.Registry.ID, approvals)}
	if published, err := format.ParseTime("published", release.Published); err == nil {
		app.Published = published.UTC().Format("2006-01-02")
	}
	if app.Title != record.Title.In("en") {
		app.ManifestTitle = record.Title.In("en")
	}
	app.Path = publisher.Path + name + "/"
	if owner != publisher.ID {
		app.Path = publisher.Path + owner + "/" + name + "/"
	}
	app.Category = category(release, record)
	for id, platform := range release.Platforms {
		app.Platforms = append(app.Platforms, PlatformInfo{ID: id, Label: platformLabel(id), Size: platform.File.Size})
	}
	sort.Slice(app.Platforms, func(i, j int) bool { return platformOrder(app.Platforms[i].ID) < platformOrder(app.Platforms[j].ID) })
	app.Libraries = libraries(release)
	app.Requires = requires(release)
	if record.License != nil {
		app.License = record.License.SPDX
		if strings.HasPrefix(record.License.URL, "https://") {
			app.LicenseURL = record.License.URL
		}
	}
	for _, key := range []string{"home", "source", "support", "privacy"} {
		if link := record.Links[key]; strings.HasPrefix(link, "https://") {
			app.Links = append(app.Links, Link{Label: key, URL: link})
		}
	}
	base := format.URLContext{Base: loaded.fetcher.Base()}
	if icon := release.Media.Icon; icon != nil {
		if path, err := thisRef.picture(ctx, *icon, version.URLs[icon.Name], base); err == nil {
			app.Icon = &Picture{Path: path, Width: icon.Width, Height: icon.Height}
		} else {
			thisRef.warn(fmt.Sprintf("%s: no icon: %v", record.ID, err))
		}
	}
	for _, shot := range release.Media.Screenshots {
		if path, err := thisRef.picture(ctx, shot.File, version.URLs[shot.File.Name], base); err == nil {
			app.Screenshots = append(app.Screenshots, Picture{Path: path, Width: shot.File.Width, Height: shot.File.Height, Caption: shot.Caption.In("en")})
		} else {
			thisRef.warn(fmt.Sprintf("%s: a screenshot left out: %v", record.ID, err))
		}
	}
	if app.Runtime {
		publisher.Runtimes = append(publisher.Runtimes, app)
	} else {
		publisher.Apps = append(publisher.Apps, app)
	}
	return nil
}

// withdrawn is a release the registry yanked or revoked.
func withdrawn(body format.IndexBody, release format.Release) bool {
	for _, yank := range body.Yanked {
		if yank.App == release.App && yank.Version == release.Version {
			return true
		}
	}
	for _, revoked := range body.Revoked.Versions {
		if revoked.App == release.App && revoked.Version == release.Version {
			return true
		}
	}
	return false
}

// describe is the publisher's markdown as safe HTML
// (codecs-text-markdown: no raw HTML; links to https, http and the page's
// own anchors, as App Katalog's details), with no picture from elsewhere
// (the pages' CSP refuses them too).
func describe(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	written := markdown.HTML(text, markdown.GFM, markdown.HTMLOptions{AllowURL: func(destination string) bool {
		lower := strings.ToLower(destination)
		return strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "#")
	}})
	// no picture from elsewhere (the site loads no outside file): a
	// picture's source emptied, its alt text kept (the writer escapes the
	// quotes in attributes, so the source ends at the first one)
	return pictureSource.ReplaceAllString(written, `<img src=""`)
}

var pictureSource = regexp.MustCompile(`<img src="[^"]*"`)

// picture fetches a picture from its URLs, checks it against the signed
// file object, decodes it with Go's decoders within the limits and keeps
// a PNG encoded here (as App Katalog: no browser parses publisher bytes).
func (thisRef *collector) picture(ctx context.Context, file format.Image, urls []string, base format.URLContext) (string, error) {
	path := "/store/media/" + file.SHA256 + ".png"
	if _, ok := thisRef.catalog.Pictures[path]; ok {
		return path, nil
	}
	if err := format.CheckSHA256("sha256", file.SHA256); err != nil {
		return "", err
	}
	var problems []string
	for i, raw := range urls {
		location, err := format.ResolveURL("url", raw, base, i > 0)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		data, err := thisRef.get(ctx, location.String(), file.Size)
		if err == nil {
			sum := sha256.Sum256(data)
			if int64(len(data)) != file.Size || hex.EncodeToString(sum[:]) != file.SHA256 {
				err = errors.New("not the picture the publisher signed (its SHA-256 or size differ)")
			}
		}
		var decoded image.Image
		if err == nil {
			decoded, err = decodePicture(data, file.Type)
		}
		if err == nil {
			var encoded bytes.Buffer
			if err = png.Encode(&encoded, decoded); err == nil {
				thisRef.catalog.Pictures[path] = encoded.Bytes()
				return path, nil
			}
		}
		problems = append(problems, location.Redacted()+": "+err.Error())
	}
	if len(problems) == 0 {
		return "", errors.New("no URL")
	}
	return "", errors.New(strings.Join(problems, "; "))
}

// decodePicture decodes a PNG, JPEG or WebP within 4096x4096 pixels (the
// daemon's rule, internal/service).
func decodePicture(data []byte, kind string) (image.Image, error) {
	var config image.Config
	var err error
	switch kind {
	case "image/png":
		config, err = png.DecodeConfig(bytes.NewReader(data))
	case "image/jpeg":
		config, err = jpeg.DecodeConfig(bytes.NewReader(data))
	case "image/webp":
		config, err = webp.DecodeConfig(bytes.NewReader(data))
	default:
		return nil, fmt.Errorf("the type %q", kind)
	}
	if err != nil {
		return nil, err
	}
	if config.Width < 1 || config.Height < 1 || config.Width > format.MaxPixels || config.Height > format.MaxPixels {
		return nil, fmt.Errorf("%dx%d pixels, at most %dx%d", config.Width, config.Height, format.MaxPixels, format.MaxPixels)
	}
	switch kind {
	case "image/png":
		return png.Decode(bytes.NewReader(data))
	case "image/jpeg":
		return jpeg.Decode(bytes.NewReader(data))
	}
	return webp.Decode(bytes.NewReader(data), webp.MaxPixels(format.MaxPixels*format.MaxPixels))
}

// level works out a publisher's proof level as the daemon does (spec
// 3.2a): its proof location counts when it proves the keys the registry
// vouches for (or signs its apps with); each further place serving the
// same keys adds its owner once.
func (thisRef *collector) level(ctx context.Context, publisher *Publisher, body format.IndexBody) {
	location, _ := format.ProofURL(publisher.ID)
	read := thisRef.proof(ctx, publisher.ID)
	first := Place{Name: publisher.ID, URL: location}
	if read.err != nil {
		first.State, first.Problem = "failed", shortError(read.err)
		publisher.ProofProblem = first.Problem
		publisher.Places = []Place{first}
		return
	}
	if publisher.Name == "" {
		publisher.Name = read.proof.Name.In("en")
	}
	if publisher.Home == "" && strings.HasPrefix(read.proof.URL, "https://") {
		publisher.Home = read.proof.URL
	}
	if problem := provesKeys(publisher.ID, read.proof, body); problem != "" {
		first.State, first.Problem = "failed", problem
		publisher.ProofProblem = problem
		publisher.Places = []Place{first}
		return
	}
	first.State = "proven"
	publisher.Places = []Place{first}
	owners := map[string]string{format.Controller(publisher.ID): publisher.ID}
	for _, also := range read.proof.Also {
		place := Place{Name: also}
		place.URL, _ = format.ProofURL(also)
		data, err := thisRef.get(ctx, place.URL, format.MaxProof)
		if err == nil {
			err = format.CheckPlace(data, read.proof)
		}
		switch {
		case err != nil:
			place.State, place.Problem = "failed", shortError(err)
		default:
			controller := format.Controller(also)
			if owner, seen := owners[controller]; seen {
				place.State, place.SameAs = "same owner", owner
			} else {
				place.State = "proven"
				owners[controller] = also
			}
		}
		publisher.Places = append(publisher.Places, place)
	}
	publisher.Proven = len(owners)
	publisher.Level = format.Level(len(owners))
}

// provesKeys is "" when the proof file lists a current key the registry
// vouches for, or (vouching for none) one that signs its apps; none of
// them revoked. Else why not.
func provesKeys(publisher string, proof format.Proof, body format.IndexBody) string {
	var wanted []string
	for _, entry := range body.Publishers {
		if entry.ID == publisher {
			for _, key := range entry.Keys {
				wanted = append(wanted, key.ID+":"+key.Public)
			}
		}
	}
	for _, revoked := range body.Revoked.Keys {
		if revoked.Publisher == publisher {
			return "a key revoked by the registry"
		}
	}
	for _, key := range proof.Keys {
		if key.Retired != "" || slices.ContainsFunc(proof.Revoked, func(own format.RevokedOwn) bool { return own.ID == key.ID }) {
			continue
		}
		if len(wanted) == 0 || slices.Contains(wanted, key.ID+":"+key.Public) {
			return ""
		}
	}
	return "its proof file lists none of the keys the registry vouches for"
}

// shortError is the last part of an error, as the daemon's details show
// it ("no such host", "HTTP 404").
func shortError(err error) string {
	var status *httpclient.StatusError
	if errors.As(err, &status) && status.Response != nil {
		if status.Response.StatusCode == http.StatusNotFound {
			return "proof file missing (HTTP 404)"
		}
		return fmt.Sprintf("proof file: HTTP %d", status.Response.StatusCode)
	}
	if errors.Is(err, os.ErrNotExist) {
		return "proof file missing"
	}
	if errors.Is(err, format.ErrPlaceKey) {
		return "different key"
	}
	text := err.Error()
	if at := strings.LastIndex(text, ": "); at >= 0 && at+2 < len(text) {
		text = text[at+2:]
	}
	return text
}
