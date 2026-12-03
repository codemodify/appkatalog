package main

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/codemodify/appkatalog/akapi"
	sizes "github.com/codemodify/appkatalog/internal/size"
)

// The words the list and the details window show, the same as the page's
// (spec 6.2, 6.4): sizes, the phases of a job, the badges, the order.

// sizeText is a size as every UI writes it: "3 MB", "8.1 MB", "1.4 GB"
// (powers of 1000, internal/size).
func sizeText(bytes int64) string { return sizes.Text(bytes) }

// ofText is "8.1 of 24 MB": done in the total's unit.
func ofText(done, total int64) string { return sizes.Of(done, total) }

// phaseText is a running job's phase in words (spec 6.2): "Resolving",
// "Downloading 8.1 of 24 MB", "Checking", "Unpacking", "Linking".
func phaseText(job akapi.Job) string {
	if job.Kind == "remove" && !job.Over() {
		return "Removing"
	}
	switch job.Phase {
	case akapi.PhaseQueued:
		return "Waiting"
	case akapi.PhaseResolve:
		return "Resolving"
	case akapi.PhaseDownload:
		if job.Total > 0 {
			return "Downloading " + ofText(job.Done, job.Total)
		}
		return "Downloading"
	case akapi.PhaseVerify:
		return "Checking"
	case akapi.PhaseUnpack:
		return "Unpacking"
	case akapi.PhaseLink:
		return "Linking"
	case akapi.PhaseDone:
		return "Done"
	case akapi.PhaseCancelled:
		return "Cancelled"
	case akapi.PhaseFailed:
		return "Failed"
	}
	return job.Phase
}

// progressOf is how far a job is, 0 to 1: the download's share while it
// downloads, the phase's place in the pipeline otherwise.
func progressOf(job akapi.Job) float64 {
	steps := map[string]float64{akapi.PhaseQueued: 0, akapi.PhaseResolve: 0.02, akapi.PhaseVerify: 0.85, akapi.PhaseUnpack: 0.9, akapi.PhaseLink: 0.97, akapi.PhaseDone: 1}
	if job.Phase == akapi.PhaseDownload {
		if job.Total <= 0 {
			return 0.05
		}
		return 0.05 + 0.8*float64(job.Done)/float64(job.Total)
	}
	return steps[job.Phase]
}

// failureText is the red line under a failed row: what failed, then why.
func failureText(job akapi.Job) string {
	what := map[string]string{"install": "Install", "update": "Update", "remove": "Remove"}[job.Kind]
	if what == "" {
		what = "The job"
	}
	if job.Refused {
		return what + " refused: " + job.Error
	}
	return what + " failed: " + job.Error
}

// badges are a row's badges in words (spec 6.2: text, not colour alone),
// each with whether it is a warning (drawn red).
func badges(row akapi.Row) []badge {
	var made []badge
	has := func(mark string) bool {
		for _, each := range row.Marks {
			if each == mark {
				return true
			}
		}
		return false
	}
	if row.Approved {
		made = append(made, badge{text: "Approved"})
	}
	if has("yanked") {
		made = append(made, badge{text: "Withdrawn"})
	}
	if has("revoked") {
		made = append(made, badge{text: "Dangerous", warn: true})
	}
	if has("key-changed") {
		made = append(made, badge{text: "Key changed", warn: true})
	}
	if has("system") {
		made = append(made, badge{text: "Installed for everyone"})
	}
	if has("required") {
		made = append(made, badge{text: "Required by your organisation"})
	}
	if has("org-pinned") {
		made = append(made, badge{text: "Pinned by your organisation at " + row.Hold})
	} else if row.Policy == akapi.PolicyHold && row.Hold != "" {
		made = append(made, badge{text: "Held at " + row.Hold})
	}
	if has("source-unavailable") {
		made = append(made, badge{text: "source unavailable"})
	}
	if has("registry-expired") {
		made = append(made, badge{text: "registry expired", warn: true})
	}
	if row.Runtime { // spec 2.5: apps need it, nobody runs it
		made = append(made, badge{text: "Runtime"})
		if len(row.NeededBy) > 0 {
			made = append(made, badge{text: "Needed by " + strings.Join(row.NeededBy, ", ")})
		}
	}
	return made
}

// requiresText is a runtime's or an app's line on its needs (spec 2.5),
// the page's words; "" for an app needing none.
func requiresText(row akapi.Row) string {
	switch {
	case row.Runtime && len(row.NeededBy) > 0:
		return "A runtime: apps need it, nobody runs it. Needed by " + strings.Join(row.NeededBy, ", ") + ": it goes when they do."
	case row.Runtime:
		return "A runtime: apps need it, nobody runs it. Nothing installed needs it."
	case len(row.Requires) > 0:
		return "Needs " + strings.Join(row.Requires, ", ") + ", installed with it once for every app needing it."
	}
	return ""
}

// badge is a word on a row.
type badge struct {
	text string
	warn bool
}

// required says the machine's fleet policy requires the app, or it is
// installed for everyone (an administrator's): Remove… is not offered (the
// daemon refuses it anyway).
func required(row akapi.Row) bool {
	for _, mark := range row.Marks {
		if mark == "required" || mark == "system" {
			return true
		}
	}
	return row.Runtime && len(row.NeededBy) > 0 // goes with the last app needing it (spec 2.5)
}

// dangerous says a version the user has was marked dangerous.
func dangerous(row akapi.Row) bool {
	for _, mark := range row.Marks {
		if mark == "revoked" {
			return true
		}
	}
	return false
}

// matchOf is how well a row matches the words searched: the title
// beginning with them first, then the title holding them, then the ID.
func matchOf(row akapi.Row, words string) int {
	words = strings.ToLower(strings.TrimSpace(words))
	if words == "" {
		return 0
	}
	title := strings.ToLower(row.Title)
	switch {
	case strings.HasPrefix(title, words):
		return 0
	case strings.Contains(title, words):
		return 1
	case strings.Contains(strings.ToLower(row.ID), words):
		return 2
	}
	return 3
}

// sortRows orders the rows as the list shows them: by match quality while
// searching, then by title (then ID: two apps of one name from two
// publishers). An app's state (installed, an update) never moves it: the
// order stays the same across install, update and remove (the owner,
// 2026-12-03; the page's web/src/words.ts sortRows the same).
func sortRows(rows []akapi.Row, words string) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if ma, mb := matchOf(a, words), matchOf(b, words); ma != mb {
			return ma < mb
		}
		if ta, tb := strings.ToLower(titleOf(a)), strings.ToLower(titleOf(b)); ta != tb {
			return ta < tb
		}
		return a.ID < b.ID
	})
}

// titleOf is a row's title, its ID where it has none.
func titleOf(row akapi.Row) string {
	if row.Title != "" {
		return row.Title
	}
	return row.ID
}

// detailsTitle is the details' title (the owner, 2026-11-25): "App Katalog
// - <app> - <publisher>", as the page's (web/src/words.ts detailsTitle).
func detailsTitle(row akapi.Row) string {
	publisher := row.PublisherName
	if publisher == "" {
		publisher = row.Publisher
	}
	return "App Katalog - " + titleOf(row) + " - " + publisher
}

// policyWords are the update policies as Versions offers them.
func policyWords(hold string) []string {
	held := "Hold at the active version"
	if hold != "" {
		held = "Hold at " + hold
	}
	return []string{"Tell me", "Install automatically", held}
}

// policyIndex is a policy's place among policyWords.
func policyIndex(policy string) int {
	switch policy {
	case akapi.PolicyAuto:
		return 1
	case akapi.PolicyHold:
		return 2
	}
	return 0
}

// policies are the policies by their place among policyWords.
var policies = []string{akapi.PolicyNotify, akapi.PolicyAuto, akapi.PolicyHold}

// permissionWords are the permissions a manifest declares, in words
// (spec 6.4: "Asks for: network, all your files, ...").
var permissionWords = map[string]string{
	"network":       "network",
	"files-home":    "your home folder's files",
	"files-all":     "all your files",
	"camera":        "the camera",
	"microphone":    "the microphone",
	"location":      "your location",
	"screen":        "the screen",
	"notifications": "notifications",
	"autostart":     "start at login",
	"devices":       "devices",
	"system":        "the system's settings",
	"admin":         "administrator rights",
}

// permissionsText is "Asks for: network, your home folder's files".
func permissionsText(permissions []string) string {
	if len(permissions) == 0 {
		return "Asks for nothing"
	}
	words := make([]string, len(permissions))
	for index, permission := range permissions {
		if word, ok := permissionWords[permission]; ok {
			words[index] = word
		} else {
			words[index] = strings.ReplaceAll(permission, "-", " ")
		}
	}
	return "Asks for: " + strings.Join(words, ", ")
}

// versionState is a version's state in words (spec 6.4): Active,
// Installed, Withdrawn, Dangerous; nothing for one only available.
func versionState(version akapi.VersionInfo) []string {
	var words []string
	switch version.State {
	case "active":
		words = append(words, "Active")
	case "installed":
		words = append(words, "Installed")
	}
	if version.Yanked {
		words = append(words, "Withdrawn")
	}
	if version.Revoked != "" {
		words = append(words, "Dangerous")
	}
	if version.Approved {
		words = append(words, "Approved")
	}
	if !version.Runs {
		words = append(words, "not for this machine")
	}
	return words
}

// installCommand is the command that installs an app from a terminal,
// with appk, the short name appkatalog installs beside its own.
func installCommand(id string) string { return "appk install " + id }

// promptGlyph stands before an install command: a terminal's prompt.
const promptGlyph = "$"

// storageText is the storage footer's text (spec 6.2).
func storageText(storage akapi.Storage) string {
	return "Apps " + sizeText(storage.Apps) + " (old versions " + sizeText(storage.Old) + ") · Cache " + sizeText(storage.Cache)
}

// shortDate is the date of an RFC 3339 time ("2026-11-18").
func shortDate(text string) string {
	if len(text) >= 10 {
		return text[:10]
	}
	return text
}

// licenceName is a licence as people read it: a LicenseRef-* identifier
// without its prefix, its dashes as spaces; SPDX-listed IDs and
// expressions as they are (as the page's licenceName).
func licenceName(spdx string) string {
	words := strings.Fields(spdx)
	for index, word := range words {
		if name, ok := strings.CutPrefix(word, "LicenseRef-"); ok {
			words[index] = strings.ReplaceAll(name, "-", " ")
		}
	}
	return strings.Join(words, " ")
}

// keyShort is a key ID's short form (its first 8 characters).
func keyShort(id string) string {
	if len([]rune(id)) > 10 {
		return string([]rune(id)[:8]) + "…"
	}
	return id
}

// trustReason is why the publisher's status is what it is, in a few
// technical words (as the page's trustReason): "proven", or what stops
// it.
func trustReason(details akapi.Details) string {
	trust := details.Trust
	switch {
	case details.Key == "changed" || trust.Changed != nil:
		return "key changed, no signed rotation"
	case slices.ContainsFunc(trust.Keys, func(key akapi.Key) bool { return key.Revoked != "" }):
		return "key revoked"
	case trust.ProofError != "":
		return trust.ProofError
	case trust.Checked == "":
		return "proof not checked yet"
	case trust.KeyMissing:
		return "key not in proof"
	case trust.ID == "":
		return "key not pinned yet"
	}
	return "proven"
}

// proven is whether the publisher's keys were proven by its proof
// location.
func proven(details akapi.Details) bool { return trustReason(details) == "proven" }

// proofResult is what reading the proof location gave.
func proofResult(details akapi.Details) string {
	switch trust := details.Trust; {
	case trust.ProofError != "":
		return trust.ProofError
	case trust.Checked != "":
		return "read " + shortDate(trust.Checked)
	}
	return "not checked yet"
}

// levelName is a level as the badge says it (as the page's): "Green",
// "Gold", "Platinum" (spec 3.2a); "" for none.
func levelName(level string) string {
	if level == "" {
		return ""
	}
	return strings.ToUpper(level[:1]) + level[1:]
}

// levelTip is what a level means, in plain words: "Proven in 2 places".
func levelTip(proven int) string {
	if proven == 1 {
		return "Proven in 1 place"
	}
	return "Proven in " + strconv.Itoa(proven) + " places"
}

// placeResult is what a further place gave, in plain words (as the
// page's).
func placeResult(place akapi.Place) string {
	switch place.State {
	case "proven":
		if place.Checked != "" {
			return "proven, read " + shortDate(place.Checked)
		}
		return "proven"
	case "same owner":
		return "proven, the same owner as " + place.SameAs + ": counted once"
	case "failed":
		if place.Problem == "" {
			return "does not count: failed"
		}
		return "does not count: " + place.Problem
	}
	return "not checked yet"
}

// licenceURL is where a licence's text is: the package's license.url, or
// the SPDX list's page for a listed ID (a single ID, not a LicenseRef-*);
// "" for none.
func licenceURL(spdx, url string) string {
	if url != "" {
		return url
	}
	if spdx == "" || strings.HasPrefix(spdx, "LicenseRef-") || strings.ContainsAny(spdx, " ()") {
		return ""
	}
	return "https://spdx.org/licenses/" + spdx + ".html"
}

// userRegistries are the registries the person's lists show: never the
// edition's own, built in (appkatalog.net, the platform; the owner,
// 2026-12-03), as the page's (web/src/words.ts).
func userRegistries(registries []akapi.Registry) []akapi.Registry {
	shown := make([]akapi.Registry, 0, len(registries))
	for _, registry := range registries {
		if !registry.BuiltIn {
			shown = append(shown, registry)
		}
	}
	return shown
}

// aboutText is About's line on App Katalog itself: its version and update
// (the page's aboutText).
func aboutText(self akapi.SelfInfo) string {
	version := "App Katalog " + self.Version
	switch {
	case self.Job != "":
		return version + ": updating to " + self.Latest
	case self.Update && self.Held:
		return version + ": " + self.Latest + " is out, updates held"
	case self.Update:
		return version + ": " + self.Latest + " is out (appkatalog self update)"
	case self.Latest != "":
		return version + ": up to date"
	}
	return version
}

// runtimesText is About's runtimes line: "Runtimes: CEF 156.0.28, used by App Katalog".
func runtimesText(self akapi.SelfInfo) string {
	var parts []string
	for _, runtime := range self.Runtimes {
		part := titleOrID(runtime.Title, runtime.ID) + " " + runtime.Version
		if len(runtime.NeededBy) > 0 {
			part += ", used by " + strings.Join(runtime.NeededBy, ", ")
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return ""
	}
	return "Runtimes: " + strings.Join(parts, "; ")
}

func titleOrID(title, id string) string {
	if title != "" {
		return title
	}
	return id
}
