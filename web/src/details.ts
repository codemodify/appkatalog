// The details window (spec 6.4): over the list, a title bar with the app's
// icon and title, two tabs, Overview and Versions; this app's job's
// progress with Cancel; the publisher's key state with Accept new key.

import type { Details, Job, VersionInfo } from "./akapi.ts";
import { append, button, h, picture } from "./dom.ts";
import { openRemove } from "./remove.ts";
import { call, cancel, copy, install, jobFor, onJobs, openApp, registryName, running, toast, update } from "./store.ts";
import {
	allowedChannels, failureText, managed, installCommand, keyText, over, permissionsText, phaseText, policies, policyWords,
	progressOf, shortDate, sizeText, titleOf, versionState,
} from "./words.ts";

const dialog = document.getElementById("details") as HTMLDialogElement;
const viewer = document.getElementById("viewer") as HTMLDialogElement;
let shown: Details | undefined;
let tab: "overview" | "versions" = "overview";
let allChannels = false;
let asked = 0; // the fetch whose answer is drawn

export const detailsOpen = (): boolean => dialog.open;

export async function openDetails(id: string, at: "overview" | "versions" = "overview"): Promise<void> {
	tab = at;
	allChannels = false;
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

function draw(): void {
	const details = shown!;
	const title = titleOf(details);
	const installed = (details.installed ?? []).length > 0;
	const head = h("div", { class: "dialog-head" }, picture(details.icon, title, "icon-small"), h("h2", { id: "details-title" }, title),
		button("Close", () => dialog.close(), { title: "Close (Escape)", "aria-label": "Close" }));
	const iconElement = head.firstElementChild as HTMLElement;
	iconElement.setAttribute("style", "width: 24px; height: 24px; border-radius: 5px; font-size: 13px");

	const publisher = details.publisher_name ? `${details.publisher_name} (${details.publisher})` : details.publisher;
	const line = h("div", { class: "head-line" }, h("span", {}, publisher), h("span", { class: "muted" }, keyShort(details)));
	for (const id of details.registries ?? []) line.append(h("span", { class: "chip" }, registryName(id)));
	if (details.approved) line.append(h("span", { class: "chip" }, "Approved"));

	const actions = h("div", { class: "head-actions", id: "details-actions" });
	const tabs = h("div", { role: "tablist", "aria-label": "Details" },
		h("button", { type: "button", role: "tab", id: "tab-overview", "aria-selected": String(tab === "overview"), tabindex: tab === "overview" ? 0 : -1, onclick: () => showTab("overview", true) }, "Overview"),
		h("button", { type: "button", role: "tab", id: "tab-versions", "aria-selected": String(tab === "versions"), tabindex: tab === "versions" ? 0 : -1, onclick: () => showTab("versions", true) }, "Versions"));
	const body = h("div", { class: "dialog-body", role: "tabpanel", "aria-labelledby": "tab-" + tab });
	if (tab === "overview") overview(body, details);
	else versions(body, details);
	dialog.replaceChildren(head, line, actions, tabs, body);
	drawProgress();
	void installed;
}

function keyShort(details: Details): string {
	if (details.key === "changed") return "key changed";
	if (!details.trust?.id) return "";
	return details.trust.vouched ? `key vouched by ${details.trust.vouched}` : "key verified";
}

// drawProgress draws the actions, or this app's job's progress.
function drawProgress(): void {
	const details = shown;
	const actions = document.getElementById("details-actions");
	if (!details || !actions) return;
	const job = jobFor(details.id);
	const live = job && !over(job) ? job : undefined;
	const parts: (HTMLElement | null)[] = [];
	if (live) {
		const percent = Math.round(progressOf(live) * 100);
		parts.push(h("span", { class: "phase" }, phaseText(live)),
			h("div", { class: "bar", role: "progressbar", "aria-label": phaseText(live), "aria-valuenow": percent, "aria-valuemin": 0, "aria-valuemax": 100 }, h("div", { style: `width: ${percent}%` })),
			button("Cancel", () => cancel(live.id), { title: "Cancel (Ctrl+.)" }));
	} else {
		const installed = (details.installed ?? []).length > 0;
		if (!installed && details.latest) parts.push(button(`Install ${details.latest}${details.size ? " (" + sizeText(details.size) + ")" : ""}`, () => install(details.id), { class: "primary", id: "details-install" }));
		if (installed && details.update) parts.push(button(`Update to ${details.latest}`, () => update(details.id), { class: "update", id: "details-update" }));
		if (installed && details.menu) parts.push(button("Open", () => openApp(details), { id: "details-open" }));
		if (installed && !managed(details)) parts.push(button("Remove…", () => openRemove(details.id), { id: "details-remove", class: "danger", title: "Remove (Delete)" }));
		if (job && job.phase === "failed") parts.push(h("span", { class: "failure", role: "alert" }, failureText(job)));
		if (job && job.phase === "done" && job.notes?.length) parts.push(h("span", { class: "muted" }, job.notes.join("; ")));
	}
	actions.replaceChildren(...parts.filter((part): part is HTMLElement => part !== null));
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
	facts.append(h("p", {}, "App ID " + details.id + " ", button("Copy install command", () => copy(installCommand(details.id), "The install command"), { id: "copy-install" })));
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

function versionLine(details: Details, version: VersionInfo, job: Job | undefined): HTMLElement {
	const words = versionState(version);
	const line = h("div", { class: "line" },
		h("span", { class: "v" }, version.version),
		h("span", { class: "muted" }, (version.channels ?? []).join(", ")),
		h("span", { class: "muted" }, shortDate(version.published)),
		version.size ? h("span", { class: "muted" }, sizeText(version.size)) : null,
		...words.map((word) => h("span", { class: word === "Dangerous" ? "chip warn" : "chip" }, word)),
		h("span", { class: "grow" }));
	const busy = !!job;
	const onDisk = version.state === "active" || version.state === "installed";
	if (!onDisk && version.runs && !version.yanked && !version.revoked) {
		line.append(button("Install", () => install(details.id, version.version, true), { id: `install-${cssID(version.version)}`, disabled: busy }));
	}
	if (version.state === "installed") {
		line.append(button("Make active", () => makeActive(details, version.version), { id: `active-${cssID(version.version)}`, disabled: busy }));
	}
	if (onDisk) {
		line.append(button("Remove", () => openRemove(details.id, version.version), { class: "danger", id: `remove-${cssID(version.version)}`, disabled: busy }));
	}
	const element = h("div", { class: "version" }, line);
	if (version.notes_html || version.notes) {
		const notes = h("div", { class: "description" });
		if (version.notes_html) notes.innerHTML = version.notes_html; // the daemon's safe HTML
		else notes.textContent = version.notes ?? "";
		element.append(h("details", {}, h("summary", {}, "Release notes"), notes));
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
