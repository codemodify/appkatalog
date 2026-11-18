package e2e

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/sign"
)

// TestHTTPSRegistry is a company's static registry on a web server: the
// index, listing and manifests read with networking-http-client's Get
// within their limits, the archive downloaded with its Download (the
// signed size as MaxBytes, the SHA-256 hashed as the bytes arrive,
// goframework R310), resumed after a cut, and a server giving other bytes
// refused.
func TestHTTPSRegistry(t *testing.T) {
	w := newWorld(t)
	w.reg = filepath.Join(w.dir, "web", "registry")
	w.url = "https://example.com/registry/"
	must(t, pack.InitRegistry(w.reg, pack.RegistryInfo{ID: w.registryID, Name: format.Text{"en": "Test"}, URL: w.url}))
	must(t, pack.Keyring(w.reg, w.root, []sign.Public{w.index.Public()}, []sign.Public{w.approval.Public()}, w.now.Add(-time.Hour), 365*24*time.Hour))
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))

	var cut, corrupt atomic.Bool
	var archives atomic.Int32
	files := http.FileServer(http.Dir(filepath.Join(w.dir, "web")))
	server := httptest.NewTLSServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Host != "example.com" {
			http.NotFound(response, request)
			return
		}
		if strings.HasSuffix(request.URL.Path, ".tar.xz") {
			archives.Add(1)
			data, err := os.ReadFile(filepath.Join(w.dir, "web", filepath.FromSlash(strings.TrimPrefix(request.URL.Path, "/"))))
			if err != nil {
				http.NotFound(response, request)
				return
			}
			if corrupt.Load() {
				data = append([]byte(nil), data...)
				data[len(data)/2] ^= 0xff
			}
			if cut.Load() && request.Header.Get("Range") == "" {
				// half the body, then the connection dropped: Download resumes
				// with a Range request
				response.Header().Set("Content-Length", strconv.Itoa(len(data)))
				response.Header().Set("ETag", `"fixed"`)
				response.Header().Set("Accept-Ranges", "bytes")
				response.WriteHeader(http.StatusOK)
				response.Write(data[:len(data)/2])
				if hijacker, ok := response.(http.Hijacker); ok {
					response.(http.Flusher).Flush()
					connection, _, _ := hijacker.Hijack()
					connection.Close()
				}
				return
			}
			response.Header().Set("ETag", `"fixed"`)
			http.ServeContent(response, request, "archive", time.Unix(1700000000, 0), strings.NewReader(string(data)))
			return
		}
		files.ServeHTTP(response, request)
	}))
	t.Cleanup(server.Close)
	client := server.Client()
	transport := client.Transport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	client.Transport = transport

	d := newDaemon(t, client)
	d.join(w, true)
	id := "example.com/hello"
	cut.Store(true)
	done(t, d.install(akapi.InstallRequest{ID: id}))
	if archives.Load() < 2 {
		t.Fatalf("the cut download was not resumed: %d requests", archives.Load())
	}
	if got := d.runs(id, "hello", d.home); got != "hello 1.0" {
		t.Fatalf("the command runs %q", got)
	}

	cut.Store(false)
	corrupt.Store(true)
	w.now = w.now.Add(time.Minute)
	w.publish(w.release(app{name: "hello", version: "2.0", seq: 2}))
	_, err := d.s.Refresh(background, w.registryID)
	must(t, err)
	refusedWith(t, d.install(akapi.InstallRequest{ID: id, Version: "2.0"}), "signed")
	d.nothingLeft(id, "2.0")
}
