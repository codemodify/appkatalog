// appkatalog's page (spec 6), the whole UI of appkatalog-wui and of
// appkatalog-gui: one list of the daemon's merged catalogue, the details
// window, Settings. It connects to the daemon through the server that
// serves it (/clients) in the WUI and through desktop-web's relay in the
// GUI (goframework R309: no port for it), patches its rows in place as the daemon's states
// change (no reloads), and shows each job's progress where the app is.

import { connect, type Link, type Status } from "app-client-typescript";
import { katalogStates, newKatalog, type Row } from "./akapi.ts";
import { button, glyph, h, icon, iconButton, picture } from "./dom.ts";
import { detailsOnly, openDetails, refreshDetails, detailsOpen } from "./details.ts";
import { openRemove } from "./remove.ts";
import { run, runMenuOpen } from "./run.ts";
import { restore } from "./appearance.ts";
import { mountTitleBar } from "./titlebar.ts";
import { openSettings, refreshSettings } from "./settings.ts";
import { cancel, call, copyButton, guiCall, install, jobFor, onCatalogue, onJobs, retry, running, state, tellCatalogue, tellJobs, update, updateAll } from "./store.ts";
import { badges, canRun, uiWord, failureText, installCommand, installTip, isInstalled, mainAction, managed, over, phaseText, progressOf, sortRows, storageText, detailsTitle, titleOf, userRegistries } from "./words.ts";

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
const list = $("list");
const search = $<HTMLInputElement>("search");
// the installed-only toggle in the title bar (the owner, 2026-11-23): its
// aria-pressed is its state
const installedOnly = $<HTMLButtonElement>("installed-only");
const installedOn = (): boolean => installedOnly.getAttribute("aria-pressed") === "true";
function toggleInstalled(): void {
	installedOnly.setAttribute("aria-pressed", String(!installedOn()));
	fetchRows();
}
const registryFilter = $<HTMLSelectElement>("registry-filter");
let selected = ""; // the selected row's app ID
let baseTitle = "App Katalog"; // the brand's name in a branded edition
const rowElements = new Map<string, HTMLElement>();
let fetchedRevision = -1;
let fetching = false;
let fetchAgain = false;

// --- the look: the theme and the corners, kept in this browser (appearance.ts) -----

restore();

// --- the window's own title bar in the GUI (desktop-web, the page draws it) ---------

interface DesktopWeb {
	relay?: (name: string) => Promise<Link>;
	on?: (event: string, handler: (payload: unknown) => void) => unknown;
}
// the shared component (titlebar.ts): the brand's mark and name, the tools
// index.html holds, minimise, maximise and close
mountTitleBar($("titlebar"), {
	icon: h("img", { src: "/favicon.svg", alt: "" }), title: "App Katalog", titleID: "brand-name",
	controls: ["minimize", "maximize", "close"], dimInactive: true,
});
let bridged = false;
function bridge(): void {
	const desktop = (window as unknown as { desktopWeb?: DesktopWeb }).desktopWeb;
	if (bridged || !desktop?.on) return;
	bridged = true;
	// a notification clicked: the window shows the app it was about
	desktop.on("appkatalog.open", (id) => {
		if (typeof id === "string" && id) showDetails(id);
	});
}
bridge();
window.addEventListener("desktopWebReady", bridge);

// showDetails opens an app's details: in the GUI a window of their own
// (the owner, 2026-11-23; gui/details.go), in the WUI the page's dialog.
function showDetails(id: string): void {
	if (inGUI() && !detailsOnly) {
		const row = state.rows.find((each) => each.id === id);
		const asked = guiCall<void>("openDetails", id, row ? detailsTitle(row) : "");
		if (asked) {
			asked.catch(() => openDetails(id));
			return;
		}
	}
	openDetails(id);
}

// inGUI says the page is in appkatalog-gui's window (desktop-web's bridge).
export function inGUI(): boolean {
	return !!(window as unknown as { desktopWeb?: unknown }).desktopWeb;
}

// askStartup asks, once, whether the GUI starts in the tray at login
// (spec 6.7: asked first); the page's server says whether it is the GUI's.
async function askStartup(): Promise<void> {
	if (!inGUI()) return;
	const startup = await guiCall<{ asked: boolean }>("startup")?.catch(() => ({ asked: true }));
	if (!startup || startup.asked) return;
	const dialog = $<HTMLDialogElement>("ask");
	const say = async (on: boolean) => {
		dialog.close();
		await guiCall("setStartup", on)?.catch(() => undefined);
	};
	dialog.replaceChildren(
		h("div", { class: "dialog-head" }, h("h2", { id: "ask-title" }, `Start ${baseTitle} at login?`)),
		h("div", { class: "dialog-body" }, h("p", {}, `${baseTitle} can start in the tray when you log in, to tell you about updates. You can change this in Settings.`)),
		h("div", { class: "dialog-foot" }, button("No", () => say(false), { id: "ask-no" }), button("Start at login", () => say(true), { id: "ask-yes", class: "primary" })));
	dialog.addEventListener("cancel", () => say(false), { once: true });
	dialog.showModal();
}

// --- the rows -------------------------------------------------------------------------

function filter() {
	return { words: search.value.trim(), installed: installedOn(), registry: registryFilter.value };
}

// fetchRows asks the daemon for the list again and patches it in place;
// one fetch at a time, the last one asked for always made.
async function fetchRows(): Promise<void> {
	if (!state.katalog) return;
	if (fetching) {
		fetchAgain = true;
		return;
	}
	fetching = true;
	try {
		const asked = filter();
		const [rows, registries, storage] = await Promise.all([
			call((k) => k.Catalogue(asked)),
			call((k) => k.Registries()),
			call((k) => k.Storage()),
		]);
		if (registries) {
			state.registries = userRegistries(registries);
			showRegistries();
		}
		if (storage) {
			state.storage = storage;
			$("storage-text").textContent = storageText(storage.apps, storage.old, storage.cache);
		}
		if (rows) {
			state.rows = sortRows(rows, asked.words);
			showRows();
		}
		tellCatalogue();
	} finally {
		fetching = false;
		if (fetchAgain) {
			fetchAgain = false;
			fetchRows();
		}
	}
}

let searchTimer = 0;
search.addEventListener("input", () => {
	clearTimeout(searchTimer);
	searchTimer = window.setTimeout(fetchRows, 80);
});
installedOnly.addEventListener("click", toggleInstalled);
registryFilter.addEventListener("change", fetchRows);

function showRegistries(): void {
	const chosen = registryFilter.value;
	const options = [h("option", { value: "" }, "All registries")];
	for (const registry of state.registries) options.push(h("option", { value: registry.id }, registry.name || registry.id));
	registryFilter.replaceChildren(...options);
	registryFilter.value = state.registries.some((r) => r.id === chosen) ? chosen : "";
}

function showRows(): void {
	const seen = new Set<string>();
	let previous: Element | null = null;
	for (const row of state.rows) {
		seen.add(row.id);
		const element = drawRow(row);
		const at: Element | null = previous ? previous.nextElementSibling : list.firstElementChild;
		if (at !== element) list.insertBefore(element, at);
		previous = element;
	}
	for (const [id, element] of rowElements) {
		if (!seen.has(id)) {
			element.remove();
			rowElements.delete(id);
		}
	}
	if (!state.rows.some((row) => row.id === selected)) selected = state.rows[0]?.id ?? "";
	markSelected(false);
	const empty = $("empty");
	empty.hidden = state.rows.length > 0;
	empty.textContent = state.registries.length === 0 ? "No apps yet: add a registry in Settings." : "No app matches.";
}

// drawRow draws a row anew in its element (kept, so the list never jumps):
// the icon centred on two lines (the owner, 2026-11-23): the title, the
// actions as icons (run, download or update, copy, details) or a job's
// progress at the right; under them, smaller, the install command (it
// holds the app ID) and, right-aligned under the icons, the badges and the
// version pair. The install line gives way first.
function drawRow(row: Row): HTMLElement {
	let element = rowElements.get(row.id);
	if (!element) {
		element = h("div", { class: "row", role: "option", id: "row-" + cssID(row.id) });
		element.dataset.id = row.id;
		element.addEventListener("click", () => select(row.id, true));
		element.addEventListener("dblclick", () => showDetails(row.id));
		rowElements.set(row.id, element);
	}
	const job = jobFor(row.id);
	const live = job && !over(job) ? job : undefined;
	const failed = job && job.phase === "failed" ? job : undefined;
	const title = titleOf(row);
	const publisher = row.publisher_name ? `${row.publisher_name} (${row.publisher})` : row.publisher;

	const side = h("div", { class: "side" });
	if (live) {
		const bar = h("div", { class: "bar", role: "progressbar", "aria-label": phaseText(live), "aria-valuemin": 0, "aria-valuemax": 100, "aria-valuenow": Math.round(progressOf(live) * 100) },
			h("div", { style: `width: ${Math.round(progressOf(live) * 100)}%` }));
		side.append(h("div", { class: "progress" }, h("span", { class: "phase" }, phaseText(live)), bar,
			iconButton("stop", "Cancel", () => cancel(live.id), { id: "cancel-" + cssID(row.id) }, "Cancel (Ctrl+.)")));
	} else {
		side.append(actionsOf(row));
	}
	const versions = h("div", { class: "versions" });
	for (const badge of badges(row)) versions.append(h("span", { class: badge.warn ? "chip warn" : "chip" }, badge.text));
	versions.append(versionPair(row)); // its right edge under the icons
	const command = installCommand(row.id);
	element.replaceChildren(
		picture(row.icon, title, "icon", row.id),
		h("div", { class: "title", title: `${title}, by ${publisher}` }, h("span", { class: "name" }, title)),
		side,
		h("div", { class: "command", title: command }, glyph("terminal"), h("code", {}, command)),
		versions,
	);
	if (failed) {
		element.append(h("div", { class: "failure", role: "alert" }, h("span", { title: failureText(failed) }, failureText(failed)),
			failed.kind !== "remove" ? button("Retry", () => retry(failed)) : null));
	}
	element.classList.toggle("selected", row.id === selected);
	element.setAttribute("aria-selected", String(row.id === selected));
	element.setAttribute("aria-label", `${title}, ${row.id}`);
	return element;
}

// none is agoratool's mark for a version that is not there: three crosses
// (its U+26CC) between middle dots, drawn as lines so no font has to hold
// the glyph.
function none(label: string, className: string): HTMLElement {
	const cross = () => {
		const made = glyph("cross");
		made.setAttribute("class", "glyph cross");
		return made;
	};
	return h("span", { class: "none " + className, role: "img", "aria-label": label, title: label }, cross(), "·", cross(), "·", cross());
}

// versionPair is agoratool's "(cloud) latest ➜ (pc) installed": the
// installed one red while an update waits; three red crosses where none
// is installed, three crosses where none is published.
function versionPair(row: Row): HTMLElement {
	const pair = h("div", { class: "pair" });
	pair.append(icon("cloud", `Latest on ${row.channel || "stable"}`),
		row.latest ? h("span", { class: "latest" }, row.latest) : none("none published here", "muted"),
		h("span", { class: "sep", "aria-hidden": "true" }, "➜"),
		icon("pc", isInstalled(row) ? (row.update ? "Installed and active: an update waits" : "Installed and active") : "Not installed"));
	if (isInstalled(row)) pair.append(h("span", { class: row.update ? "old installed" : "installed" }, row.active || "?"));
	else pair.append(none("not installed", "old not-installed"));
	return pair;
}

// actionsOf are the row's actions as icons, always in the same four
// places: run (installed apps with a menu entry), details, copy the
// install command, download or update (disabled while the active version
// is the newest: the icons keep their columns from row to row).
function actionsOf(row: Row): HTMLElement {
	const actions = h("div", { class: "actions" });
	actions.dataset.primary = mainAction(row, undefined); // a narrow window shows this one alone (index.html)
	const id = cssID(row.id);
	const installed = isInstalled(row);
	const runs = canRun(row);
	const several = (row.uis ?? []).length > 1;
	const runButton: HTMLButtonElement = iconButton("run", `Run ${titleOf(row)}`, () => run(row, runButton), { id: "run-" + id, class: "icon-btn run", disabled: !runs, ...(several ? { "aria-haspopup": "menu" } : {}) },
		runs ? `Run ${titleOf(row)}` + (several ? ": " + (row.uis ?? []).map((ui) => uiWord(ui.kind)).join(", ") : "") + (mainAction(row, undefined) === "open" ? " (Ctrl+Enter)" : "")
			: installed ? `${titleOf(row)} has no menu entry: run ${row.command || "it"} from a terminal` : "Not installed");
	actions.append(runButton);
	// run, details, copy, then install or update (the owner, 2026-11-25)
	actions.append(iconButton("info", "Details", () => showDetails(row.id), { id: "info-" + id }, "Details (Enter)"));
	actions.append(copyButton(installCommand(row.id), { id: "copy-" + id }));
	if (installed && row.update) {
		actions.append(iconButton("update", `Update ${titleOf(row)}`, () => update(row.id), { id: "update-" + id, class: "icon-btn update" }, `Update to ${row.latest} (Ctrl+Enter)`));
	} else if (!installed && row.latest) {
		actions.append(iconButton("download", `Install ${titleOf(row)}`, () => install(row.id), { id: "install-" + id, class: "icon-btn download" },
			installTip(row) + " (Ctrl+Enter)"));
	} else {
		actions.append(iconButton("download", installed ? `${titleOf(row)} is up to date` : "Nothing to install", () => undefined,
			{ id: "install-" + id, class: "icon-btn download", disabled: true },
			installed ? `${titleOf(row)} ${row.active ?? ""} is the newest`.replace("  ", " ") : "No version of it runs here"));
	}
	return actions;
}

function cssID(id: string): string {
	return id.replace(/[^a-zA-Z0-9_-]/g, "_");
}

// --- the selection and the keys (spec 6.8) ----------------------------------------------

function select(id: string, focus: boolean): void {
	selected = id;
	markSelected(true);
	if (focus) list.focus();
}

function markSelected(scroll: boolean): void {
	for (const [id, element] of rowElements) {
		const on = id === selected;
		element.classList.toggle("selected", on);
		element.setAttribute("aria-selected", String(on));
		if (on) {
			list.setAttribute("aria-activedescendant", element.id);
			if (scroll) element.scrollIntoView({ block: "nearest" });
		}
	}
}

function move(by: number | "home" | "end"): void {
	if (!state.rows.length) return;
	const index = state.rows.findIndex((row) => row.id === selected);
	let next = by === "home" ? 0 : by === "end" ? state.rows.length - 1 : Math.min(state.rows.length - 1, Math.max(0, (index < 0 ? 0 : index) + by));
	selected = state.rows[next].id;
	markSelected(true);
}

function pageSize(): number {
	const first = list.firstElementChild as HTMLElement | null;
	return Math.max(1, Math.floor(list.clientHeight / (first?.offsetHeight || 60)) - 1);
}

function current(): Row | undefined {
	return state.rows.find((row) => row.id === selected);
}

function mainOfSelected(): void {
	const row = current();
	if (!row) return;
	const job = running(row.id);
	switch (mainAction(row, job)) {
		case "install":
			install(row.id);
			break;
		case "update":
			update(row.id);
			break;
		case "open":
			run(row, document.getElementById("run-" + cssID(row.id)) ?? undefined);
			break;
	}
}

function anyDialogOpen(): boolean {
	return !!document.querySelector("dialog[open]");
}

function inText(target: EventTarget | null): boolean {
	return target instanceof HTMLInputElement && ["text", "search", "number", "url"].includes(target.type) || target instanceof HTMLTextAreaElement || target instanceof HTMLSelectElement;
}

document.addEventListener("keydown", (event) => {
	const ctrl = event.ctrlKey || event.metaKey;
	const key = event.key;
	// the keys a dialog does not take: Settings over the details, F5
	if (key === "F5") {
		event.preventDefault(); // the browser's reload is taken over
		refreshNow();
		return;
	}
	if (runMenuOpen()) return; // Run's menu has the keys (run.ts)
	if (anyDialogOpen()) return; // the dialogs' own keys (details.ts, settings.ts); Escape closes them
	if (ctrl && key.toLowerCase() === "f" && !event.shiftKey) {
		event.preventDefault();
		search.focus();
		search.select();
	} else if (key === "Escape") {
		if (search.value) {
			event.preventDefault();
			search.value = "";
			fetchRows();
		}
	} else if (ctrl && event.shiftKey && key.toLowerCase() === "u") {
		event.preventDefault();
		if (state.catalogue.updates > 0) updateAll();
	} else if (ctrl && key.toLowerCase() === "i" && !event.shiftKey) {
		event.preventDefault();
		toggleInstalled();
	} else if (ctrl && key === ",") {
		event.preventDefault();
		openSettings();
	} else if (ctrl && key === ".") {
		event.preventDefault();
		const job = current() && running(current()!.id);
		if (job) cancel(job.id);
	} else if (ctrl && key === "Enter") {
		event.preventDefault();
		mainOfSelected();
	} else if (key === "Enter" && !ctrl && (event.target === list || event.target === search)) {
		event.preventDefault();
		if (selected) showDetails(selected);
	} else if (key === "Delete" && !inText(event.target)) {
		event.preventDefault();
		const row = current();
		if (row && isInstalled(row) && !managed(row)) openRemove(row.id);
	} else if (!inText(event.target) || event.target === search && (key === "ArrowUp" || key === "ArrowDown" || key === "PageUp" || key === "PageDown")) {
		const moves: Record<string, number | "home" | "end"> = { ArrowUp: -1, ArrowDown: 1, PageUp: -pageSize(), PageDown: pageSize(), Home: "home", End: "end" };
		if (key in moves && !ctrl && !event.altKey) {
			event.preventDefault();
			move(moves[key]);
		}
	}
});

// --- the title bar's buttons, the strip, the footer -------------------------------

$("update-all").addEventListener("click", () => updateAll());
$("settings-button").addEventListener("click", () => openSettings());
$("refresh").addEventListener("click", () => refreshNow());
$("clear-cache").addEventListener("click", async () => {
	const storage = await call((k) => k.ClearCache());
	if (storage) {
		state.storage = storage;
		$("storage-text").textContent = storageText(storage.apps, storage.old, storage.cache);
	}
});

let refreshing = false;
export async function refreshNow(): Promise<void> {
	if (refreshing) return;
	refreshing = true;
	const refresh = $<HTMLButtonElement>("refresh");
	refresh.classList.add("busy");
	refresh.setAttribute("aria-label", "Refreshing the registries");
	refresh.disabled = true;
	await call((k) => k.Refresh(""));
	refresh.classList.remove("busy");
	refresh.setAttribute("aria-label", "Refresh");
	refresh.disabled = false;
	refreshing = false;
	fetchRows();
}

function showCounts(): void {
	const count = state.catalogue.updates;

	const updateAllButton = $("update-all");
	updateAllButton.hidden = count === 0;
	updateAllButton.setAttribute("aria-label", `Update all (${count})`);
	updateAllButton.title = `Update every app with an update: ${count} (Ctrl+Shift+U)`;
	$("update-count").textContent = count > 99 ? "99+" : String(count);
	if (!detailsOnly) document.title = count ? `${baseTitle} (${count})` : baseTitle;
}

function showStrip(): void {
	const strip = $("strip");
	const lines: HTMLElement[] = [];
	if (state.link) lines.push(h("div", { class: state.link.startsWith("connecting") ? "note" : "problem", role: "status" }, state.link));
	for (const problem of state.catalogue.problems ?? []) lines.push(h("div", { class: "problem", role: "alert" }, problem.text));
	strip.replaceChildren(...lines);
}

// --- the edition's brand (spec 8.5): its name, logo and colours ----------------

async function showBrand(): Promise<void> {
	const brand = await call((k) => k.Brand());
	if (!brand) return;
	state.brand = brand;
	if (!brand.id) return;
	$("brand-name").textContent = brand.name;
	baseTitle = brand.name;
	showCounts();
	if (brand.logo) ($("titlebar").querySelector(".brand img") as HTMLImageElement).src = "/brand-logo.png";
	const root = document.documentElement.style;
	if (brand.accent) root.setProperty("--brand-accent", brand.accent);
	if (brand.accent_dark) root.setProperty("--brand-accent-dark", brand.accent_dark);
}

// --- the connection ---------------------------------------------------------------------

onJobs(() => {
	for (const row of state.rows) drawRow(row);
	markSelected(false);
});

function statusText(status: Status): string {
	switch (status.phase) {
		case "connected":
			return "";
		case "connecting":
			return "connecting to appkatalogd…";
		case "waiting":
			return `appkatalogd cannot be reached${status.error ? ": " + status.error : ""}; trying again`;
	}
	return "the connection to appkatalogd ended";
}

// desktopBridge is desktop-web's bridge once its relay is there.
function desktopBridge(): Promise<DesktopWeb> {
	const now = (window as unknown as { desktopWeb?: DesktopWeb }).desktopWeb;
	if (now?.relay) return Promise.resolve(now);
	return new Promise((resolve) => {
		const ready = () => {
			const bridge = (window as unknown as { desktopWeb?: DesktopWeb }).desktopWeb;
			if (bridge?.relay) {
				window.removeEventListener("desktopWebReady", ready);
				resolve(bridge);
			}
		};
		window.addEventListener("desktopWebReady", ready);
	});
}

// way is how the page reaches the daemon: the GUI's server says relay.
async function way(): Promise<{ url?: string; link?: () => Promise<Link> }> {
	let relay = false;
	try {
		relay = ((await (await fetch("/link", { cache: "no-store" })).json()) as { relay?: boolean }).relay === true;
	} catch {
		relay = false;
	}
	if (relay) return { link: async () => (await desktopBridge()).relay!("daemon") };
	const scheme = location.protocol === "https:" ? "wss:" : "ws:";
	return { url: `${scheme}//${location.host}/clients` };
}

way()
	.then((how) => connect({
	...how,
	name: "appkatalog-page",
	reconnect: true,
	onStatus: (status) => {
		state.link = statusText(status);
		showStrip();
	},
	onConnected: () => {
		fetchedRevision = -1;
		fetchRows();
	},
	states: katalogStates({
		"katalog.jobs": (value) => {
			state.jobs = value?.jobs ?? [];
			tellJobs();
		},
		"katalog.catalogue": (value) => {
			if (!value) return;
			state.catalogue = value;
			showCounts();
			showStrip();
			if (value.revision !== fetchedRevision) {
				fetchedRevision = value.revision;
				fetchRows();
			}
		},
	}),
}))
	.then((connection) => {
		state.katalog = newKatalog(connection);
		state.link = "";
		showStrip();
		fetchRows();
		if (detailsOnly) {
			// the details window: the details alone (its registries known first)
			showBrand().finally(() => fetchRows()).finally(() => openDetails(detailsOnly));
			return;
		}
		// the first start's question names the edition: asked once its brand is known
		showBrand().finally(() => askStartup());
	})
	.catch((error) => {
		state.link = "appkatalogd cannot be reached: " + String(error?.message ?? error);
		showStrip();
	});

onCatalogue(() => {
	if (detailsOpen()) refreshDetails();
	refreshSettings();
});

if (detailsOnly) document.body.classList.add("details-window");
showCounts();
showStrip();
list.focus();
