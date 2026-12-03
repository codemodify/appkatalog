// Settings (spec 6.5), in agoratool's look (the owner, 2026-11-22): a
// dialog titled Settings with an x, groups each with a title bar over its
// body (UI: Theme, Corners, Language; Registries; Updates; Startup, the
// GUI's; Storage; Trust; Organisation; About), Close and Save at the
// bottom (no credit line: the owner, 2026-11-22). The settings are staged: the theme and the corners show at once
// across the page, everything is kept only by Save, and Close, the x and
// Escape put the page back as it was. A registry's own buttons (add,
// enable, refresh, move, remove) act at once, as they did.

import type { FleetStatus, Publisher, Registry, SelfInfo, Settings } from "./akapi.ts";
import { currentRounded, currentTheme, keep, show, themes, type Theme } from "./appearance.ts";
import { button, h, iconButton } from "./dom.ts";
import { call, guiCall, state, toast } from "./store.ts";
import { aboutText, runtimesText, shortDate, userRegistries } from "./words.ts";

const dialog = document.getElementById("settings") as HTMLDialogElement;
let settings: Settings | undefined;
let trust: Publisher[] = [];
let fleet: FleetStatus | undefined;
let startup: { available: boolean; on: boolean } = { available: false, on: false };

// the staged settings: what the dialog shows, kept by Save; the look the
// page had when it opened, put back unless saved
interface Draft { settings: Settings; theme: Theme; rounded: boolean; startup: boolean }
let draft: Draft | undefined;
let before: { theme: Theme; rounded: boolean } = { theme: "light", rounded: false };
let saved = false;

export async function openSettings(): Promise<void> {
	if (dialog.open) return;
	await load();
	before = { theme: currentTheme(), rounded: currentRounded() };
	draft = { settings: { ...(settings ?? {}) }, theme: before.theme, rounded: before.rounded, startup: startup.on };
	saved = false;
	draw();
	dialog.showModal();
	(dialog.querySelector("#theme-picker [aria-checked=true]") as HTMLElement | null)?.focus();
}

async function load(): Promise<void> {
	const [got, registries, publishers, organisation] = await Promise.all([call((k) => k.Settings()), call((k) => k.Registries()), call((k) => k.Trust()), call((k) => k.Fleet())]);
	fleet = organisation;
	if (got) settings = got;
	if (registries) state.registries = userRegistries(registries);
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

// refreshSettings draws Settings again after the catalogue changed; the
// staged settings stay.
export async function refreshSettings(): Promise<void> {
	if (!dialog.open) return;
	const focused = document.activeElement?.id;
	await load();
	draw();
	if (focused) document.getElementById(focused)?.focus();
}

// Close, the x and Escape: the page's look as it was, nothing kept.
dialog.addEventListener("close", () => {
	if (!saved) show(before.theme, before.rounded);
	draft = undefined;
	(document.getElementById("list") as HTMLElement).focus();
});

// save keeps the staged settings: the daemon's, the GUI's start at login,
// the look in this browser; then closes.
async function save(): Promise<void> {
	if (!draft) return;
	const next = draft;
	if (settings && JSON.stringify(next.settings) !== JSON.stringify(settings)) {
		const got = await call((k) => k.SetSettings(next.settings));
		if (!got) return; // the toast says why; the dialog stays
		settings = got;
	}
	if (startup.available && next.startup !== startup.on) {
		const changed = await guiCall<{ on: boolean }>("setStartup", next.startup)?.catch(() => undefined);
		if (changed) startup.on = next.startup;
		else toast("Could not change starting at login");
	}
	keep(next.theme, next.rounded);
	show(next.theme, next.rounded);
	saved = true;
	dialog.close();
}

// group is one of the dialog's groups: its title bar, its body.
function group(title: string, id: string, ...children: (Node | null)[]): HTMLElement {
	return h("section", { class: "settings-group", id: "group-" + id, "aria-label": title },
		h("div", { class: "settings-group-title" }, title), h("div", { class: "settings-group-body" }, ...children));
}

// sub is a part of a group under its grey label.
function sub(label: string, ...children: (Node | null)[]): HTMLElement {
	return h("div", { class: "settings-sub" }, h("div", { class: "settings-sublabel" }, label), ...children);
}

// picker is a row of buttons picking one value, each a preview of what it
// picks; the arrow keys move through it as through radio buttons.
function picker<T>(id: string, label: string, options: readonly (readonly [T, string, string])[], value: T, pick: (value: T) => void): HTMLElement {
	const row = h("div", { class: "picker", id, role: "radiogroup", "aria-label": label });
	const buttons: HTMLButtonElement[] = [];
	options.forEach(([option, text, key], index) => {
		const on = option === value;
		const made = h("button", { type: "button", role: "radio", id: `${id.replace(/-picker$/, "")}-${key}`, "data-pick": key, "aria-checked": String(on), tabindex: on ? 0 : -1, class: on ? "active" : undefined }, text);
		made.addEventListener("click", () => choose(index));
		buttons.push(made);
	});
	function choose(index: number): void {
		buttons.forEach((each, at) => {
			each.classList.toggle("active", at === index);
			each.setAttribute("aria-checked", String(at === index));
			each.tabIndex = at === index ? 0 : -1;
		});
		buttons[index].focus();
		pick(options[index][0]);
	}
	row.addEventListener("keydown", (event) => {
		const at = buttons.indexOf(document.activeElement as HTMLButtonElement);
		if (at < 0) return;
		const step = event.key === "ArrowRight" || event.key === "ArrowDown" ? 1 : event.key === "ArrowLeft" || event.key === "ArrowUp" ? -1 : 0;
		if (!step) return;
		event.preventDefault();
		choose((at + step + buttons.length) % buttons.length);
	});
	row.append(...buttons);
	return row;
}

function draw(): void {
	if (!draft) return;
	const d = draft;
	const s = d.settings;
	const focused = document.activeElement?.id;

	const themePicker = picker("theme-picker", "Theme", themes.map(([id, text]) => [id, text, id] as const), d.theme, (theme) => {
		d.theme = theme;
		show(d.theme, d.rounded); // a preview: kept by Save
	});
	const cornersPicker = picker("corners-picker", "Corners", [[false, "Square", "square"], [true, "Rounded", "rounded"]] as const, d.rounded, (rounded) => {
		d.rounded = rounded;
		show(d.theme, d.rounded);
	});
	const language = h("input", { type: "text", id: "language", value: s.language ?? "", placeholder: "en", size: 6, "aria-label": "Language" }) as HTMLInputElement;
	language.addEventListener("input", () => (s.language = language.value.trim()));

	const hours = h("input", { type: "number", id: "check-hours", min: 1, max: 168, value: s.check_hours ?? 6, "aria-label": "Check every (hours)" }) as HTMLInputElement;
	hours.addEventListener("input", () => (s.check_hours = Math.max(1, Number(hours.value) || 6)));
	const policy = h("select", { id: "default-policy", "aria-label": "Default for new installs" }, h("option", { value: "notify" }, "Tell me"), h("option", { value: "auto" }, "Install automatically")) as HTMLSelectElement;
	policy.value = s.policy ?? "notify";
	policy.addEventListener("change", () => (s.policy = policy.value));

	const cache = h("input", { type: "number", id: "cache-cap", min: 64, value: s.cache_mb ?? 2000, "aria-label": "Cache cap (MB)" }) as HTMLInputElement;
	cache.addEventListener("input", () => (s.cache_mb = Math.max(64, Number(cache.value) || 2000)));

	let startupGroup: HTMLElement | null = null;
	if (startup.available) {
		const box = h("input", { type: "checkbox", id: "start-at-login" }) as HTMLInputElement;
		box.checked = d.startup;
		box.addEventListener("change", () => (d.startup = box.checked));
		startupGroup = group("Startup", "startup", h("label", { class: "check" }, box, " Start App Katalog in the tray at login"));
	}

	dialog.replaceChildren(
		h("div", { class: "dialog-head" }, h("h2", { id: "settings-title" }, "Settings"),
			iconButton("close", "Close", () => dialog.close(), { id: "settings-x", class: "icon-btn head-close" }, "Close (Escape): nothing kept")),
		h("div", { class: "dialog-body settings-body" },
			group("UI", "ui", sub("Theme", themePicker), sub("Corners", cornersPicker), sub("Language", h("label", { class: "check" }, language, h("span", { class: "muted" }, " a code: en, de, …")))),
			group("Registries", "registries", state.brand?.user_registries === false ? h("p", { class: "muted" }, "This edition adds only its own registries.") : addRegistry(),
				...state.registries.map(registryPart)),
			group("Updates", "updates", sub("Check for updates every", h("label", { class: "check" }, hours, " hours")), sub("For new installs", policy)),
			startupGroup,
			group("Storage", "storage", sub("Keep the cache under", h("label", { class: "check" }, cache, " MB")), h("p", { class: "muted" }, "The totals and Clear cache are in the footer; each app's sizes in its details.")),
			group("Trust", "trust", ...trustPart()),
			fleet?.managed ? group("Organisation", "organisation", ...organisationPart(fleet)) : null,
			group("About", "about", h("p", { id: "about" }, state.brand?.id ? (state.brand.about || state.brand.name) : "App Katalog: apps from signed registries."), aboutPart()),
		),
		h("div", { class: "dialog-foot" },
			button("Close", () => dialog.close(), { id: "settings-close", title: "Close (Escape): nothing kept" }),
			button("Save", () => void save(), { id: "settings-save", class: "primary", title: "Keep these settings" })));
	if (focused) document.getElementById(focused)?.focus();
}

function registryPart(registry: Registry, index: number): HTMLElement {
	const on = h("input", { type: "checkbox", id: "registry-on-" + index }) as HTMLInputElement;
	on.checked = registry.enabled;
	on.addEventListener("change", async () => {
		const registries = await call((k) => k.EnableRegistry({ id: registry.id, enabled: on.checked }));
		if (registries) state.registries = userRegistries(registries);
		draw();
	});
	let status = registry.problem ? `could not be refreshed: ${registry.problem.replace(/^not refreshed: /, "")}; showing the last good copy` : "";
	if (!status && registry.refreshed) status = `refreshed ${shortDate(registry.refreshed)} ${registry.refreshed.slice(11, 16)}, index valid until ${shortDate(registry.expires)}`;
	const rootID = (registry.root ?? "").split(":")[0];
	const locked = (state.brand?.locked ?? []).includes(registry.id);
	return h("div", { class: "registry" },
		h("div", { class: "line" }, h("label", { title: registry.enabled ? "On: its apps are listed" : "Off" }, on), h("strong", {}, registry.name || registry.id), h("span", { class: "muted url" }, registry.url), h("span", { class: "grow" }),
			iconButton("refresh", "Refresh", async () => {
				await call((k) => k.Refresh(registry.id));
				refreshSettings();
			}, { id: "registry-refresh-" + index }, `Read ${registry.name || registry.id} again`),
			iconButton("up", "Move up", () => moveRegistry(registry, index - 1), { disabled: index === 0, id: "registry-up-" + index }, "Move up: an app's source is the first registry listing it"),
			iconButton("down", "Move down", () => moveRegistry(registry, index + 1), { disabled: index === state.registries.length - 1, id: "registry-down-" + index }),
			locked ? h("span", { class: "muted", title: "This edition's own registry: it stays" }, "Locked") : iconButton("trash", "Remove", () => confirmRemove(registry), { class: "icon-btn danger", id: "registry-remove-" + index }, `Remove ${registry.name || registry.id}`)),
		h("div", { class: registry.problem ? "failure" : "muted" }, `${registry.apps} apps · root key ${rootID}${registry.first_use ? " (pinned at first use)" : ""}${status ? " · " + status : ""}`));
}

// confirmRemove asks before a registry goes, as the TUI does; Cancel has
// the focus, so Enter removes nothing (goframework R211).
function confirmRemove(registry: Registry): void {
	const ask = document.getElementById("confirm") as HTMLDialogElement;
	const go = button("Remove", async () => {
		ask.close();
		const registries = await call((k) => k.RemoveRegistry(registry.id));
		if (registries) state.registries = userRegistries(registries);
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
	if (registries) state.registries = userRegistries(registries);
	draw();
}

function addRegistry(): HTMLElement {
	const url = h("input", { type: "text", id: "add-url", placeholder: "https://… or file:///…", "aria-label": "Registry URL" }) as HTMLInputElement;
	const key = h("input", { type: "text", id: "add-key", placeholder: "root key <id>:ed25519:<key>", "aria-label": "Root key" }) as HTMLInputElement;
	const warning = h("p", { class: "failure", hidden: true }, "Without a root key, the key the registry shows is trusted at first use: give the key its owner publishes where you can.");
	key.addEventListener("input", () => (warning.hidden = key.value.trim() !== "" || url.value.trim() === ""));
	url.addEventListener("input", () => (warning.hidden = key.value.trim() !== "" || url.value.trim() === ""));
	const add = iconButton("plus", "Add registry", async () => {
		if (!url.value.trim()) return;
		const added = await call((k) => k.AddRegistry({ url: url.value.trim(), key: key.value.trim() || undefined }));
		if (added) {
			toast(`${added.name || added.id} added`);
			refreshSettings();
		}
	}, { id: "add-registry" }, "Add registry (Enter)");
	for (const field of [url, key]) field.addEventListener("keydown", (event) => {
		if (event.key === "Enter") {
			event.preventDefault();
			add.click();
		}
	});
	return h("div", { class: "add-registry" }, h("div", { class: "form" }, url, key, add), warning);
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

// aboutPart is App Katalog itself (the owner, 2026-12-03: never an app of
// its own list): its version and update, Update now, the runtimes installed.
function aboutPart(): HTMLElement {
	const line = h("p", { id: "about-version" }, "App Katalog");
	const runtimes = h("p", { id: "about-runtimes", class: "muted" });
	const updateNow = button("Update now", async () => {
		const self = await call((k) => k.UpdateSelf());
		if (self) show(self);
	}, { id: "about-update", hidden: true });
	const show = (self: SelfInfo) => {
		line.textContent = aboutText(self);
		runtimes.textContent = runtimesText(self);
		updateNow.hidden = !self.update || self.held || !!self.job;
		if (!updateNow.hidden) updateNow.textContent = `Update to ${self.latest}`;
	};
	void call((k) => k.Self()).then((self) => self && show(self));
	return h("div", { class: "about-self" }, line, updateNow, runtimes);
}
