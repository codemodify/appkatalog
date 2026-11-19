package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/fleetapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/sign"
	client "goframework.io/app-plugin/client"
	tlsnet "goframework.io/app-spec/protocol/transport/tls"
	_ "goframework.io/app-spec/protocol/transport/websocket" // the fleet's wss://
)

// The fleet (spec 4.7, 10): the system daemon enrols the machine, keeps
// one wss:// connection to the fleet (its certificate pinned at
// enrolment, the machine's token), takes the signed policy as a state,
// applies it (the sources, required installs, pinned versions, denied
// apps removed) and reports what is installed and what failed; it writes
// the machine's rules (PolicyFile, readable by every user) so that the
// users' daemons apply them too (user_installs, allow, deny, vouched).

// fleetState is state/fleet.json (0600: the machine's token).
type fleetState struct {
	URL         string          `json:"url"`
	Fingerprint string          `json:"fingerprint"`
	Key         string          `json:"key"`
	Machine     string          `json:"machine"`
	Token       string          `json:"token"`
	Groups      []string        `json:"groups"`
	Policy      json.RawMessage `json:"policy,omitempty"`
	Contact     string          `json:"contact,omitempty"`
}

// fleetLink is the running connection to the fleet.
type fleetLink struct {
	lock    sync.Mutex
	cancel  context.CancelFunc
	fleet   fleetapi.Fleet
	problem string
	wake    chan struct{}
}

// MachineRules is the reader of the machine's rules a user's daemon gets:
// the system daemon's PolicyFile.
func MachineRules(path string) func() *format.FleetRules {
	var lock sync.Mutex
	var read time.Time
	var size int64
	var kept *format.FleetRules
	return func() *format.FleetRules {
		info, err := os.Stat(path)
		if err != nil {
			return nil
		}
		lock.Lock()
		defer lock.Unlock()
		if info.ModTime().Equal(read) && info.Size() == size {
			return kept
		}
		read, size, kept = info.ModTime(), info.Size(), nil
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		var rules format.FleetRules
		if json.Unmarshal(data, &rules) == nil && rules.Fleet != "" {
			kept = &rules
		}
		return kept
	}
}

// machineRules are the rules that apply here, nil for none; under the
// lock or not.
func (thisRef *Service) machineRules() *format.FleetRules {
	if thisRef.options.System {
		thisRef.fleetLock.Lock()
		defer thisRef.fleetLock.Unlock()
		return thisRef.rules
	}
	if thisRef.options.MachineRules != nil {
		return thisRef.options.MachineRules()
	}
	return nil
}

// vouching is whether the keys a registry vouches for may be used: the
// user's setting, and the fleet's (spec 10.2: a lower level only stricter).
func (thisRef *Service) vouching() bool {
	if rules := thisRef.machineRules(); rules != nil && rules.Vouched == "off" {
		return false
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.settings.Vouched != "off"
}

// policyRefusal says why the machine's rules refuse a version, "" when
// they do not; pinned is the version the rules hold the app at.
func (thisRef *Service) policyRefusal(id, version string) (string, string) {
	rules := thisRef.machineRules()
	if rules == nil {
		return "", ""
	}
	return rules.Denied(id, version, !thisRef.options.System), rules.PinnedVersion(id)
}

// policyRefusalLocked is policyRefusal called under the lock: the rules
// are read without it (the system daemon's under fleetLock, a user
// daemon's from the file).
func (thisRef *Service) policyRefusalLocked(id, version string) (string, string) {
	return thisRef.policyRefusal(id, version)
}

// Fleet is the machine's fleet.
func (thisRef *Service) Fleet(context.Context) (akapi.FleetStatus, error) {
	status := akapi.FleetStatus{System: thisRef.options.System}
	if rules := thisRef.machineRules(); rules != nil {
		status.Managed, status.Fleet, status.Serial, status.Expired = true, rules.Fleet, rules.Serial, rules.Expired
	}
	thisRef.fleetLock.Lock()
	defer thisRef.fleetLock.Unlock()
	if thisRef.fleet.URL != "" {
		status.Enrolled, status.URL, status.Machine, status.Groups, status.Contact = true, thisRef.fleet.URL, thisRef.fleet.Machine, thisRef.fleet.Groups, thisRef.fleet.Contact
	}
	if thisRef.fleetConn != nil {
		thisRef.fleetConn.lock.Lock()
		status.Problem = thisRef.fleetConn.problem
		thisRef.fleetConn.lock.Unlock()
	}
	return status, nil
}

// FleetJoin enrols the machine (spec 10.1): the code at the fleet's
// enrolment address over HTTPS, the fleet's certificate pinned then, the
// policy verified with the key given; the system daemon only.
func (thisRef *Service) FleetJoin(ctx context.Context, request akapi.FleetJoinRequest) (akapi.FleetStatus, error) {
	if !thisRef.options.System {
		return akapi.FleetStatus{}, refused("only the system daemon enrols the machine (an administrator: appkatalog --system fleet join)")
	}
	key, err := sign.ParseIDPublic(request.Key)
	if err != nil {
		return akapi.FleetStatus{}, fmt.Errorf("--key: %w", err)
	}
	base, err := url.Parse(request.URL)
	if err != nil || base.Scheme != "https" || base.Host == "" {
		return akapi.FleetStatus{}, fmt.Errorf("the fleet's address %q: https://host[:port]", request.URL)
	}
	// the fleet's certificate, as presented at enrolment (the one-time code
	// is the trust), pinned from now on
	var fingerprint string
	config := thisRef.options.FleetTLS
	if config == nil {
		config = &tls.Config{MinVersion: tls.VersionTLS12}
	} else {
		config = config.Clone()
	}
	verify := config.VerifyConnection
	config.InsecureSkipVerify = true
	config.VerifyConnection = func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 {
			return errors.New("no certificate")
		}
		sum := sha256.Sum256(state.PeerCertificates[0].Raw)
		fingerprint = "sha256:" + hex.EncodeToString(sum[:])
		if verify != nil {
			return verify(state)
		}
		return nil
	}
	body, _ := json.Marshal(fleetapi.EnrolRequest{Code: strings.TrimSpace(request.Code), OS: thisRef.options.GOOS, Arch: thisRef.options.GOARCH})
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, base.ResolveReference(&url.URL{Path: fleetapi.EnrolPath}).String(), bytes.NewReader(body))
	if err != nil {
		return akapi.FleetStatus{}, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	answer, err := (&http.Client{Timeout: time.Minute, Transport: &http.Transport{TLSClientConfig: config, Proxy: http.ProxyFromEnvironment}}).Do(httpRequest)
	if err != nil {
		return akapi.FleetStatus{}, err
	}
	defer answer.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(answer.Body, format.MaxPolicy+64<<10))
	if answer.StatusCode != http.StatusOK {
		return akapi.FleetStatus{}, fmt.Errorf("the fleet refused the code: %d %s", answer.StatusCode, strings.TrimSpace(string(data)))
	}
	var enrolled fleetapi.EnrolAnswer
	if err := json.Unmarshal(data, &enrolled); err != nil {
		return akapi.FleetStatus{}, err
	}
	if enrolled.Key != "" && enrolled.Key != request.Key {
		return akapi.FleetStatus{}, refused("the fleet's policy key is %s, not the one given (%s)", enrolled.Key, request.Key)
	}
	state := fleetState{URL: base.String(), Fingerprint: fingerprint, Key: request.Key, Machine: enrolled.Machine, Token: enrolled.Token, Groups: enrolled.Groups}
	if len(enrolled.Policy) > 0 {
		if _, _, err := format.ParseFleetPolicy(enrolled.Policy, key, thisRef.now()); err != nil {
			return akapi.FleetStatus{}, refused("the fleet's policy: %v", err)
		}
		state.Policy = enrolled.Policy
	}
	thisRef.fleetLock.Lock()
	thisRef.fleet = state
	err = thisRef.saveFleet()
	thisRef.fleetLock.Unlock()
	if err != nil {
		return akapi.FleetStatus{}, err
	}
	thisRef.applyPolicy(state.Policy)
	thisRef.options.Log("info", fmt.Sprintf("enrolled in the fleet at %s as %s (groups %s)", state.URL, state.Machine, strings.Join(state.Groups, ", ")))
	thisRef.wakeFleet()
	return thisRef.Fleet(ctx)
}

// FleetLeave leaves the fleet: the rules end, what was installed stays.
func (thisRef *Service) FleetLeave(ctx context.Context) (akapi.FleetStatus, error) {
	if !thisRef.options.System {
		return akapi.FleetStatus{}, refused("only the system daemon is enrolled")
	}
	thisRef.fleetLock.Lock()
	thisRef.fleet, thisRef.rules = fleetState{}, nil
	err := thisRef.saveFleet()
	thisRef.fleetLock.Unlock()
	os.Remove(thisRef.options.PolicyFile)
	thisRef.wakeFleet()
	thisRef.changed()
	if err != nil {
		return akapi.FleetStatus{}, err
	}
	return thisRef.Fleet(ctx)
}

func (thisRef *Service) fleetFile() string {
	return filepath.Join(thisRef.layout.State(), "fleet.json")
}

// saveFleet writes fleet.json (0600); under fleetLock.
func (thisRef *Service) saveFleet() error {
	if thisRef.fleet.URL == "" {
		err := os.Remove(thisRef.fleetFile())
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	data, err := json.MarshalIndent(thisRef.fleet, "", "\t")
	if err != nil {
		return err
	}
	return writeFile(thisRef.fleetFile(), data, 0o600)
}

// loadFleet reads fleet.json at start.
func (thisRef *Service) loadFleet() {
	data, err := os.ReadFile(thisRef.fleetFile())
	if err != nil {
		return
	}
	var state fleetState
	if json.Unmarshal(data, &state) == nil {
		thisRef.fleet = state
	}
}

// applyPolicy verifies a signed policy with the pinned key and makes its
// rules the machine's: kept, written for the users' daemons, applied.
func (thisRef *Service) applyPolicy(policy json.RawMessage) {
	if len(policy) == 0 {
		return
	}
	thisRef.fleetLock.Lock()
	state := thisRef.fleet
	thisRef.fleetLock.Unlock()
	key, err := sign.ParseIDPublic(state.Key)
	if err != nil {
		return
	}
	body, expired, err := format.ParseFleetPolicy(policy, key, thisRef.now())
	if err != nil {
		thisRef.options.Log("warning", "the fleet's policy refused: "+err.Error())
		return
	}
	thisRef.fleetLock.Lock()
	if thisRef.rules != nil && body.Serial < thisRef.rules.Serial {
		thisRef.fleetLock.Unlock()
		thisRef.options.Log("warning", fmt.Sprintf("the fleet's policy %d is older than %d: refused (a rollback)", body.Serial, thisRef.rules.Serial))
		return
	}
	rules := body.RulesFor(state.Groups, expired)
	thisRef.rules = &rules
	thisRef.fleet.Policy = policy
	thisRef.saveFleet()
	thisRef.fleetLock.Unlock()
	if thisRef.options.PolicyFile != "" {
		data, _ := json.MarshalIndent(rules, "", "\t")
		os.MkdirAll(filepath.Dir(thisRef.options.PolicyFile), 0o755)
		if err := writeFile(thisRef.options.PolicyFile, data, 0o644); err != nil {
			thisRef.options.Log("warning", "the machine's rules for its users: "+err.Error())
		}
	}
	thisRef.changed()
	go thisRef.reconcile(context.Background())
}

// reconcile makes the machine what its rules say (spec 10.2): the fleet's
// sources added, the pinned versions installed and active (held), the
// required apps installed (kept updated: auto when the fleet says so),
// denied versions removed. It waits for the jobs it starts, then reports.
func (thisRef *Service) reconcile(ctx context.Context) {
	thisRef.reconciling.Lock()
	defer thisRef.reconciling.Unlock()
	rules := thisRef.machineRules()
	if rules == nil || !thisRef.options.System {
		return
	}
	thisRef.lock.Lock()
	have := map[string]bool{}
	for _, state := range thisRef.registries.Registries {
		have[state.ID] = true
	}
	thisRef.lock.Unlock()
	for _, source := range rules.Sources {
		if !have[source.ID] && rules.RegistryAllowed(source.ID) {
			if _, err := thisRef.AddRegistry(ctx, akapi.AddRegistryRequest{URL: source.URL, Key: source.Root}); err != nil {
				thisRef.options.Log("warning", fmt.Sprintf("the fleet's registry %s: %v", source.ID, err))
			}
		}
	}
	var jobs []akapi.Job
	installed := func(id string) *installedApp {
		thisRef.lock.Lock()
		defer thisRef.lock.Unlock()
		return thisRef.installed.Apps[id]
	}
	for _, pinned := range rules.Pinned {
		app := installed(pinned.App)
		if app == nil || app.Versions[pinned.Version] == nil {
			if job, err := thisRef.Install(ctx, akapi.InstallRequest{ID: pinned.App, Version: pinned.Version, Use: true}); err == nil {
				jobs = append(jobs, job)
			}
		}
	}
	if !rules.Expired { // an expired policy stops required installs (spec 10.2)
		for _, required := range rules.Required {
			if required.Scope == "user" || rules.PinnedVersion(required.App) != "" {
				continue
			}
			if installed(required.App) == nil {
				if job, err := thisRef.Install(ctx, akapi.InstallRequest{ID: required.App, Channel: required.Channel}); err == nil {
					jobs = append(jobs, job)
				}
			}
		}
	}
	thisRef.waitJobs(ctx, jobs)
	jobs = nil
	for _, pinned := range rules.Pinned {
		if app := installed(pinned.App); app != nil && app.Versions[pinned.Version] != nil {
			thisRef.switchTo(pinned.App, pinned.Version, false)
			thisRef.lock.Lock()
			app.Policy, app.Hold = akapi.PolicyHold, pinned.Version
			thisRef.save("installed.json")
			thisRef.lock.Unlock()
		}
	}
	if rules.Updates != nil && rules.Updates.Mode == "auto" {
		for _, required := range rules.Required {
			if app := installed(required.App); app != nil && rules.PinnedVersion(required.App) == "" && app.Policy != akapi.PolicyAuto {
				thisRef.SetPolicy(ctx, akapi.PolicyRequest{ID: required.App, Policy: akapi.PolicyAuto})
			}
		}
	}
	for _, denied := range rules.Deny {
		id, version, _ := strings.Cut(denied, "@")
		app := installed(id)
		if app == nil || version != "" && app.Versions[version] == nil {
			continue
		}
		if job, err := thisRef.Remove(ctx, akapi.RemoveRequest{ID: id, Version: version}); err == nil {
			jobs = append(jobs, job)
		}
	}
	thisRef.waitJobs(ctx, jobs)
	thisRef.report(ctx)
}

// waitJobs waits for jobs to end (10 minutes at most).
func (thisRef *Service) waitJobs(ctx context.Context, jobs []akapi.Job) {
	deadline := time.Now().Add(10 * time.Minute)
	for len(jobs) > 0 && time.Now().Before(deadline) && ctx.Err() == nil {
		running := false
		all, _ := thisRef.Jobs(ctx)
		for _, job := range jobs {
			for _, each := range all {
				if each.ID == job.ID && !each.Over() {
					running = true
				}
			}
		}
		if !running {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// inventory is what the machine has, for the fleet.
func (thisRef *Service) inventory() fleetapi.Inventory {
	thisRef.fleetLock.Lock()
	machine := thisRef.fleet.Machine
	var serial int64
	if thisRef.rules != nil {
		serial = thisRef.rules.Serial
	}
	thisRef.fleetLock.Unlock()
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	inventory := fleetapi.Inventory{Machine: machine, OS: thisRef.options.GOOS, Version: thisRef.options.OSVersion(), Arch: thisRef.options.GOARCH,
		Appkatalog: thisRef.options.Version, Serial: serial, Apps: []fleetapi.App{}, At: thisRef.stamp()}
	for _, id := range sortedKeys(thisRef.installed.Apps) {
		app := thisRef.installed.Apps[id]
		inventory.Apps = append(inventory.Apps, fleetapi.App{ID: id, Versions: installedVersions(app), Active: app.Active, Scope: "system", Policy: app.Policy})
	}
	return inventory
}

// report sends the inventory, when connected.
func (thisRef *Service) report(ctx context.Context) {
	thisRef.fleetLock.Lock()
	link := thisRef.fleetConn
	thisRef.fleetLock.Unlock()
	if link == nil {
		return
	}
	link.lock.Lock()
	fleet := link.fleet
	link.lock.Unlock()
	if fleet == nil {
		return
	}
	call, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := fleet.Report(call, thisRef.inventory()); err != nil {
		thisRef.options.Log("warning", "reporting to the fleet: "+err.Error())
		return
	}
	thisRef.fleetLock.Lock()
	thisRef.fleet.Contact = thisRef.stamp()
	thisRef.saveFleet()
	thisRef.fleetLock.Unlock()
}

// failed tells the fleet a job failed.
func (thisRef *Service) failed(job akapi.Job) {
	if !thisRef.options.System {
		return
	}
	thisRef.fleetLock.Lock()
	link, machine := thisRef.fleetConn, thisRef.fleet.Machine
	thisRef.fleetLock.Unlock()
	if link == nil {
		return
	}
	link.lock.Lock()
	fleet := link.fleet
	link.lock.Unlock()
	if fleet == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		fleet.Failed(ctx, fleetapi.Failure{Machine: machine, App: job.App, Version: job.Version, Phase: job.Phase, Error: job.Error, At: thisRef.stamp()})
	}()
}

func (thisRef *Service) wakeFleet() {
	thisRef.fleetLock.Lock()
	defer thisRef.fleetLock.Unlock()
	if thisRef.fleetConn != nil {
		select {
		case thisRef.fleetConn.wake <- struct{}{}:
		default:
		}
	}
}

// FleetLoop keeps the connection to the fleet while the machine is
// enrolled (the system daemon), until ctx ends: the policy state applied
// as it changes, a report at each connection and every report_every.
func (thisRef *Service) FleetLoop(ctx context.Context) {
	if !thisRef.options.System {
		return
	}
	link := &fleetLink{wake: make(chan struct{}, 1)}
	thisRef.fleetLock.Lock()
	thisRef.fleetConn = link
	thisRef.fleetLock.Unlock()
	if len(thisRef.fleet.Policy) > 0 {
		thisRef.applyPolicy(thisRef.fleet.Policy)
	}
	for ctx.Err() == nil {
		thisRef.fleetLock.Lock()
		state := thisRef.fleet
		thisRef.fleetLock.Unlock()
		if state.URL == "" {
			select {
			case <-ctx.Done():
				return
			case <-link.wake:
				continue
			}
		}
		err := thisRef.fleetSession(ctx, link, state)
		link.lock.Lock()
		link.fleet = nil
		if err != nil {
			link.problem = err.Error()
		}
		link.lock.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-link.wake:
		case <-time.After(30 * time.Second):
		}
	}
}

// fleetSession is one connection to the fleet, until it ends, ctx ends or
// the enrolment changes.
func (thisRef *Service) fleetSession(ctx context.Context, link *fleetLink, state fleetState) error {
	base, err := url.Parse(state.URL)
	if err != nil {
		return err
	}
	address := "wss://" + base.Host + fleetapi.ClientsPath
	pinned, err := pinnedConfig(state.Fingerprint)
	if err != nil {
		return err
	}
	session, cancel := context.WithCancel(ctx)
	defer cancel()
	options := client.Options{Address: address, Name: "appkatalogd", Version: thisRef.options.Version, Token: state.Token}
	options.Transport = append(options.Transport, tlsnet.Config(pinned))
	connection, err := client.Connect(session, options, client.OnState(fleetapi.PolicyEvent, func(_ context.Context, policy fleetapi.PolicyState) {
		thisRef.applyPolicy(policy.Policy)
	}))
	if err != nil {
		return fmt.Errorf("the fleet at %s: %w", address, err)
	}
	defer connection.Close()
	link.lock.Lock()
	link.fleet, link.problem = fleetapi.NewFleet(connection), ""
	link.lock.Unlock()
	thisRef.report(session)
	every := 6 * time.Hour
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-connection.Done():
			return errors.New("the fleet's connection ended")
		case <-link.wake:
			thisRef.fleetLock.Lock()
			same := thisRef.fleet.URL == state.URL && thisRef.fleet.Token == state.Token
			thisRef.fleetLock.Unlock()
			if !same {
				return nil
			}
		case <-time.After(every):
			thisRef.report(session)
		}
	}
}

// pinnedConfig trusts exactly the certificate pinned at enrolment.
func pinnedConfig(fingerprint string) (*tls.Config, error) {
	want, ok := strings.CutPrefix(fingerprint, "sha256:")
	if !ok {
		return nil, fmt.Errorf("no pinned certificate")
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true, VerifyConnection: func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 {
			return errors.New("no certificate")
		}
		sum := sha256.Sum256(state.PeerCertificates[0].Raw)
		if hex.EncodeToString(sum[:]) != want {
			return errors.New("the fleet's certificate is not the one pinned at enrolment")
		}
		return nil
	}}, nil
}

// fleetSources adds, in a user's daemon, the fleet's registries its
// machine's group may use (the system daemon adds them in reconcile).
func (thisRef *Service) fleetSources(ctx context.Context) {
	rules := thisRef.machineRules()
	if rules == nil || thisRef.options.System {
		return
	}
	thisRef.lock.Lock()
	have := map[string]bool{}
	for _, state := range thisRef.registries.Registries {
		have[state.ID] = true
	}
	thisRef.lock.Unlock()
	for _, source := range rules.Sources {
		if !have[source.ID] && rules.RegistryAllowed(source.ID) {
			if _, err := thisRef.AddRegistry(ctx, akapi.AddRegistryRequest{URL: source.URL, Key: source.Root}); err != nil {
				thisRef.options.Log("warning", fmt.Sprintf("the fleet's registry %s: %v", source.ID, err))
			}
		}
	}
}
