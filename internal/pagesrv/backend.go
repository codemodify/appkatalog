package pagesrv

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/link"
	"goframework.io/app-plugin/client/ensure"
	"goframework.io/app-plugin/client/ensure/userservice"
	disk "goframework.io/vfs-source-disk"
)

// Backend is the server's own connection to the daemon (the pictures,
// Open; the GUI's tray), and the daemon started when it does not answer
// at the default address (the user's service first, goframework R115):
// at start, and again at most every 30 seconds while a page cannot reach
// it.
type Backend struct {
	Name, Version string
	// Jobs and Catalogue hear the daemon's states (the GUI's tray).
	Jobs      func(akapi.JobsState)
	Catalogue func(akapi.CatalogueState)
	Log       func(format string, v ...any)

	ctx    context.Context
	mutex  sync.Mutex
	link   *link.Link
	last   time.Time
	busy   bool
	socket string
}

// Socket is the daemon's pages socket in the user's runtime folder.
func Socket() (string, error) {
	address, err := link.DefaultAddress()
	if err != nil {
		return "", err
	}
	socket := filepath.FromSlash(strings.TrimPrefix(address, "unix://"))
	return filepath.Join(filepath.Dir(socket), akapi.WebSocketName), nil
}

// Start connects in the background until ctx ends.
func (thisRef *Backend) Start(ctx context.Context) {
	thisRef.ctx = ctx
	if thisRef.Log == nil {
		thisRef.Log = func(string, ...any) {}
	}
	go func() {
		for ctx.Err() == nil {
			connected, err := link.Connect(ctx, link.Options{Name: thisRef.Name, Version: thisRef.Version, Jobs: thisRef.Jobs,
				Catalogue: thisRef.Catalogue, Reconnect: true})
			if err == nil {
				thisRef.mutex.Lock()
				thisRef.link = connected
				thisRef.mutex.Unlock()
				<-ctx.Done()
				connected.Close()
				return
			}
			thisRef.Log("%v", err)
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
		}
	}()
}

// Katalog is the daemon's API, nil until connected.
func (thisRef *Backend) Katalog() akapi.Katalog {
	thisRef.mutex.Lock()
	defer thisRef.mutex.Unlock()
	if thisRef.link == nil {
		return nil
	}
	return thisRef.link
}

// Unreachable starts the daemon again (a page could not reach it), at
// most every 30 seconds.
func (thisRef *Backend) Unreachable() {
	thisRef.mutex.Lock()
	if thisRef.busy || time.Since(thisRef.last) < 30*time.Second || thisRef.ctx == nil {
		thisRef.mutex.Unlock()
		return
	}
	thisRef.busy, thisRef.last = true, time.Now()
	thisRef.mutex.Unlock()
	go func() {
		defer func() {
			thisRef.mutex.Lock()
			thisRef.busy = false
			thisRef.mutex.Unlock()
		}()
		address, err := link.DefaultAddress()
		if err != nil {
			return
		}
		options := ensure.Options{Name: link.Daemon, Address: address, Service: userservice.Starter(link.Daemon), Timeout: 15 * time.Second}
		if places, err := disk.UserPlaces("appkatalog"); err == nil {
			options.Logs = places.Logs
		}
		if _, err := ensure.Daemon(thisRef.ctx, options); err != nil {
			thisRef.Log("starting %s: %v", link.Daemon, err)
		}
	}()
}
