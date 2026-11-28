package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/pagesrv"
	httpserver "goframework.io/networking-http-server"
)

// ServerConfig is where the store is reached.
type ServerConfig struct {
	// Listen is the address it listens at; Hosts more names it answers
	// to (its public name: "appkatalog.net").
	Listen string
	Hosts  []string
	// TLS says the server is reached over TLS: the curators' cookie is
	// Secure.
	TLS bool
}

// Handler is the store's HTTP side (spec 9): the publishers' API, the
// static registry under /registry/, the curators' review page under
// /review.
func (thisRef *Store) Handler(config ServerConfig) (handler http.Handler, err error) {
	defer func() {
		if problem := recover(); problem != nil {
			handler, err = nil, errors.New("the store's names: listen "+config.Listen+": "+toString(problem))
		}
	}()
	names := append(httpserver.LoopbackNames(config.Listen), config.Hosts...)
	if len(names) == 0 {
		return nil, errors.New("the store listens off the loopback interface: give the names it is reached by (hosts)")
	}
	origins := httpserver.Origins(httpserver.OriginsOf(config.Listen, config.Hosts...)...)
	mux := httpserver.NewMux(httpserver.Hosts(names...), httpserver.SecurityHeaders(""), httpserver.Recover(nil))
	api := mux.With(httpserver.RateLimitBy(perAddress(thisRef.config), nil, 5*time.Second), httpserver.BodyLimit(format.MaxUpload))
	api.HandleFunc("POST "+pack.StoreUploads, func(w http.ResponseWriter, r *http.Request) {
		state, err := thisRef.Upload(r.Context(), r)
		if err != nil {
			fail(w, err)
			return
		}
		answer(w, http.StatusAccepted, state)
	})
	api.HandleFunc("GET "+pack.StoreUploads+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		state, err := thisRef.Status(r.Context(), r, r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		answer(w, http.StatusOK, state)
	})
	api.HandleFunc("POST "+pack.StoreYank, func(w http.ResponseWriter, r *http.Request) {
		if err := thisRef.PublisherYank(r.Context(), r); err != nil {
			fail(w, err)
			return
		}
		answer(w, http.StatusOK, map[string]string{})
	})
	api.HandleFunc("POST "+pack.StoreDirectory, func(w http.ResponseWriter, r *http.Request) {
		entry, err := thisRef.ListRegistry(r.Context(), r)
		if err != nil {
			fail(w, err)
			return
		}
		answer(w, http.StatusOK, entry)
	})
	mux.HandleFunc("GET /registry/{path...}", thisRef.static)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(pagesrv.Favicon))
	})
	review := &review{store: thisRef, secure: config.TLS, sessions: map[string]session{}}
	review.routes(mux, origins)
	return mux, nil
}

func toString(value any) string {
	if err, ok := value.(error); ok {
		return err.Error()
	}
	if text, ok := value.(string); ok {
		return text
	}
	return "a bad name"
}

func answer(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}

func fail(w http.ResponseWriter, err error) {
	var refused *Refused
	if errors.As(err, &refused) {
		http.Error(w, refused.Why, refused.Status)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

// published are the registry folder's files a client reads: the index,
// the hash-named listing and manifests, hosted files (none yet: spec 9.6).
var published = regexp.MustCompile(`^(index\.json|listing\.[0-9a-f]{16}\.json|apps/.+\.[0-9a-f]{16}\.json|files/.+)$`)

// static serves the registry's published files, nothing else of the
// folder (its working manifests, its keys' files, registry.json).
func (thisRef *Store) static(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("path")
	if name != path.Clean(name) || strings.HasPrefix(name, "/") || strings.Contains(name, "..") || !published.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	if name == pack.IndexFile {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // named by their hash
	}
	file := filepath.Join(thisRef.config.Folder, filepath.FromSlash(name))
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, file)
}

// --- the review page (spec 9.3) ------------------------------------------------

type session struct {
	curator string
	expires time.Time
}

type review struct {
	store    *Store
	secure   bool
	lock     sync.Mutex
	sessions map[string]session
}

const cookieName = "appkatalog-review"

func (thisRef *review) routes(mux *httpserver.Mux, origins httpserver.Middleware) {
	mux.HandleFunc("GET /review", thisRef.page(thisRef.queue))
	mux.HandleFunc("GET /review/uploads/{id}", thisRef.page(thisRef.item))
	mux.HandleFunc("GET /review/registry", thisRef.page(thisRef.registry))
	mux.HandleFunc("GET /review/log", thisRef.page(thisRef.log))
	mux.Handle("POST /review/sign-in", origins(http.HandlerFunc(thisRef.signIn)))
	mux.Handle("POST /review/sign-out", origins(http.HandlerFunc(thisRef.signOut)))
	mux.Handle("POST /review/uploads/{id}/approve", origins(thisRef.action(func(r *http.Request, curator string) error {
		return thisRef.store.Approve(r.PathValue("id"), curator)
	})))
	mux.Handle("POST /review/uploads/{id}/reject", origins(thisRef.action(func(r *http.Request, curator string) error {
		return thisRef.store.Reject(r.PathValue("id"), curator, strings.TrimSpace(r.PostFormValue("reason")))
	})))
	mux.Handle("POST /review/takedown", origins(thisRef.action(func(r *http.Request, curator string) error {
		app, version := strings.TrimSpace(r.PostFormValue("app")), strings.TrimSpace(r.PostFormValue("version"))
		reason := strings.TrimSpace(r.PostFormValue("reason"))
		switch r.PostFormValue("action") {
		case "badge":
			return thisRef.store.Badge(app, version, curator)
		case "yank":
			return thisRef.store.Yank(app, version, curator, reason)
		case "revoke":
			return thisRef.store.RevokeVersion(app, version, curator, reason)
		case "revoke-key":
			since, err := time.Parse(time.RFC3339, strings.TrimSpace(r.PostFormValue("since")))
			if err != nil {
				return errors.New("since: an RFC 3339 time, 2026-11-18T00:00:00Z")
			}
			return thisRef.store.RevokeKey(strings.TrimSpace(r.PostFormValue("publisher")), strings.TrimSpace(r.PostFormValue("key")), since, curator, reason)
		case "remove-publisher":
			return thisRef.store.RemovePublisher(strings.TrimSpace(r.PostFormValue("publisher")), curator, reason)
		case "accept-key":
			return thisRef.store.AcceptKey(r.Context(), strings.TrimSpace(r.PostFormValue("publisher")), curator, reason)
		}
		return errors.New("no such action")
	})))
}

// curator is the signed-in curator of a request, "" for none.
func (thisRef *review) curator(r *http.Request) string {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	found, ok := thisRef.sessions[cookie.Value]
	if !ok || time.Now().After(found.expires) {
		delete(thisRef.sessions, cookie.Value)
		return ""
	}
	return found.curator
}

func (thisRef *review) signIn(w http.ResponseWriter, r *http.Request) {
	curator := thisRef.store.Curator(r.PostFormValue("token"))
	if curator == "" {
		time.Sleep(time.Second) // a guessed token costs a second
		render(w, http.StatusUnauthorized, view{Title: "Sign in", Problem: "That token is no curator's."})
		return
	}
	value := make([]byte, 32)
	rand.Read(value)
	id := hex.EncodeToString(value)
	thisRef.lock.Lock()
	thisRef.sessions[id] = session{curator: curator, expires: time.Now().Add(12 * time.Hour)}
	thisRef.lock.Unlock()
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: id, Path: "/review", HttpOnly: true, Secure: thisRef.secure,
		SameSite: http.SameSiteStrictMode, MaxAge: 12 * 3600})
	http.Redirect(w, r, "/review", http.StatusSeeOther)
}

func (thisRef *review) signOut(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(cookieName); err == nil {
		thisRef.lock.Lock()
		delete(thisRef.sessions, cookie.Value)
		thisRef.lock.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/review", MaxAge: -1, HttpOnly: true, Secure: thisRef.secure, SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/review", http.StatusSeeOther)
}

// page serves a page to a signed-in curator, the sign-in form otherwise.
func (thisRef *review) page(fill func(r *http.Request, v *view) int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := view{Curator: thisRef.curator(r), Problem: r.URL.Query().Get("problem"), Done: r.URL.Query().Get("done")}
		if v.Curator == "" {
			v.Title = "Sign in"
			render(w, http.StatusOK, v)
			return
		}
		render(w, fill(r, &v), v)
	}
}

// action runs a curator's change and goes back where it came from.
func (thisRef *review) action(do func(r *http.Request, curator string) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		curator := thisRef.curator(r)
		if curator == "" {
			http.Error(w, "sign in first", http.StatusUnauthorized)
			return
		}
		back := r.PostFormValue("back")
		if !strings.HasPrefix(back, "/review") || strings.ContainsAny(back, "?#\\") || strings.HasPrefix(back, "//") {
			back = "/review"
		}
		if err := do(r, curator); err != nil {
			http.Redirect(w, r, back+"?problem="+urlEscape(err.Error()), http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, back+"?done="+urlEscape("Done."), http.StatusSeeOther)
	})
}

func urlEscape(text string) string {
	var out strings.Builder
	for _, b := range []byte(text) {
		if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '.' || b == '-' || b == '_' {
			out.WriteByte(b)
		} else {
			out.WriteString("%" + strings.ToUpper(hex.EncodeToString([]byte{b})))
		}
	}
	return out.String()
}

type view struct {
	Title, Curator, Problem, Done string
	// Page is the page shown: "queue", "item", "registry", "log".
	Page            string
	Waiting, Recent []pack.UploadState
	Item            *Item
	DiffLines       []diffLine
	Apps            []appRow
	Publishers      []publisherRow
	KeyChanges      []keyChangeRow
	Log             []Event
}

type diffLine struct{ Kind, Text string }

type appRow struct {
	ID, Publisher string
	Versions      []string
}

type publisherRow struct{ ID, Since string }

type keyChangeRow struct{ Publisher, Key, Seen string }

func (thisRef *review) queue(_ *http.Request, v *view) int {
	v.Title, v.Page = "The queue", "queue"
	for _, each := range thisRef.store.Uploads() {
		if each.State == "waiting" {
			v.Waiting = append(v.Waiting, each)
		} else if len(v.Recent) < 30 {
			v.Recent = append(v.Recent, each)
		}
	}
	return http.StatusOK
}

func (thisRef *review) item(r *http.Request, v *view) int {
	item, ok := thisRef.store.Review(r.PathValue("id"))
	if !ok {
		v.Title, v.Problem = "No such upload", "No upload "+r.PathValue("id")+"."
		return http.StatusNotFound
	}
	v.Title, v.Item, v.Page = item.App+" "+item.Version, &item, "item"
	for _, line := range strings.Split(strings.TrimRight(item.Diff, "\n"), "\n") {
		if line == "" {
			continue
		}
		kind := "same"
		switch line[0] {
		case '+':
			kind = "added"
		case '-':
			kind = "removed"
		case '@':
			kind = "hunk"
		}
		v.DiffLines = append(v.DiffLines, diffLine{Kind: kind, Text: line})
	}
	return http.StatusOK
}

func (thisRef *review) registry(_ *http.Request, v *view) int {
	v.Title, v.Page = "Takedowns and badges", "registry"
	folder := thisRef.store.config.Folder
	entries, _ := filepath.Glob(filepath.Join(folder, "apps", "*", "*.json"))
	more, _ := filepath.Glob(filepath.Join(folder, "apps", "*", "*", "*.json"))
	for _, file := range append(entries, more...) {
		relative, _ := filepath.Rel(filepath.Join(folder, "apps"), file)
		id := strings.TrimSuffix(filepath.ToSlash(relative), ".json")
		if strings.Contains(path.Base(id), ".") || format.CheckAppID(id) != nil {
			continue
		}
		parsed, found, err := pack.Manifest(folder, id)
		if err != nil || !found {
			continue
		}
		row := appRow{ID: id, Publisher: parsed.App.Publisher.ID}
		for i := len(parsed.Releases) - 1; i >= 0; i-- {
			row.Versions = append(row.Versions, parsed.Releases[i].Version)
		}
		v.Apps = append(v.Apps, row)
	}
	for id, since := range thisRef.store.Publishers() {
		v.Publishers = append(v.Publishers, publisherRow{ID: id, Since: since})
	}
	for publisher, change := range thisRef.store.KeyChanges() {
		v.KeyChanges = append(v.KeyChanges, keyChangeRow{Publisher: publisher, Key: change.Key, Seen: change.Seen})
	}
	return http.StatusOK
}

func (thisRef *review) log(_ *http.Request, v *view) int {
	v.Title, v.Log, v.Page = "The log", thisRef.store.Log(), "log"
	return http.StatusOK
}

func render(w http.ResponseWriter, status int, v view) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := pageTemplate.Execute(w, v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// pageTemplate is the review page: server-made HTML (html/template escapes
// every value), forms without script, under the strict CSP.
var pageTemplate = template.Must(template.New("review").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · appkatalog-registry</title>
<style>
body{margin:0;font:14px/1.45 system-ui,sans-serif;background:#eff0f1;color:#232629}
header{display:flex;gap:16px;align-items:center;padding:8px 16px;background:#dee0e2;border-bottom:1px solid #c5c9cd}
header strong{margin-right:auto} header a{color:#2980b9;text-decoration:none}
main{max-width:1100px;margin:16px auto;padding:0 16px}
section{background:#fcfcfc;border:1px solid #d1d5d9;border-radius:6px;padding:12px 16px;margin-bottom:14px}
h1{font-size:18px;margin:0 0 10px} h2{font-size:15px;margin:0 0 8px}
table{border-collapse:collapse;width:100%} td,th{text-align:left;padding:4px 8px;border-bottom:1px solid #e5e8eb;vertical-align:top}
.ok{color:#27ae60}.bad{color:#c0392b;font-weight:600}.muted{color:#6e7175}
.problem{background:#fbe8e6;color:#c0392b;padding:8px 12px;border-radius:6px;margin-bottom:12px}
.done{background:#e3f6ea;color:#1e7d46;padding:8px 12px;border-radius:6px;margin-bottom:12px}
pre{background:#f4f5f6;padding:8px;overflow:auto;font-size:12px;margin:0}
.added{color:#1e7d46}.removed{color:#c0392b}.hunk{color:#6e7175}
form.inline{display:inline} input[type=text]{min-width:220px} button{cursor:pointer}
</style></head><body>
<header><strong>appkatalog-registry</strong>{{if .Curator}}<a href="/review">Queue</a><a href="/review/registry">Takedowns and badges</a><a href="/review/log">Log</a><span class="muted">{{.Curator}}</span>
<form class="inline" method="post" action="/review/sign-out"><button type="submit">Sign out</button></form>{{end}}</header>
<main>
{{if .Problem}}<div class="problem" role="alert">{{.Problem}}</div>{{end}}
{{if .Done}}<div class="done" role="status">{{.Done}}</div>{{end}}
{{if not .Curator}}
<section><h1>Sign in</h1><p>Curators sign in with their token.</p>
<form method="post" action="/review/sign-in"><input type="password" name="token" aria-label="Curator token" autocomplete="off" required> <button type="submit" id="sign-in">Sign in</button></form></section>
{{else if eq .Page "item"}}{{with .Item}}
<section><h1>{{.App}} {{.Version}}</h1>
<p>Publisher <strong>{{.Publisher}}</strong> · proof location <span class="muted">{{.Proof}}</span> · uploaded {{.Created}} · state <strong id="state">{{.State}}</strong>{{if .Reason}} ({{.Reason}}){{end}}</p>
{{if eq .State "waiting"}}<form class="inline" method="post" action="/review/uploads/{{.ID}}/approve"><input type="hidden" name="back" value="/review/uploads/{{.ID}}"><button type="submit" id="approve">Approve: let {{.Publisher}} in</button></form>
<form class="inline" method="post" action="/review/uploads/{{.ID}}/reject"><input type="hidden" name="back" value="/review/uploads/{{.ID}}"><input type="text" name="reason" aria-label="Why" placeholder="Why it is rejected" required> <button type="submit" id="reject">Reject</button></form>{{end}}
</section>
<section><h2>Checks</h2><table>{{range .Checks}}<tr><td class="{{if .OK}}ok{{else}}bad{{end}}">{{if .OK}}passed{{else}}failed{{end}}</td><td>{{.Name}}</td><td>{{.Text}}</td></tr>{{end}}</table></section>
{{end}}
<section><h2>Changes against the version before</h2>{{if .DiffLines}}<pre>{{range .DiffLines}}<span class="{{.Kind}}">{{.Text}}</span>
{{end}}</pre>{{else}}<p class="muted">The app's first version here.</p>{{end}}</section>
{{with .Item}}<section><h2>Files</h2>{{if .Files}}<pre>{{range .Files}}{{.}}
{{end}}</pre>{{else}}<p class="muted">None listed.</p>{{end}}</section>{{end}}
{{else if eq .Page "registry"}}
<section><h1>Takedowns and badges</h1><p class="muted">Each takes a reason, shown to users, and is logged with your name.</p>
<table><tr><th>App</th><th>Version</th><th></th></tr>{{range .Apps}}{{$app := .ID}}{{range .Versions}}<tr><td>{{$app}}</td><td>{{.}}</td><td>
<form class="inline" method="post" action="/review/takedown"><input type="hidden" name="back" value="/review/registry"><input type="hidden" name="app" value="{{$app}}"><input type="hidden" name="version" value="{{.}}">
<input type="text" name="reason" aria-label="Reason" placeholder="Reason (yank, revoke)">
<button type="submit" name="action" value="badge">Approve (badge)</button> <button type="submit" name="action" value="yank">Yank</button> <button type="submit" name="action" value="revoke">Revoke</button></form></td></tr>{{end}}{{end}}</table></section>
<section><h2>Publishers</h2><table>{{range .Publishers}}<tr><td>{{.ID}}</td><td class="muted">let in {{.Since}}</td><td>
<form class="inline" method="post" action="/review/takedown"><input type="hidden" name="back" value="/review/registry"><input type="hidden" name="publisher" value="{{.ID}}"><input type="hidden" name="action" value="remove-publisher">
<input type="text" name="reason" aria-label="Reason" placeholder="Reason" required> <button type="submit">Remove the publisher</button></form></td></tr>{{end}}</table>
<h2>New keys refused</h2>{{if not .KeyChanges}}<p class="muted">None.</p>{{end}}<p class="muted">A publisher who lost their key cannot sign a rotation: check their proof location says the new key (and that they say so elsewhere), then accept it. Users see the key change as usual.</p>
<table>{{range .KeyChanges}}<tr><td>{{.Publisher}}</td><td>{{.Key}}</td><td class="muted">refused {{.Seen}}</td><td>
<form class="inline" method="post" action="/review/takedown"><input type="hidden" name="back" value="/review/registry"><input type="hidden" name="publisher" value="{{.Publisher}}"><input type="hidden" name="action" value="accept-key">
<input type="text" name="reason" aria-label="How it was checked" placeholder="How it was checked" required> <button type="submit">Accept the new key</button></form></td></tr>{{end}}</table>
<h2>Revoke a publisher's key</h2><form method="post" action="/review/takedown"><input type="hidden" name="back" value="/review/registry"><input type="hidden" name="action" value="revoke-key">
<input type="text" name="publisher" aria-label="Publisher" placeholder="Publisher ID" required> <input type="text" name="key" aria-label="Key ID" placeholder="Key ID" required>
<input type="text" name="since" aria-label="Compromised since" placeholder="Compromised since (2026-11-18T00:00:00Z)" required> <input type="text" name="reason" aria-label="Reason" placeholder="Reason" required> <button type="submit">Revoke the key</button></form></section>
{{else if eq .Page "log"}}
<section><h1>The log</h1>{{if not .Log}}<p class="muted">Nothing yet.</p>{{end}}<table>{{range .Log}}<tr><td class="muted">{{.At}}</td><td>{{.Who}}</td><td>{{.Action}}</td><td>{{.Subject}}</td><td>{{.Reason}}</td></tr>{{end}}</table></section>
{{else}}
<section><h1>Waiting</h1>{{if .Waiting}}<table>{{range .Waiting}}<tr><td><a href="/review/uploads/{{.ID}}">{{.App}} {{.Version}}</a></td><td>{{.Publisher}} (new)</td><td class="muted">{{.Created}}</td></tr>{{end}}</table>{{else}}<p class="muted">Nothing waits.</p>{{end}}</section>
<section><h2>Recent</h2>{{if .Recent}}<table>{{range .Recent}}<tr><td><a href="/review/uploads/{{.ID}}">{{.App}} {{.Version}}</a></td><td>{{.State}}</td><td>{{.Reason}}</td><td class="muted">{{.Created}}</td></tr>{{end}}</table>{{else}}<p class="muted">No uploads yet.</p>{{end}}</section>
{{end}}
</main></body></html>`))
