// node --test src/: the page's words, the same as the terminal UI's.
import { test } from "node:test";
import assert from "node:assert/strict";
import type { Details, Job, Row } from "./akapi.ts";
import { gradientOf, gradients, initialsOf } from "./dom.ts";
import type { Registry, SelfInfo } from "./akapi.ts";
import { aboutText, runtimesText, userRegistries } from "./words.ts";
import { allowedChannels, badges, canRun, uiWord, detailsTitle, keyShort, licenceName, levelName, levelTip, licenceURL, placeResult, proofResult, proven, trustReason, failureText, installCommand, installTip, mainAction, managed, ofText, permissionsText, phaseText, progressOf, sizeText, sortRows, storageText } from "./words.ts";

const row = (fields: Partial<Row>): Row => ({ id: "example.com/x", title: "X", summary: "", publisher: "example.com", ...fields });
const job = (fields: Partial<Job>): Job => ({ id: "1", app: "example.com/x", kind: "install", phase: "queued", ...fields });

test("sizes as the terminal UI writes them", () => {
	assert.equal(sizeText(3_100_000), "3.1 MB");
	assert.equal(sizeText(24_000_000), "24 MB");
	assert.equal(sizeText(1_400_000_000), "1.4 GB");
	assert.equal(sizeText(512), "512 bytes");
	assert.equal(ofText(8_100_000, 24_000_000), "8.1 of 24 MB");
	assert.equal(storageText(1_400_000_000, 310_000_000, 412_000_000), "Apps 1.4 GB (old versions 310 MB) · Cache 412 MB");
});

test("the phases in words, and a bar that moves", () => {
	assert.equal(phaseText(job({ phase: "download", done: 8_100_000, total: 24_000_000 })), "Downloading 8.1 of 24 MB");
	assert.equal(phaseText(job({ phase: "verify" })), "Checking");
	assert.equal(phaseText(job({ kind: "remove", phase: "link" })), "Removing");
	assert.equal(phaseText(job({ phase: "queued" })), "Waiting");
	assert.ok(progressOf(job({ phase: "download", done: 12, total: 24 })) > progressOf(job({ phase: "download", done: 1, total: 24 })));
	assert.equal(failureText(job({ phase: "failed", kind: "update", error: "every mirror refused" })), "Update failed: every mirror refused");
	assert.equal(failureText(job({ phase: "failed", refused: true, error: "not signed" })), "Install refused: not signed");
});

test("the row's main action and its badges", () => {
	assert.equal(mainAction(row({ latest: "1.0" }), undefined), "install");
	assert.equal(mainAction(row({ latest: "2.0", installed: ["1.0"], active: "1.0", update: true }), undefined), "update");
	assert.equal(mainAction(row({ latest: "1.0", installed: ["1.0"], active: "1.0", menu: true }), undefined), "open");
	assert.equal(mainAction(row({ latest: "1.0", installed: ["1.0"], active: "1.0" }), undefined), "");
	assert.equal(mainAction(row({ latest: "1.0" }), job({ phase: "download" })), "cancel");
	assert.deepEqual(badges(row({ approved: true, marks: ["revoked", "key-changed"], policy: "hold", hold: "1.0" })).map((b) => b.text),
		["Approved", "Dangerous", "Key changed", "Held at 1.0"]);
	assert.deepEqual(badges(row({ marks: ["required", "org-pinned"], hold: "2.0", policy: "hold" })).map((b) => b.text),
		["Required by your organisation", "Pinned by your organisation at 2.0"]);
	assert.equal(installTip(row({ title: "Search CLI", latest: "1.4.0", size: 3_100_000, unpacked: 9_400_000 })), "Install Search CLI 1.4.0, download 3.1 MB, 9.4 MB on disk");
});

test("by title, whatever is installed or has an update: install, update and remove move no row", () => {
	const rows = [row({ id: "a/z", title: "Zed" }), row({ id: "a/b", title: "Bee", installed: ["1"] }), row({ id: "a/c", title: "Cee", installed: ["1"], update: true }), row({ id: "a/a", title: "Ant" })];
	assert.deepEqual(sortRows(rows, "").map((r) => r.title), ["Ant", "Bee", "Cee", "Zed"]);
	const after = rows.map((r) => r.id === "a/z" ? { ...r, installed: ["1"] } : r.id === "a/b" ? { ...r, installed: [] } : r);
	assert.deepEqual(sortRows(after, "").map((r) => r.title), ["Ant", "Bee", "Cee", "Zed"]);
	assert.deepEqual(sortRows(rows, "ze").map((r) => r.title)[0], "Zed");
});

test("permissions in words; a channel takes the more stable ones", () => {
	assert.equal(permissionsText(["network", "files-home"]), "Asks for: network, your home folder's files");
	assert.equal(permissionsText([]), "Asks for nothing");
	assert.deepEqual(allowedChannels(["stable", "beta", "nightly"], "beta"), ["stable", "beta"]);
	assert.deepEqual(allowedChannels(["stable", "beta"], ""), ["stable"]);
});

test("an app installed for everyone: its badge, not removable", () => {
	assert.deepEqual(badges(row({ marks: ["system"], installed: ["1.0"], active: "1.0" })).map((b) => b.text).includes("Installed for everyone"), true);
	assert.equal(managed(row({ marks: ["system"] })), true);
	assert.equal(managed(row({ marks: ["required"] })), true);
	assert.equal(managed(row({ marks: [] })), false);
});

test("the install command uses appk, the short name", () => {
	assert.equal(installCommand("example.com/hello"), "appk install example.com/hello");
});

test("an app with no icon: two initials on a gradient its ID picks", () => {
	assert.equal(initialsOf("Search CLI"), "SC");
	assert.equal(initialsOf("hello"), "HE");
	assert.equal(initialsOf("x"), "XX");
	assert.equal(initialsOf("media-player-image"), "MP");
	assert.equal(initialsOf("  "), "??");
	assert.equal(gradientOf("example.com/hello"), gradientOf("example.com/hello"));
	assert.ok(gradients.includes(gradientOf("example.com/hello")));
	const picked = new Set(["a/1", "a/2", "a/3", "a/4", "a/5", "a/6", "b/1", "b/2"].map(gradientOf));
	assert.ok(picked.size > 2, "different IDs, different gradients");
});

test("licences as people read them", () => {
	assert.equal(licenceName("LicenseRef-The-Free-License"), "The Free License");
	assert.equal(licenceName("MIT"), "MIT");
	assert.equal(licenceName("Apache-2.0"), "Apache-2.0");
	assert.equal(licenceName("MIT OR LicenseRef-Own-Terms"), "MIT OR Own Terms");
	assert.equal(licenceName(undefined), "");
});

test("the publisher's proof: proven, vouched, the result", () => {
	const details = (trust: Partial<Details["trust"]>, key = "pinned"): Details =>
		({ id: "example.com/x", title: "X", summary: "", publisher: "example.com", versions: [], key, trust: { id: "example.com", keys: [{ id: "abcdef0123456789", public: "x" }], ...trust } }) as Details;
	assert.equal(proven(details({ checked: "2026-11-22T10:00:00Z" })), true);
	assert.equal(proven(details({ checked: "2026-11-22T10:00:00Z", vouched: "test.example" })), true); // read later: proven
	assert.equal(proven(details({ vouched: "test.example" })), false);
	assert.equal(trustReason(details({ vouched: "test.example" })), "proof not checked yet");
	assert.equal(trustReason(details({ vouched: "test.example", proof_error: "proof file missing (HTTP 404)" })), "proof file missing (HTTP 404)");
	assert.equal(trustReason(details({ checked: "2026-11-22T10:00:00Z", key_missing: true })), "key not in proof");
	assert.equal(trustReason(details({ checked: "2026-11-22T10:00:00Z" }, "changed")), "key changed, no signed rotation");
	assert.equal(trustReason(details({ checked: "2026-11-22T10:00:00Z", keys: [{ id: "a", public: "x", revoked: "2026-11-01" }] })), "key revoked");
	assert.equal(trustReason(details({ checked: "2026-11-22T10:00:00Z" })), "proven");
	assert.equal(licenceURL("MIT", undefined), "https://spdx.org/licenses/MIT.html");
	assert.equal(licenceURL("Apache-2.0", "https://example.com/l"), "https://example.com/l");
	assert.equal(licenceURL("LicenseRef-The-Free-License", undefined), "");
	assert.equal(licenceURL("MIT OR Apache-2.0", undefined), "");
	assert.equal(proven(details({ checked: "2026-11-22T10:00:00Z" }, "changed")), false);
	assert.equal(proven(details({ checked: "2026-11-22T10:00:00Z", keys: [{ id: "a", public: "x", revoked: "2026-11-01" }] })), false);
	assert.equal(proofResult(details({ checked: "2026-11-22T10:00:00Z" })), "read 2026-11-22");
	assert.equal(proofResult(details({ proof_error: "proof host unreachable: no such host" })), "proof host unreachable: no such host");
	assert.equal(proofResult(details({})), "not checked yet");
	assert.equal(keyShort("abcdef0123456789"), "abcdef01…");
});

test("the publisher's level and its places, in plain words", () => {
	assert.equal(levelName("gold"), "Gold");
	assert.equal(levelName("platinum"), "Platinum");
	assert.equal(levelName(undefined), "");
	assert.equal(levelTip(1), "Proven in 1 place");
	assert.equal(levelTip(3), "Proven in 3 places");
	const place = { place: "github.com/ana", url: "https://raw.githubusercontent.com/ana/wellknown/HEAD/appkatalog.json" };
	assert.equal(placeResult({ ...place, state: "proven", checked: "2026-11-29T10:00:00Z" }), "proven, read 2026-11-29");
	assert.equal(placeResult({ ...place, state: "same owner", same_as: "example.com" }), "proven, the same owner as example.com: counted once");
	assert.equal(placeResult({ ...place, state: "failed", problem: "different key" }), "does not count: different key");
	assert.equal(placeResult({ ...place, state: "not checked" }), "not checked yet");
});

test("the details' title: App Katalog, the app, its publisher (the owner, 2026-11-25)", () => {
	assert.equal(detailsTitle(row({ title: "AK Note", publisher_name: "Example" })), "App Katalog - AK Note - Example");
	assert.equal(detailsTitle(row({ title: "", publisher_name: "" })), "App Katalog - example.com/x - example.com");
});

test("Run: the UIs' words, and what runs", () => {
	assert.deepEqual(["gui", "tui", "wui"].map(uiWord), ["Desktop", "Terminal", "Web"]);
	const installed = { installed: ["1.0"], active: "1.0", command: "x" };
	assert.equal(canRun(row({ ...installed, uis: [{ kind: "tui", command: "x-tui" }] })), true);
	assert.equal(canRun(row({ ...installed, menu: true })), true);
	assert.equal(canRun(row({ ...installed })), false); // a CLI: from a terminal
	assert.equal(canRun(row({ uis: [{ kind: "gui", command: "x" }] })), false); // not installed
	assert.equal(mainAction(row({ ...installed, uis: [{ kind: "wui", command: "x-wui" }] }), undefined), "open");
});

test("a runtime (spec 2.5): its badges, not removable while needed, never run", () => {
	const needed = row({ runtime: true, installed: ["156.0.28"], active: "156.0.28", needed_by: ["App Katalog", "Hello"] });
	assert.deepEqual(badges(needed).map((b) => b.text), ["Runtime", "Needed by App Katalog, Hello"]);
	assert.equal(managed(needed), true);
	assert.equal(managed(row({ runtime: true, installed: ["156.0.28"], active: "156.0.28" })), false);
	assert.equal(canRun(needed), false);
	assert.equal(mainAction(needed, undefined), "");
});

test("App Katalog's own registry is never listed; About says its version and update", () => {
	const registries = [{ id: "appkatalog.net", url: "https://appkatalog.net/registry/", enabled: true, apps: 2, built_in: true }, { id: "codemodify.net", url: "https://codemodify.net/appkatalog/registry/", enabled: true, apps: 13 }] as Registry[];
	assert.deepEqual(userRegistries(registries).map((r) => r.id), ["codemodify.net"]);
	const self = { app: "appkatalog.net/appkatalog", version: "2026.12.02", latest: "2026.12.02", runtimes: [{ id: "appkatalog.net/cef", title: "CEF", version: "156.0.28", needed_by: ["App Katalog"] }] } as SelfInfo;
	assert.equal(aboutText(self), "App Katalog 2026.12.02: up to date");
	assert.equal(aboutText({ ...self, latest: "2026.12.09", update: true }), "App Katalog 2026.12.02: 2026.12.09 is out");
	assert.equal(runtimesText(self), "Runtimes: CEF 156.0.28, used by App Katalog");
});
