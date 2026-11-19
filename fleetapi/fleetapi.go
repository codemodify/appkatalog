// Package fleetapi is the contract between appkatalog-fleet, a company's
// control server (spec 10), and the machines' system daemons in client
// mode (4.7): enrolment over HTTPS with a one-time code, then one wss://
// connection per machine (its token, the fleet's certificate pinned) on
// which the fleet keeps the signed policy as a state and the machine
// reports what is installed and what failed. Admin is the fleet's own
// administration, on a Unix socket on the fleet's machine.
//
//	go generate ./fleetapi
package fleetapi

import (
	"context"
	"encoding/json"

	"goframework.io/app-spec/protocol"
)

//go:generate go run goframework.io/app-plugin/stub Fleet
//go:generate go run goframework.io/app-plugin/stub Admin

// Version is the API's version.
const Version = "0.1.0"

// EnrolPath is the enrolment's HTTPS path; ClientsPath the machines'
// WebSocket's.
const (
	EnrolPath   = "/api/v1/enrol"
	ClientsPath = "/fleet/clients"
	PolicyPath  = "/policy.json"
)

// PolicyEvent is the fleet's signed policy (a state: a machine gets the
// newest at each connection and each push, so changes apply in seconds).
const PolicyEvent = "fleet.policy"

// PolicyState is PolicyEvent's state.
type PolicyState struct {
	Policy json.RawMessage `json:"policy"`
}

// FleetStates are the states the fleet keeps.
var FleetStates = protocol.States{PolicyEvent: PolicyState{}}

// Fleet is offered by the fleet to its machines.
type Fleet interface {
	// Report is the machine's inventory (spec 10.3).
	Report(ctx context.Context, inventory Inventory) error
	// Failed is a job that failed on the machine.
	Failed(ctx context.Context, failure Failure) error
}

// Inventory is what a machine has.
type Inventory struct {
	// Machine is its ID, random, made at enrolment (never the host name).
	Machine string `json:"machine"`
	OS      string `json:"os"`
	Version string `json:"os_version,omitempty"`
	Arch    string `json:"arch"`
	// Appkatalog is appkatalogd's version; Serial the policy's applied.
	Appkatalog string `json:"appkatalog"`
	Serial     int64  `json:"serial"`
	Apps       []App  `json:"apps"`
	At         string `json:"at"`
}

// App is an installed app.
type App struct {
	ID       string   `json:"id"`
	Versions []string `json:"versions"`
	Active   string   `json:"active"`
	Scope    string   `json:"scope"`
	Policy   string   `json:"policy,omitempty"`
}

// Failure is a job that failed.
type Failure struct {
	Machine string `json:"machine"`
	App     string `json:"app"`
	Version string `json:"version,omitempty"`
	Phase   string `json:"phase"`
	Error   string `json:"error"`
	At      string `json:"at"`
}

// EnrolRequest is a machine joining with a one-time code.
type EnrolRequest struct {
	Code string `json:"code"`
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

// EnrolAnswer is what a machine gets: its ID and token (0600 in its
// state), its groups, the fleet's policy key and signed policy.
type EnrolAnswer struct {
	Machine string          `json:"machine"`
	Token   string          `json:"token"`
	Groups  []string        `json:"groups"`
	Key     string          `json:"key"`
	Policy  json.RawMessage `json:"policy,omitempty"`
}

// Admin is the fleet's administration, offered on the fleet machine's
// Unix socket (appkatalog-fleet's commands).
type Admin interface {
	// NewCode makes a one-time enrolment code for a group.
	NewCode(ctx context.Context, request CodeRequest) (Code, error)
	// Machines are the machines enrolled.
	Machines(ctx context.Context, filter MachineFilter) ([]Machine, error)
	// Machine is one machine.
	Machine(ctx context.Context, id string) (Machine, error)
	// Push publishes a signed policy (its signature checked first) to
	// every machine.
	Push(ctx context.Context, policy json.RawMessage) (Pushed, error)
}

// CodeRequest asks for an enrolment code.
type CodeRequest struct {
	Groups []string `json:"groups"`
}

// Code is a one-time enrolment code, good for a day.
type Code struct {
	Code    string `json:"code"`
	Expires string `json:"expires"`
	// Key is the fleet's policy key, <id>:ed25519:<key>, for join's --key.
	Key string `json:"key"`
}

// MachineFilter narrows Machines.
type MachineFilter struct {
	Group   string `json:"group,omitempty"`
	Failing bool   `json:"failing,omitempty"`
}

// Machine is a machine as the fleet knows it.
type Machine struct {
	ID        string    `json:"id"`
	Groups    []string  `json:"groups"`
	Enrolled  string    `json:"enrolled"`
	Contact   string    `json:"contact,omitempty"`
	Inventory Inventory `json:"inventory"`
	Failures  []Failure `json:"failures,omitempty"`
}

// Pushed says what was pushed.
type Pushed struct {
	Serial   int64 `json:"serial"`
	Machines int   `json:"machines"`
}
