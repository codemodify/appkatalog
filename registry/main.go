// Command appkatalog-registry is the store operator's service (spec 9,
// appkatalog.net): publishers upload signed releases (the signature is the
// login: no accounts, no developer tokens), a new publisher's first
// publish waits for a curator's OK in the review page (/review), curators
// approve, reject, badge and take down; the service writes and serves the
// same static registry a company makes with appkatalog-packager
// (/registry/), its index signed by the online index key and re-signed
// before half its expiry. Files stay at the publishers' URLs (hosting
// later, spec 9.6).
//
//	appkatalog-registry --config store.json          # serve
//	appkatalog-registry curator-token --name NAME     # a new curator token, and the line for curators
//	appkatalog-registry site OUT --key ROOT            # appkatalog.net's static pages from the directory (internal/site)
//
// The registry folder is made first with appkatalog-packager registry init
// (its URL the service's /registry/) and registry keyring (the root key
// kept offline). store.json (Config) names the folder, the state folder,
// the index and approval key files, the curators' token digests, and TLS:
// certificate files, or ACME (networking-acme: Let's Encrypt by default),
// or none on the loopback interface alone (a tunnel, tests).
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/sign"
	"github.com/codemodify/appkatalog/internal/site"
	"github.com/codemodify/appkatalog/internal/store"
	app "goframework.io/app-as-service"
	"goframework.io/cliflags"
	config "goframework.io/config-json"
	source "goframework.io/config-source-file"
	logconfig "goframework.io/logging-config"
	acme "goframework.io/networking-acme"
	httpserver "goframework.io/networking-http-server"
	disk "goframework.io/vfs-source-disk"
)

// Version is appkatalog-registry's version.
var Version = "0.1.0"

// Config is store.json.
type Config struct {
	// Listen is where the service listens: "127.0.0.1:50150" by default.
	Listen string `json:"listen,omitempty"`
	// Hosts are the names it is reached by ("appkatalog.net").
	Hosts []string `json:"hosts,omitempty"`
	// ReviewListen, when given, is a second address on the loopback
	// interface, without TLS, for curators reaching the review page
	// through a tunnel (ssh -L): "127.0.0.1:50151".
	ReviewListen string `json:"review_listen,omitempty"`
	// Folder is the registry folder; State the service's own folder.
	Folder string `json:"folder"`
	State  string `json:"state"`
	// IndexKey and ApprovalKey are secret key files (0600).
	IndexKey    string `json:"index_key"`
	ApprovalKey string `json:"approval_key,omitempty"`
	// Curators are the curators' tokens' SHA-256 (hex) by name
	// (appkatalog-registry curator-token --name NAME).
	Curators map[string]string `json:"curators"`
	// Limits are the API's rate limits: each address's and each
	// publisher's requests a second, and at once (5, 30 and 0.2, 20 by
	// default).
	Limits struct {
		AddressRate    float64 `json:"address_rate,omitempty"`
		AddressBurst   int     `json:"address_burst,omitempty"`
		PublisherRate  float64 `json:"publisher_rate,omitempty"`
		PublisherBurst int     `json:"publisher_burst,omitempty"`
	} `json:"limits,omitempty"`
	// Proofs are proof files the operator gives for publishers whose
	// proof location the service cannot read (air-gapped), by publisher.
	Proofs map[string]string `json:"proofs,omitempty"`
	// TLS: Cert and Key files; or ACME's names (Let's Encrypt, or
	// Directory), its store folder and its HTTP-01 listener ("":80").
	TLS struct {
		Cert string `json:"cert,omitempty"`
		Key  string `json:"key,omitempty"`
		ACME struct {
			Names     []string `json:"names,omitempty"`
			Directory string   `json:"directory,omitempty"`
			Store     string   `json:"store,omitempty"`
			HTTP      string   `json:"http,omitempty"`
			Contact   []string `json:"contact,omitempty"`
		} `json:"acme,omitempty"`
	} `json:"tls,omitempty"`
}

// The commands' flags (cliflags: named flags only).
type (
	serveFlags struct {
		Config string `flagName:"config" flagDescription:"store.json (default: appkatalog-registry.json in the user's config folder)"`
	}
	tokenFlags struct {
		Name string `flagName:"name" flagRequired:"true" flagDescription:"The curator's name"`
	}
	siteFlags struct {
		Out       string `argName:"out" flagRequired:"true" flagDescription:"The folder to write: new, empty, or a site made before (replaced)"`
		Directory string `flagName:"directory" flagDefault:"https://appkatalog.net/registry/" flagDescription:"The directory registry"`
		Key       string `flagName:"key" flagDescription:"The directory's root key, <id>:ed25519:<key> (without: taken at first use, with a warning)"`
		Downloads string `flagName:"downloads" flagDefault:"https://appkatalog.net/" flagDescription:"Where App Katalog's installers and scripts are"`
		SelfApp   string `flagName:"self-app" flagDefault:"appkatalog.net/appkatalog" flagDescription:"App Katalog's own app: its page points to the installers"`
		From      string `flagName:"from" flagDescription:"URL prefixes read from local folders, PREFIX=DIR[,PREFIX=DIR]: the web roots before an upload (the pages still show the URLs)"`
	}
)

func main() {
	app.AnswerVersion("appkatalog-registry", Version)
	err := cliflags.Execute(func() (*cliflags.Command, error) {
		root := &cliflags.Command{Name: "appkatalog-registry", Description: "The store operator's service: uploads, the curators' review page, the signed registry",
			Version: Version, Flags: serveFlags{}, Examples: []string{"appkatalog-registry --config store.json"},
			Handler: func(i *cliflags.Invocation) error { return serve(i.Flags.(serveFlags).Config) }}
		err := root.AddCommand(&cliflags.Command{Name: "curator-token", Description: "A new curator token, and the line for store.json's curators",
			Flags: tokenFlags{}, Examples: []string{"appkatalog-registry curator-token --name alice"},
			Handler: func(i *cliflags.Invocation) error {
				name := i.Flags.(tokenFlags).Name
				token := make([]byte, 32)
				rand.Read(token)
				text := hex.EncodeToString(token)
				fmt.Printf("token (give it to %s, once): %s\nfor store.json's curators: %q: %q\n", name, text, name, store.TokenDigest(text))
				return nil
			}})
		if err != nil {
			return root, err
		}
		err = root.AddCommand(&cliflags.Command{Name: "site", Description: "Make appkatalog.net's static pages from the directory registry and the registries it lists (each checked as App Katalog does)",
			Flags: siteFlags{}, Examples: []string{
				"appkatalog-registry site out/site --key 5f30ab544685222d:ed25519:...",
				"appkatalog-registry site out/site --from https://appkatalog.net/=site/appkatalog.net,https://codemodify.net/=site/codemodify.net",
			},
			Handler: func(i *cliflags.Invocation) error { return makeSite(i.Flags.(siteFlags)) }})
		return root, err
	})
	if err == nil {
		return
	}
	var bad *cliflags.Error
	if errors.As(err, &bad) {
		fmt.Fprintln(os.Stderr, "appkatalog-registry:", err)
		os.Exit(2)
	}
	fail(err)
}

// serve runs the service with store.json.
func serve(file string) error {
	if file == "" {
		places, err := disk.UserPlaces("appkatalog")
		if err != nil {
			return err
		}
		file = filepath.Join(places.Config, "appkatalog-registry.json")
	}
	settings := Config{Listen: "127.0.0.1:50150"}
	if _, err := config.Load(&settings, source.Open(file), source.Environment("APPKATALOG_REGISTRY")); err != nil {
		return err
	}

	var service *store.Store
	var web, reviewWeb *httpserver.Server
	var listener, reviewListener net.Listener
	var tlsOn bool
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	app.Run(app.App[Config]{
		Name: "appkatalog-registry", Version: Version, Config: settings,
		Logging: logconfig.Config{Level: logconfig.Info},
		Start: func(start context.Context, a *app.Context[Config]) error {
			c := a.Config()
			indexKey, err := sign.ReadSecretFile(c.IndexKey)
			if err != nil {
				return fmt.Errorf("index_key: %w", err)
			}
			var approvalKey sign.Secret
			if c.ApprovalKey != "" {
				if approvalKey, err = sign.ReadSecretFile(c.ApprovalKey); err != nil {
					return fmt.Errorf("approval_key: %w", err)
				}
			}
			proofs := map[string][]byte{}
			for publisher, path := range c.Proofs {
				if proofs[publisher], err = os.ReadFile(path); err != nil {
					return err
				}
			}
			service, err = store.New(start, store.Config{Folder: c.Folder, State: c.State, IndexKey: indexKey, ApprovalKey: approvalKey,
				Curators: c.Curators, Proofs: proofs, Log: a.Log.Infof,
				AddressRate: c.Limits.AddressRate, AddressBurst: c.Limits.AddressBurst, PublisherRate: c.Limits.PublisherRate, PublisherBurst: c.Limits.PublisherBurst})
			if err != nil {
				return err
			}
			server := &http.Server{ReadHeaderTimeout: 10 * time.Second}
			switch {
			case c.TLS.Cert != "":
				tlsOn = true
			case len(c.TLS.ACME.Names) > 0:
				folder, err := disk.Create(c.TLS.ACME.Store, 0o700)
				if err != nil {
					return err
				}
				directory := c.TLS.ACME.Directory
				if directory == "" {
					directory = acme.LetsEncrypt
				}
				manager, err := acme.New(acme.Settings{Authorities: []acme.Authority{{Directory: directory}}, Store: folder,
					AgreeTerms: true, Contact: c.TLS.ACME.Contact, Names: c.TLS.ACME.Names})
				if err != nil {
					return err
				}
				server.TLSConfig = manager.TLSConfig()
				go manager.Run(ctx)
				if c.TLS.ACME.HTTP != "" {
					go http.ListenAndServe(c.TLS.ACME.HTTP, manager.HTTPChallenges(nil))
				}
				tlsOn = true
			default:
				host, _, _ := net.SplitHostPort(c.Listen)
				if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
					return fmt.Errorf("listen %s: off the loopback interface the service needs TLS (tls.cert and tls.key, or tls.acme)", c.Listen)
				}
			}
			handler, err := service.Handler(store.ServerConfig{Listen: c.Listen, Hosts: c.Hosts, TLS: tlsOn})
			if err != nil {
				return err
			}
			server.Handler = handler
			web = &httpserver.Server{HTTP: server}
			if listener, err = net.Listen("tcp", c.Listen); err != nil {
				return err
			}
			if c.ReviewListen != "" {
				host, _, _ := net.SplitHostPort(c.ReviewListen)
				if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
					return fmt.Errorf("review_listen %s: on the loopback interface only (no TLS there)", c.ReviewListen)
				}
				reviewHandler, err := service.Handler(store.ServerConfig{Listen: c.ReviewListen})
				if err != nil {
					return err
				}
				if reviewListener, err = net.Listen("tcp", c.ReviewListen); err != nil {
					return err
				}
				reviewWeb = &httpserver.Server{HTTP: &http.Server{Handler: reviewHandler, ReadHeaderTimeout: 10 * time.Second}}
				go reviewWeb.Serve(reviewListener)
				a.Log.Infof("the review page also at http://%s/review", reviewListener.Addr())
			}
			if err := service.Resign(); err != nil {
				a.Log.Warningf("the index: %v", err)
			}
			go service.Run(ctx)
			scheme := "http"
			if tlsOn {
				scheme = "https"
			}
			a.Log.Infof("serving the store at %s://%s/ (the registry under /registry/, the review page /review)", scheme, listener.Addr())
			return nil
		},
		Run: func(context.Context, *app.Context[Config]) error {
			c := settings
			var err error
			switch {
			case tlsOn && c.TLS.Cert != "":
				err = web.HTTP.ServeTLS(listener, c.TLS.Cert, c.TLS.Key)
			case tlsOn:
				err = web.HTTP.ServeTLS(listener, "", "")
			default:
				return web.Serve(listener)
			}
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		},
		Stop: func(stopping context.Context, a *app.Context[Config]) error {
			stop()
			if reviewWeb != nil {
				reviewWeb.Shutdown(stopping)
			}
			err := web.Shutdown(stopping)
			service.Close(stopping)
			return err
		},
	})
	return nil
}

// makeSite collects the directory's registries and writes the pages.
func makeSite(flags siteFlags) error {
	from := map[string]string{}
	for _, pair := range strings.Split(flags.From, ",") {
		if pair = strings.TrimSpace(pair); pair == "" {
			continue
		}
		prefix, folder, ok := strings.Cut(pair, "=")
		if !ok || !strings.HasPrefix(prefix, "https://") || folder == "" {
			return fmt.Errorf("--from %q: PREFIX=DIR, the prefix an https:// URL", pair)
		}
		if !strings.HasSuffix(prefix, "/") {
			prefix += "/"
		}
		from[prefix] = folder
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	catalog, err := site.Collect(ctx, site.Options{Directory: flags.Directory, Root: flags.Key, Downloads: flags.Downloads, From: from, SelfApp: flags.SelfApp,
		Log: func(text string) { fmt.Fprintln(os.Stderr, "warning:", text) }})
	if err != nil {
		return err
	}
	if err := site.Write(flags.Out, catalog); err != nil {
		return err
	}
	pages, _ := site.Pages(catalog)
	fmt.Printf("%s: %d pages, %d pictures; %d publishers, %d apps; %d warnings\n", flags.Out, len(pages), len(catalog.Pictures), len(catalog.Publishers), len(catalog.Apps), len(catalog.Warnings))
	fmt.Printf("its top-level paths: %s\n", strings.Join(site.Paths(catalog), " "))
	return nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "appkatalog-registry:", err)
	os.Exit(1)
}
