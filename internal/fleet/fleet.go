// Package fleet is appkatalog-fleet's core (spec 10): a company's control
// server. Machines enrol with a one-time code (their system daemon, 4.7),
// keep one wss:// connection on which the fleet holds the signed policy as
// a state and they report what is installed and what failed; the admins
// make codes, list machines and push policies they signed offline, on a
// Unix socket on the fleet's machine.
package fleet

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/appkatalog/fleetapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/sign"
	app "goframework.io/app-as-service-w-plugins"
	httpserver "goframework.io/networking-http-server"
	disk "goframework.io/vfs-source-disk"
	statefile "goframework.io/vfs-statefile"
)

// Config is what a fleet needs.
type Config struct {
	// State is the fleet's folder (machines, codes, the policy).
	State string
	// Key is the fleet's policy key (public), <id>:ed25519:<key>: the
	// policies pushed are signed with its secret, offline.
	Key string
	Now func() time.Time
	Log func(format string, v ...any)
}

// Fleet is a running fleet.
type Fleet struct {
	config Config
	key    sign.Public
	saver  *statefile.Saver

	lock  sync.Mutex
	state saved
	// clients are the machines' connections (set by Clients).
	clients *app.Clients
}

type saved struct {
	Codes    map[string]code     `json:"codes"`
	Machines map[string]*machine `json:"machines"`
	Policy   json.RawMessage     `json:"policy,omitempty"`
}

type code struct {
	Groups  []string `json:"groups"`
	Expires string   `json:"expires"`
}

type machine struct {
	fleetapi.Machine
	Digest string `json:"digest"`
}

// New opens a fleet.
func New(ctx context.Context, config Config) (*Fleet, error) {
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.Log == nil {
		config.Log = func(string, ...any) {}
	}
	key, err := sign.ParseIDPublic(config.Key)
	if err != nil {
		return nil, fmt.Errorf("the fleet's policy key: %w", err)
	}
	folder, err := disk.Create(config.State, 0o700)
	if err != nil {
		return nil, err
	}
	state, err := statefile.Load[saved](ctx, folder, "fleet.json")
	if errors.Is(err, statefile.ErrDamaged) {
		config.Log("%v", err)
	} else if err != nil {
		return nil, err
	}
	if state.Codes == nil {
		state.Codes = map[string]code{}
	}
	if state.Machines == nil {
		state.Machines = map[string]*machine{}
	}
	thisRef := &Fleet{config: config, key: key, state: state}
	thisRef.saver = statefile.NewSaver(folder, "fleet.json", thisRef.snapshot, statefile.Delay(100*time.Millisecond), statefile.Indent("\t"))
	return thisRef, nil
}

func (thisRef *Fleet) snapshot() saved {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	data, _ := json.Marshal(thisRef.state)
	var copied saved
	json.Unmarshal(data, &copied)
	return copied
}

// Close writes what changed last.
func (thisRef *Fleet) Close(ctx context.Context) error { return thisRef.saver.Close(ctx) }

func (thisRef *Fleet) stamp() string {
	return thisRef.config.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
}

func secret(bytes int) string {
	value := make([]byte, bytes)
	rand.Read(value)
	return hex.EncodeToString(value)
}

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Clients are the machines' connections: the Fleet API, the policy as a
// state, each machine admitted by its token (mounted at
// fleetapi.ClientsPath through Handler).
func (thisRef *Fleet) Clients() *app.Clients {
	clients := app.NewClients(app.ClientsConfig{
		Admit: func(credentials app.ClientCredentials) (string, error) {
			if id := thisRef.machineOf(credentials.Token); id != "" {
				return id, nil
			}
			return "", errors.New("not a machine's token")
		},
	}, app.Implement[fleetapi.Fleet](machines{thisRef}, fleetapi.Version))
	thisRef.lock.Lock()
	policy := thisRef.state.Policy
	thisRef.clients = clients
	thisRef.lock.Unlock()
	clients.SetState(fleetapi.PolicyEvent, fleetapi.PolicyState{Policy: policy})
	return clients
}

// machineOf is the machine a token admits, "" for none.
func (thisRef *Fleet) machineOf(token string) string {
	if token == "" {
		return ""
	}
	given := digest(token)
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	found := ""
	for id, each := range thisRef.state.Machines {
		if len(each.Digest) == len(given) {
			var differ byte
			for i := range len(given) {
				differ |= given[i] ^ each.Digest[i]
			}
			if differ == 0 {
				found = id
			}
		}
	}
	return found
}

// Handler is the fleet's HTTPS side: enrolment, the policy as a file, the
// machines' WebSocket.
func (thisRef *Fleet) Handler(listen string, hosts []string, clients *app.Clients) (handler http.Handler, err error) {
	defer func() {
		if problem := recover(); problem != nil {
			handler, err = nil, fmt.Errorf("the fleet's names: %v", problem)
		}
	}()
	names := append(httpserver.LoopbackNames(listen), hosts...)
	mux := httpserver.NewMux(httpserver.Hosts(names...), httpserver.SecurityHeaders(""), httpserver.Recover(nil))
	mux.Handle("POST "+fleetapi.EnrolPath, httpserver.BodyLimit(64<<10)(http.HandlerFunc(thisRef.enrol)))
	mux.HandleFunc("GET "+fleetapi.PolicyPath, func(w http.ResponseWriter, _ *http.Request) {
		thisRef.lock.Lock()
		policy := thisRef.state.Policy
		thisRef.lock.Unlock()
		if len(policy) == 0 {
			http.Error(w, "no policy yet", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(policy)
	})
	mux.Handle("GET "+fleetapi.ClientsPath, clients.Handler())
	return mux, nil
}

// enrol takes a one-time code (spec 10.1).
func (thisRef *Fleet) enrol(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	var request fleetapi.EnrolRequest
	if json.Unmarshal(data, &request) != nil {
		http.Error(w, "an enrolment: {code}", http.StatusBadRequest)
		return
	}
	normalised := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(request.Code)))
	thisRef.lock.Lock()
	entry, ok := thisRef.state.Codes[normalised]
	if ok {
		delete(thisRef.state.Codes, normalised) // once
	}
	if expires, err := time.Parse(time.RFC3339, entry.Expires); !ok || err != nil || thisRef.config.Now().After(expires) {
		thisRef.lock.Unlock()
		time.Sleep(time.Second)
		http.Error(w, "the code is unknown, used or expired", http.StatusForbidden)
		return
	}
	id, token := secret(8), secret(32)
	thisRef.state.Machines[id] = &machine{Machine: fleetapi.Machine{ID: id, Groups: entry.Groups, Enrolled: thisRef.stamp(),
		Inventory: fleetapi.Inventory{Machine: id, OS: request.OS, Arch: request.Arch, Apps: []fleetapi.App{}}}, Digest: digest(token)}
	policy := thisRef.state.Policy
	thisRef.saver.Changed()
	thisRef.lock.Unlock()
	thisRef.config.Log("machine %s enrolled (groups %s)", id, strings.Join(entry.Groups, ", "))
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(fleetapi.EnrolAnswer{Machine: id, Token: token, Groups: entry.Groups, Key: thisRef.config.Key, Policy: policy})
}

// machines is the Fleet API the machines call.
type machines struct{ fleet *Fleet }

func (thisRef machines) who(ctx context.Context) (*machine, error) {
	client := app.ClientOf(ctx)
	if client == nil {
		return nil, errors.New("no machine")
	}
	thisRef.fleet.lock.Lock()
	defer thisRef.fleet.lock.Unlock()
	found, ok := thisRef.fleet.state.Machines[client.Identity()]
	if !ok {
		return nil, errors.New("no such machine")
	}
	return found, nil
}

func (thisRef machines) Report(ctx context.Context, inventory fleetapi.Inventory) error {
	found, err := thisRef.who(ctx)
	if err != nil {
		return err
	}
	thisRef.fleet.lock.Lock()
	defer thisRef.fleet.lock.Unlock()
	inventory.Machine = found.ID
	found.Inventory, found.Contact = inventory, thisRef.fleet.stamp()
	thisRef.fleet.saver.Changed()
	return nil
}

func (thisRef machines) Failed(ctx context.Context, failure fleetapi.Failure) error {
	found, err := thisRef.who(ctx)
	if err != nil {
		return err
	}
	thisRef.fleet.lock.Lock()
	defer thisRef.fleet.lock.Unlock()
	failure.Machine = found.ID
	found.Failures = append(found.Failures, failure)
	if len(found.Failures) > 50 {
		found.Failures = found.Failures[len(found.Failures)-50:]
	}
	found.Contact = thisRef.fleet.stamp()
	thisRef.fleet.saver.Changed()
	thisRef.fleet.config.Log("machine %s: %s %s failed: %s", found.ID, failure.App, failure.Version, failure.Error)
	return nil
}

// Admin is the fleet's administration (fleetapi.Admin).
type Admin struct{ Fleet *Fleet }

// NewCode makes a one-time enrolment code, good for a day.
func (thisRef Admin) NewCode(_ context.Context, request fleetapi.CodeRequest) (fleetapi.Code, error) {
	for _, group := range request.Groups {
		if err := format.CheckSlug("group", group); err != nil {
			return fleetapi.Code{}, err
		}
	}
	raw := strings.ToUpper(secret(5))[:9]
	text := raw[0:3] + "-" + raw[3:6] + "-" + raw[6:9]
	fleet := thisRef.Fleet
	fleet.lock.Lock()
	defer fleet.lock.Unlock()
	expires := fleet.config.Now().Add(24 * time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)
	fleet.state.Codes[strings.ReplaceAll(text, "-", "")] = code{Groups: request.Groups, Expires: expires}
	fleet.saver.Changed()
	return fleetapi.Code{Code: text, Expires: expires, Key: fleet.config.Key}, nil
}

// Machines are the machines enrolled.
func (thisRef Admin) Machines(_ context.Context, filter fleetapi.MachineFilter) ([]fleetapi.Machine, error) {
	fleet := thisRef.Fleet
	fleet.lock.Lock()
	defer fleet.lock.Unlock()
	list := []fleetapi.Machine{}
	for _, each := range fleet.state.Machines {
		if filter.Group != "" && !slices.Contains(each.Groups, filter.Group) || filter.Failing && len(each.Failures) == 0 {
			continue
		}
		list = append(list, each.Machine)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].Enrolled < list[j].Enrolled || list[i].Enrolled == list[j].Enrolled && list[i].ID < list[j].ID
	})
	return list, nil
}

// Machine is one machine.
func (thisRef Admin) Machine(_ context.Context, id string) (fleetapi.Machine, error) {
	fleet := thisRef.Fleet
	fleet.lock.Lock()
	defer fleet.lock.Unlock()
	found, ok := fleet.state.Machines[id]
	if !ok {
		return fleetapi.Machine{}, fmt.Errorf("no machine %s", id)
	}
	return found.Machine, nil
}

// Push publishes a signed policy: its signature by the fleet's key, its
// serial above the current one; every machine gets it at once.
func (thisRef Admin) Push(_ context.Context, policy json.RawMessage) (fleetapi.Pushed, error) {
	fleet := thisRef.Fleet
	body, expired, err := format.ParseFleetPolicy(policy, fleet.key, fleet.config.Now())
	if err != nil {
		return fleetapi.Pushed{}, err
	}
	if expired {
		return fleetapi.Pushed{}, errors.New("the policy has expired: sign it again with a later expires")
	}
	fleet.lock.Lock()
	if len(fleet.state.Policy) > 0 {
		if current, _, err := format.ParseFleetPolicy(fleet.state.Policy, fleet.key, fleet.config.Now()); err == nil && body.Serial <= current.Serial {
			fleet.lock.Unlock()
			return fleetapi.Pushed{}, fmt.Errorf("serial %d is not above the current %d", body.Serial, current.Serial)
		}
	}
	fleet.state.Policy = policy
	count := len(fleet.state.Machines)
	clients := fleet.clients
	fleet.saver.Changed()
	fleet.lock.Unlock()
	if clients != nil {
		clients.SetState(fleetapi.PolicyEvent, fleetapi.PolicyState{Policy: policy})
	}
	fleet.config.Log("policy %d pushed", body.Serial)
	return fleetapi.Pushed{Serial: body.Serial, Machines: count}, nil
}

// SignPolicy signs a policy body (JSON) with the fleet's secret key: what
// appkatalog-fleet policy sign does, offline.
func SignPolicy(body []byte, key sign.Secret) ([]byte, error) {
	var value format.FleetPolicyBody
	if err := json.Unmarshal(body, &value); err != nil {
		return nil, err
	}
	if value.Kind == "" {
		value.Kind = format.KindFleetPolicy
	}
	if err := format.CheckFleetPolicy(value); err != nil {
		return nil, err
	}
	signed, signature, err := sign.SignValue(key, sign.FleetPolicy, value)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(format.FleetPolicy{Signed: signed, Signatures: []sign.Signature{signature}}, "", "  ")
}
