// What the page knows of the daemon's state, and the actions every part
// of the page shares (the list, the details window, Settings).

import { NotConnectedError } from "app-client-typescript";
import type { CatalogueState, Job, Katalog, Registry, Row, Storage } from "./akapi.ts";
import { over } from "./words.ts";

export const state = {
	katalog: undefined as Katalog | undefined,
	catalogue: { revision: 0, updates: 0, problems: [] } as CatalogueState,
	jobs: [] as Job[],
	registries: [] as Registry[],
	rows: [] as Row[],
	storage: { apps: 0, cache: 0, old: 0 } as Storage,
	link: "connecting to appkatalogd…", // "" once connected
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
export const install = (id: string, version?: string, use?: boolean) => call((k) => k.Install({ id, version, use }));
export const update = (id: string) => call((k) => k.Update({ ids: [id] }));
export const updateAll = () => call((k) => k.Update({ all: true }));
export const cancel = (job: string) => call((k) => k.Cancel(job));

// retry starts a failed job again.
export function retry(job: Job): void {
	if (job.kind === "update") update(job.app);
	else if (job.kind === "install") install(job.app, job.version);
}

// openApp starts an installed app's main command: the page's own server
// starts it (the UI's process, never the daemon's).
export async function openApp(row: Row): Promise<void> {
	try {
		const answer = await fetch("/open", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ id: row.id }) });
		if (!answer.ok) {
			const body = await answer.json().catch(() => ({ error: answer.statusText }));
			toast(`${row.title}: ${body.error ?? answer.statusText}`);
			return;
		}
		toast(`Starting ${row.title}`);
	} catch (error) {
		toast(messageOf(error));
	}
}

// copy puts text on the clipboard.
export async function copy(text: string, what: string): Promise<void> {
	try {
		await navigator.clipboard.writeText(text);
		toast(`${what} copied`);
	} catch {
		toast(text);
	}
}
