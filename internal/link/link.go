// Package link is the Go clients' connection to appkatalogd: the API,
// callable at once, and the jobs' state as it changes.
package link

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/launch"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-plugin/client/ensure"
	"goframework.io/app-plugin/client/ensure/userservice"
	tlsnet "goframework.io/app-spec/protocol/transport/tls"
	_ "goframework.io/app-spec/protocol/transport/websocket" // wss:// remote daemons
	disk "goframework.io/vfs-source-disk"
)

// Daemon is the daemon's program.
const Daemon = "appkatalogd"

// ErrUnreachable is a daemon that does not answer.
var ErrUnreachable = errors.New("the daemon does not answer")

// DefaultAddress is where the daemon listens on this machine by default.
func DefaultAddress() (string, error) {
	places, err := disk.UserPlaces("appkatalog")
	if err != nil {
		return "", err
	}
	return "unix://" + filepath.ToSlash(filepath.Join(places.Runtime, akapi.SocketName)), nil
}

// Options are how a client connects.
type Options struct {
	// Address is the daemon's; "" the default, where the daemon is started
	// when it does not answer (the user's service, else the program beside
	// this one or on PATH).
	Address       string
	Name, Version string
	// Jobs hears the jobs' state at each connection and each change;
	// Catalogue the catalogue's.
	Jobs      func(akapi.JobsState)
	Catalogue func(akapi.CatalogueState)
	// Reconnect dials again whenever the connection ends (the daemon
	// restarted), until Close.
	Reconnect bool
	// Token is a remote daemon's token (spec 4.4); Fingerprint its
	// certificate's SHA-256, sha256:<hex>, pinned in place of the system's
	// authorities (a certificate the daemon made itself).
	Token, Fingerprint string
}

// SystemAddress is the system daemon's socket (spec 4.7, 10.1):
// /run/appkatalog/appkatalogd.sock on Linux and the BSDs,
// /var/run/appkatalog/appkatalogd.sock on macOS,
// %ProgramData%\appkatalog\appkatalogd.sock on Windows;
// APPKATALOG_SYSTEM_SOCKET overrides it (tests, unusual installs).
func SystemAddress() string {
	if path := os.Getenv("APPKATALOG_SYSTEM_SOCKET"); path != "" {
		return "unix://" + filepath.ToSlash(path)
	}
	switch runtime.GOOS {
	case "windows":
		return "unix://" + filepath.ToSlash(filepath.Join(os.Getenv("ProgramData"), "appkatalog", akapi.SocketName))
	case "darwin":
		return "unix:///var/run/appkatalog/" + akapi.SocketName
	}
	return "unix:///run/appkatalog/" + akapi.SocketName
}

// SystemRoot is the system daemon's folder: /opt/appkatalog (Linux, the
// BSDs), /Library/appkatalog (macOS), %ProgramFiles%\appkatalog
// (Windows); APPKATALOG_SYSTEM_ROOT overrides it.
func SystemRoot() string {
	if root := os.Getenv("APPKATALOG_SYSTEM_ROOT"); root != "" {
		return root
	}
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(os.Getenv("ProgramFiles"), "appkatalog")
	case "darwin":
		return "/Library/appkatalog"
	}
	return "/opt/appkatalog"
}

// SystemLayout is the system daemon's places (spec 4.1; the suite's one
// layout, 2026-11-26): root (SystemRoot, or --root) keeps bin, apps, shims
// and staging; the state in the machine's data folder (/var/lib/appkatalog
// on Linux, /var/db/appkatalog on the BSDs, /Library/Application Support/
// appkatalog on macOS, %ProgramData%\appkatalog on Windows) and the cache in
// its cache folder. A root given (--root, APPKATALOG_SYSTEM_ROOT: tests,
// another place) keeps them under it, unless APPKATALOG_SYSTEM_DATA names
// the data folder.
func SystemLayout(root string) launch.Layout {
	given := root != "" || os.Getenv("APPKATALOG_SYSTEM_ROOT") != ""
	if root == "" {
		root = SystemRoot()
	}
	layout := launch.Layout{Root: root}
	if data := os.Getenv("APPKATALOG_SYSTEM_DATA"); data != "" {
		layout.Data = data
	} else if !given {
		if places, err := disk.SystemPlaces("appkatalog"); err == nil {
			layout.Data, layout.CacheDir = places.Data, places.Cache
		}
	}
	return layout
}

// PinnedTLS is a TLS configuration trusting exactly the certificate whose
// SHA-256 is fingerprint ("sha256:<hex>").
func PinnedTLS(fingerprint string) (*tls.Config, error) {
	want, ok := strings.CutPrefix(strings.ToLower(fingerprint), "sha256:")
	if !ok || len(want) != 64 {
		return nil, fmt.Errorf("the fingerprint %q: sha256:<64 hex digits>", fingerprint)
	}
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // the pin below is the check
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("no certificate")
			}
			sum := sha256.Sum256(state.PeerCertificates[0].Raw)
			if hex.EncodeToString(sum[:]) != want {
				return fmt.Errorf("the certificate is not the one pinned (%s)", fingerprint)
			}
			return nil
		},
	}, nil
}

// Link is a connection to the daemon.
type Link struct {
	akapi.Katalog
	connection *client.Connection
}

// Close ends the connection.
func (thisRef *Link) Close() { thisRef.connection.Close() }

// Done is closed once the connection is over: closed, or (without
// Options.Reconnect) ended, the daemon gone or not answering its pings;
// Err tells why. Every call fails at once after it.
func (thisRef *Link) Done() <-chan struct{} { return thisRef.connection.Done() }

// Err tells why the connection is over: nil while it is not, and after
// Close.
func (thisRef *Link) Err() error { return thisRef.connection.Err() }

// Connect connects to the daemon, starting it first when the address is
// the default one and it does not answer.
func Connect(ctx context.Context, options Options) (*Link, error) {
	address := options.Address
	if address == "" {
		var err error
		if address, err = DefaultAddress(); err != nil {
			return nil, err
		}
		settings := ensure.Options{Name: Daemon, Address: address, Service: userservice.Starter(Daemon), Timeout: 15 * time.Second}
		if places, err := disk.UserPlaces("appkatalog"); err == nil {
			settings.Logs = places.Logs
		}
		if _, err := ensure.Daemon(ctx, settings); err != nil {
			return nil, fmt.Errorf("%w: %s could not be started: %v", ErrUnreachable, Daemon, err)
		}
	}
	var parts []client.Part
	if options.Jobs != nil {
		parts = append(parts, client.OnState(akapi.JobsEvent, func(_ context.Context, state akapi.JobsState) { options.Jobs(state) }))
	}
	if options.Catalogue != nil {
		parts = append(parts, client.OnState(akapi.CatalogueEvent, func(_ context.Context, state akapi.CatalogueState) { options.Catalogue(state) }))
	}
	clientOptions := client.Options{Address: address, Name: options.Name, Version: options.Version, Reconnect: options.Reconnect, Token: options.Token}
	if options.Fingerprint != "" {
		config, err := PinnedTLS(options.Fingerprint)
		if err != nil {
			return nil, err
		}
		clientOptions.Transport = append(clientOptions.Transport, tlsnet.Config(config))
	}
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	connection, err := client.Connect(dialCtx, clientOptions, parts...)
	if err != nil {
		return nil, fmt.Errorf("%w at %s: %v", ErrUnreachable, address, err)
	}
	return &Link{Katalog: akapi.NewKatalog(connection), connection: connection}, nil
}
