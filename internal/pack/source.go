// Package pack is appkatalog-packager's library (spec 8): the developer's
// authoring file appkatalog-app.json, the build of a release's archives,
// pictures and records into out/<version>/, signing and verifying them,
// key files, proof files and rotations, and a company's own static
// registry folder (spec 2, 8.2, 8.4): add, approve, yank, revoke, build
// the signed index, check it as a client would.
//
// Every rule a published record is held to is internal/format's; every
// signature internal/sign's; the index's chain of trust
// internal/registry's. This package only puts them together.
package pack

import (
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// SourceFile is the authoring file's name in the developer's folder.
const SourceFile = "appkatalog-app.json"

// ErrSource is an authoring file or a dist folder the packager refuses.
var ErrSource = errors.New("refused")

func refuse(field, text string, args ...any) error {
	return fmt.Errorf("%w: %s: %s", ErrSource, field, fmt.Sprintf(text, args...))
}

// Source is appkatalog-app.json (kind appkatalog/source, schema 1), as
// spec 8.1 shows it. Text values may be "@path": the text of the file at
// path, relative to the developer's folder.
type Source struct {
	Kind        string              `json:"kind"`
	Schema      int                 `json:"schema"`
	App         string              `json:"app"`
	Publisher   SourcePublisher     `json:"publisher"`
	Title       format.Text         `json:"title"`
	Summary     format.Text         `json:"summary"`
	Description format.Text         `json:"description,omitempty"`
	Tags        []string            `json:"tags,omitempty"`
	License     *format.License     `json:"license,omitempty"`
	Links       map[string]string   `json:"links,omitempty"`
	Channels    []string            `json:"channels"`
	Platforms   []string            `json:"platforms"`
	Dist        string              `json:"dist,omitempty"`
	Format      map[string]string   `json:"format,omitempty"`
	URLs        []string            `json:"urls,omitempty"`
	MediaURLs   []string            `json:"media_urls,omitempty"`
	Notes       *SourceNotes        `json:"notes,omitempty"`
	MinOS       map[string]string   `json:"min_os,omitempty"`
	Commands    []format.Command    `json:"commands"`
	Media       SourceMedia         `json:"media,omitzero"`
	Permissions []string            `json:"permissions,omitempty"`
	Data        map[string][]string `json:"data,omitempty"`
	// SystemLibraries are the system libraries the app needs, per OS or
	// platform, as the release record carries them (spec 2.3).
	SystemLibraries map[string][]format.Library `json:"system_libraries,omitempty"`
	// Requires are the runtimes the app needs, per OS or platform (spec
	// 2.5); Runtime makes the source a runtime's (no commands).
	Requires map[string][]format.Requirement `json:"requires,omitempty"`
	Runtime  *format.Runtime                 `json:"runtime,omitempty"`
}

// SourcePublisher is the publisher's display name and home page; its ID is
// the app ID's first part.
type SourcePublisher struct {
	Name format.Text `json:"name"`
	URL  string      `json:"url,omitempty"`
}

// SourceNotes says where a version's release notes come from: a CHANGELOG
// file (the section headed by the version), or a folder of
// <version>.<lang>.md files.
type SourceNotes struct {
	From string `json:"from"`
}

// SourceMedia are the pictures' files, relative to the developer's folder.
type SourceMedia struct {
	Icon        string             `json:"icon,omitempty"`
	Screenshots []SourceScreenshot `json:"screenshots,omitempty"`
}

// SourceScreenshot is a screenshot's file and caption.
type SourceScreenshot struct {
	File    string      `json:"file"`
	Caption format.Text `json:"caption,omitempty"`
}

// The defaults of the authoring file.
const (
	DefaultDist = "dist/{os}-{arch}"
	maxSource   = 1 << 20
)

// SuiteSystems are the six systems the suite builds for; Init's default
// platforms are each on amd64 and arm64.
var SuiteSystems = []string{"linux", "freebsd", "openbsd", "netbsd", "darwin", "windows"}

// DefaultPlatforms are the six suite systems on amd64 and arm64.
func DefaultPlatforms() []string {
	var platforms []string
	for _, goos := range SuiteSystems {
		platforms = append(platforms, goos+"/amd64", goos+"/arm64")
	}
	return platforms
}

// ReadSource reads dir/appkatalog-app.json and checks it: its kind (a
// proof file or another document is refused by name), its members (an
// unknown member is refused: a typo would otherwise drop a field
// silently), and every rule its records will be held to, as far as the
// file alone tells them (Check reads the files it names too).
func ReadSource(dir string) (Source, error) {
	data, err := os.ReadFile(filepath.Join(dir, SourceFile))
	if err != nil {
		return Source{}, err
	}
	return ParseSource(data)
}

// ParseSource reads an authoring file's bytes and checks them as
// ReadSource does.
func ParseSource(data []byte) (Source, error) {
	var source Source
	if len(data) > maxSource {
		return source, refuse(SourceFile, "larger than %d bytes", maxSource)
	}
	var head struct {
		Kind   string `json:"kind"`
		Schema int    `json:"schema"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return source, refuse(SourceFile, "%v", err)
	}
	if head.Kind != format.KindSource {
		name := ""
		switch head.Kind {
		case format.KindProof:
			name = " (a publisher's proof file, appkatalog.json)"
		case format.KindManifest, format.KindIndex, format.KindListing:
			name = " (a registry's file)"
		}
		return source, refuse("kind", "%q%s, not %q", head.Kind, name, format.KindSource)
	}
	if head.Schema != format.Schema {
		return source, refuse("schema", "%d: this packager reads schema %d", head.Schema, format.Schema)
	}
	if err := json.Unmarshal(data, &source, json.RejectUnknownMembers(true)); err != nil {
		return source, refuse(SourceFile, "%v", err)
	}
	return source, source.check()
}

// Name is the app's name: the app ID's last part.
func (thisRef Source) Name() string {
	_, name, _ := format.SplitAppID(thisRef.App)
	return name
}

// PublisherID is the app ID's publisher part.
func (thisRef Source) PublisherID() string {
	publisher, _, _ := format.SplitAppID(thisRef.App)
	return publisher
}

// DistFolder is the dist folder of a platform, relative to the
// developer's folder.
func (thisRef Source) DistFolder(platform string) string {
	goos, goarch, _ := strings.Cut(platform, "/")
	template := thisRef.Dist
	if template == "" {
		template = DefaultDist
	}
	return strings.NewReplacer("{os}", goos, "{arch}", goarch).Replace(template)
}

// FormatFor is the archive format of an OS: the source's format for the
// OS, else its "*", else zip on Windows and tar.xz elsewhere.
func (thisRef Source) FormatFor(goos string) string {
	if chosen, ok := thisRef.Format[goos]; ok {
		return chosen
	}
	if chosen, ok := thisRef.Format["*"]; ok {
		return chosen
	}
	if goos == "windows" {
		return format.Zip
	}
	return format.TarXz
}

// ArchiveName is a platform's archive's name for version.
func (thisRef Source) ArchiveName(version, platform string) string {
	goos, goarch, _ := strings.Cut(platform, "/")
	return fmt.Sprintf("%s-%s-%s-%s.%s", thisRef.Name(), version, goos, goarch, thisRef.FormatFor(goos))
}

// placeholder is a SHA-256 for the records checked before any file is
// made.
var placeholder = strings.Repeat("0", 64)

// check checks the authoring file alone.
func (thisRef Source) check() error {
	publisher, name, err := format.SplitAppID(thisRef.App)
	if err != nil {
		return fmt.Errorf("app: %w", err)
	}
	if len(thisRef.Platforms) == 0 {
		return refuse("platforms", "missing: the platforms to build, <goos>/<goarch>")
	}
	for i, platform := range thisRef.Platforms {
		if err := format.CheckPlatform("platforms", platform); err != nil {
			return err
		}
		if slices.Contains(thisRef.Platforms[:i], platform) {
			return refuse("platforms", "%q twice", platform)
		}
		dist := thisRef.DistFolder(platform)
		if err := format.CheckSafePath("dist", dist); err != nil {
			return err
		}
	}
	if thisRef.Dist != "" {
		rest := strings.NewReplacer("{os}", "", "{arch}", "").Replace(thisRef.Dist)
		if strings.ContainsAny(rest, "{}") {
			return refuse("dist", "%q: only {os} and {arch} are replaced", thisRef.Dist)
		}
		if !strings.Contains(thisRef.Dist, "{os}") || !strings.Contains(thisRef.Dist, "{arch}") {
			return refuse("dist", "%q: a folder per platform names {os} and {arch}", thisRef.Dist)
		}
	}
	for goos, chosen := range thisRef.Format {
		if goos != "*" && !slices.Contains(format.GOOSes, goos) {
			return refuse("format", "%q is not an OS or *", goos)
		}
		if chosen != format.TarXz && chosen != format.Zip {
			return refuse("format."+goos, "%q: tar.xz or zip", chosen)
		}
	}
	for _, template := range thisRef.URLs {
		if err := checkTemplate("urls", template, name, false); err != nil {
			return err
		}
	}
	for _, template := range thisRef.MediaURLs {
		if err := checkTemplate("media_urls", template, name, true); err != nil {
			return err
		}
	}
	if thisRef.Notes != nil {
		if err := format.CheckSafePath("notes.from", strings.TrimSuffix(thisRef.Notes.From, "/")); err != nil {
			return err
		}
	}
	for goos := range thisRef.MinOS {
		if !slices.Contains(format.GOOSes, goos) {
			return refuse("min_os", "%q is not an OS", goos)
		}
	}
	for _, permission := range thisRef.Permissions {
		if !format.KnownPermission(permission) {
			return refuse("permissions", "%q is not one of %s", permission, strings.Join(format.Permissions, ", "))
		}
	}
	if thisRef.Media.Icon != "" {
		if err := format.CheckSafePath("media.icon", thisRef.Media.Icon); err != nil {
			return err
		}
	}
	if len(thisRef.Media.Screenshots) > 10 {
		return refuse("media.screenshots", "%d, at most 10", len(thisRef.Media.Screenshots))
	}
	for i, shot := range thisRef.Media.Screenshots {
		if err := format.CheckSafePath(fmt.Sprintf("media.screenshots[%d].file", i), shot.File); err != nil {
			return err
		}
	}
	// the records, with placeholders for what only a build tells
	app := thisRef.appRecord(publisher)
	if err := format.CheckAppRecord(app); err != nil {
		return err
	}
	release := thisRef.release(app, "0", 1, app.Channels[:1], time.Unix(0, 0))
	for _, platform := range thisRef.Platforms {
		goos, _, _ := strings.Cut(platform, "/")
		release.Platforms[platform] = format.Platform{
			File:  format.File{Name: thisRef.ArchiveName("0", platform), Format: thisRef.FormatFor(goos), Size: 1, SHA256: placeholder},
			MinOS: thisRef.MinOS[goos],
		}
	}
	if thisRef.Media.Icon != "" {
		release.Media.Icon = &format.Image{Name: "icon-256.png", Type: "image/png", Size: 1, SHA256: placeholder, Width: 256, Height: 256}
	}
	for i, shot := range thisRef.Media.Screenshots {
		release.Media.Screenshots = append(release.Media.Screenshots, format.Screenshot{
			File:    format.Image{Name: fmt.Sprintf("screenshot-0-%d.png", i+1), Type: "image/png", Size: 1, SHA256: placeholder, Width: 1, Height: 1},
			Caption: shot.Caption,
		})
	}
	return format.CheckRelease(release, app)
}

// checkTemplate checks a URL template: its placeholders known, and an
// https:// URL once they are filled in. Each file needs a URL of its own:
// {file}, or for archives {os} and {arch}.
func checkTemplate(field, template, name string, media bool) error {
	rest := template
	for _, known := range []string{"{app}", "{version}", "{os}", "{arch}", "{file}"} {
		rest = strings.ReplaceAll(rest, known, "")
	}
	if strings.ContainsAny(rest, "{}") {
		return refuse(field, "%q: only {app}, {version}, {os}, {arch} and {file} are replaced", template)
	}
	hasFile := strings.Contains(template, "{file}")
	switch {
	case media && (strings.Contains(template, "{os}") || strings.Contains(template, "{arch}")):
		return refuse(field, "%q: a picture has no {os} or {arch}", template)
	case media && !hasFile:
		return refuse(field, "%q: names {file}, so that each picture has its own URL", template)
	case !media && !hasFile && (!strings.Contains(template, "{os}") || !strings.Contains(template, "{arch}")):
		return refuse(field, "%q: names {file}, or {os} and {arch}, so that each archive has its own URL", template)
	}
	filled := expandTemplate(template, name, "1.0.0", "linux", "amd64", "x.tar.xz")
	if _, err := format.ResolveURL(field, filled, format.URLContext{}, false); err != nil {
		return err
	}
	return nil
}

// expandTemplate fills a URL template in.
func expandTemplate(template, name, version, goos, goarch, file string) string {
	return strings.NewReplacer("{app}", name, "{version}", version, "{os}", goos, "{arch}", goarch, "{file}", file).Replace(template)
}

// appRecord is the source's app record, its texts as written.
func (thisRef Source) appRecord(publisher string) format.AppRecord {
	return format.AppRecord{
		Kind:        format.KindApp,
		ID:          thisRef.App,
		Publisher:   format.Publisher{ID: publisher, Name: thisRef.Publisher.Name, URL: thisRef.Publisher.URL},
		Title:       thisRef.Title,
		Summary:     thisRef.Summary,
		Description: thisRef.Description,
		Tags:        thisRef.Tags,
		License:     thisRef.License,
		Links:       thisRef.Links,
		Channels:    thisRef.Channels,
	}
}

// release is the source's release record without its files.
func (thisRef Source) release(app format.AppRecord, version string, seq int64, channels []string, published time.Time) format.Release {
	return format.Release{
		Kind:        format.KindRelease,
		App:         app.ID,
		Version:     version,
		Seq:         seq,
		Channels:    channels,
		Published:   published.UTC().Format(time.RFC3339),
		Platforms:   map[string]format.Platform{},
		Commands:    thisRef.Commands,
		Permissions: thisRef.Permissions,
		Data:        thisRef.Data,

		SystemLibraries: thisRef.SystemLibraries,
		Requires:        thisRef.Requires,
		Runtime:         thisRef.Runtime,
	}
}

// texts reads the "@path" texts of the developer's folder.
type texts struct {
	ctx  context.Context
	fsys vfs.FS
}

func openTexts(ctx context.Context, dir string) (*texts, error) {
	fsys, err := disk.Open(dir)
	if err != nil {
		return nil, err
	}
	return &texts{ctx: ctx, fsys: fsys}, nil
}

func (thisRef *texts) Close() error { return thisRef.fsys.Close() }

// read reads a file of the developer's folder, at most limit bytes.
func (thisRef *texts) read(field, path string, limit int64) ([]byte, error) {
	if err := format.CheckSafePath(field, path); err != nil {
		return nil, err
	}
	data, err := vfs.ReadFile(thisRef.ctx, thisRef.fsys, path, vfs.Limit(limit))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", field, err)
	}
	return data, nil
}

// text is a text with each "@path" value read from its file: a one-line
// text without its final line break.
func (thisRef *texts) text(field string, text format.Text, markdown bool) (format.Text, error) {
	if len(text) == 0 {
		return text, nil
	}
	result := format.Text{}
	for lang, value := range text {
		path, ok := strings.CutPrefix(value, "@")
		if !ok {
			result[lang] = value
			continue
		}
		data, err := thisRef.read(field+"."+lang, path, 64<<10)
		if err != nil {
			return nil, err
		}
		value = strings.ReplaceAll(string(data), "\r\n", "\n")
		if markdown {
			value = strings.TrimRight(value, "\n")
		} else {
			value = strings.TrimSuffix(value, "\n")
		}
		result[lang] = value
	}
	return result, nil
}

// expanded is the source with every "@path" text read.
func (thisRef *texts) expanded(source Source) (Source, error) {
	var err error
	if source.Publisher.Name, err = thisRef.text("publisher.name", source.Publisher.Name, false); err != nil {
		return source, err
	}
	if source.Title, err = thisRef.text("title", source.Title, false); err != nil {
		return source, err
	}
	if source.Summary, err = thisRef.text("summary", source.Summary, false); err != nil {
		return source, err
	}
	if source.Description, err = thisRef.text("description", source.Description, true); err != nil {
		return source, err
	}
	shots := slices.Clone(source.Media.Screenshots)
	for i := range shots {
		if shots[i].Caption, err = thisRef.text(fmt.Sprintf("media.screenshots[%d].caption", i), shots[i].Caption, false); err != nil {
			return source, err
		}
	}
	source.Media.Screenshots = shots
	commands := slices.Clone(source.Commands)
	for i, command := range commands {
		field := fmt.Sprintf("commands[%d]", i)
		if command.Menu != nil {
			menu := *command.Menu
			if menu.Title, err = thisRef.text(field+".menu.title", menu.Title, false); err != nil {
				return source, err
			}
			if menu.Comment, err = thisRef.text(field+".menu.comment", menu.Comment, false); err != nil {
				return source, err
			}
			commands[i].Menu = &menu
		}
		if command.Opens != nil {
			opens := *command.Opens
			opens.FileTypes = slices.Clone(opens.FileTypes)
			for j := range opens.FileTypes {
				if opens.FileTypes[j].Description, err = thisRef.text(fmt.Sprintf("%s.opens.file_types[%d].description", field, j), opens.FileTypes[j].Description, false); err != nil {
					return source, err
				}
			}
			commands[i].Opens = &opens
		}
	}
	source.Commands = commands
	return source, nil
}

// notes are a version's release notes as the source says where they are:
// nil when it says nothing.
func (thisRef *texts) notes(source Source, version string) (format.Text, error) {
	if source.Notes == nil || source.Notes.From == "" {
		return nil, nil
	}
	from := strings.TrimSuffix(source.Notes.From, "/")
	entry, err := thisRef.fsys.Stat(thisRef.ctx, from)
	if err != nil {
		return nil, fmt.Errorf("notes.from: %w", err)
	}
	if entry.Kind == vfs.FolderKind {
		notes := format.Text{}
		prefix := version + "."
		entries, err := vfs.ReadDir(thisRef.ctx, thisRef.fsys, from)
		if err != nil {
			return nil, fmt.Errorf("notes.from: %w", err)
		}
		for _, file := range entries {
			rest, ok := strings.CutPrefix(file.Name, prefix)
			if !ok || file.Kind != vfs.FileKind {
				continue
			}
			lang, ok := strings.CutSuffix(rest, ".md")
			if !ok || strings.Contains(lang, ".") {
				continue
			}
			data, err := thisRef.read("notes."+lang, from+"/"+file.Name, 64<<10)
			if err != nil {
				return nil, err
			}
			notes[lang] = strings.TrimRight(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		}
		if len(notes) == 0 {
			return nil, refuse("notes", "no %s/%s.<lang>.md", from, version)
		}
		if _, ok := notes["en"]; !ok {
			return nil, refuse("notes", "no %s/%s.en.md: English is required", from, version)
		}
		return notes, nil
	}
	data, err := thisRef.read("notes.from", from, 16<<20)
	if err != nil {
		return nil, err
	}
	section, found := ChangelogSection(data, version)
	if !found {
		return nil, refuse("notes", "%s has no section \"## %s\" or \"## [%s]\"", from, version, version)
	}
	if section == "" {
		return nil, nil
	}
	return format.Text{"en": section}, nil
}

// ChangelogSection is the section of a CHANGELOG whose heading is version
// ("## 1.2.0", "## [1.2.0]", either followed by a space and more, such as
// " - 2026-11-18"), up to the next "## " heading, without its heading and
// the blank lines around it. Headings inside fenced code are not
// headings.
func ChangelogSection(data []byte, version string) (string, bool) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	var lines []string
	inside, fenced, found := false, false, false
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(line, "## ") {
			if inside {
				break
			}
			if headingIs(strings.TrimSpace(line[3:]), version) {
				inside, found = true, true
				continue
			}
		}
		if inside {
			lines = append(lines, line)
		}
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n \t"), found
}

func headingIs(heading, version string) bool {
	for _, form := range []string{version, "[" + version + "]"} {
		if heading == form || strings.HasPrefix(heading, form+" ") {
			return true
		}
	}
	return false
}

// Init writes a starter appkatalog-app.json in dir and makes a dist
// folder for each platform; platforms empty are the six suite systems on
// amd64 and arm64. app empty is "example.com/" and the folder's name, for
// the developer to change. An existing authoring file is never written
// over.
func Init(dir, app string, platforms []string) error {
	if len(platforms) == 0 {
		platforms = DefaultPlatforms()
	}
	if app == "" {
		absolute, err := filepath.Abs(dir)
		if err != nil {
			return err
		}
		app = "example.com/" + slug(filepath.Base(absolute))
	}
	publisher, name, err := format.SplitAppID(app)
	if err != nil {
		return fmt.Errorf("--app: %w", err)
	}
	path := map[string]string{}
	for _, platform := range platforms {
		if err := format.CheckPlatform("platforms", platform); err != nil {
			return err
		}
		goos, _, _ := strings.Cut(platform, "/")
		if goos == "windows" {
			path[goos] = "bin/" + name + ".exe"
		} else {
			path[goos] = "bin/" + name
		}
	}
	source := Source{
		Kind:      format.KindSource,
		Schema:    format.Schema,
		App:       app,
		Publisher: SourcePublisher{Name: format.Text{"en": publisher}},
		Title:     format.Text{"en": name},
		Summary:   format.Text{"en": "What " + name + " does, in one line"},
		Channels:  []string{"stable"},
		Platforms: platforms,
		Dist:      DefaultDist,
		Format:    map[string]string{"*": format.TarXz, "windows": format.Zip},
		Commands:  []format.Command{{Name: name, Main: true, Path: path}},
	}
	if err := source.check(); err != nil {
		return err
	}
	data, err := format.Encode(source)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(dir, SourceFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s: there already; init never writes over it", filepath.Join(dir, SourceFile))
		}
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	for _, platform := range platforms {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(source.DistFolder(platform))), 0o755); err != nil {
			return err
		}
	}
	return nil
}

// slug makes a folder's name an app name: lowercase letters, digits and
// dashes.
func slug(text string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out.WriteRune(r)
		case out.Len() > 0 && !strings.HasSuffix(out.String(), "-"):
			out.WriteByte('-')
		}
	}
	result := strings.Trim(out.String(), "-")
	if len(result) > 64 {
		result = strings.Trim(result[:64], "-")
	}
	if result == "" {
		return "app"
	}
	return result
}
