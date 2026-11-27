// What the page knows of the daemon's state, and the actions every part
// of the page shares (the list, the details window, Settings).

import { NotConnectedError } from "app-client-typescript";
import type { Asks, BrandInfo, CatalogueState, Job, Katalog, Registry, Row, Storage } from "./akapi.ts";
import { over, uiWord } from "./words.ts";
import { glyph, iconButton, type Attrs } from "./dom.ts";

export const state = {
	katalog: undefined as Katalog | undefined,
	catalogue: { revision: 0, updates: 0, problems: [] } as CatalogueState,
	jobs: [] as Job[],
	registries: [] as Registry[],
	rows: [] as Row[],
	storage: { apps: 0, cache: 0, old: 0 } as Storage,
	link: "connecting to appkatalogd…", // "" once connected
	brand: undefined as BrandInfo | undefined,
};

type Listener = () => void;
const listeners = { jobs: new Set<Listener>(), catalogue: new Set<Listener>() };

export function onJobs(listener: Listener): () => void {
	listeners.jobs.add(listener);
	return () => listeners.jobs.delete(listener);
}
export function onCatalogue(listener: Listener): () => void {
	listeners.catalogue.add(listener);
	return () => listeners.catalogue.delete(listener);
}
export function tellJobs(): void {
	for (const listener of listeners.jobs) listener();
}
export function tellCatalogue(): void {
	for (const listener of listeners.catalogue) listener();
}

// jobFor is an app's job to show: the one running or waiting, else the
// last that ended (a failure stays shown under the row until the next).
export function jobFor(id: string): Job | undefined {
	let last: Job | undefined;
	for (const job of state.jobs) {
		if (job.app !== id) continue;
		if (!over(job)) return job;
		last = job;
	}
	return last;
}

// running is an app's job running or waiting.
export function running(id: string): Job | undefined {
	const job = jobFor(id);
	return job && !over(job) ? job : undefined;
}

// call runs work on the daemon; a failure is shown, never thrown.
export async function call<T>(work: (katalog: Katalog) => Promise<T>): Promise<T | undefined> {
	if (!state.katalog) {
		toast("Not connected to appkatalogd");
		return undefined;
	}
	try {
		return await work(state.katalog);
	} catch (error) {
		toast(error instanceof NotConnectedError ? "Not connected to appkatalogd" : messageOf(error));
		return undefined;
	}
}

export function messageOf(error: unknown): string {
	if (error && typeof error === "object" && "message" in error) return String((error as { message: unknown }).message);
	return String(error);
}

let toastTimer = 0;
export function toast(text: string): void {
	let element = document.getElementById("toast");
	if (!element) {
		element = document.createElement("div");
		element.id = "toast";
		element.className = "toast";
		element.setAttribute("role", "status");
		document.body.appendChild(element);
	}
	element.textContent = text;
	element.hidden = false;
	clearTimeout(toastTimer);
	toastTimer = window.setTimeout(() => (element!.hidden = true), 5000);
}

// registryName is a registry's name from its signed index, never its URL.
export function registryName(id: string): string {
	const found = state.registries.find((registry) => registry.id === id);
	return found?.name || id;
}

// The actions.
// install installs an app; a first install of an app that asks
// something (spec 6.4: its file types, URL schemes, starting at login)
// asks it first, in one dialog, each answer no unless ticked.
export async function install(id: string, version?: string, use?: boolean): Promise<void> {
	const row = state.rows.find((each) => each.id === id);
	const asks = row && !(row.installed ?? []).length ? row.asks : undefined;
	if (!asks) {
		await call((k) => k.Install({ id, version, use }));
		return;
	}
	const answers = await askFirstInstall(row!.title || id, asks);
	if (!answers) return; // cancelled: nothing installed
	await call((k) => k.Install({ id, version, use, ...answers }));
}

function askFirstInstall(title: string, asks: Asks): Promise<{ defaults: boolean; handlers: boolean; autostart: boolean } | undefined> {
	const dialog = document.getElementById("first-install") as HTMLDialogElement;
	return new Promise((resolve) => {
		let answered = false;
		const box = (id: string, text: string) => {
			const input = document.createElement("input");
			input.type = "checkbox";
			input.id = id;
			const label = document.createElement("label");
			label.append(input, " " + text);
			const line = document.createElement("p");
			line.append(label);
			return { input, line };
		};
		const types = asks.file_types?.length ? box("ask-defaults", `Open ${asks.file_types.join(", ")} with ${title} by default`) : undefined;
		const schemes = asks.schemes?.length ? box("ask-handlers", `Handle ${asks.schemes.map((s) => s + ":").join(", ")} links with ${title}`) : undefined;
		const login = asks.autostart ? box("ask-autostart", `Start ${title} at login`) : undefined;
		const finish = (answers?: { defaults: boolean; handlers: boolean; autostart: boolean }) => {
			if (answered) return;
			answered = true;
			if (dialog.open) dialog.close();
			resolve(answers);
		};
		const head = document.createElement("div");
		head.className = "dialog-head";
		const h2 = document.createElement("h2");
		h2.id = "first-install-title";
		h2.textContent = `Install ${title}`;
		head.append(h2);
		const body = document.createElement("div");
		body.className = "dialog-body";
		const intro = document.createElement("p");
		intro.textContent = `${title} asks:`;
		body.append(intro, ...[types, schemes, login].filter((each) => each).map((each) => each!.line));
		const foot = document.createElement("div");
		foot.className = "dialog-foot";
		const cancelButton = document.createElement("button");
		cancelButton.type = "button";
		cancelButton.id = "first-install-cancel";
		cancelButton.textContent = "Cancel";
		cancelButton.onclick = () => finish(undefined);
		const go = document.createElement("button");
		go.type = "button";
		go.id = "first-install-go";
		go.className = "primary";
		go.textContent = "Install";
		go.onclick = () => finish({ defaults: !!types?.input.checked, handlers: !!schemes?.input.checked, autostart: !!login?.input.checked });
		foot.append(cancelButton, go);
		dialog.replaceChildren(head, body, foot);
		dialog.addEventListener("close", () => finish(undefined), { once: true });
		dialog.showModal();
		go.focus();
	});
}
export const update = (id: string) => call((k) => k.Update({ ids: [id] }));
export const updateAll = () => call((k) => k.Update({ all: true }));
export const cancel = (job: string) => call((k) => k.Cancel(job));

// retry starts a failed job again.
export function retry(job: Job): void {
	if (job.kind === "update") update(job.app);
	else if (job.kind === "install") install(job.app, job.version);
}

// guiCall is a call bound by appkatalog-gui (desktop-web's bridge: open,
// startup, setStartup), undefined outside the GUI.
export function guiCall<T>(name: string, ...args: unknown[]): Promise<T> | undefined {
	const bridge = (window as unknown as { desktopWeb?: { invoke?: (name: string, ...args: unknown[]) => Promise<T> } }).desktopWeb;
	return bridge?.invoke?.(name, ...args);
}

// openApp starts an installed app's UI of kind ("gui", "tui", "wui"; ""
// its first, or its main command), in the UI's process (never the
// daemon's): the GUI's bound call, the WUI's server.
export async function openApp(row: Row, kind = ""): Promise<void> {
	try {
		const bound = guiCall<void>("open", row.id, kind);
		if (bound) {
			await bound;
			toast(`Starting ${row.title}` + (kind ? ` (${uiWord(kind)})` : ""));
			return;
		}
		const answer = await fetch("/open", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ id: row.id, ui: kind }) });
		if (!answer.ok) {
			const body = await answer.json().catch(() => ({ error: answer.statusText }));
			toast(`${row.title}: ${body.error ?? answer.statusText}`);
			return;
		}
		toast(`Starting ${row.title}` + (kind ? ` (${uiWord(kind)})` : ""));
	} catch (error) {
		toast(messageOf(error));
	}
}

// copy puts text on the clipboard (through a selected text area where
// the browser keeps the clipboard API from the page) and says so: true
// once copied, else the text is shown to copy by hand.
export async function copy(text: string, what: string): Promise<boolean> {
	let done = false;
	try {
		await navigator.clipboard.writeText(text);
		done = true;
	} catch {
		const area = document.createElement("textarea");
		area.value = text;
		area.setAttribute("readonly", "");
		area.style.position = "fixed";
		area.style.opacity = "0";
		document.body.append(area);
		area.select();
		try {
			done = document.execCommand("copy");
		} catch {
			done = false;
		}
		area.remove();
	}
	toast(done ? `${what} copied: ${text}` : text);
	return done;
}

// copyButton is the copy icon of an install line: it copies exactly text
// and shows a check for a moment ("Copied").
export function copyButton(text: string, attrs: Attrs = {}): HTMLButtonElement {
	const tip = `Copy: ${text}`;
	const made = iconButton("copy", "Copy the install command", async () => {
		if (!(await copy(text, "The install command"))) return;
		made.classList.add("copied");
		made.replaceChildren(glyph("check"));
		made.title = "Copied";
		window.setTimeout(() => {
			made.classList.remove("copied");
			made.replaceChildren(glyph("copy"));
			made.title = tip;
		}, 1200);
	}, attrs, tip);
	return made;
}
