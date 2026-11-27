// Run (spec 6.2, the owner 2026-11-26): an app with several UIs offers
// them in a menu under the Run button, Window, Terminal, Browser; one
// with one UI, or none (its main command), runs at once. Up and Down
// move, Enter or a click runs, the item's letter runs it, Escape or a
// click elsewhere closes, giving the focus back to the button.

import type { Row } from "./akapi.ts";
import { h } from "./dom.ts";
import { openApp } from "./store.ts";
import { uiWord } from "./words.ts";

let shown: HTMLElement | undefined;

// run is Run on row, from the button anchor.
export function run(row: Row, anchor?: HTMLElement): void {
	const uis = row.uis ?? [];
	if (uis.length < 2) {
		openApp(row);
		return;
	}
	closeRunMenu();
	const items = uis.map((ui) => {
		const word = uiWord(ui.kind);
		const item = h("button", { type: "button", role: "menuitem", class: "menu-item", id: "run-" + ui.kind, "data-key": word[0].toLowerCase() },
			h("u", {}, word[0]), word.slice(1));
		item.addEventListener("click", (event) => {
			event.stopPropagation();
			closeRunMenu();
			openApp(row, ui.kind);
		});
		return item;
	});
	const menu = h("div", { class: "menu", role: "menu", id: "run-menu", "aria-label": `Run ${row.title || row.id}` }, ...items);
	menu.addEventListener("keydown", (event) => {
		const at = items.indexOf(document.activeElement as HTMLButtonElement);
		if (event.key === "ArrowDown" || event.key === "ArrowUp") {
			event.preventDefault();
			const step = event.key === "ArrowDown" ? 1 : items.length - 1;
			items[(Math.max(at, 0) + step) % items.length].focus();
		} else if (event.key === "Escape" || event.key === "Tab") {
			event.preventDefault();
			event.stopPropagation();
			closeRunMenu();
			anchor?.focus();
		} else if (event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
			const item = items.find((each) => each.dataset.key === event.key.toLowerCase());
			if (item) {
				event.preventDefault();
				event.stopPropagation();
				item.click();
			}
		}
	});
	// in the open dialog's top layer when there is one (the details)
	(anchor?.closest("dialog") ?? document.querySelector("dialog[open]") ?? document.body).append(menu);
	const width = menu.offsetWidth, height = menu.offsetHeight;
	const box = anchor?.getBoundingClientRect();
	const left = box ? Math.max(4, Math.min(box.left, window.innerWidth - width - 4)) : (window.innerWidth - width) / 2;
	const top = !box ? (window.innerHeight - height) / 2
		: box.bottom + height + 4 <= window.innerHeight ? box.bottom + 2 : Math.max(4, box.top - height - 2);
	menu.style.left = `${left}px`;
	menu.style.top = `${top}px`;
	shown = menu;
	items[0].focus();
	setTimeout(() => document.addEventListener("pointerdown", outside, true));
}

function outside(event: Event): void {
	if (shown && !shown.contains(event.target as Node)) closeRunMenu();
}

// closeRunMenu closes Run's menu, if open.
export function closeRunMenu(): void {
	shown?.remove();
	shown = undefined;
	document.removeEventListener("pointerdown", outside, true);
}

// runMenuOpen is whether Run's menu is open (the page's keys wait).
export const runMenuOpen = (): boolean => !!shown;
