// Settings (spec 6.5): one dialog with its parts in one scroll:
// Appearance, Registries, Updates, Startup (the GUI's), Storage, Trust,
// About.

import type { FleetStatus, Publisher, Registry, Settings } from "./akapi.ts";
import { button, h } from "./dom.ts";
import { call, guiCall, state, toast } from "./store.ts";
import { shortDate } from "./words.ts";

const dialog = document.getElementById("settings") as HTMLDialogElement;
let settings: Settings | undefined;
let trust: Publisher[] = [];
let fleet: FleetStatus | undefined;
let startup: { available: boolean; on: boolean } = { available: false, on: false };

export async function openSettings(): Promise<void> {
	await load();
	draw();
	if (!dialog.open) dialog.showModal();
	(dialog.querySelector("input, select, button") as HTMLElement | null)?.focus();
}

async function load(): Promise<void> {
	const [got, registries, publishers, organisation] = await Promise.all([call((k) => k.Settings()), call((k) => k.Registries()), call((k) => k.Trust()), call((k) => k.Fleet())]);
	fleet = organisation;
	if (got) settings = got;
	if (registries) state.registries = registries;
	if (publishers) trust = publishers;
	if (!(window as unknown as { desktopWeb?: unknown }).desktopWeb) {
		startup = { available: false, on: false }; // the GUI's alone
		return;
	}
	try {
		const got = await guiCall<{ on: boolean }>("startup");
		startup = got ? { available: true, on: got.on === true } : { available: false, on: false };
	} catch {
		startup = { available: false, on: false };
	}
}

// refreshSettings draws Settings again after the catalogue changed.
export async function refreshSettings(): Promise<void> {
	if (!dialog.open) return;
	const focused = document.activeElement?.id;
	await load();
	draw();
	if (focused) document.getElementById(focused)?.focus();
}

dialog.addEventListener("close", () => (document.getElementById("list") as HTMLElement).focus());

async function save(change: (s: Settings) => void): Promise<void> {
	if (!settings) return;
	const next = { ...settings };
	change(next);
	const saved = await call((k) => k.SetSettings(next));
	if (saved) settings = saved;
	draw();
}

function part(title: string, ...children: (Node | null)[]): HTMLElement {
	return h("section", { class: "settings-part" }, h("h3", {}, title), ...children);
}

function draw(): void {
	const s = settings ?? {};
	const focused = document.activeElement?.id;
	const theme = document.documentElement.dataset.theme === "dark" ? "dark" : "light";
	const themes = h("div", { class: "form", role: "radiogroup", "aria-label": "Theme" });
	for (const [value, label] of [["light", "Light"], ["dark", "Dark"]]) {
		const radio = h("input", { type: "radio", name: "theme", id: "theme-" + value, value }) as HTMLInputElement;
		radio.checked = theme === value;
		radio.addEventListener("change", () => {
			document.documentElement.dataset.theme = value;
			try {
				localStorage.setItem("appkatalog-theme", value);
			} catch {
				// kept for this visit only
			}
		});
		themes.append(h("label", {}, radio, " " + label));
	}
	const language = h("input", { type: "text", id: "language", value: s.language ?? "", placeholder: "en", size: 6, "aria-label": "Language" }) as HTMLInputElement;
	language.addEventListener("change", () => save((next) => (next.language = language.value.trim())));

	const hours = h("input", { type: "number", id: "check-hours", min: 1, max: 168, value: s.check_hours ?? 6, "aria-label": "Check every (hours)" }) as HTMLInputElement;
	hours.addEventListener("change", () => save((next) => (next.check_hours = Math.max(1, Number(hours.value) || 6))));
	const policy = h("select", { id: "default-policy", "aria-label": "Default for new installs" }, h("option", { value: "notify" }, "Tell me"), h("option", { value: "auto" }, "Install automatically")) as HTMLSelectElement;
	policy.value = s.policy ?? "notify";
	policy.addEventListener("change", () => save((next) => (next.policy = policy.value)));

	const cache = h("input", { type: "number", id: "cache-cap", min: 64, value: s.cache_mb ?? 2000, "aria-label": "Cache cap (MB)" }) as HTMLInputElement;
	cache.addEventListener("change", () => save((next) => (next.cache_mb = Math.max(64, Number(cache.value) || 2000))));

	const startupPart = startup.available ? part("Startup", h("label", {}, (() => {
		const box = h("input", { type: "checkbox", id: "start-at-login" }) as HTMLInputElement;
		box.checked = startup.on;
		box.addEventListener("change", async () => {
			const changed = await guiCall<{ on: boolean }>("setStartup", box.checked)?.catch(() => undefined);
			if (!changed) toast("Could not change starting at login");
			startup.on = box.checked;
		});
		return box;
	})(), " Start appkatalog in the tray at login")) : null;

	dialog.replaceChildren(
		h("div", { class: "dialog-head" }, h("h2", { id: "settings-title" }, "Settings"), button("Close", () => dialog.close(), { title: "Close (Escape)" })),
		h("div", { class: "dialog-body" },
			part("Appearance", themes, h("p", {}, h("label", {}, "Language ", language))),
			part("Registries", ...state.registries.map(registryPart), state.brand?.user_registries === false ? h("p", { class: "muted" }, "This edition adds only its own registries.") : addRegistry()),
			part("Updates", h("p", {}, h("label", {}, "Check every ", hours, " hours")), h("p", {}, h("label", {}, "Default for new installs ", policy))),
			startupPart,
			part("Storage", h("p", {}, h("label", {}, "Cache cap ", cache, " MB")), h("p", { class: "muted" }, "The totals and Clear cache are in the footer; each app's sizes in its details.")),
			part("Trust", ...trustPart()),
			fleet?.managed ? part("Organisation", ...organisationPart(fleet)) : null,
			part("About", h("p", { id: "about" }, state.brand?.id ? (state.brand.about || state.brand.name) : "App Katalog: apps from signed registries."),
				state.brand?.powered_by === false ? null : h("p", { class: "muted" }, "Powered by App Katalog")),
		));
	if (focused) document.getElementById(focused)?.focus();
}

function registryPart(registry: Registry, index: number): HTMLElement {
	const on = h("input", { type: "checkbox", id: "registry-on-" + index }) as HTMLInputElement;
	on.checked = registry.enabled;
	on.addEventListener("change", async () => {
		const registries = await call((k) => k.EnableRegistry({ id: registry.id, enabled: on.checked }));
		if (registries) state.registries = registries;
		draw();
	});
	let status = registry.problem ? `could not be refreshed: ${registry.problem.replace(/^not refreshed: /, "")}; showing the last good copy` : "";
	if (!status && registry.refreshed) status = `refreshed ${shortDate(registry.refreshed)} ${registry.refreshed.slice(11, 16)}, index valid until ${shortDate(registry.expires)}`;
	const rootID = (registry.root ?? "").split(":")[0];
	return h("div", { class: "registry" },
		h("div", { class: "line" }, h("label", {}, on, " "), h("strong", {}, registry.name || registry.id), h("span", { class: "muted" }, registry.url), h("span", { class: "grow" }),
			button("Refresh", async () => {
				await call((k) => k.Refresh(registry.id));
				refreshSettings();
			}, { id: "registry-refresh-" + index }),
			button("Move up", () => moveRegistry(registry, index - 1), { disabled: index === 0, id: "registry-up-" + index }),
			button("Move down", () => moveRegistry(registry, index + 1), { disabled: index === state.registries.length - 1, id: "registry-down-" + index }),
			(state.brand?.locked ?? []).includes(registry.id) ? h("span", { class: "muted", title: "This edition's own registry: it stays" }, "Locked") : button("Remove", () => confirmRemove(registry), { class: "danger", id: "registry-remove-" + index })),
		h("div", { class: registry.problem ? "failure" : "muted" }, `${registry.apps} apps · root key ${rootID}${registry.first_use ? " (pinned at first use)" : ""}${status ? " · " + status : ""}`));
}

// confirmRemove asks before a registry goes, as the TUI does; Cancel has
// the focus, so Enter removes nothing (goframework R211).
function confirmRemove(registry: Registry): void {
	const ask = document.getElementById("confirm") as HTMLDialogElement;
	const go = button("Remove", async () => {
		ask.close();
		const registries = await call((k) => k.RemoveRegistry(registry.id));
		if (registries) state.registries = registries;
		draw();
	}, { class: "danger", id: "confirm-remove" });
	const cancel = button("Cancel", () => ask.close(), { id: "confirm-cancel" });
	ask.replaceChildren(
		h("div", { class: "dialog-head" }, h("h2", { id: "confirm-title" }, "Remove registry")),
		h("div", { class: "dialog-body" }, h("p", {}, `Remove ${registry.name || registry.id}? The apps installed from it stay.`)),
		h("div", { class: "dialog-foot" }, cancel, go));
	ask.showModal();
	cancel.focus();
}

async function moveRegistry(registry: Registry, position: number): Promise<void> {
	const registries = await call((k) => k.MoveRegistry({ id: registry.id, position }));
	if (registries) state.registries = registries;
	draw();
}

function addRegistry(): HTMLElement {
	const url = h("input", { type: "text", id: "add-url", placeholder: "https://… or file:///…", "aria-label": "Registry URL" }) as HTMLInputElement;
	const key = h("input", { type: "text", id: "add-key", placeholder: "root key <id>:ed25519:<key>", "aria-label": "Root key" }) as HTMLInputElement;
	const warning = h("p", { class: "failure", hidden: true }, "Without a root key, the key the registry shows is trusted at first use: give the key its owner publishes where you can.");
	key.addEventListener("input", () => (warning.hidden = key.value.trim() !== "" || url.value.trim() === ""));
	url.addEventListener("input", () => (warning.hidden = key.value.trim() !== "" || url.value.trim() === ""));
	const add = button("Add registry", async () => {
		if (!url.value.trim()) return;
		const added = await call((k) => k.AddRegistry({ url: url.value.trim(), key: key.value.trim() || undefined }));
		if (added) {
			toast(`${added.name || added.id} added`);
			refreshSettings();
		}
	}, { id: "add-registry" });
	return h("div", {}, h("div", { class: "form" }, url, key, add), warning);
}

function trustPart(): HTMLElement[] {
	if (!trust.length) return [h("p", { class: "muted" }, "No publisher's keys pinned yet: they are pinned at the first install.")];
	return trust.map((publisher) => h("div", { class: "registry" },
		h("div", { class: "line" }, h("strong", {}, publisher.id), h("span", { class: "muted" }, `since ${shortDate(publisher.pinned)}${publisher.vouched ? ", vouched by " + publisher.vouched : ""}`)),
		...(publisher.keys ?? []).map((key) => h("div", { class: "muted" }, `${key.id}${key.retired ? " retired " + shortDate(key.retired) : ""}${key.revoked ? " revoked since " + shortDate(key.revoked) : ""}`)),
		publisher.changed ? h("div", { class: "failure" }, `Key change waiting: ${publisher.changed.id} `, button("Accept new key", async () => {
			if (await call((k) => k.AcceptKey({ publisher: publisher.id, key: publisher.changed!.id }))) refreshSettings();
		})) : null));
}

function organisationPart(status: FleetStatus): HTMLElement[] {
	const lines = [h("p", { id: "organisation" }, `Managed by ${status.fleet} (policy ${status.serial ?? 0})`)];
	if (status.enrolled) lines.push(h("p", { class: "muted" }, `Enrolled as ${status.machine} in ${(status.groups ?? []).join(", ")} at ${status.url}${status.contact ? ", last contact " + status.contact : ""}`));
	if (status.expired) lines.push(h("p", { class: "failure" }, "The policy has expired: its rules stay, required installs wait for a new one."));
	if (status.problem) lines.push(h("p", { class: "failure" }, status.problem));
	return lines;
}
