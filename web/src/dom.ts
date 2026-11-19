// Building the page's DOM from data: text nodes only (spec 6.1: the page
// never builds HTML from data; the daemon's safe HTML of a description is
// the one exception, set where it is shown).

type Child = Node | string | null | undefined | false;

export interface Attrs {
	[name: string]: string | number | boolean | undefined | ((event: Event) => void);
}

// h makes an element: attributes ("class", "title", "aria-*", "on<event>"
// handlers, booleans as present or not) and children (strings as text).
export function h<K extends keyof HTMLElementTagNameMap>(tag: K, attrs: Attrs = {}, ...children: Child[]): HTMLElementTagNameMap[K] {
	const element = document.createElement(tag);
	for (const [name, value] of Object.entries(attrs)) {
		if (value === undefined || value === false) continue;
		if (typeof value === "function") {
			element.addEventListener(name.slice(2), value);
		} else if (value === true) {
			element.setAttribute(name, "");
		} else {
			element.setAttribute(name, String(value));
		}
	}
	append(element, ...children);
	return element;
}

export function append(parent: Node, ...children: Child[]): void {
	for (const child of children) {
		if (child === null || child === undefined || child === false) continue;
		parent.appendChild(typeof child === "string" ? document.createTextNode(child) : child);
	}
}

// button is a labelled button (every button has a text label).
export function button(label: string, click: () => void, attrs: Attrs = {}): HTMLButtonElement {
	return h("button", { type: "button", ...attrs, onclick: (event: Event) => { event.stopPropagation(); click(); } }, label);
}

const SVG = "http://www.w3.org/2000/svg";

// icon is a small line drawing: "cloud" (in a registry) or "pc" (installed).
export function icon(name: "cloud" | "pc", title: string): SVGSVGElement {
	const svg = document.createElementNS(SVG, "svg");
	svg.setAttribute("viewBox", "0 0 16 16");
	svg.setAttribute("role", "img");
	svg.setAttribute("aria-label", title);
	const tip = document.createElementNS(SVG, "title");
	tip.textContent = title;
	svg.appendChild(tip);
	const path = document.createElementNS(SVG, "path");
	path.setAttribute("d", name === "cloud" ? "M4.5 12.5h7a3 3 0 0 0 .4-6 4 4 0 0 0-7.7 1A2.5 2.5 0 0 0 4.5 12.5z" : "M2 3h12v8H2zM6 14h4M8 11v3");
	svg.appendChild(path);
	return svg;
}

// picture is the daemon's PNG of a picture, or a letter tile while it
// loads or where there is none.
export function picture(media: string | undefined, title: string, className: string): HTMLElement {
	const letter = h("span", { class: className + " tile", "aria-hidden": "true" }, (title.trim()[0] ?? "?").toUpperCase());
	if (!media) return letter;
	const image = h("img", { class: className, alt: "", src: `/media/${media}.png`, loading: "lazy" });
	image.addEventListener("error", () => image.replaceWith(letter));
	return image;
}
