package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/codemodify/appkatalog/akapi"
)

// The words the list and the details window show, the same as the page's
// (spec 6.2, 6.4): sizes, the phases of a job, the badges, the order.

// sizeText is a size as the page writes it: "3 MB", "8.1 MB", "1.4 GB",
// "310 MB" (powers of 1000, one decimal under 10).
func sizeText(bytes int64) string {
	value, unit := unitOf(bytes)
	if unit == "bytes" {
		return strconv.FormatInt(bytes, 10) + " bytes"
	}
	return number(float64(bytes)/value) + " " + unit
}

// unitOf is the unit a size is written in, and its size.
func unitOf(bytes int64) (float64, string) {
	switch {
	case bytes >= 1e9:
		return 1e9, "GB"
	case bytes >= 1e6:
		return 1e6, "MB"
	case bytes >= 1e3:
		return 1e3, "KB"
	}
	return 1, "bytes"
}

// number is a value with one decimal under 10 ("8.1", "3"), none from 10.
func number(value float64) string {
	if value >= 10 {
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	text := strconv.FormatFloat(value, 'f', 1, 64)
	return strings.TrimSuffix(text, ".0")
}

// ofText is "8.1 of 24 MB": done in the total's unit.
func ofText(done, total int64) string {
	value, unit := unitOf(total)
	if unit == "bytes" {
		return fmt.Sprintf("%d of %d bytes", done, total)
	}
	return number(float64(done)/value) + " of " + number(float64(total)/value) + " " + unit
}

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
	if row.Policy == akapi.PolicyHold && row.Hold != "" {
		made = append(made, badge{text: "Held at " + row.Hold})
	}
	if has("source-unavailable") {
		made = append(made, badge{text: "source unavailable"})
	}
	if has("registry-expired") {
		made = append(made, badge{text: "registry expired", warn: true})
	}
	return made
}

// badge is a word on a row.
type badge struct {
	text string
	warn bool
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

// group is a row's place in the order: installed with an update first,
// then installed, then the rest (spec 6.2).
func group(row akapi.Row) int {
	switch {
	case len(row.Installed) > 0 && row.Update:
		return 0
	case len(row.Installed) > 0:
		return 1
	}
	return 2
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
// searching, then by group, each by title (then ID: two apps of one name
// from two publishers).
func sortRows(rows []akapi.Row, words string) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if ma, mb := matchOf(a, words), matchOf(b, words); ma != mb {
			return ma < mb
		}
		if ga, gb := group(a), group(b); ga != gb {
			return ga < gb
		}
		if ta, tb := strings.ToLower(a.Title), strings.ToLower(b.Title); ta != tb {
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

// installCommand is the command that installs an app from a terminal.
func installCommand(id string) string { return "appkatalog install " + id }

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

// keyText is the publisher key's state in words (spec 6.4).
func keyText(details akapi.Details) string {
	trust := details.Trust
	switch {
	case details.Key == "changed" || trust.Changed != nil:
		return "The publisher's key changed without a signed rotation: updates stop until you accept the new key."
	case trust.ID == "":
		return "Key not pinned yet: pinned at the first install."
	case trust.Vouched != "":
		return "Key vouched by " + trust.Vouched + ", pinned " + shortDate(trust.Pinned)
	}
	return "Key verified at " + details.Publisher + ", pinned " + shortDate(trust.Pinned)
}
