package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/sign"
	"github.com/codemodify/appkatalog/internal/store"
)

// replaying is a transport keeping the last request it sent, to send it
// again as an attacker would.
type replaying struct {
	next http.RoundTripper
	lock sync.Mutex
	last *http.Request
	body []byte
}

func (thisRef *replaying) RoundTrip(request *http.Request) (*http.Response, error) {
	var body []byte
	if request.Body != nil {
		body, _ = io.ReadAll(request.Body)
		request.Body = io.NopCloser(bytes.NewReader(body))
	}
	thisRef.lock.Lock()
	thisRef.last, thisRef.body = request.Clone(context.Background()), body
	thisRef.lock.Unlock()
	return thisRef.next.RoundTrip(request)
}

func (thisRef *replaying) again(client *http.Client) int {
	thisRef.lock.Lock()
	request := thisRef.last.Clone(context.Background())
	request.Body = io.NopCloser(bytes.NewReader(thisRef.body))
	thisRef.lock.Unlock()
	answer, err := client.Do(request)
	if err != nil {
		return 0
	}
	answer.Body.Close()
	return answer.StatusCode
}

// TestStore is the store service (spec 9, M3) end to end, in process
// over TLS: the packager's publish (the signature is the login), a new
// publisher waiting for a curator, the review page's sign-in and Approve,
// the daemon installing from the store's registry, a known publisher's
// next version live at once, the badge, the publisher's yank, a
// curator's revoke and the removal of the publisher reaching the daemon;
// a replayed request, another key, a file not the one signed, the
// folder's private files refused.
func TestStore(t *testing.T) {
	w := newWorld(t)
	w.reg = filepath.Join(w.dir, "store", "registry")
	w.url = "https://example.com/registry/"
	must(t, pack.InitRegistry(w.reg, pack.RegistryInfo{ID: w.registryID, Name: format.Text{"en": "Test store"}, URL: w.url}))
	must(t, pack.Keyring(w.reg, w.root, []sign.Public{w.index.Public()}, []sign.Public{w.approval.Public()}, w.now.Add(-time.Hour), 365*24*time.Hour))

	// the publisher's files at their URLs, their proof file at their
	// proof location; the store beside them (one TLS name: example.com)
	var corrupt atomic.Bool
	var service *store.Store
	var handler http.Handler
	served := http.NewServeMux()
	served.HandleFunc("/.well-known/appkatalog.json", func(response http.ResponseWriter, _ *http.Request) { response.Write(w.proof) })
	served.HandleFunc("/pub/", func(response http.ResponseWriter, request *http.Request) {
		data, err := os.ReadFile(filepath.Join(w.dir, "src", filepath.FromSlash(strings.TrimPrefix(request.URL.Path, "/pub/"))))
		if err != nil {
			http.NotFound(response, request)
			return
		}
		if corrupt.Load() && strings.HasSuffix(request.URL.Path, ".tar.xz") {
			data[len(data)/2] ^= 0xff
		}
		response.Write(data)
	})
	served.HandleFunc("/", func(response http.ResponseWriter, request *http.Request) { handler.ServeHTTP(response, request) })
	server := httptest.NewTLSServer(served)
	t.Cleanup(server.Close)
	client := server.Client()
	transport := client.Transport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	client.Transport = transport

	state := filepath.Join(w.dir, "store", "state")
	curatorToken := "a-curator-token-for-tests"
	var err error
	service, err = store.New(background, store.Config{Folder: w.reg, State: state, IndexKey: w.index, ApprovalKey: w.approval,
		Curators: map[string]string{"ana": store.TokenDigest(curatorToken)}, HTTP: client})
	must(t, err)
	t.Cleanup(func() { service.Close(background) })
	handler, err = service.Handler(store.ServerConfig{Listen: "127.0.0.1:443", Hosts: []string{"example.com"}, TLS: true})
	must(t, err)

	// a release whose files are at the publisher's URLs
	urls := func(version string) {
		src := filepath.Join(w.dir, "src", "hello")
		data, _ := os.ReadFile(filepath.Join(src, pack.SourceFile))
		var source map[string]any
		must(t, json.Unmarshal(data, &source))
		source["urls"] = []string{"https://example.com/pub/hello/out/{version}/{file}"}
		source["media_urls"] = []string{"https://example.com/pub/hello/out/{version}/{file}"}
		data, _ = json.MarshalIndent(source, "", "\t")
		must(t, os.WriteFile(filepath.Join(src, pack.SourceFile), data, 0o644))
	}
	w.release(app{name: "hello", version: "0.1", seq: 1}) // makes the source
	urls("1.0")
	out1 := w.release(app{name: "hello", version: "1.0", seq: 2, menu: true, shots: true})
	replay := &replaying{next: client.Transport}
	publisher := pack.Store{Base: "https://example.com", Key: w.publisher, HTTP: &http.Client{Transport: replay}}

	// a new publisher's first publish waits for a curator
	first, err := publisher.Publish(background, out1)
	must(t, err)
	if first.State != "waiting" || len(first.Checks) < 5 {
		t.Fatalf("the first publish: %+v", first)
	}
	for _, check := range first.Checks {
		if !check.OK {
			t.Fatalf("a check failed: %+v", check)
		}
	}
	if code := replay.again(&http.Client{Transport: client.Transport}); code != http.StatusUnauthorized {
		t.Fatalf("a replayed upload: %d", code)
	}
	thief, _ := sign.Generate()
	if _, err := (pack.Store{Base: "https://example.com", Key: thief, HTTP: client}).Status(background, first.ID); err == nil {
		t.Fatal("another key read the upload's state")
	}
	status, err := publisher.Status(background, first.ID)
	if err != nil || status.State != "waiting" {
		t.Fatalf("the state: %+v %v", status, err)
	}

	// the curator signs in and approves
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, Transport: client.Transport}
	post := func(path string, form url.Values) string {
		request, _ := http.NewRequest("POST", "https://example.com"+path, strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Origin", "https://example.com")
		answer, err := browser.Do(request)
		must(t, err)
		page, _ := io.ReadAll(answer.Body)
		answer.Body.Close()
		return string(page)
	}
	if page := post("/review/sign-in", url.Values{"token": {"wrong"}}); !strings.Contains(page, "no curator") {
		t.Fatalf("a wrong token signed in:\n%s", page)
	}
	if page := post("/review/sign-in", url.Values{"token": {curatorToken}}); !strings.Contains(page, "Waiting") || !strings.Contains(page, "example.com/hello 1.0") {
		t.Fatalf("the queue:\n%s", page)
	}
	answer, err := browser.Get("https://example.com/review/uploads/" + first.ID)
	must(t, err)
	item, _ := io.ReadAll(answer.Body)
	answer.Body.Close()
	if !strings.Contains(string(item), "Approve: let example.com in") || !strings.Contains(string(item), "archive linux/amd64") {
		t.Fatalf("the item:\n%s", item)
	}
	request, _ := http.NewRequest("POST", "https://example.com/review/uploads/"+first.ID+"/approve", strings.NewReader("back=/review"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Origin", "https://evil.example")
	if answer, _ := browser.Do(request); answer == nil || answer.StatusCode != http.StatusForbidden {
		t.Fatalf("an approve from another origin: %v", answer)
	}
	post("/review/uploads/"+first.ID+"/approve", url.Values{"back": {"/review/uploads/" + first.ID}})
	if status, _ := publisher.Status(background, first.ID); status.State != "live" {
		t.Fatalf("approved: %+v", status)
	}

	// the daemon installs from the store
	d := newDaemon(t, client)
	d.join(w, false)
	id := "example.com/hello"
	done(t, d.install(akapi.InstallRequest{ID: id}))

	// a known publisher's next version is live at once
	w.now = w.now.Add(time.Minute)
	urls("2.0")
	second, err := publisher.Publish(background, w.release(app{name: "hello", version: "2.0", seq: 3, menu: true, shots: true}))
	if err != nil || second.State != "live" {
		t.Fatalf("a known publisher's next version: %+v %v", second, err)
	}
	if item, ok := service.Review(second.ID); !ok || !strings.Contains(item.Diff, `"version": "2.0"`) {
		t.Fatalf("the diff against 1.0: %+v", item)
	}
	_, err = d.s.Refresh(background, w.registryID)
	must(t, err)
	rows, _ := d.s.Catalogue(background, akapi.Filter{})
	if rows[0].Latest != "2.0" || !rows[0].Update || rows[0].Approved {
		t.Fatalf("the row after 2.0: %+v", rows[0])
	}

	// the curator's badge, the publisher's yank, the curator's revoke
	post("/review/takedown", url.Values{"action": {"badge"}, "app": {id}, "version": {"2.0"}, "back": {"/review/registry"}})
	d.s.Refresh(background, w.registryID)
	if rows, _ := d.s.Catalogue(background, akapi.Filter{}); !rows[0].Approved {
		t.Fatalf("the badge: %+v", rows[0])
	}
	must(t, publisher.Yank(background, pack.StoreYankRequest{App: id, Version: "2.0", Reason: format.Text{"en": "Crashes"}}))
	d.s.Refresh(background, w.registryID)
	if rows, _ := d.s.Catalogue(background, akapi.Filter{}); rows[0].Latest != "1.0" || rows[0].Update {
		t.Fatalf("2.0 yanked: %+v", rows[0])
	}
	post("/review/takedown", url.Values{"action": {"revoke"}, "app": {id}, "version": {"1.0"}, "reason": {"Uploads files"}, "back": {"/review/registry"}})
	d.s.Refresh(background, w.registryID)
	if rows, _ := d.s.Catalogue(background, akapi.Filter{}); !strings.Contains(strings.Join(rows[0].Marks, " "), "revoked") {
		t.Fatalf("1.0 revoked: %+v", rows[0])
	}

	// the proof location taken over: a key no signed rotation reaches
	thief2, _ := sign.Generate()
	kept, keptKey := w.proof, w.publisher
	w.proof, w.publisher = proofWith(t, w, []sign.Public{thief2.Public()}, nil), thief2
	w.now = w.now.Add(time.Minute)
	urls("2.5")
	_, err = (pack.Store{Base: "https://example.com", Key: thief2, HTTP: client}).Publish(background, w.release(app{name: "hello", version: "2.5", seq: 4}))
	var refused *pack.StoreError
	if !errors.As(err, &refused) || refused.Status != http.StatusForbidden || !strings.Contains(refused.Why, "key changed") {
		t.Fatalf("a taken-over proof location: %v", err)
	}
	w.proof, w.publisher = kept, keptKey

	// a file not the one signed is rejected by the checks
	corrupt.Store(true)
	w.now = w.now.Add(time.Minute)
	urls("3.0")
	third, err := publisher.Publish(background, w.release(app{name: "hello", version: "3.0", seq: 5}))
	if err != nil || third.State != "rejected" || !strings.Contains(third.Reason, "file hello-3.0") || !strings.Contains(third.Reason, "checksum") {
		t.Fatalf("a corrupt file: %+v %v", third, err)
	}
	corrupt.Store(false)

	// the publisher lost their key: the new one, refused, is listed for the
	// curators, who accept it after checking the proof location; the next
	// upload goes live; the daemon sees the key change as usual
	lost, lostKey := w.proof, w.publisher
	w.proof, w.publisher = proofWith(t, w, []sign.Public{thief2.Public()}, nil), thief2
	answer, err = browser.Get("https://example.com/review/registry")
	must(t, err)
	page, _ := io.ReadAll(answer.Body)
	answer.Body.Close()
	if !strings.Contains(string(page), "New keys refused") || !strings.Contains(string(page), thief2.ID) {
		t.Fatalf("the refused key not listed:\n%s", page)
	}
	if page := post("/review/takedown", url.Values{"action": {"accept-key"}, "publisher": {"example.com"}, "reason": {""}, "back": {"/review/registry"}}); !strings.Contains(page, "say how") {
		t.Fatalf("a key accepted without saying how it was checked:\n%s", page)
	}
	post("/review/takedown", url.Values{"action": {"accept-key"}, "publisher": {"example.com"}, "reason": {"Lost laptop; confirmed by phone"}, "back": {"/review/registry"}})
	w.now = w.now.Add(time.Minute)
	urls("3.1")
	renewed, err := (pack.Store{Base: "https://example.com", Key: thief2, HTTP: client}).Publish(background, w.release(app{name: "hello", version: "3.1", seq: 6}))
	if err != nil || renewed.State != "live" {
		t.Fatalf("the accepted key's upload: %+v %v", renewed, err)
	}
	if len(service.KeyChanges()) != 0 {
		t.Fatal("the key change still listed")
	}
	d.s.Refresh(background, w.registryID)
	jobs, err := d.s.Update(background, akapi.UpdateRequest{IDs: []string{"example.com/hello"}})
	must(t, err)
	refusedWith(t, d.wait(jobs[0], nil), "changed without a signed rotation")
	if rows, _ := d.s.Catalogue(background, akapi.Filter{}); !strings.Contains(strings.Join(rows[0].Marks, " "), "key-changed") {
		t.Fatalf("the key change not seen by the daemon: %+v", rows[0])
	}
	w.proof, w.publisher = lost, lostKey

	// the publisher removed: no longer listed
	post("/review/takedown", url.Values{"action": {"remove-publisher"}, "publisher": {"example.com"}, "reason": {"Spam"}, "back": {"/review/registry"}})
	d.s.Refresh(background, w.registryID)
	if rows, _ := d.s.Catalogue(background, akapi.Filter{}); len(rows) != 1 || !strings.Contains(strings.Join(rows[0].Marks, " "), "source-unavailable") {
		t.Fatalf("removed: %+v", rows)
	}
	log := service.Log()
	if len(log) == 0 || log[0].Who != "ana" || log[0].Action != "removed the publisher" || log[0].Reason != "Spam" {
		t.Fatalf("the log: %+v", log)
	}

	// the folder's own files are not served
	for path, want := range map[string]int{"registry/index.json": 200, "registry/registry.json": 404, "registry/apps/example.com/hello.json": 404, "registry/../state/state.json": 404} {
		answer, err := client.Get("https://example.com/" + path)
		must(t, err)
		answer.Body.Close()
		if answer.StatusCode != want {
			t.Fatalf("GET /%s: %d, want %d", path, answer.StatusCode, want)
		}
	}
}
