// The details window (spec 6.4) in agoratool's look (the owner,
// 2026-11-22; 2026-11-25: no header, the title "App Katalog - <app> -
// <publisher>" in the title bar with the app's icon, a status bar at the
// bottom); two tabs,
// Overview (panels: the description, the facts, the registries, the
// screenshots) and Versions (a row per version: its number and state, its
// release date, check, trash, download and its changelog); this app's
// job's progress with Cancel; the publisher's key state with Accept new
// key. Run and remove are not in the header: run is the row's (and
// Ctrl+Enter), remove each version's trash in Versions (and Delete), as
// agoratool has them.

import type { Details, Job, VersionInfo } from "./akapi.ts";
import { button, glyph, h, iconButton, openLink, picture, urlText } from "./dom.ts";
import { mountTitleBar } from "./titlebar.ts";
import { openRemove } from "./remove.ts";
import { run } from "./run.ts";
import { call, cancel, copyButton, install, jobFor, onJobs, registryName, running, state, toast, update } from "./store.ts";
import {
	allowedChannels, failureText, keyShort, licenceName, over, permissionsText, phaseText, policies, policyWords,
	detailsTitle, levelName, levelTip, licenceURL, placeResult, progressOf, proofResult, shortDate, sizeText, titleOf, trustReason, versionState,
} from "./words.ts";

const dialog = document.getElementById("details") as HTMLDialogElement;
let shown: Details | undefined;
let tab: "overview" | "versions" = "overview";
let allChannels = false;
let notesOpen = new Set<string>(); // the versions whose changelog is shown
let asked = 0; // the fetch whose answer is drawn

export const detailsOpen = (): boolean => dialog.open;

// detailsOnly is the app the page shows the details of alone: the GUI's
// details window (gui/details.go) loads the page at /?details=<id>.
export const detailsOnly = new URLSearchParams(location.search).get("details") ?? "";

// framelessDetails: the details window is frameless (desktop-web R401,
// gui/details.go passes &frameless=1): the page draws its title bar with
// the shared component (titlebar.ts), as the main window's: the app's
// icon, detailsTitle, close alone, dimmed while inactive. The WUI's dialog
// has a head line of the same: the icon, the title, close.
const framelessDetails = !!detailsOnly && new URLSearchParams(location.search).get("frameless") === "1";
let titleBar: HTMLElement | undefined;

export async function openDetails(id: string, at: "overview" | "versions" = "overview"): Promise<void> {
	tab = at;
	allChannels = false;
	notesOpen = new Set();
	const fetched = await fetchDetails(id);
	if (!fetched) return;
	draw();
	if (!dialog.open) dialog.showModal();
	(dialog.querySelector(`[role=tab][aria-selected=true]`) as HTMLElement | null)?.focus();
}

async function fetchDetails(id: string): Promise<boolean> {
	const mine = ++asked;
	const details = await call((k) => k.App(id));
	if (!details || mine !== asked) return false;
	shown = details;
	return true;
}

// refreshDetails draws the app shown again after the catalogue changed.
export async function refreshDetails(): Promise<void> {
	if (!shown || !dialog.open) return;
	const focused = document.activeElement?.id;
	if (await fetchDetails(shown.id)) {
		draw();
		if (focused) document.getElementById(focused)?.focus();
	}
}

onJobs(() => {
	if (shown && dialog.open) drawProgress();
});

dialog.addEventListener("close", () => {
	shown = undefined;
	if (detailsOnly) {
		// the details window: closing the details closes it (gui/details.go)
		const bridge = (window as unknown as { desktopWeb?: { invoke?: (name: string) => Promise<unknown> } }).desktopWeb;
		void bridge?.invoke?.("closeDetails")?.catch(() => window.close());
		return;
	}
	(document.getElementById("list") as HTMLElement).focus();
});

dialog.addEventListener("keydown", (event) => {
	if (!shown) return;
	const ctrl = event.ctrlKey || event.metaKey;
	if ((event.key === "ArrowLeft" || event.key === "ArrowRight") && (event.target as HTMLElement).getAttribute("role") === "tab") {
		event.preventDefault();
		showTab(tab === "overview" ? "versions" : "overview", true);
	} else if (ctrl && event.key === "Enter") {
		event.preventDefault();
		mainAction(shown);
	} else if (ctrl && event.key === ".") {
		event.preventDefault();
		const job = running(shown.id);
		if (job) cancel(job.id);
	} else if (event.key === "Delete" && !(event.target instanceof HTMLInputElement) && !(event.target instanceof HTMLSelectElement)) {
		event.preventDefault();
		if ((shown.installed ?? []).length) openRemove(shown.id);
	} else if (ctrl && event.key === ",") {
		event.preventDefault();
		import("./settings.ts").then((settings) => settings.openSettings());
	}
});

function mainAction(details: Details): void {
	const job = running(details.id);
	if (job) return;
	if (!(details.installed ?? []).length) install(details.id);
	else if (details.update) update(details.id);
	else if (details.uis?.length || details.menu) run(details, dialog.querySelector<HTMLElement>("#details-run") ?? undefined);
}

function showTab(next: "overview" | "versions", focus: boolean): void {
	tab = next;
	draw();
	if (focus) (dialog.querySelector(`[role=tab][aria-selected=true]`) as HTMLElement | null)?.focus();
}

// draw draws the window: the title bar (the GUI's window, frameless) or
// the dialog's head line (the WUI): the app's icon, the title, close; the
// tabs right under it, the job's progress or notes, the tab's body, then
// the status bar (empty for now: the owner, 2026-11-25).
function draw(): void {
	const details = shown!;
	const title = detailsTitle(details);
	if (detailsOnly) document.title = title; // the details window's title (its engine shows the page's)
	let bar: HTMLElement;
	if (framelessDetails) {
		// made once (its listeners), its icon and title brought up to date
		titleBar ??= mountTitleBar(h("header", { class: "details-titlebar" }), {
			icon: h("span"), title, titleID: "details-title", controls: ["close"], // desktopWeb.close()
			dimInactive: true,
		});
		titleBar.querySelector(".brand")!.firstElementChild!.replaceWith(picture(details.icon, titleOf(details), "", details.id));
		titleBar.querySelector(".title-text")!.textContent = title;
		bar = titleBar;
	} else {
		bar = h("div", { class: "dialog-head details-head" }, picture(details.icon, titleOf(details), "", details.id),
			h("h2", { id: "details-title" }, title),
			iconButton("close", "Close", () => dialog.close(), { id: "details-close" }, "Close (Escape)"));
	}

	const progress = h("div", { class: "head-actions", id: "details-progress" });
	const tabs = h("div", { role: "tablist", "aria-label": "Details" },
		h("button", { type: "button", role: "tab", id: "tab-overview", "aria-selected": String(tab === "overview"), tabindex: tab === "overview" ? 0 : -1, onclick: () => showTab("overview", true) }, "Overview"),
		h("button", { type: "button", role: "tab", id: "tab-versions", "aria-selected": String(tab === "versions"), tabindex: tab === "versions" ? 0 : -1, onclick: () => showTab("versions", true) }, "Versions"));
	// focusable: the keys scroll it (the screenshots take no focus now)
	const body = h("div", { class: "dialog-body details-body", role: "tabpanel", "aria-labelledby": "tab-" + tab, tabindex: 0 });
	if (tab === "overview") overview(body, details);
	else versions(body, details);
	const status = h("footer", { class: "statusbar", id: "details-status" });
	dialog.replaceChildren(bar, tabs, progress, body, status);
	drawProgress();
}


// drawProgress draws, under the tabs, this app's job's progress, its
// failure or its notes.
function drawProgress(): void {
	const details = shown;
	const progress = document.getElementById("details-progress");
	if (!details || !progress) return;
	const job = jobFor(details.id);
	const live = job && !over(job) ? job : undefined;

	const lines: (HTMLElement | null)[] = [];
	if (live) {
		const percent = Math.round(progressOf(live) * 100);
		lines.push(h("span", { class: "phase" }, phaseText(live)),
			h("div", { class: "bar", role: "progressbar", "aria-label": phaseText(live), "aria-valuenow": percent, "aria-valuemin": 0, "aria-valuemax": 100 }, h("div", { style: `width: ${percent}%` })),
			iconButton("stop", "Cancel", () => cancel(live.id), { id: "details-cancel" }, "Cancel (Ctrl+.)"));
	} else {
		if (job && job.phase === "failed") lines.push(h("span", { class: "failure", role: "alert" }, failureText(job)));
		if (job && job.phase === "done" && job.notes?.length) lines.push(h("span", { class: "muted" }, job.notes.join("; ")));
	}
	progress.replaceChildren(...lines.filter((part): part is HTMLElement => part !== null));
	progress.hidden = lines.length === 0;
}

// --- Overview ---------------------------------------------------------------------

// panel is one of agoratool's boxes in the details.
function panel(className: string, ...children: (Node | null)[]): HTMLElement {
	return h("div", { class: "panel " + className }, ...children);
}

// facts is agoratool's info grid: a muted name, then its value.
function facts(rows: [string, ...(Node | string | null)[]][]): HTMLElement {
	const grid = h("div", { class: "info-grid" });
	for (const [name, ...value] of rows) grid.append(h("div", { class: "k" }, name), h("div", { class: "v" }, ...value));
	return grid;
}

function overview(body: HTMLElement, details: Details): void {
	if (details.key === "changed" || details.trust?.changed) {
		const changed = details.trust?.changed?.id ?? "";
		body.append(h("div", { class: "warnbox", role: "alert" },
			h("p", {}, "The publisher's key changed without a signed rotation. This can mean the publisher lost its key, or that someone else took over its proof location. Updates from it stop until you accept the new key."),
			changed ? h("p", {}, "New key: " + changed) : null,
			h("div", { class: "actions" },
				button("Accept new key", () => acceptKey(details, changed), { id: "accept-key", class: "danger" }),
				button("Keep blocking", () => toast("Updates from " + details.publisher + " stay stopped")))));
	}
	if (details.needs) {
		// the system libraries missing (spec 5.1): the command, Retry (the
		// install, or the update, checks again); appkatalog never runs it
		const needs = details.needs;
		const installed = !!(details.installed ?? []).length;
		body.append(h("div", { class: "warnbox needs", role: "alert", id: "needs" },
			h("p", {}, needs.text),
			needs.command ? h("p", { class: "command" }, h("code", { id: "needs-command" }, needs.command), " ", copyButton(needs.command, { id: "needs-copy" })) : null,
			h("div", { class: "actions" },
				button("Retry", () => (installed ? update(details.id) : install(details.id)), { id: "needs-retry" }))));
	}
	if (details.runtime) {
		// a runtime (spec 2.5): what it is, and who needs it
		body.append(h("p", { class: "muted", id: "runtime" }, "A runtime: apps need it, nobody runs it. " +
			(details.needed_by?.length ? "Needed by " + details.needed_by.join(", ") + ": it goes when they do." : "Nothing installed needs it.")));
	} else if (details.requires?.length) {
		body.append(h("p", { class: "muted", id: "requires" }, "Needs " + details.requires.join(", ") + ", installed with it once for every app needing it."));
	}
	const about = panel("panel-description", h("p", { class: "summary" }, details.summary));
	if (details.description_html) {
		const description = h("div", { class: "description" });
		description.innerHTML = details.description_html; // the daemon's safe HTML (spec 6.1), under the page's CSP
		for (const link of description.querySelectorAll("a")) {
			link.setAttribute("target", "_blank");
			link.setAttribute("rel", "noopener noreferrer");
		}
		about.append(description);
	}
	body.append(about);

	body.append(panel("panel-facts panel-publisher", publisherFacts(details)));

	const rows: [string, ...(Node | string | null)[]][] = [["App", `${titleOf(details)} (${details.id})`]];
	if (details.license || details.license_url) {
		// the package's license.url, else the SPDX list's page for a listed
		// ID; a LicenseRef-* with no URL has none (no licence file in the format)
		const url = licenceURL(details.license, details.license_url);
		rows.push(["Licence", details.license ? h("span", { title: details.license }, licenceName(details.license)) : null,
			details.license && url ? "  " : null, url ? urlText(url, { id: "open-licence" }) : null]);
	}
	for (const [name, url] of Object.entries(details.links ?? {})) {
		rows.push([name[0].toUpperCase() + name.slice(1), urlText(url)]);
	}
	rows.push(["Asks for", permissionsText(details.permissions).replace(/^Asks for:? ?/, "") || "nothing"]);
	if (details.data?.length) rows.push(["Data", `${details.data.join(", ")}${details.data_size ? " (" + sizeText(details.data_size) + ")" : ""}`]);
	body.append(panel("panel-facts", facts(rows)));

	const registries: [string, ...(Node | string | null)[]][] = [];
	for (const id of details.registries ?? []) {
		const registry = state.registries.find((each) => each.id === id);
		registries.push(["Registry", h("span", {}, registryName(id)), registry?.url ? "  " : null, registry?.url ? urlText(registry.url) : null,
			details.approved ? h("span", { class: "chip" }, "Approved") : null]);
	}
	if (registries.length) body.append(panel("panel-facts", facts(registries)));

	const shots = details.screenshots ?? [];
	if (shots.length) {
		// each at its own size, one image pixel a CSS pixel (the format gives
		// no scale), only made smaller to fit the width; a click does nothing
		// (the owner, 2026-11-25)
		const strip = h("div", { class: "strip-shots", role: "list", "aria-label": "Screenshots" });
		shots.forEach((shot, index) => {
			strip.append(h("img", {
				role: "listitem", src: `/media/${shot.media}.png`, alt: shot.caption || `Screenshot ${index + 1}`, title: shot.caption || undefined, loading: "lazy",
				width: shot.width || undefined, height: shot.height || undefined,
			}));
		});
		body.append(panel("panel-screenshots", strip));
	}
}

// publisherFacts is the publisher as the owner asked (2026-11-22): a status
// icon (a green check: its keys proven by its proof location; an amber
// warning: only vouched for by a registry, changed, revoked or not
// proven) and its name, then label and value lines: Proof (the location
// its ID names, its open button, what reading it gave), Vouched by (the
// registry, its URL, when it checked; only when vouching was used), Key
// (the short ID, the full one in its tooltip, and when it was pinned).
function publisherFacts(details: Details): HTMLElement {
	const trust = details.trust;
	const reason = trustReason(details);
	const ok = reason === "proven";
	const status = h("span", { class: ok ? "status ok" : "status warn", id: "publisher-status", role: "img", "aria-label": ok ? "proven" : "not proven" },
		glyph(ok ? "verified" : "warning"));
	// the level (spec 3.2a): a chip after the reason, only when proven
	const level = ok && trust?.level
		? h("span", { class: `chip level level-${trust.level}`, id: "publisher-level", title: levelTip(trust.proven) }, levelName(trust.level))
		: null;
	const rows: [string, ...(Node | string | null)[]][] = [
		["Status", status, h("span", { class: ok ? "ok-text" : "warn-text", id: "trust-reason" }, reason), level],
		["Publisher", h("strong", {}, details.publisher_name || details.publisher),
			details.publisher_name && details.publisher_name !== details.publisher ? "  " : null,
			details.publisher_name && details.publisher_name !== details.publisher ? h("code", {}, details.publisher) : null],
	];
	if (trust?.proof) rows.push(["Proof", urlText(trust.proof, { id: "open-proof" }), "  ", h("span", { class: trust.proof_error ? "warn-text" : "muted", id: "proof-result" }, proofResult(details))]);
	// each further place: its name, its open button, what it gave
	for (const place of trust?.places ?? []) {
		const tone = place.state === "failed" ? "warn-text" : place.state === "not checked" ? "muted" : "ok-text";
		rows.push(["Also at", h("span", { class: "url-text" }, h("span", { title: place.url }, place.place), openLink(place.url)), "  ",
			h("span", { class: tone + " place-result" }, placeResult(place))]);
	}
	if (trust?.vouched) {
		const registry = state.registries.find((each) => each.id === trust.vouched);
		rows.push(["Vouched by", h("span", {}, trust.vouched), registry?.url ? "  " : null, registry?.url ? urlText(registry.url) : null,
			trust.vouched_checked ? h("span", { class: "muted" }, "  checked " + shortDate(trust.vouched_checked)) : null]);
	}
	const keys = (trust?.keys ?? []).filter((key) => !key.retired);
	if (keys.length) {
		for (const key of keys) {
			rows.push(["Key", h("code", { title: key.id }, keyShort(key.id)), h("span", { class: "muted" }, "  pinned " + shortDate(trust.pinned)),
				key.revoked ? h("span", { class: "warn-text" }, "  revoked " + shortDate(key.revoked)) : null]);
		}
	} else {
		rows.push(["Key", h("span", { class: "muted" }, "not pinned")]);
	}
	if (trust?.changed) rows.push(["Changed", h("code", { title: trust.changed.id, class: "warn-text" }, keyShort(trust.changed.id))]);
	return facts(rows);
}

async function acceptKey(details: Details, key: string): Promise<void> {
	if (!key) return;
	const accepted = await call((k) => k.AcceptKey({ publisher: details.publisher, key }));
	if (accepted) {
		toast(`${details.publisher}'s new key accepted`);
		refreshDetails();
	}
}

// --- Versions -----------------------------------------------------------------------

function versions(body: HTMLElement, details: Details): void {
	const top = h("div", { class: "versions-top panel" });
	const channels = details.channels ?? [];
	if (channels.length) {
		const select = h("select", { id: "channel", "aria-label": "Channel" }) as HTMLSelectElement;
		for (const channel of channels) select.append(h("option", { value: channel }, channel));
		select.value = details.channel || channels[0];
		select.addEventListener("change", async () => {
			if (await call((k) => k.SetChannel({ id: details.id, channel: select.value }))) refreshDetails();
		});
		top.append(h("label", {}, "Channel ", select));
	}
	const sources = details.registries ?? [];
	if (sources.length) {
		const select = h("select", { id: "source", "aria-label": "Updates from" }) as HTMLSelectElement;
		for (const id of sources) select.append(h("option", { value: id }, registryName(id)));
		select.value = details.source || sources[0];
		select.disabled = !(details.installed ?? []).length;
		select.addEventListener("change", async () => {
			if (await call((k) => k.SetSource({ id: details.id, registry: select.value }))) refreshDetails();
		});
		top.append(h("label", {}, "Updates from ", select));
	}
	const all = h("input", { type: "checkbox", id: "all-channels" }) as HTMLInputElement;
	all.checked = allChannels;
	all.addEventListener("change", () => {
		allChannels = all.checked;
		draw();
		document.getElementById("all-channels")?.focus();
	});
	top.append(h("label", {}, all, " Show all channels"));
	body.append(top);

	if ((details.installed ?? []).length && !(details.marks ?? []).includes("system")) {
		const policy = h("div", { class: "policy panel", role: "radiogroup", "aria-label": "Updates" }, h("span", {}, "Updates:"));
		const words = policyWords(details.policy === "hold" ? details.hold || details.active : details.active);
		policies.forEach((name, index) => {
			const radio = h("input", { type: "radio", name: "policy", id: "policy-" + name, value: name }) as HTMLInputElement;
			radio.checked = (details.policy || "notify") === name;
			radio.addEventListener("change", async () => {
				if (await call((k) => k.SetPolicy({ id: details.id, policy: name, hold: name === "hold" ? details.active : undefined }))) refreshDetails();
			});
			policy.append(h("label", {}, radio, " " + words[index]));
		});
		body.append(policy);
	}

	const allowed = allowedChannels(details.channels, details.channel);
	const list = (details.versions ?? []).slice().reverse().filter((version) =>
		allChannels || version.state !== "available" || (version.channels ?? []).some((channel) => allowed.includes(channel)));
	const job = running(details.id);
	const table = h("div", { class: "versions-table" });
	list.forEach((version, index) => table.append(versionLine(details, version, job, index === 0 && version.version === details.latest)));
	body.append(table);
	if (!list.length) body.append(h("p", { class: "muted" }, "No versions."));
}

// versionLine is a version as agoratool's Versions has it: its number
// with "(latest)", "(active)" or "(installed)" (and, installed, its folder
// under it), "released:" its date, its channels and size; its warnings;
// then its actions as icons: make active (check), remove (trash), install
// (download), changelog (info, only where the version has one).
function versionLine(details: Details, version: VersionInfo, job: Job | undefined, latest: boolean): HTMLElement {
	const words = versionState(version);
	const id = cssID(version.version);
	const marks = [latest ? "latest" : "", version.state === "active" ? "active" : version.state === "installed" ? "installed" : ""].filter(Boolean);
	const number = h("div", { class: "v" }, h("span", { class: "number" }, version.version), ...marks.map((mark) => h("span", { class: "muted mark" }, ` (${mark})`)));
	if (version.folder) number.append(h("div", { class: "folder", title: version.folder }, version.folder));
	const line = h("div", { class: "line" },
		number,
		h("span", { class: "muted released" }, "released: " + (shortDate(version.published) || "—")),
		h("span", { class: "muted" }, [(version.channels ?? []).join(", "), version.size ? sizeText(version.size) : ""].filter(Boolean).join(" · ")),
		...words.filter((word) => word !== "Active" && word !== "Installed").map((word) => h("span", { class: word === "Dangerous" ? "chip warn" : "chip" }, word)),
		h("span", { class: "grow" }));
	const busy = !!job;
	const onDisk = version.state === "active" || version.state === "installed";
	// three places, as agoratool's columns: check; trash or download; info
	const icons = h("span", { class: "version-icons" });
	const slot = () => h("span", { class: "slot", "aria-hidden": "true" });
	if (version.state === "installed") {
		icons.append(iconButton("check", `Make ${version.version} active`, () => makeActive(details, version.version), { id: `active-${id}`, disabled: busy }));
	} else {
		icons.append(slot());
	}
	const installable = !onDisk && version.runs && !version.yanked && !version.revoked;
	if (!onDisk && !installable) icons.append(slot());
	if (onDisk) {
		icons.append(iconButton("trash", `Remove ${version.version}…`, () => openRemove(details.id, version.version), { class: "icon-btn danger", id: `remove-${id}`, disabled: busy }));
	}
	if (installable) {
		icons.append(iconButton("download", `Install ${version.version}`, () => install(details.id, version.version, true), { id: `install-${id}`, disabled: busy },
			`Install ${version.version}${version.size ? ", download " + sizeText(version.size) : ""}`));
	}
	const hasNotes = !!(version.notes_html || version.notes);
	if (hasNotes) {
		const open = notesOpen.has(version.version);
		icons.append(iconButton("info", `Changelog of ${version.version}`, () => {
			if (notesOpen.has(version.version)) notesOpen.delete(version.version);
			else notesOpen.add(version.version);
			draw();
			document.getElementById(`notes-${id}`)?.focus();
		}, { id: `notes-${id}`, "aria-expanded": String(open), class: open ? "icon-btn on" : "icon-btn" }, open ? "Hide the changelog" : "The changelog"));
	} else {
		icons.append(slot());
	}
	line.append(icons);
	const element = h("div", { class: "version" }, line);
	if (hasNotes && notesOpen.has(version.version)) {
		const notes = h("div", { class: "description notes", id: `changelog-${id}` });
		if (version.notes_html) notes.innerHTML = version.notes_html; // the daemon's safe HTML
		else notes.textContent = version.notes ?? "";
		element.append(notes);
	}
	for (const pin of details.pins ?? []) {
		if (pin.version === version.version) element.append(h("div", { class: "muted" }, "pinned in " + pin.dir));
	}
	return element;
}

async function makeActive(details: Details, version: string): Promise<void> {
	const result = await call((k) => k.SetActive({ id: details.id, version }));
	if (!result) return;
	toast(result.held ? `${titleOf(details)} ${version} is active; updates are held at it` : `${titleOf(details)} ${version} is active`);
	refreshDetails();
}

function cssID(text: string): string {
	return text.replace(/[^a-zA-Z0-9_-]/g, "_");
}
