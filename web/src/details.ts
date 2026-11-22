// The details window (spec 6.4): over the list, a title bar with the app's
// icon and title, two tabs, Overview and Versions; this app's job's
// progress with Cancel; the publisher's key state with Accept new key.

import type { Details, Job, VersionInfo } from "./akapi.ts";
import { append, button, glyph, h, iconButton, picture } from "./dom.ts";
import { openRemove } from "./remove.ts";
import { call, cancel, copyButton, install, jobFor, onJobs, openApp, registryName, running, toast, update } from "./store.ts";
import {
	allowedChannels, failureText, managed, installCommand, keyText, over, permissionsText, phaseText, policies, policyWords,
	progressOf, shortDate, sizeText, titleOf, versionState,
} from "./words.ts";

const dialog = document.getElementById("details") as HTMLDialogElement;
const viewer = document.getElementById("viewer") as HTMLDialogElement;
let shown: Details | undefined;
let tab: "overview" | "versions" = "overview";
let allChannels = false;
let notesOpen = new Set<string>(); // the versions whose changelog is shown
let asked = 0; // the fetch whose answer is drawn

export const detailsOpen = (): boolean => dialog.open;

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
	else if (details.menu) openApp(details);
}

function showTab(next: "overview" | "versions", focus: boolean): void {
	tab = next;
	draw();
	if (focus) (dialog.querySelector(`[role=tab][aria-selected=true]`) as HTMLElement | null)?.focus();
}

// draw draws the window: the title bar (the icon, the title, then run,
// install or update, remove and close as icons), the install command
// under it as on the row, the publisher's line, the job's progress, the
// tabs.
function draw(): void {
	const details = shown!;
	const title = titleOf(details);
	const head = h("div", { class: "dialog-head" }, picture(details.icon, title, "icon-small", details.id), h("h2", { id: "details-title" }, title),
		h("span", { class: "head-icons", id: "details-actions" }),
		iconButton("close", "Close", () => dialog.close(), { id: "details-close" }, "Close (Escape)"));

	const command = installCommand(details.id);
	const commandLine = h("div", { class: "command head-command" }, glyph("terminal"), h("code", { id: "details-command" }, command),
		copyButton(command, { id: "copy-install" }));

	const publisher = details.publisher_name ? `${details.publisher_name} (${details.publisher})` : details.publisher;
	const line = h("div", { class: "head-line" }, h("span", {}, publisher), h("span", { class: "muted" }, keyShort(details)));
	for (const id of details.registries ?? []) line.append(h("span", { class: "chip" }, registryName(id)));
	if (details.approved) line.append(h("span", { class: "chip" }, "Approved"));

	const progress = h("div", { class: "head-actions", id: "details-progress" });
	const tabs = h("div", { role: "tablist", "aria-label": "Details" },
		h("button", { type: "button", role: "tab", id: "tab-overview", "aria-selected": String(tab === "overview"), tabindex: tab === "overview" ? 0 : -1, onclick: () => showTab("overview", true) }, "Overview"),
		h("button", { type: "button", role: "tab", id: "tab-versions", "aria-selected": String(tab === "versions"), tabindex: tab === "versions" ? 0 : -1, onclick: () => showTab("versions", true) }, "Versions"));
	const body = h("div", { class: "dialog-body", role: "tabpanel", "aria-labelledby": "tab-" + tab });
	if (tab === "overview") overview(body, details);
	else versions(body, details);
	dialog.replaceChildren(head, commandLine, line, progress, tabs, body);
	drawProgress();
}

function keyShort(details: Details): string {
	if (details.key === "changed") return "key changed";
	if (!details.trust?.id) return "";
	return details.trust.vouched ? `key vouched by ${details.trust.vouched}` : "key verified";
}

// drawProgress draws the title bar's icons (run, install or update,
// remove: the row's order) and, under the title, this app's job's
// progress, its failure or its notes.
function drawProgress(): void {
	const details = shown;
	const icons = document.getElementById("details-actions");
	const progress = document.getElementById("details-progress");
	if (!details || !icons || !progress) return;
	const job = jobFor(details.id);
	const live = job && !over(job) ? job : undefined;
	const title = titleOf(details);
	const installed = (details.installed ?? []).length > 0;
	const busy = !!live;
	const canRun = installed && !!details.menu;
	const parts: HTMLElement[] = [
		iconButton("run", `Start ${title}`, () => openApp(details), { id: "details-open", class: "icon-btn run", disabled: !canRun || busy },
			canRun ? `Start ${title}` : installed ? `${title} has no menu entry: run ${details.command || "it"} from a terminal` : "Not installed"),
	];
	if (installed && details.update) {
		parts.push(iconButton("update", `Update ${title}`, () => update(details.id), { id: "details-update", class: "icon-btn update", disabled: busy }, `Update to ${details.latest} (Ctrl+Enter)`));
	} else if (!installed && details.latest) {
		parts.push(iconButton("download", `Install ${title}`, () => install(details.id), { id: "details-install", class: "icon-btn download", disabled: busy },
			`Install ${details.latest}${details.size ? ", download " + sizeText(details.size) : ""} (Ctrl+Enter)`));
	}
	if (installed && !managed(details)) {
		parts.push(iconButton("trash", "Remove…", () => openRemove(details.id), { id: "details-remove", class: "icon-btn danger", disabled: busy }, "Remove… (Delete)"));
	}
	icons.replaceChildren(...parts);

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

function overview(body: HTMLElement, details: Details): void {
	append(body, h("p", {}, details.summary));
	if (details.key === "changed" || details.trust?.changed) {
		const changed = details.trust?.changed?.id ?? "";
		body.append(h("div", { class: "warnbox", role: "alert" },
			h("p", {}, "The publisher's key changed without a signed rotation. This can mean the publisher lost its key, or that someone else took over its proof location. Updates from it stop until you accept the new key."),
			changed ? h("p", {}, "New key: " + changed) : null,
			h("div", { class: "actions" },
				button("Accept new key", () => acceptKey(details, changed), { id: "accept-key", class: "danger" }),
				button("Keep blocking", () => toast("Updates from " + details.publisher + " stay stopped")))));
	}
	if (details.description_html) {
		const description = h("div", { class: "description" });
		description.innerHTML = details.description_html; // the daemon's safe HTML (spec 6.1), under the page's CSP
		for (const link of description.querySelectorAll("a")) {
			link.setAttribute("target", "_blank");
			link.setAttribute("rel", "noopener noreferrer");
		}
		body.append(description);
	}
	const shots = details.screenshots ?? [];
	if (shots.length) {
		const strip = h("div", { class: "strip-shots", role: "list", "aria-label": "Screenshots" });
		shots.forEach((shot, index) => {
			const thumb = h("button", { type: "button", role: "listitem", title: shot.caption || `Screenshot ${index + 1}`, "aria-label": shot.caption || `Screenshot ${index + 1}`, onclick: () => openViewer(index) },
				h("img", { src: `/media/${shot.media}.png`, alt: shot.caption ?? "", loading: "lazy" }));
			strip.append(thumb);
		});
		body.append(strip);
	}
	const facts = h("div", { class: "facts" });
	facts.append(h("p", {}, permissionsText(details.permissions)));
	if (details.data?.length) facts.append(h("p", {}, `Data: ${details.data.join(", ")}${details.data_size ? " (" + sizeText(details.data_size) + ")" : ""}`));
	const links = h("p", {});
	if (details.license) links.append(h("span", {}, "Licence " + details.license));
	for (const [name, url] of Object.entries(details.links ?? {})) {
		if (!/^https?:\/\//i.test(url)) continue;
		if (links.childNodes.length) links.append(" · ");
		links.append(h("a", { href: url, target: "_blank", rel: "noopener noreferrer" }, name[0].toUpperCase() + name.slice(1)));
	}
	if (links.childNodes.length) facts.append(links);
	facts.append(h("p", {}, "App ID " + details.id));
	facts.append(h("p", { class: "muted" }, keyText(details)));
	body.append(facts);
}

async function acceptKey(details: Details, key: string): Promise<void> {
	if (!key) return;
	const accepted = await call((k) => k.AcceptKey({ publisher: details.publisher, key }));
	if (accepted) {
		toast(`${details.publisher}'s new key accepted`);
		refreshDetails();
	}
}

// --- the large picture, Left/Right --------------------------------------------------

let viewing = 0;
function openViewer(index: number): void {
	viewing = index;
	drawViewer();
	if (!viewer.open) viewer.showModal();
}
function drawViewer(): void {
	const shots = shown?.screenshots ?? [];
	const shot = shots[viewing];
	if (!shot) return;
	viewer.replaceChildren(
		h("div", { class: "dialog-head" }, h("h2", {}, shot.caption || `Screenshot ${viewing + 1}`), button("Close", () => viewer.close(), { title: "Close (Escape)" })),
		h("div", { class: "dialog-body" }, h("img", { src: `/media/${shot.media}.png`, alt: shot.caption ?? "" })),
		h("div", { class: "dialog-foot" }, h("span", { class: "muted" }, `${viewing + 1} of ${shots.length}`),
			button("Previous", () => step(-1), { disabled: viewing === 0, title: "Previous (Left)" }),
			button("Next", () => step(1), { disabled: viewing === shots.length - 1, title: "Next (Right)" })));
}
function step(by: number): void {
	const shots = shown?.screenshots ?? [];
	viewing = Math.max(0, Math.min(shots.length - 1, viewing + by));
	drawViewer();
}
viewer.addEventListener("keydown", (event) => {
	if (event.key === "ArrowLeft") {
		event.preventDefault();
		step(-1);
	} else if (event.key === "ArrowRight") {
		event.preventDefault();
		step(1);
	}
});

// --- Versions -----------------------------------------------------------------------

function versions(body: HTMLElement, details: Details): void {
	const top = h("div", { class: "versions-top" });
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
		const policy = h("div", { class: "policy", role: "radiogroup", "aria-label": "Updates" }, h("span", {}, "Updates:"));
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
	for (const version of list) body.append(versionLine(details, version, job));
	if (!list.length) body.append(h("p", { class: "muted" }, "No versions."));
}

// versionLine is a version: its number (and, installed, its folder under
// it), its channels, date, size and state; then its actions as icons:
// make active (check), remove (trash), install (download), changelog
// (info, only where the version has one).
function versionLine(details: Details, version: VersionInfo, job: Job | undefined): HTMLElement {
	const words = versionState(version);
	const id = cssID(version.version);
	const number = h("div", { class: "v" }, h("span", { class: "number" }, version.version));
	if (version.folder) number.append(h("div", { class: "folder", title: version.folder }, version.folder));
	const line = h("div", { class: "line" },
		number,
		h("span", { class: "muted" }, (version.channels ?? []).join(", ")),
		h("span", { class: "muted" }, shortDate(version.published)),
		version.size ? h("span", { class: "muted" }, sizeText(version.size)) : null,
		...words.map((word) => h("span", { class: word === "Dangerous" ? "chip warn" : "chip" }, word)),
		h("span", { class: "grow" }));
	const busy = !!job;
	const onDisk = version.state === "active" || version.state === "installed";
	const icons = h("span", { class: "version-icons" });
	if (version.state === "installed") {
		icons.append(iconButton("check", `Make ${version.version} active`, () => makeActive(details, version.version), { id: `active-${id}`, disabled: busy }));
	}
	if (onDisk) {
		icons.append(iconButton("trash", `Remove ${version.version}…`, () => openRemove(details.id, version.version), { class: "icon-btn danger", id: `remove-${id}`, disabled: busy }));
	}
	if (!onDisk && version.runs && !version.yanked && !version.revoked) {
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
