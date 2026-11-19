package format

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/sign"
)

// KindFleetPolicy is a fleet's policy (spec 10.2).
const KindFleetPolicy = "appkatalog/fleet-policy"

// MaxPolicy bounds a fleet policy.
const MaxPolicy = 1 << 20

// FleetPolicy is a signed fleet policy as received.
type FleetPolicy struct {
	Signed     Raw              `json:"signed"`
	Signatures []sign.Signature `json:"signatures"`
}

// FleetPolicyBody is a fleet policy's signed member.
type FleetPolicyBody struct {
	Kind    string `json:"kind"`
	Fleet   string `json:"fleet"`
	Serial  int64  `json:"serial"`
	Issued  string `json:"issued"`
	Expires string `json:"expires"`
	// Sources are registries the fleet adds to its machines, by their root
	// keys (filled in: spec 10.2's registries name them by ID).
	Sources     []FleetSource         `json:"sources,omitempty"`
	Groups      map[string]FleetGroup `json:"groups"`
	ReportEvery string                `json:"report_every,omitempty"`
}

// FleetSource is a registry a fleet adds.
type FleetSource struct {
	ID   string `json:"id"`
	URL  string `json:"url"`
	Root string `json:"root"`
}

// FleetGroup is a machine group's rules; a member a group gives replaces
// "*"'s.
type FleetGroup struct {
	Registries   []string        `json:"registries,omitempty"`
	Allow        *FleetAllow     `json:"allow,omitempty"`
	Deny         *FleetDeny      `json:"deny,omitempty"`
	Required     []FleetRequired `json:"required,omitempty"`
	Pinned       []FleetPinned   `json:"pinned,omitempty"`
	UserInstalls string          `json:"user_installs,omitempty"`
	Vouched      string          `json:"vouched,omitempty"`
	Updates      *FleetUpdates   `json:"updates,omitempty"`
}

// FleetAllow is what may be installed: empty lists, anything.
type FleetAllow struct {
	Publishers []string `json:"publishers"`
	Apps       []string `json:"apps"`
}

// FleetDeny is what is never installed (and removed: "remove" advice).
type FleetDeny struct {
	Apps []string `json:"apps"`
}

// FleetRequired is an app installed and kept updated.
type FleetRequired struct {
	App     string `json:"app"`
	Channel string `json:"channel,omitempty"`
	// Scope is "system" (the system daemon installs it) or "user".
	Scope string `json:"scope,omitempty"`
}

// FleetPinned is an app held at exactly one version.
type FleetPinned struct {
	App     string `json:"app"`
	Version string `json:"version"`
}

// FleetUpdates says when auto updates run.
type FleetUpdates struct {
	Mode      string `json:"mode"`
	Window    string `json:"window,omitempty"`
	LocalTime bool   `json:"local_time,omitempty"`
}

// ParseFleetPolicy reads a fleet policy, verifies it with the fleet's key
// (pinned at enrolment) and checks its rules; now judges its expiry, which
// the caller decides about (spec 10.2: an expired policy keeps its rules
// but stops required installs): expired says so.
func ParseFleetPolicy(data []byte, key sign.Public, now time.Time) (FleetPolicyBody, bool, error) {
	var policy FleetPolicy
	var body FleetPolicyBody
	if len(data) > MaxPolicy {
		return body, false, invalid("policy", "larger than %d bytes", MaxPolicy)
	}
	if err := Decode("policy", data, &policy); err != nil {
		return body, false, err
	}
	signed := false
	for _, signature := range policy.Signatures {
		if signature.Key == key.ID && sign.Verify(key, sign.FleetPolicy, policy.Signed, signature) == nil {
			signed = true
		}
	}
	if !signed {
		return body, false, fmt.Errorf("%w: the policy is not signed by the fleet's key %s", sign.ErrSignature, key.ID)
	}
	if err := signedMember("policy.signed", policy.Signed, &body); err != nil {
		return body, false, err
	}
	if err := CheckFleetPolicy(body); err != nil {
		return body, false, err
	}
	expires, _ := ParseTime("policy.expires", body.Expires)
	return body, !now.Before(expires), nil
}

// CheckFleetPolicy checks a policy's rules.
func CheckFleetPolicy(body FleetPolicyBody) error {
	if body.Kind != KindFleetPolicy {
		return invalid("policy.kind", "%q, not %q", body.Kind, KindFleetPolicy)
	}
	if err := CheckSlug("policy.fleet", body.Fleet); err != nil {
		return err
	}
	if body.Serial < 1 {
		return invalid("policy.serial", "%d: a serial is 1 or more", body.Serial)
	}
	if _, err := ParseTime("policy.issued", body.Issued); err != nil {
		return err
	}
	if _, err := ParseTime("policy.expires", body.Expires); err != nil {
		return err
	}
	if body.ReportEvery != "" {
		if every, err := time.ParseDuration(body.ReportEvery); err != nil || every < time.Minute {
			return invalid("policy.report_every", "%q: a duration of a minute or more", body.ReportEvery)
		}
	}
	for i, source := range body.Sources {
		field := fmt.Sprintf("policy.sources[%d]", i)
		if err := CheckRegistryID(field+".id", source.ID); err != nil {
			return err
		}
		if !strings.HasPrefix(source.URL, "https://") && !strings.HasPrefix(source.URL, "file://") {
			return invalid(field+".url", "%q: https:// or file://", source.URL)
		}
		if _, err := sign.ParseIDPublic(source.Root); err != nil {
			return invalid(field+".root", "%v", err)
		}
	}
	for name, group := range body.Groups {
		field := "policy.groups." + name
		if name != "*" {
			if err := CheckSlug(field, name); err != nil {
				return err
			}
		}
		if group.Allow != nil {
			for _, publisher := range group.Allow.Publishers {
				if err := CheckPublisherID(publisher); err != nil {
					return fmt.Errorf("%s.allow: %w", field, err)
				}
			}
			for _, app := range group.Allow.Apps {
				if err := CheckAppID(app); err != nil {
					return fmt.Errorf("%s.allow: %w", field, err)
				}
			}
		}
		if group.Deny != nil {
			for _, app := range group.Deny.Apps {
				id, version, _ := strings.Cut(app, "@")
				if err := CheckAppID(id); err != nil {
					return fmt.Errorf("%s.deny: %w", field, err)
				}
				if version != "" {
					if err := CheckVersion(version); err != nil {
						return fmt.Errorf("%s.deny: %w", field, err)
					}
				}
			}
		}
		for _, required := range group.Required {
			if err := CheckAppID(required.App); err != nil {
				return fmt.Errorf("%s.required: %w", field, err)
			}
			if required.Channel != "" {
				if err := CheckSlug(field+".required.channel", required.Channel); err != nil {
					return err
				}
			}
			if required.Scope != "" && required.Scope != "system" && required.Scope != "user" {
				return invalid(field+".required.scope", "%q: system or user", required.Scope)
			}
		}
		for _, pinned := range group.Pinned {
			if err := CheckAppID(pinned.App); err != nil {
				return fmt.Errorf("%s.pinned: %w", field, err)
			}
			if err := CheckVersion(pinned.Version); err != nil {
				return fmt.Errorf("%s.pinned: %w", field, err)
			}
		}
		if !slices.Contains([]string{"", "allowed", "allowed-only", "none"}, group.UserInstalls) {
			return invalid(field+".user_installs", "%q: allowed, allowed-only or none", group.UserInstalls)
		}
		if group.Vouched != "" && group.Vouched != "off" && group.Vouched != "fallback" {
			return invalid(field+".vouched", "%q: off or fallback", group.Vouched)
		}
		if group.Updates != nil && group.Updates.Mode != "notify" && group.Updates.Mode != "auto" {
			return invalid(field+".updates.mode", "%q: notify or auto", group.Updates.Mode)
		}
		if group.Updates != nil && group.Updates.Window != "" {
			if _, _, err := parseWindow(group.Updates.Window); err != nil {
				return invalid(field+".updates.window", "%v", err)
			}
		}
		for _, id := range group.Registries {
			if err := CheckRegistryID(field+".registries", id); err != nil {
				return err
			}
		}
	}
	return nil
}

// parseWindow reads "HH:MM-HH:MM" as minutes of the day; the end may be
// before the start (a window across midnight).
func parseWindow(text string) (int, int, error) {
	from, to, ok := strings.Cut(text, "-")
	if !ok {
		return 0, 0, fmt.Errorf("%q: HH:MM-HH:MM", text)
	}
	minutes := func(clock string) (int, error) {
		parsed, err := time.Parse("15:04", strings.TrimSpace(clock))
		if err != nil {
			return 0, fmt.Errorf("%q: HH:MM-HH:MM", text)
		}
		return parsed.Hour()*60 + parsed.Minute(), nil
	}
	start, err := minutes(from)
	if err != nil {
		return 0, 0, err
	}
	end, err := minutes(to)
	if err != nil {
		return 0, 0, err
	}
	if start == end {
		return 0, 0, fmt.Errorf("%q: an empty window", text)
	}
	return start, end, nil
}

// UpdateWait is how long automatic updates wait at now: 0 inside the
// window (or with none), else until it opens (spec 10.2: the window is
// UTC unless local_time).
func (thisRef FleetRules) UpdateWait(now time.Time) time.Duration {
	if thisRef.Updates == nil || thisRef.Updates.Window == "" {
		return 0
	}
	start, end, err := parseWindow(thisRef.Updates.Window)
	if err != nil {
		return 0
	}
	if !thisRef.Updates.LocalTime {
		now = now.UTC()
	}
	minute := now.Hour()*60 + now.Minute()
	inside := start < end && minute >= start && minute < end || start > end && (minute >= start || minute < end)
	if inside {
		return 0
	}
	wait := (start - minute + 24*60) % (24 * 60)
	return time.Duration(wait)*time.Minute - time.Duration(now.Second())*time.Second
}

// RegistryAllowed is whether the machine's group lets it use a registry:
// any, when the rules name none.
func (thisRef FleetRules) RegistryAllowed(id string) bool {
	return thisRef.Registries == nil || slices.Contains(thisRef.Registries, id)
}

// FleetRules are a machine's rules: the "*" group's, each member a
// machine's group gives replacing it (the groups in order, the last
// giving a member winning).
type FleetRules struct {
	Fleet        string          `json:"fleet"`
	Serial       int64           `json:"serial"`
	Expired      bool            `json:"expired,omitempty"`
	Registries   []string        `json:"registries,omitempty"`
	Allow        *FleetAllow     `json:"allow,omitempty"`
	Deny         []string        `json:"deny,omitempty"`
	Required     []FleetRequired `json:"required,omitempty"`
	Pinned       []FleetPinned   `json:"pinned,omitempty"`
	UserInstalls string          `json:"user_installs,omitempty"`
	Vouched      string          `json:"vouched,omitempty"`
	Updates      *FleetUpdates   `json:"updates,omitempty"`
	Sources      []FleetSource   `json:"sources,omitempty"`
}

// RulesFor are a machine's rules in its groups.
func (thisRef FleetPolicyBody) RulesFor(groups []string, expired bool) FleetRules {
	rules := FleetRules{Fleet: thisRef.Fleet, Serial: thisRef.Serial, Expired: expired, Sources: thisRef.Sources}
	apply := func(group FleetGroup) {
		if group.Registries != nil {
			rules.Registries = group.Registries
		}
		if group.Allow != nil {
			rules.Allow = group.Allow
		}
		if group.Deny != nil {
			rules.Deny = group.Deny.Apps
		}
		if group.Required != nil {
			rules.Required = group.Required
		}
		if group.Pinned != nil {
			rules.Pinned = group.Pinned
		}
		if group.UserInstalls != "" {
			rules.UserInstalls = group.UserInstalls
		}
		if group.Vouched != "" {
			rules.Vouched = group.Vouched
		}
		if group.Updates != nil {
			rules.Updates = group.Updates
		}
	}
	if group, ok := thisRef.Groups["*"]; ok {
		apply(group)
	}
	for _, name := range groups {
		if group, ok := thisRef.Groups[name]; ok && name != "*" {
			apply(group)
		}
	}
	return rules
}

// Denied says why the rules refuse app's version, "" when they do not:
// denied, or not allowed (when an allow list is given).
func (thisRef FleetRules) Denied(app, version string, user bool) string {
	for _, denied := range thisRef.Deny {
		if denied == app || version != "" && denied == app+"@"+version {
			return "your organisation's policy denies " + denied
		}
	}
	if user && thisRef.UserInstalls == "none" {
		return "your organisation's policy allows no installs by users on this machine"
	}
	allowListed := thisRef.Allow != nil && (len(thisRef.Allow.Apps) > 0 || len(thisRef.Allow.Publishers) > 0)
	if allowListed || user && thisRef.UserInstalls == "allowed-only" {
		publisher, _, _ := SplitAppID(app)
		if thisRef.Allow == nil || !slices.Contains(thisRef.Allow.Apps, app) && !slices.Contains(thisRef.Allow.Publishers, publisher) {
			return "your organisation's policy does not allow " + app
		}
	}
	return ""
}

// PinnedVersion is the version the rules pin app at, "" when none.
func (thisRef FleetRules) PinnedVersion(app string) string {
	for _, pinned := range thisRef.Pinned {
		if pinned.App == app {
			return pinned.Version
		}
	}
	return ""
}

// IsRequired is whether the rules require app.
func (thisRef FleetRules) IsRequired(app string) bool {
	for _, required := range thisRef.Required {
		if required.App == app {
			return true
		}
	}
	return false
}
