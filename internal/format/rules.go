package format

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// ErrInvalid is a document or a string the rules refuse.
var ErrInvalid = errors.New("refused")

func invalid(field, format string, args ...any) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalid, field, fmt.Sprintf(format, args...))
}

var (
	appName     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	versionRule = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)
	commandRule = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	slugRule    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	accountRule = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
	labelRule   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	langRule    = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8}){0,3}$`)
	sha256Rule  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	keyIDRule   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	schemeRule  = regexp.MustCompile(`^[a-z][a-z0-9+.-]{1,31}$`)
	libraryRule = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`)
	packageRule = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+@/:-]{0,127}$`)
	mimeRule    = regexp.MustCompile(`^[a-z0-9][a-z0-9!#$&^_.+-]{0,63}/[a-z0-9][a-z0-9!#$&^_.+-]{0,126}$`)
	extRule     = regexp.MustCompile(`^[a-z0-9][a-z0-9_+-]{0,31}$`)
	minOSRule   = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,9}){0,3}$`)

	// a library's folder (Library.Folders): absolute, or from a variable
	// (%NAME%, $NAME, ${NAME}); letters, digits, space and ._+@-()%${}:/\
	folderRule = regexp.MustCompile(`^(/|%[A-Za-z_][A-Za-z0-9_()]*%|\$\{?[A-Za-z_][A-Za-z0-9_]*\}?|[A-Za-z]:[\\/]|\\\\[^\\/])[A-Za-z0-9 ._+@()%${}:/\\-]{0,259}$`)
)

// Forge is a code host whose accounts are publisher IDs (spec 3.1).
type Forge struct {
	// Host is the forge's host name: "github.com".
	Host string
	// Depth is how many path elements an account has: 1, or 0 for a
	// group path of any depth (GitLab's groups and subgroups, up to 8).
	Depth int
	// Raw is the proof file's URL for an account: "{account}" is the
	// account's path.
	Raw string
	// Pages is the forge's pages domain, whose subdomain <account>.<Pages>
	// is that account's ("github.io"): the same controller (spec 3.2a).
	Pages string
	// RepoRaw is the proof file's URL for a further place naming a
	// repository of an account (<host>/<account>/<repo>): its file
	// wellknown/appkatalog.json at the default branch; "{account}" and
	// "{repo}" are the paths. "" where the forge has none (GitLab: an
	// account's group path has no fixed depth, so a repository is not
	// told from a subgroup).
	RepoRaw string
}

// Forges are the known forges (spec 3.1; a brand may add its own, M5).
// An account's proof file is appkatalog.json in its repository wellknown,
// at the default branch; a further place may also name a repository of an
// account, whose file wellknown/appkatalog.json is the proof (the owner,
// 2026-12-03: appkatalog.net's in github.com/codemodify/appkatalog).
var Forges = []Forge{
	{Host: "github.com", Depth: 1, Raw: "https://raw.githubusercontent.com/{account}/wellknown/HEAD/appkatalog.json", Pages: "github.io",
		RepoRaw: "https://raw.githubusercontent.com/{account}/{repo}/HEAD/wellknown/appkatalog.json"},
	{Host: "gitlab.com", Depth: 0, Raw: "https://gitlab.com/{account}/wellknown/-/raw/HEAD/appkatalog.json", Pages: "gitlab.io"},
	{Host: "codeberg.org", Depth: 1, Raw: "https://codeberg.org/{account}/wellknown/raw/branch/HEAD/appkatalog.json", Pages: "codeberg.page",
		RepoRaw: "https://codeberg.org/{account}/{repo}/raw/branch/HEAD/wellknown/appkatalog.json"},
}

// repoPlace splits a further place naming a forge repository
// (<host>/<account>/<repo>, the forge having RepoRaw): its account's
// publisher ID and the repository; ok false for any other place.
func repoPlace(place string) (account, repo string, forge Forge, ok bool) {
	host, path, hasPath := strings.Cut(place, "/")
	if !hasPath {
		return "", "", Forge{}, false
	}
	forge, isForge := forgeOf(host)
	elements := strings.Split(path, "/")
	if !isForge || forge.RepoRaw == "" || forge.Depth == 0 || len(elements) != forge.Depth+1 {
		return "", "", Forge{}, false
	}
	return host + "/" + strings.Join(elements[:forge.Depth], "/"), elements[forge.Depth], forge, true
}

// CheckPlaceName checks a further place (spec 3.2a): a domain, a forge
// account (a publisher ID), or a repository of a forge account
// (<host>/<account>/<repo>, GitHub and Codeberg).
func CheckPlaceName(place string) error {
	if account, repo, _, ok := repoPlace(place); ok {
		if err := CheckPublisherID(account); err != nil {
			return err
		}
		if !accountRule.MatchString(repo) || strings.HasSuffix(repo, ".") || strings.Contains(repo, "..") {
			return invalid("place", "%q: %q is not a repository name", place, repo)
		}
		return nil
	}
	return CheckPublisherID(place)
}

func forgeOf(host string) (Forge, bool) {
	for _, forge := range Forges {
		if forge.Host == host {
			return forge, true
		}
	}
	return Forge{}, false
}

// validDomain is a lowercase DNS name of two labels at least, no port.
func validDomain(name string) bool {
	if len(name) > 253 {
		return false
	}
	labels := strings.Split(name, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if !labelRule.MatchString(label) {
			return false
		}
	}
	// the last label is no number (no IP addresses)
	_, err := strconv.Atoi(labels[len(labels)-1])
	return err != nil
}

// CheckPublisherID checks a publisher ID: a domain, or a known forge's
// host and an account path.
func CheckPublisherID(id string) error {
	host, account, hasPath := strings.Cut(id, "/")
	if !validDomain(host) {
		return invalid("publisher", "%q is not a lowercase domain name", host)
	}
	if !hasPath {
		if _, isForge := forgeOf(host); isForge {
			return invalid("publisher", "%q is a forge: its publisher IDs name an account (%s/<account>)", id, host)
		}
		return nil
	}
	forge, ok := forgeOf(host)
	if !ok {
		return invalid("publisher", "%q: a path is allowed after a known forge only (github.com, gitlab.com, codeberg.org)", id)
	}
	elements := strings.Split(account, "/")
	if forge.Depth > 0 && len(elements) != forge.Depth || forge.Depth == 0 && len(elements) > 8 {
		return invalid("publisher", "%q: an account on %s is %d path elements", id, host, max(forge.Depth, 1))
	}
	for _, element := range elements {
		if !accountRule.MatchString(element) || strings.HasSuffix(element, ".") || strings.Contains(element, "..") {
			return invalid("publisher", "%q: %q is not an account name", id, element)
		}
	}
	return nil
}

// ProofURL is where a publisher's proof file is (spec 3.1), and where a
// further place serves it (a domain, a forge account, or a forge account's
// repository, spec 3.2a).
func ProofURL(publisher string) (string, error) {
	if account, repo, forge, ok := repoPlace(publisher); ok {
		if err := CheckPlaceName(publisher); err != nil {
			return "", err
		}
		_, path, _ := strings.Cut(account, "/")
		return strings.NewReplacer("{account}", path, "{repo}", repo).Replace(forge.RepoRaw), nil
	}
	if err := CheckPublisherID(publisher); err != nil {
		return "", err
	}
	host, account, hasPath := strings.Cut(publisher, "/")
	if !hasPath {
		return "https://" + host + "/.well-known/appkatalog.json", nil
	}
	forge, _ := forgeOf(host)
	return strings.ReplaceAll(forge.Raw, "{account}", account), nil
}

// The proof levels (spec 3.2a): how many controllers serve a publisher's
// proof, its proof location counted as the first.
const (
	LevelGreen    = "green"
	LevelGold     = "gold"
	LevelPlatinum = "platinum"
)

// MaxAlso is how many further places a proof file lists at most.
const MaxAlso = 16

// Level is the level of a publisher proven by places controllers: green
// for 1 (its proof location alone), gold for 2, platinum for 3 or more;
// "" for none.
func Level(places int) string {
	switch {
	case places >= 3:
		return LevelPlatinum
	case places == 2:
		return LevelGold
	case places == 1:
		return LevelGreen
	}
	return ""
}

// Controller is who controls a place (a publisher ID or a further place,
// spec 3.2a), for counting: a forge account ("github.com/ana"; on GitLab
// its top group, "gitlab.com/acme" for "gitlab.com/acme/tools"; a forge's
// pages domain "ana.github.io" is the account "github.com/ana"), or a
// domain's last two labels ("example.com" for "docs.example.com"). The
// last two labels can only count too few, never too many: two owners
// under one public suffix ("a.co.uk", "b.co.uk") count once, but one
// owner's subdomains never count twice (a public suffix list is
// goframework R419's).
func Controller(place string) string {
	if account, _, _, ok := repoPlace(place); ok {
		return account // a repository counts as its account: one controller (github.com/ana)
	}
	host, account, hasPath := strings.Cut(place, "/")
	if hasPath {
		top, _, _ := strings.Cut(account, "/")
		return host + "/" + top
	}
	for _, forge := range Forges {
		if sub, ok := strings.CutSuffix(host, "."+forge.Pages); ok && forge.Pages != "" {
			labels := strings.Split(sub, ".")
			return forge.Host + "/" + labels[len(labels)-1]
		}
	}
	labels := strings.Split(host, ".")
	if len(labels) > 2 {
		labels = labels[len(labels)-2:]
	}
	return strings.Join(labels, ".")
}

// SplitAppID splits an app ID into its publisher ID and its name.
func SplitAppID(id string) (publisher, name string, err error) {
	cut := strings.LastIndexByte(id, '/')
	if cut < 0 {
		return "", "", invalid("app", "%q is not <publisher>/<name>", id)
	}
	publisher, name = id[:cut], id[cut+1:]
	if !appName.MatchString(name) {
		return "", "", invalid("app", "%q: the name %q is not ^[a-z0-9][a-z0-9-]{0,63}$", id, name)
	}
	if err := CheckPublisherID(publisher); err != nil {
		return "", "", err
	}
	return publisher, name, nil
}

// CheckAppID checks an app ID.
func CheckAppID(id string) error {
	_, _, err := SplitAppID(id)
	return err
}

// reserved is whether name is a Windows reserved name, whatever its case
// and whatever follows a dot.
func reserved(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	base = strings.TrimRight(strings.ToUpper(base), " ")
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if utf8.RuneCountInString(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		return strings.ContainsAny(base[3:], "0123456789¹²³")
	}
	return false
}

// CheckVersion checks a version string: a safe folder name.
func CheckVersion(version string) error {
	if !versionRule.MatchString(version) || strings.HasSuffix(version, ".") || strings.Contains(version, "..") || reserved(version) {
		return invalid("version", "%q is not a safe folder name (^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$, no .., no trailing ., no Windows reserved name)", version)
	}
	return nil
}

// ownApps are the apps that are editions of appkatalog itself (spec 1.1:
// appkatalog.net/appkatalog, and a branded edition's self_app, which its
// programs allow with AllowOwnApp): only they may name commands appk and
// appkatalog*.
var (
	ownLock sync.Mutex
	// appkatalog.net/appkatalog since 2026-12-03 (the owner: App Katalog published by appkatalog.net);
	// codemodify.net/appkatalog, its ID before, still its own (earlier installs' registries)
	ownApps = map[string]bool{"appkatalog.net/appkatalog": true, "codemodify.net/appkatalog": true}
)

// AllowOwnApp makes an app an edition of appkatalog itself (a branded
// edition's self_app, at start).
func AllowOwnApp(id string) {
	if id != "" {
		ownLock.Lock()
		ownApps[id] = true
		ownLock.Unlock()
	}
}

// OwnApp is whether the app is an edition of appkatalog itself.
func OwnApp(id string) bool {
	ownLock.Lock()
	defer ownLock.Unlock()
	return ownApps[id]
}

// checkAppCommand checks a release's command name: appkatalog's own
// names for appkatalog's own app only.
func checkAppCommand(app, name string) error {
	if OwnApp(app) && (name == "appk" || strings.HasPrefix(name, "appkatalog")) {
		if name == "appkatalog-shim" {
			return invalid("command", "%q is the shims' own program", name)
		}
		return CheckCommandName("x" + name)
	}
	return CheckCommandName(name)
}

// CheckCommandName checks a command's (a shim's) name.
func CheckCommandName(name string) error {
	if !commandRule.MatchString(name) || strings.HasSuffix(name, ".") || strings.Contains(name, "..") || reserved(name) {
		return invalid("command", "%q is not ^[a-z0-9][a-z0-9._-]{0,63}$ without a trailing . or a Windows reserved name", name)
	}
	if name == "appk" || strings.HasPrefix(name, "appkatalog") {
		return invalid("command", "%q is appkatalog's own", name)
	}
	return nil
}

// CheckSlug checks a tag or a channel.
func CheckSlug(field, slug string) error {
	if !slugRule.MatchString(slug) {
		return invalid(field, "%q is not ^[a-z0-9][a-z0-9-]{0,31}$", slug)
	}
	return nil
}

// CheckSafePath checks a safe relative path (spec 2.3): "/"-separated,
// elements of 1-255 bytes of UTF-8, no "." or "..", no "\" or ":", no
// control characters, no trailing "." or space, no Windows reserved
// name, at most 1024 bytes and 64 levels.
func CheckSafePath(field, path string) error {
	if path == "" || len(path) > 1024 {
		return invalid(field, "a path of 1 to 1024 bytes")
	}
	if !utf8.ValidString(path) {
		return invalid(field, "%q is not UTF-8", path)
	}
	elements := strings.Split(path, "/")
	if len(elements) > 64 {
		return invalid(field, "%q is deeper than 64 levels", path)
	}
	for _, element := range elements {
		switch {
		case element == "" || len(element) > 255:
			return invalid(field, "%q: an empty or too long element (a leading, doubled or trailing /?)", path)
		case element == "." || element == "..":
			return invalid(field, "%q: no . or .. element", path)
		case strings.ContainsAny(element, `\:`):
			return invalid(field, `%q: no \ or :`, path)
		case strings.HasSuffix(element, ".") || strings.HasSuffix(element, " "):
			return invalid(field, "%q: no element ends in . or a space", path)
		case reserved(element):
			return invalid(field, "%q: %q is a Windows reserved name", path, element)
		}
		for _, r := range element {
			if unicode.IsControl(r) || r == 0x7f {
				return invalid(field, "%q: a control character", path)
			}
		}
	}
	return nil
}

// CheckFileName checks a file's name: a safe path of one element.
func CheckFileName(field, name string) error {
	if strings.Contains(name, "/") {
		return invalid(field, "%q: a file name, not a path", name)
	}
	return CheckSafePath(field, name)
}

// userFolders are the user's own folders, which no app's data folder may
// be or hold (spec 2.3).
var userFolders = []string{"Desktop", "Documents", "Downloads", "Pictures", "Music", "Videos", "Public", "Templates", "Movies"}

// CheckDataFolder checks an app's data folder: "{home}/" and a safe path,
// never one of the user's own folders or one above them, never
// {home}/.appkatalog.
func CheckDataFolder(field, folder string) error {
	rest, ok := strings.CutPrefix(folder, "{home}/")
	if !ok {
		return invalid(field, "%q does not start with {home}/", folder)
	}
	if err := CheckSafePath(field, rest); err != nil {
		return err
	}
	first, _, _ := strings.Cut(rest, "/")
	if strings.EqualFold(first, ".appkatalog") {
		return invalid(field, "%q is appkatalog's own folder", folder)
	}
	if !strings.Contains(rest, "/") {
		for _, own := range userFolders {
			if strings.EqualFold(first, own) {
				return invalid(field, "%q is one of the user's own folders", folder)
			}
		}
	}
	return nil
}

// CheckSHA256 checks a SHA-256 in lowercase hex.
func CheckSHA256(field, sum string) error {
	if !sha256Rule.MatchString(sum) {
		return invalid(field, "%q is not 64 lowercase hex digits", sum)
	}
	return nil
}

// CheckKeyID checks a key ID: 16 lowercase hex digits.
func CheckKeyID(field, id string) error {
	if !keyIDRule.MatchString(id) {
		return invalid(field, "%q is not a key ID (16 lowercase hex digits)", id)
	}
	return nil
}

// ParseTime reads an RFC 3339 UTC time ("Z").
func ParseTime(field, text string) (time.Time, error) {
	when, err := time.Parse(time.RFC3339, text)
	if err != nil || !strings.HasSuffix(text, "Z") {
		return time.Time{}, invalid(field, "%q is not an RFC 3339 UTC time", text)
	}
	return when, nil
}

// checkLine checks one line of text: UTF-8, no control characters.
func checkLine(field, text string, most int) error {
	if !utf8.ValidString(text) {
		return invalid(field, "not UTF-8")
	}
	count := utf8.RuneCountInString(text)
	if count < 1 || count > most {
		return invalid(field, "1 to %d characters, not %d", most, count)
	}
	for _, r := range text {
		if unicode.IsControl(r) || r == 0x7f || r == ' ' || r == ' ' {
			return invalid(field, "a control character in one line of text")
		}
	}
	return nil
}

// checkMarkdown checks a markdown text: UTF-8, no control characters but
// "\n", at most most bytes.
func checkMarkdown(field, text string, most int) error {
	if !utf8.ValidString(text) {
		return invalid(field, "not UTF-8")
	}
	if len(text) > most {
		return invalid(field, "more than %d bytes", most)
	}
	for _, r := range text {
		if r != '\n' && (unicode.IsControl(r) || r == 0x7f) {
			return invalid(field, "a control character")
		}
	}
	return nil
}

// CheckText checks a text by language: BCP 47 codes, English present,
// each one line of 1 to most characters.
func CheckText(field string, text Text, most int, required bool) error {
	return checkText(field, text, required, func(field, value string) error { return checkLine(field, value, most) })
}

// CheckMarkdownText checks a markdown text by language.
func CheckMarkdownText(field string, text Text, most int, required bool) error {
	return checkText(field, text, required, func(field, value string) error { return checkMarkdown(field, value, most) })
}

func checkText(field string, text Text, required bool, each func(string, string) error) error {
	if len(text) == 0 {
		if required {
			return invalid(field, "missing")
		}
		return nil
	}
	if _, ok := text["en"]; !ok {
		return invalid(field, "no English (en) text")
	}
	for lang, value := range text {
		if !langRule.MatchString(lang) {
			return invalid(field, "%q is not a language code", lang)
		}
		if err := each(field+"."+lang, value); err != nil {
			return err
		}
	}
	return nil
}

// URLContext says which URLs a document may hold (spec 2.3, URL schemes).
type URLContext struct {
	// Base is the registry's base URL, against which relative URLs resolve.
	Base *url.URL
	// HTTPMirrors allows http:// mirrors (the user's or brand's choice).
	HTTPMirrors bool
}

// ResolveURL checks a URL from a registry and makes it absolute: https://
// everywhere; http:// only for mirrors when allowed; file:// and relative
// URLs only when the registry is a file:// registry, and then only inside
// its own folder; anything else refused.
func ResolveURL(field, raw string, context URLContext, mirror bool) (*url.URL, error) {
	if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, " \t\r\n\\") {
		return nil, invalid(field, "%q is not a URL", raw)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, invalid(field, "%q is not a URL", raw)
	}
	local := context.Base != nil && context.Base.Scheme == "file"
	switch {
	case parsed.Scheme == "https":
		if parsed.Host == "" || parsed.User != nil {
			return nil, invalid(field, "%q: an https URL names a host and no user", raw)
		}
		return parsed, nil
	case parsed.Scheme == "http" && mirror && context.HTTPMirrors:
		if parsed.Host == "" || parsed.User != nil {
			return nil, invalid(field, "%q: an http URL names a host and no user", raw)
		}
		return parsed, nil
	case local && (parsed.Scheme == "file" || parsed.Scheme == "" && parsed.Host == "" && !strings.HasPrefix(raw, "/")):
		resolved := context.Base.ResolveReference(parsed)
		if resolved.Scheme != "file" || resolved.Host != "" && resolved.Host != "localhost" {
			return nil, invalid(field, "%q: a file URL on this machine", raw)
		}
		base := context.Base.Path
		if !strings.HasSuffix(base, "/") {
			base += "/"
		}
		// the path as the disk will read it: escapes decoded, cleaned
		clean := path.Clean(resolved.Path)
		if !strings.HasPrefix(clean, base) || strings.ContainsAny(clean, "\\\x00") {
			return nil, invalid(field, "%q leads outside the registry's own folder", raw)
		}
		resolved.Path, resolved.RawPath = clean, ""
		return resolved, nil
	}
	return nil, invalid(field, "%q: https:// only (file:// and relative URLs in a file:// registry; http:// mirrors when allowed)", raw)
}

// CheckSchemeClaim checks a URL scheme an app may claim as a handler.
func CheckSchemeClaim(field, scheme string) error {
	if !schemeRule.MatchString(scheme) {
		return invalid(field, "%q is not ^[a-z][a-z0-9+.-]{1,31}$", scheme)
	}
	switch scheme {
	case "http", "https", "file", "about", "blob", "data", "javascript", "appkatalog", "vbscript", "ftp", "ws", "wss", "chrome", "resource":
		return invalid(field, "%q may not be claimed", scheme)
	}
	if strings.HasPrefix(scheme, "ms-") {
		return invalid(field, "%q may not be claimed", scheme)
	}
	return nil
}

// Permissions are the words a release may declare (spec 2.3).
var Permissions = []string{"network", "files-home", "files-all", "camera", "microphone", "location", "screen",
	"notifications", "autostart", "devices", "system", "admin"}

// KnownPermission is whether a permission is in the vocabulary.
func KnownPermission(word string) bool {
	for _, known := range Permissions {
		if known == word {
			return true
		}
	}
	return false
}

// Categories are freedesktop's main categories, the ones a menu entry
// may name.
var Categories = []string{"AudioVideo", "Audio", "Video", "Development", "Education", "Game", "Graphics",
	"Network", "Office", "Science", "Settings", "System", "Utility",
	// additional categories commonly paired with them
	"FileManager", "TerminalEmulator", "TextEditor", "WebBrowser", "Email", "Chat", "Calculator", "Viewer",
	"Player", "Recorder", "Security", "Archiving", "Compression", "Database", "IDE", "Debugger", "Spreadsheet",
	"WordProcessor", "Presentation", "Photography", "Monitor", "PackageManager", "Telephony", "Music",
	"Finance", "Calendar", "ContactManagement", "Dictionary", "Documentation", "News", "FileTransfer",
	"P2P", "RemoteAccess", "Scanning", "Printing", "Clock", "Accessibility", "Maps"}

func knownCategory(name string) bool {
	for _, known := range Categories {
		if known == name {
			return true
		}
	}
	return false
}

// GOOSes and GOARCHes are the platforms a release may name.
var (
	GOOSes   = []string{"linux", "freebsd", "openbsd", "netbsd", "darwin", "windows", "dragonfly", "illumos", "solaris", "aix", "android", "ios", "plan9"}
	GOARCHes = []string{"amd64", "arm64", "386", "arm", "riscv64", "ppc64le", "ppc64", "s390x", "loong64", "mips64le", "mips64", "mipsle", "mips"}
)

func known(list []string, value string) bool {
	for _, each := range list {
		if each == value {
			return true
		}
	}
	return false
}

// CheckPlatform checks "<goos>/<goarch>".
func CheckPlatform(field, platform string) error {
	goos, goarch, ok := strings.Cut(platform, "/")
	if !ok || !known(GOOSes, goos) || !known(GOARCHes, goarch) {
		return invalid(field, "%q is not <goos>/<goarch> in Go's names", platform)
	}
	return nil
}

// maxSafeInteger is 2^53: a signed document's integers stay below it.
const maxSafeInteger = 1 << 53

// CheckPlain checks a signed document's JSON: only strings, integers below
// 2^53, booleans, arrays, objects and null; no floating-point numbers, no
// duplicate member names, valid UTF-8 (spec 2.3, "Signed documents").
func CheckPlain(field string, value []byte) error {
	decoder := jsontext.NewDecoder(bytes.NewReader(value))
	for {
		token, err := decoder.ReadToken()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return invalid(field, "%v", err)
		}
		if token.Kind() == '0' {
			number, err := strconv.ParseInt(token.String(), 10, 64)
			if err != nil || number >= maxSafeInteger || number <= -maxSafeInteger {
				return invalid(field, "the number %s is not an integer below 2^53", token.String())
			}
		}
	}
}
