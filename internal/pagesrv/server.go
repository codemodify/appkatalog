// Package pagesrv is the page's own loopback server, the one code path of
// appkatalog-wui and appkatalog-gui (spec 6.1, the owner's answer 11): it
// serves the page (internal/page), passes the page's WebSocket on to the
// daemon's pages socket (appkatalogd-web.sock, a Unix socket: the daemon
// opens no TCP port), serves the pictures as the PNGs the daemon made
// (/media/<sha256>.png) and starts an installed app's main command for
// Open (POST /open: the UI's process starts it, never the daemon).
//
// It answers only to its own names (httpserver.Hosts: a site whose name
// was pointed at this machine is refused, 421), takes the WebSocket and
// the POSTs only from its own page's origin (httpserver.Origins, 403),
// sends its strict CSP (httpserver.PagePolicy: no inline script, pictures
// from itself), and with sign-in on (httpserver.Launch) lets in only the
// person given its one-time link, which the browser exchanges for an
// HttpOnly SameSite=Strict cookie. The page holds no token. The WebSocket
// goes on to the daemon without the browser's Origin and cookie: the
// checks were made here, and the daemon takes the clients of its pages
// socket as local ones (LocalHandler).
package pagesrv

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/brand"
	"github.com/codemodify/appkatalog/internal/open"
	"goframework.io/graphics-fonts/webfonts"
	httpserver "goframework.io/networking-http-server"
)

// Config is what the server needs.
type Config struct {
	// Page is the page's files (internal/page's Files).
	Page fs.FS
	// Listen is where it is reached, "127.0.0.1:50140": its names on the
	// loopback interface are localhost, 127.0.0.1 and [::1] at that port.
	Listen string
	// Hosts are more names it answers to.
	Hosts []string
	// SignIn turns the one-time link's sign-in on; Key signs the links (32
	// bytes or more; empty: a key of its own); Cookie is the session
	// cookie's name.
	SignIn bool
	Key    []byte
	Cookie string
	// Socket is the daemon's pages socket, a path, which the page's
	// WebSocket (/clients) is passed on to; "" for a page that reaches the
	// daemon through desktop-web's relay instead (the GUI, goframework
	// R309): GET /link tells the page which.
	Socket string
	// Katalog is the daemon's API, for the pictures and Open; nil while
	// the daemon is not reached.
	Katalog func() akapi.Katalog
	// Open starts an installed app's UI of kind, or its main command
	// (internal/open's UI).
	Open func(kind, command string) error
	// Unreachable is told when a page's WebSocket cannot reach the daemon.
	Unreachable func()
	// Log hears what goes wrong.
	Log func(format string, v ...any)
	// Extra, when given, is more of the page: the GUI's own calls.
	Extra func(mux *httpserver.Mux, origins httpserver.Middleware)
}

// Server is the page's server.
type Server struct {
	handler http.Handler
	launch  *httpserver.Launch
}

// ServeHTTP serves a request.
func (thisRef *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	thisRef.handler.ServeHTTP(w, r)
}

// Link is the page's address base with a new launch token, good once
// for ten minutes; base itself with sign-in off.
func (thisRef *Server) Link(base string) (string, error) { return thisRef.launch.Link(base) }

// New returns the server.
func New(config Config) (server *Server, err error) {
	if _, err := fs.Stat(config.Page, "index.html"); err != nil {
		return nil, err
	}
	if config.Log == nil {
		config.Log = func(string, ...any) {}
	}
	page, err := httpserver.Page(config.Page, httpserver.PageSettings{})
	if err != nil {
		return nil, err
	}
	defer func() { // Hosts and OriginsOf panic on a name that is not a Host value
		if problem := recover(); problem != nil {
			server, err = nil, fmt.Errorf("the server's names (listen %q, hosts %q): %v", config.Listen, config.Hosts, problem)
		}
	}()
	names := append(httpserver.LoopbackNames(config.Listen), config.Hosts...)
	if len(names) == 0 {
		return nil, fmt.Errorf("the server's address %q is not on the loopback interface: give the names it is reached by", config.Listen)
	}
	if config.Cookie == "" {
		_, port, _ := net.SplitHostPort(config.Listen)
		config.Cookie = "appkatalog-" + port
	}
	launch, err := httpserver.NewLaunch(httpserver.LaunchSettings{Off: !config.SignIn, Cookie: config.Cookie, Key: config.Key})
	if err != nil {
		return nil, err
	}
	origins := httpserver.Origins(httpserver.OriginsOf(config.Listen, config.Hosts...)...)
	mux := httpserver.NewMux(httpserver.Hosts(names...), httpserver.SecurityHeaders(""), httpserver.Recover(nil), launch.Require)
	mux.Handle("GET /", page)
	faces := webfonts.Default()
	mux.Handle("GET /fonts/", http.StripPrefix("/fonts/", webfonts.Handler(faces)))
	mux.Handle("GET /fonts/fonts.css", webfonts.Stylesheet("/fonts/", faces))
	for _, path := range []string{"GET /favicon.ico", "GET /favicon.svg"} {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(Favicon))
		})
	}
	mux.HandleFunc("GET /brand-logo.png", func(w http.ResponseWriter, r *http.Request) {
		logo := brand.Logo()
		if logo == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(logo)
	})
	if config.Socket != "" {
		mux.Handle("GET /clients", origins(proxy(config.Socket, config.Log, config.Unreachable)))
	}
	mux.HandleFunc("GET /link", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintf(w, "{\"relay\":%t}\n", config.Socket == "")
	})
	mux.HandleFunc("GET /media/{name}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := strings.CutSuffix(r.PathValue("name"), ".png")
		katalog := daemon(config)
		if !ok || katalog == nil {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		data, err := katalog.Media(ctx, id)
		if err != nil {
			http.Error(w, "no such picture", http.StatusNotFound)
			return
		}
		// named by its source's SHA-256: never another picture
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		w.Write(data)
	})
	mux.Handle("POST /open", origins(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var asked struct {
			ID string `json:"id"`
			// UI is the kind Run asked for ("gui", "tui", "wui"), "" its first
			UI string `json:"ui,omitempty"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&asked); err != nil {
			http.Error(w, "an app's ID", http.StatusBadRequest)
			return
		}
		katalog := daemon(config)
		if katalog == nil || config.Open == nil {
			http.Error(w, "appkatalogd cannot be reached", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		details, err := katalog.App(ctx, asked.ID)
		var kind, command string
		if err == nil {
			kind, command, err = open.Choose(details.Row, asked.UI)
		}
		if err == nil {
			err = config.Open(kind, command)
		}
		answer(w, err)
	})))
	mux.HandleFunc("GET /sign-in", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintf(w, "{\"on\":%t}\n", !launch.Off())
	})
	if config.Extra != nil {
		config.Extra(mux, origins)
	}
	return &Server{handler: mux, launch: launch}, nil
}

func daemon(config Config) akapi.Katalog {
	if config.Katalog == nil {
		return nil
	}
	return config.Katalog()
}

// answer writes {"error": ...} (500) or {} (200).
func answer(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	w.Write([]byte("{}\n"))
}

// proxy passes the page's WebSocket on to the daemon's pages socket:
// without the browser's Origin (checked here), cookies and Authorization.
func proxy(socket string, log func(string, ...any), unreachable func()) http.Handler {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
		DisableCompression: true,
	}
	target := &url.URL{Scheme: "http", Host: "appkatalogd", Path: "/clients"}
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(request *httputil.ProxyRequest) {
			request.Out.URL.Scheme, request.Out.URL.Host, request.Out.URL.Path = target.Scheme, target.Host, target.Path
			request.Out.URL.RawPath = ""
			request.Out.Host = target.Host
			for _, header := range []string{"Origin", "Cookie", "Authorization", "Forwarded", "X-Forwarded-For"} {
				request.Out.Header.Del(header)
			}
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			log("passing a page's connection on to appkatalogd: %v", err)
			http.Error(w, "appkatalogd cannot be reached", http.StatusBadGateway)
			if unreachable != nil {
				unreachable()
			}
		},
	}
}

// PageAddress is the page's address for a link, from where the server
// listens: an address of every interface is reached at 127.0.0.1.
func PageAddress(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen + "/"
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/"
}

// Favicon is appkatalog's mark: a box with a down arrow.
const Favicon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect x="3" y="9" width="26" height="20" rx="4" fill="#2f6fd0"/><path d="M3 13h26" stroke="#1f4f9a" stroke-width="2"/><path d="M16 3v14m-5-5 5 5 5-5" fill="none" stroke="#fff" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/></svg>`
