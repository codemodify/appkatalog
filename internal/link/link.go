// Package link is the Go clients' connection to appkatalogd: the API,
// callable at once, and the jobs' state as it changes.
package link

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-plugin/client/ensure"
	"goframework.io/app-plugin/client/ensure/userservice"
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
}

// Link is a connection to the daemon.
type Link struct {
	akapi.Katalog
	connection *client.Connection
}

// Close ends the connection.
func (thisRef *Link) Close() { thisRef.connection.Close() }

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
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	connection, err := client.Connect(dialCtx, client.Options{Address: address, Name: options.Name, Version: options.Version, Reconnect: options.Reconnect}, parts...)
	if err != nil {
		return nil, fmt.Errorf("%w at %s: %v", ErrUnreachable, address, err)
	}
	return &Link{Katalog: akapi.NewKatalog(connection), connection: connection}, nil
}
