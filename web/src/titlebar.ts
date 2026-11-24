// The window's own title bar, drawn by the page (the owner, 2026-11-24: a
// child window uses its parent's windowing): the GUI's main window has it,
// and the details window will once desktop-web makes second windows
// frameless (R401). The WUI's top bar is the same bar without the
// window's buttons. One component: an icon, a title, the window's tools,
// then its controls (minimise, maximise, close, whichever it has); the bar
// is the window's drag region, its buttons are not; it can dim while its
// window is not the active one.

import { h } from "./dom.ts";

export type Control = "minimize" | "maximize" | "close";

export interface TitleBarOptions {
	// icon is the picture at the left (the brand's mark, an app's icon).
	icon: HTMLElement;
	// title is its text; titleID the id of the element holding it.
	title: string;
	titleID?: string;
	// tools are the bar's own buttons, right of the title, before the controls.
	tools?: HTMLElement[];
	// controls are the window's buttons, in this order; shown only in a
	// window desktop-web draws frameless (its bridge has close).
	controls: Control[];
	// onClose is what close does; the window's close by default.
	onClose?: () => void;
	// dimInactive dims the bar while the window is not the active one.
	dimInactive?: boolean;
}

interface WindowBridge {
	minimize?: () => unknown;
	toggleMaximize?: () => unknown;
	close?: () => unknown;
}

const drawn: Record<Control, { id: string; label: string; svg: string; region?: string; className?: string }> = {
	minimize: { id: "win-min", label: "Minimize", svg: '<path d="M2 6.5h8"/>' },
	maximize: { id: "win-max", label: "Maximize", svg: '<rect x="2" y="2" width="8" height="8"/>', region: "maximize" },
	close: { id: "win-close", label: "Close", svg: '<path d="M2.5 2.5l7 7M9.5 2.5l-7 7"/>', className: "close" },
};

const SVG = "http://www.w3.org/2000/svg";

function controlButton(control: Control): HTMLButtonElement {
	const look = drawn[control];
	const button = h("button", { type: "button", id: look.id, title: look.label, "aria-label": look.label, class: look.className, "data-desktop-web-app-region": look.region });
	const svg = document.createElementNS(SVG, "svg");
	svg.setAttribute("viewBox", "0 0 12 12");
	svg.innerHTML = look.svg; // fixed drawings above, never data
	button.append(svg);
	return button;
}

// mountTitleBar fills a bar (an empty <header>, or one holding its tools
// already) as options say and wires its controls to the window.
export function mountTitleBar(bar: HTMLElement, options: TitleBarOptions): HTMLElement {
	bar.classList.add("titlebar");
	const tools = options.tools ?? [...bar.children].filter((child): child is HTMLElement => child instanceof HTMLElement);
	const brand = h("span", { class: "brand" }, options.icon, h("span", { id: options.titleID, class: "title-text" }, options.title));
	const buttons = h("span", { class: "window-buttons", id: "window-buttons", hidden: true }, ...options.controls.map(controlButton));
	bar.replaceChildren(brand, h("span", { class: "spacer" }), ...tools, buttons);
	const wire = () => {
		const bridge = (window as unknown as { desktopWeb?: WindowBridge }).desktopWeb;
		if (!bridge?.close) return;
		buttons.hidden = false;
		for (const control of options.controls) {
			const button = buttons.querySelector<HTMLButtonElement>("#" + drawn[control].id)!;
			button.onclick = control === "minimize" ? () => bridge.minimize?.()
				: control === "maximize" ? () => bridge.toggleMaximize?.()
					: () => (options.onClose ? options.onClose() : bridge.close?.());
		}
	};
	wire();
	window.addEventListener("desktopWebReady", wire);
	if (options.dimInactive) {
		const active = () => bar.classList.toggle("inactive", !document.hasFocus());
		window.addEventListener("focus", active);
		window.addEventListener("blur", active);
		active();
	}
	return bar;
}
