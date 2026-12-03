// The words the page shows, the same as the terminal UI's (tui/words.go,
// spec 6.2 and 6.4): sizes, a job's phase, the badges, the order of the
// rows, the version states, the permissions. Pure functions: words.test.ts
// checks them under Node.

import type { Details, Job, Place, Registry, Row, SelfInfo, VersionInfo } from "./akapi.ts";

// unitOf is the unit a size is written in, and its size (powers of 1000).
function unitOf(bytes: number): [number, string] {
	if (bytes >= 1e9) return [1e9, "GB"];
	if (bytes >= 1e6) return [1e6, "MB"];
	if (bytes >= 1e3) return [1e3, "KB"];
	return [1, "bytes"];
}

// number is a value with one decimal under 10 ("8.1", "3"), none from 10.
function number(value: number): string {
	if (value >= 10) return Math.round(value).toString();
	const text = (Math.round(value * 10) / 10).toFixed(1);
	return text.endsWith(".0") ? text.slice(0, -2) : text;
}

// sizeText is "3 MB", "8.1 MB", "1.4 GB", "310 MB".
export function sizeText(bytes: number | undefined): string {
	const value = bytes ?? 0;
	const [unit, name] = unitOf(value);
	if (name === "bytes") return `${value} bytes`;
	return `${number(value / unit)} ${name}`;
}

// ofText is "8.1 of 24 MB": done in the total's unit.
export function ofText(done: number, total: number): string {
	const [unit, name] = unitOf(total);
	if (name === "bytes") return `${done} of ${total} bytes`;
	return `${number(done / unit)} of ${number(total / unit)} ${name}`;
}

export const over = (job: Job): boolean => job.phase === "done" || job.phase === "failed" || job.phase === "cancelled";

// phaseText is a running job's phase in words: "Resolving", "Downloading
// 8.1 of 24 MB", "Checking", "Unpacking", "Linking".
export function phaseText(job: Job): string {
	if (job.kind === "remove" && !over(job)) return "Removing";
	switch (job.phase) {
		case "queued":
			return "Waiting";
		case "resolve":
			return "Resolving";
		case "download":
			return job.total ? "Downloading " + ofText(job.done ?? 0, job.total) : "Downloading";
		case "verify":
			return "Checking";
		case "unpack":
			return "Unpacking";
		case "link":
			return "Linking";
		case "done":
			return "Done";
		case "cancelled":
			return "Cancelled";
		case "failed":
			return "Failed";
	}
	return job.phase;
}

// progressOf is how far a job is, 0 to 1.
export function progressOf(job: Job): number {
	const steps: Record<string, number> = { queued: 0, resolve: 0.02, verify: 0.85, unpack: 0.9, link: 0.97, done: 1 };
	if (job.phase === "download") {
		if (!job.total) return 0.05;
		return 0.05 + (0.8 * (job.done ?? 0)) / job.total;
	}
	return steps[job.phase] ?? 0;
}

// failureText is the red line under a failed row.
export function failureText(job: Job): string {
	const what = ({ install: "Install", update: "Update", remove: "Remove" } as Record<string, string>)[job.kind] ?? "The job";
	return (job.refused ? what + " refused: " : what + " failed: ") + (job.error ?? "");
}

export interface Badge {
	text: string;
	warn?: boolean;
}

const has = (row: Row, mark: string): boolean => (row.marks ?? []).includes(mark);

// badges are a row's badges in words (text, not colour alone).
export function badges(row: Row): Badge[] {
	const made: Badge[] = [];
	if (row.approved) made.push({ text: "Approved" });
	if (has(row, "yanked")) made.push({ text: "Withdrawn" });
	if (has(row, "revoked")) made.push({ text: "Dangerous", warn: true });
	if (has(row, "key-changed")) made.push({ text: "Key changed", warn: true });
	if (has(row, "system")) made.push({ text: "Installed for everyone" });
	if (has(row, "required")) made.push({ text: "Required by your organisation" });
	if (has(row, "org-pinned")) made.push({ text: "Pinned by your organisation at " + (row.hold ?? "") });
	else if (row.policy === "hold" && row.hold) made.push({ text: "Held at " + row.hold });
	if (has(row, "source-unavailable")) made.push({ text: "source unavailable" });
	if (has(row, "registry-expired")) made.push({ text: "registry expired", warn: true });
	// a runtime (spec 2.5): apps need it, nobody runs it
	if (row.runtime) made.push({ text: "Runtime" });
	if (row.runtime && row.needed_by?.length) made.push({ text: "Needed by " + row.needed_by.join(", ") });
	return made;
}

export const dangerous = (row: Row): boolean => has(row, "revoked");
export const isInstalled = (row: Row): boolean => (row.installed ?? []).length > 0;


// group is a row's place: installed with an update, installed, the rest.
// matchOf is how well a row matches the words searched.
function matchOf(row: Row, words: string): number {
	const searched = words.trim().toLowerCase();
	if (!searched) return 0;
	const title = row.title.toLowerCase();
	if (title.startsWith(searched)) return 0;
	if (title.includes(searched)) return 1;
	if (row.id.toLowerCase().includes(searched)) return 2;
	return 3;
}

// sortRows orders the rows as the list shows them: by match quality while
// searching, then by title (then ID). An app's state (installed, an update)
// never moves it: the order stays the same across install, update and
// remove (the owner, 2026-12-03).
export function sortRows(rows: Row[], words: string): Row[] {
	return rows.slice().sort((a, b) => {
		const ma = matchOf(a, words), mb = matchOf(b, words);
		if (ma !== mb) return ma - mb;
		const ta = titleOf(a).toLowerCase(), tb = titleOf(b).toLowerCase();
		if (ta !== tb) return ta < tb ? -1 : 1;
		return a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
	});
}

export const titleOf = (row: Row): string => row.title || row.id;

// detailsTitle is the details' title (the owner, 2026-11-25): "App Katalog
// - <app> - <publisher>", in the GUI's window title and its page's title
// bar, the WUI's dialog and the TUI's head alike.
export const detailsTitle = (row: Pick<Row, "id" | "title" | "publisher" | "publisher_name">): string =>
	`App Katalog - ${row.title || row.id} - ${row.publisher_name || row.publisher}`;

// canRun is whether Run starts something of the app: installed, with a UI
// declared (spec 2.3's ui roles) or a menu entry (its main command).
export const canRun = (row: Row): boolean => isInstalled(row) && (!!row.uis?.length || !!row.menu);

// uiWord is a UI's kind in Run's menu, the same in every UI: Desktop,
// Terminal, Web (the owner's words, 2026-12-03).
export const uiWord = (kind: string): string => kind === "tui" ? "Terminal" : kind === "wui" ? "Web" : "Desktop";

// mainAction is the row's main action (Ctrl+Enter): Install, Update, Run
// ("open": a UI or a desktop app), or none.
export function mainAction(row: Row, job: Job | undefined): "install" | "update" | "open" | "cancel" | "" {
	if (job && !over(job)) return "cancel";
	if (!isInstalled(row)) return row.latest ? "install" : "";
	if (row.update) return "update";
	if (row.uis?.length || row.menu) return "open";
	return "";
}

// managed is whether the person may not remove or change the app: required
// by the machine's fleet, installed for everyone (an administrator's), or
// a runtime installed apps need (it goes with the last of them).
export function managed(row: { marks?: string[] | null; runtime?: boolean; needed_by?: string[] | null }): boolean {
	return (row.marks ?? []).some((mark) => mark === "required" || mark === "system") || (!!row.runtime && !!row.needed_by?.length);
}

// installTip is "Install Search CLI 1.4.0, download 3.1 MB, 9.4 MB on disk".
export function installTip(row: Row): string {
	let text = `Install ${titleOf(row)} ${row.latest ?? ""}`.trimEnd();
	if (row.size) text += `, download ${sizeText(row.size)}`;
	if (row.unpacked) text += `, ${sizeText(row.unpacked)} on disk`;
	return text;
}

// The update policies, as Versions offers them.
export function policyWords(hold: string | undefined): string[] {
	return ["Tell me", "Install automatically", hold ? "Hold at " + hold : "Hold at the active version"];
}
export const policies = ["notify", "auto", "hold"];

const permissionWords: Record<string, string> = {
	network: "network",
	"files-home": "your home folder's files",
	"files-all": "all your files",
	camera: "the camera",
	microphone: "the microphone",
	location: "your location",
	screen: "the screen",
	notifications: "notifications",
	autostart: "start at login",
	devices: "devices",
	system: "the system's settings",
	admin: "administrator rights",
};

// permissionsText is "Asks for: network, your home folder's files".
export function permissionsText(permissions: string[] | null | undefined): string {
	if (!permissions?.length) return "Asks for nothing";
	return "Asks for: " + permissions.map((p) => permissionWords[p] ?? p.replaceAll("-", " ")).join(", ");
}

// versionState is a version's state in words: Active, Installed,
// Withdrawn, Dangerous, Approved; nothing for one only available.
export function versionState(version: VersionInfo): string[] {
	const words: string[] = [];
	if (version.state === "active") words.push("Active");
	if (version.state === "installed") words.push("Installed");
	if (version.yanked) words.push("Withdrawn");
	if (version.revoked) words.push("Dangerous");
	if (version.approved) words.push("Approved");
	if (!version.runs) words.push("not for this machine");
	return words;
}

// installCommand is the line that installs an app from a terminal, with
// appk, the short name appkatalog installs beside its own.
export const installCommand = (id: string): string => "appk install " + id;

export const shortDate = (text: string | undefined): string => (text ?? "").slice(0, 10);

// storageText is the storage footer's text.
export function storageText(apps: number, old: number, cache: number): string {
	return `Apps ${sizeText(apps)} (old versions ${sizeText(old)}) · Cache ${sizeText(cache)}`;
}

// licenceName is a licence as people read it: a LicenseRef-* identifier
// without its prefix, its dashes as spaces ("LicenseRef-The-Free-License":
// "The Free License"); SPDX-listed IDs and expressions as they are.
export function licenceName(spdx: string | undefined): string {
	return (spdx ?? "").replace(/LicenseRef-([A-Za-z0-9.-]+)/g, (_, name: string) => name.replaceAll("-", " ")).trim();
}

// keyShort is a key ID's short form (its first 8 characters).
export const keyShort = (id: string): string => (id.length > 10 ? id.slice(0, 8) + "…" : id);

// trustReason is why the publisher's status is what it is, in a few
// technical words (the owner, 2026-11-22): "proven" (its keys read at its
// proof location), or what stops it: a key change, a revoked key, the
// proof location's problem as the daemon saw it ("proof file missing
// (HTTP 404)", "proof host unreachable: <why>"), "proof not checked yet",
// "key not in proof", "key not pinned yet".
export function trustReason(details: Details): string {
	const trust = details.trust;
	if (details.key === "changed" || trust?.changed) return "key changed, no signed rotation";
	if ((trust?.keys ?? []).some((key) => key.revoked)) return "key revoked";
	if (trust?.proof_error) return trust.proof_error;
	if (!trust?.checked) return "proof not checked yet";
	if (trust.key_missing) return "key not in proof";
	if (!trust.id) return "key not pinned yet";
	return "proven";
}

// proven is whether the publisher's keys were proven by its proof
// location: read there, listed, no change waiting, none revoked.
export const proven = (details: Details): boolean => trustReason(details) === "proven";

// proofResult is what reading the proof location gave: "read <date>", its
// problem, or "not checked yet".
export function proofResult(details: Details): string {
	const trust = details.trust;
	if (trust?.proof_error) return trust.proof_error;
	if (trust?.checked) return "read " + shortDate(trust.checked);
	return "not checked yet";
}

// levelName is a level as the badge says it: "Green", "Gold",
// "Platinum" (spec 3.2a); "" for none.
export const levelName = (level: string | undefined): string => (level ? level[0].toUpperCase() + level.slice(1) : "");

// levelTip is what a level means, in plain words: "Proven in 2 places".
export const levelTip = (proven: number | undefined): string => `Proven in ${proven ?? 0} ${proven === 1 ? "place" : "places"}`;

// placeResult is what a further place gave, in plain words: "proven",
// "the same owner as <x>, counted once", why it does not count, or "not
// checked yet".
export function placeResult(place: Place): string {
	switch (place.state) {
		case "proven":
			return "proven" + (place.checked ? ", read " + shortDate(place.checked) : "");
		case "same owner":
			return `proven, the same owner as ${place.same_as}: counted once`;
		case "failed":
			return "does not count: " + (place.problem || "failed");
	}
	return "not checked yet";
}

// spdxListed is whether an SPDX expression is a single ID of the SPDX
// list (not a LicenseRef-*, not an expression): its page is
// https://spdx.org/licenses/<ID>.html.
export const spdxListed = (spdx: string | undefined): boolean => !!spdx && /^[A-Za-z0-9][A-Za-z0-9.+-]*$/.test(spdx) && !spdx.startsWith("LicenseRef-");

// licenceURL is where a licence's text is: the package's license.url, or
// the SPDX list's page for a listed ID; "" for none (a LicenseRef-* with
// no URL: the format carries no licence file).
export function licenceURL(spdx: string | undefined, url: string | undefined): string {
	if (url) return url;
	if (spdxListed(spdx)) return `https://spdx.org/licenses/${spdx}.html`;
	return "";
}

// allowedChannels are the channels a subscription takes: it and every
// more stable one (the app's list is most stable first).
export function allowedChannels(channels: string[] | null | undefined, channel: string | undefined): string[] {
	const all = channels ?? [];
	const index = channel ? all.indexOf(channel) : -1;
	return index < 0 ? all.slice(0, 1) : all.slice(0, index + 1);
}

// userRegistries are the registries the person's lists show: never the
// edition's own, built in (appkatalog.net, the platform; the owner,
// 2026-12-03).
export const userRegistries = (registries: Registry[]): Registry[] => registries.filter((registry) => !registry.built_in);

// aboutText is Settings' About line on App Katalog itself (the owner,
// 2026-12-03): its version, and its update.
export function aboutText(self: SelfInfo): string {
	const version = `App Katalog ${self.version}`;
	if (self.job) return `${version}: updating to ${self.latest}`;
	if (self.update) return self.held ? `${version}: ${self.latest} is out, updates held` : `${version}: ${self.latest} is out`;
	return self.latest ? `${version}: up to date` : version;
}

// runtimesText is About's runtimes line: "Runtimes: CEF 156.0.28, used by App Katalog".
export const runtimesText = (self: SelfInfo): string =>
	self.runtimes?.length ? "Runtimes: " + self.runtimes.map((r) => `${r.title || r.id} ${r.version}${r.needed_by?.length ? ", used by " + r.needed_by.join(", ") : ""}`).join("; ") : "";
