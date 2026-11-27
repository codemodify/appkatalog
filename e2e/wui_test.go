package e2e

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// freePort is a port on 127.0.0.1 nothing listens on now.
func freePort(t testing.TB) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

// TestWUI drives the built appkatalog-wui against a real appkatalogd in a
// temp home (the page itself runs in the VM's Chromium): sign-in by the
// one-time link, the page with its CSP, other hosts and origins refused,
// the page's WebSocket passed on to the daemon's pages socket, the
// pictures as the daemon's PNGs, Open from the page's own origin only.
func TestWUI(t *testing.T) {
	u := newUser(t)
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1, menu: true, shots: true}))
	u.start()
	u.ok(0, "", "appkatalog", "registry", "add", w.url, "--key", w.rootKey())
	u.ok(0, "", "appkatalog", "trust", "accept", w.publisherID, w.publisherKey())

	port := freePort(t)
	address := fmt.Sprintf("127.0.0.1:%d", port)
	env := append(u.env(), "APPKATALOG_WUI_LISTEN="+address)
	server := exec.Command(filepath.Join(u.bins, "appkatalog-wui"))
	server.Env = env
	log, err := os.Create(filepath.Join(u.home, "appkatalog-wui.log"))
	must(t, err)
	server.Stdout, server.Stderr = log, log
	must(t, server.Start())
	t.Cleanup(func() {
		server.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func() { server.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			server.Process.Kill()
		}
	})
	base := "http://" + address + "/"
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if connection, err := net.Dial("tcp", address); err == nil {
			connection.Close()
			break
		}
		if time.Now().After(deadline) {
			data, _ := os.ReadFile(log.Name())
			t.Fatalf("appkatalog-wui did not start:\n%s", data)
		}
	}

	plain := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if answer, err := plain.Get(base); err != nil || answer.StatusCode == http.StatusOK {
		t.Fatalf("the page without signing in: %v %v", answer, err)
	}

	// the link, as appkatalog-wui link prints it
	linkCommand := exec.Command(filepath.Join(u.bins, "appkatalog-wui"), "link")
	linkCommand.Env = env
	printed, err := linkCommand.Output()
	must(t, err)
	link := strings.TrimSpace(string(printed))
	if !strings.HasPrefix(link, base) {
		t.Fatalf("the link %q", link)
	}
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	answer, err := browser.Get(link)
	if err != nil || answer.StatusCode != http.StatusOK {
		t.Fatalf("signing in by the link: %v %v", answer, err)
	}
	answer.Body.Close()
	if answer, err = browser.Get(base); err != nil || answer.StatusCode != http.StatusOK {
		t.Fatalf("the page once signed in: %v %v", answer, err)
	}
	page, _ := io.ReadAll(answer.Body)
	answer.Body.Close()
	if !bytes.Contains(page, []byte(`<script type="module" src="/app.js">`)) || !strings.Contains(answer.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("the page: %s\n%v", page[:min(len(page), 200)], answer.Header)
	}
	if again, err := plain.Get(link); err != nil || again.StatusCode == http.StatusOK {
		t.Fatalf("the link used twice: %v %v", again, err)
	}

	// another host (DNS rebinding) and another origin are refused
	request, _ := http.NewRequest("GET", base, nil)
	request.Host = "evil.example:" + fmt.Sprint(port)
	if answer, err := browser.Do(request); err != nil || answer.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("another host: %v %v", answer, err)
	}
	cookies := jar.Cookies(&url.URL{Scheme: "http", Host: address})
	if len(cookies) == 0 {
		t.Fatal("no session cookie")
	}
	upgrade := func(origin string) string {
		connection, err := net.Dial("tcp", address)
		must(t, err)
		defer connection.Close()
		fmt.Fprintf(connection, "GET /clients HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Protocol: v1.app-plugin.goframework.io\r\nOrigin: %s\r\nCookie: %s=%s\r\n\r\n",
			address, origin, cookies[0].Name, cookies[0].Value)
		connection.SetReadDeadline(time.Now().Add(10 * time.Second))
		status, err := bufio.NewReader(connection).ReadString('\n')
		if err != nil {
			t.Fatalf("the WebSocket's answer: %v", err)
		}
		return status
	}
	if status := upgrade("http://evil.example"); !strings.Contains(status, " 403 ") {
		t.Fatalf("a WebSocket from another origin: %q", status)
	}
	if status := upgrade(strings.TrimSuffix(base, "/")); !strings.Contains(status, " 101 ") {
		data, _ := os.ReadFile(log.Name())
		t.Fatalf("the page's WebSocket, passed on to the daemon: %q\n%s", status, data)
	}

	// the pictures: the daemon's PNG of the icon, nothing for a path
	rows := u.ok(0, "", "appkatalog", "list", "--json")
	icon := between(rows, `"icon": "`, `"`)
	if icon == "" {
		t.Fatalf("no icon in %s", rows)
	}
	var picture []byte
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if answer, err := browser.Get(base + "media/" + icon + ".png"); err == nil && answer.StatusCode == http.StatusOK {
			picture, _ = io.ReadAll(answer.Body)
			answer.Body.Close()
			break
		}
	}
	if !bytes.HasPrefix(picture, []byte("\x89PNG")) {
		t.Fatal("the icon is not the daemon's PNG")
	}
	if answer, err := browser.Get(base + "media/..%2f..%2fetc%2fpasswd.png"); err != nil || answer.StatusCode == http.StatusOK {
		t.Fatalf("a picture by a path: %v %v", answer, err)
	}

	// Open: from the page's own origin only, an installed app only
	post := func(origin, body string) int {
		request, _ := http.NewRequest("POST", base+"open", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", origin)
		answer, err := browser.Do(request)
		must(t, err)
		answer.Body.Close()
		return answer.StatusCode
	}
	if code := post("http://evil.example", `{"id":"example.com/hello"}`); code != http.StatusForbidden {
		t.Fatalf("Open from another origin: %d", code)
	}
	if code := post(strings.TrimSuffix(base, "/"), `{"id":"example.com/hello"}`); code == http.StatusOK {
		t.Fatalf("Open of an app not installed: %d", code)
	}
	u.ok(0, "", "appkatalog", "install", "example.com/hello")
	if code := post(strings.TrimSuffix(base, "/"), `{"id":"example.com/hello"}`); code != http.StatusOK {
		data, _ := os.ReadFile(log.Name())
		t.Fatalf("Open of an installed app: %d\n%s", code, data)
	}
	if code := post(strings.TrimSuffix(base, "/"), `{"id":"example.com/hello","ui":"tui"}`); code == http.StatusOK {
		t.Fatalf("Run of a UI the app has not: %d", code)
	}
}

// between is the text after start up to end in text, "" when not there.
func between(text, start, end string) string {
	_, after, ok := strings.Cut(text, start)
	if !ok {
		return ""
	}
	value, _, _ := strings.Cut(after, end)
	return value
}
