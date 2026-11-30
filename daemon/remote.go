package main

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/service"
	app "goframework.io/app-as-service-w-plugins"
	_ "goframework.io/app-spec/protocol/transport/websocket" // the wss:// listener
)

// remoteHost runs remote access's listener (spec 4.4) as the daemon's
// state says: a second set of clients on wss://, each admitted by its
// token, its role checked on every call (guarded).
type remoteHost struct {
	katalog *service.Service
	info    app.Info
	log     func(format string, v ...any)

	lock    sync.Mutex
	clients *app.Clients
}

// apply stops the listener and starts it again as the state says.
func (thisRef *remoteHost) apply(ctx context.Context) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if thisRef.clients != nil {
		thisRef.clients.Stop(ctx)
		thisRef.clients = nil
	}
	on, listen, config, err := thisRef.katalog.RemoteConfig()
	if err != nil {
		thisRef.log("remote access: %v", err)
		return
	}
	if !on {
		return
	}
	clients := app.NewClients(app.ClientsConfig{
		Listen:    []string{"wss://" + listen + "/clients"},
		TLSConfig: config,
		Admit: func(credentials app.ClientCredentials) (string, error) {
			if identity := thisRef.katalog.RemoteIdentity(credentials.Token); identity != "" {
				return identity, nil
			}
			return "", errors.New("not a remote client's token")
		},
	}, app.Implement[akapi.Katalog](guarded{thisRef.katalog}, akapi.Version))
	clients.SetState(akapi.JobsEvent, akapi.JobsState{Jobs: []akapi.Job{}})
	clients.SetState(akapi.CatalogueEvent, thisRef.katalog.CatalogueState())
	if err := clients.Start(ctx, thisRef.info, nil); err != nil {
		thisRef.log("remote access at %s: %v", listen, err)
		return
	}
	thisRef.clients = clients
	thisRef.log("remote access at wss://%s/clients", listen)
}

// setState tells the remote clients a state too.
func (thisRef *remoteHost) setState(name string, value any) {
	thisRef.lock.Lock()
	clients := thisRef.clients
	thisRef.lock.Unlock()
	if clients != nil {
		clients.SetState(name, value)
	}
}

func (thisRef *remoteHost) stop(ctx context.Context) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if thisRef.clients != nil {
		thisRef.clients.Stop(ctx)
	}
}

// guarded is the API for remote clients: a view role reads only; manage
// also installs, updates and removes; neither enrols in a fleet nor
// changes remote access (those stay on this machine).
type guarded struct{ *service.Service }

var errView = errors.New("this remote client's role is view: it reads only")
var errLocal = errors.New("remote access and fleet enrolment are changed on the machine itself")

func may(ctx context.Context) error {
	client := app.ClientOf(ctx)
	if client != nil && strings.HasPrefix(client.Identity(), "remote:view:") {
		return errView
	}
	return nil
}

func (thisRef guarded) Install(ctx context.Context, request akapi.InstallRequest) (akapi.Job, error) {
	if err := may(ctx); err != nil {
		return akapi.Job{}, err
	}
	return thisRef.Service.Install(ctx, request)
}
func (thisRef guarded) Update(ctx context.Context, request akapi.UpdateRequest) ([]akapi.Job, error) {
	if err := may(ctx); err != nil {
		return nil, err
	}
	return thisRef.Service.Update(ctx, request)
}
func (thisRef guarded) Remove(ctx context.Context, request akapi.RemoveRequest) (akapi.Job, error) {
	if err := may(ctx); err != nil {
		return akapi.Job{}, err
	}
	return thisRef.Service.Remove(ctx, request)
}
func (thisRef guarded) SetActive(ctx context.Context, request akapi.SetActiveRequest) (akapi.SetActiveResult, error) {
	if err := may(ctx); err != nil {
		return akapi.SetActiveResult{}, err
	}
	return thisRef.Service.SetActive(ctx, request)
}
func (thisRef guarded) SetPolicy(ctx context.Context, request akapi.PolicyRequest) (akapi.Row, error) {
	if err := may(ctx); err != nil {
		return akapi.Row{}, err
	}
	return thisRef.Service.SetPolicy(ctx, request)
}
func (thisRef guarded) SetChannel(ctx context.Context, request akapi.ChannelRequest) (akapi.Row, error) {
	if err := may(ctx); err != nil {
		return akapi.Row{}, err
	}
	return thisRef.Service.SetChannel(ctx, request)
}
func (thisRef guarded) SetSource(ctx context.Context, request akapi.SourceRequest) (akapi.Row, error) {
	if err := may(ctx); err != nil {
		return akapi.Row{}, err
	}
	return thisRef.Service.SetSource(ctx, request)
}
func (thisRef guarded) AddRegistry(ctx context.Context, request akapi.AddRegistryRequest) (akapi.Registry, error) {
	if err := may(ctx); err != nil {
		return akapi.Registry{}, err
	}
	return thisRef.Service.AddRegistry(ctx, request)
}
func (thisRef guarded) RemoveRegistry(ctx context.Context, id string) ([]akapi.Registry, error) {
	if err := may(ctx); err != nil {
		return nil, err
	}
	return thisRef.Service.RemoveRegistry(ctx, id)
}
func (thisRef guarded) EnableRegistry(ctx context.Context, request akapi.EnableRequest) ([]akapi.Registry, error) {
	if err := may(ctx); err != nil {
		return nil, err
	}
	return thisRef.Service.EnableRegistry(ctx, request)
}
func (thisRef guarded) MoveRegistry(ctx context.Context, request akapi.MoveRequest) ([]akapi.Registry, error) {
	if err := may(ctx); err != nil {
		return nil, err
	}
	return thisRef.Service.MoveRegistry(ctx, request)
}
func (thisRef guarded) Refresh(ctx context.Context, id string) ([]akapi.Registry, error) {
	if err := may(ctx); err != nil {
		return nil, err
	}
	return thisRef.Service.Refresh(ctx, id)
}
func (thisRef guarded) SetSettings(ctx context.Context, settings akapi.Settings) (akapi.Settings, error) {
	if err := may(ctx); err != nil {
		return akapi.Settings{}, err
	}
	return thisRef.Service.SetSettings(ctx, settings)
}
func (thisRef guarded) Cancel(ctx context.Context, id string) (akapi.Job, error) {
	if err := may(ctx); err != nil {
		return akapi.Job{}, err
	}
	return thisRef.Service.Cancel(ctx, id)
}
func (thisRef guarded) AcceptKey(ctx context.Context, request akapi.AcceptRequest) (akapi.Publisher, error) {
	if err := may(ctx); err != nil {
		return akapi.Publisher{}, err
	}
	return thisRef.Service.AcceptKey(ctx, request)
}
func (thisRef guarded) ForgetPublisher(ctx context.Context, publisher string) ([]akapi.Publisher, error) {
	if err := may(ctx); err != nil {
		return nil, err
	}
	return thisRef.Service.ForgetPublisher(ctx, publisher)
}
func (thisRef guarded) Pin(ctx context.Context, request akapi.PinRequest) (akapi.Pin, error) {
	if err := may(ctx); err != nil {
		return akapi.Pin{}, err
	}
	return thisRef.Service.Pin(ctx, request)
}
func (thisRef guarded) Unpin(ctx context.Context, request akapi.UnpinRequest) ([]akapi.Pin, error) {
	if err := may(ctx); err != nil {
		return nil, err
	}
	return thisRef.Service.Unpin(ctx, request)
}
func (thisRef guarded) ClearCache(ctx context.Context) (akapi.Storage, error) {
	if err := may(ctx); err != nil {
		return akapi.Storage{}, err
	}
	return thisRef.Service.ClearCache(ctx)
}
func (thisRef guarded) EnsureEdition(ctx context.Context) ([]akapi.Job, error) {
	if err := may(ctx); err != nil {
		return nil, err
	}
	return thisRef.Service.EnsureEdition(ctx)
}
func (thisRef guarded) FleetJoin(context.Context, akapi.FleetJoinRequest) (akapi.FleetStatus, error) {
	return akapi.FleetStatus{}, errLocal
}
func (thisRef guarded) FleetLeave(context.Context) (akapi.FleetStatus, error) {
	return akapi.FleetStatus{}, errLocal
}
func (thisRef guarded) RemoteEnable(context.Context, akapi.RemoteEnableRequest) (akapi.RemoteStatus, error) {
	return akapi.RemoteStatus{}, errLocal
}
func (thisRef guarded) RemoteDisable(context.Context) (akapi.RemoteStatus, error) {
	return akapi.RemoteStatus{}, errLocal
}
func (thisRef guarded) RemoteToken(context.Context, akapi.RemoteTokenRequest) (akapi.RemoteToken, error) {
	return akapi.RemoteToken{}, errLocal
}
func (thisRef guarded) RemoteRevoke(context.Context, string) (akapi.RemoteStatus, error) {
	return akapi.RemoteStatus{}, errLocal
}
