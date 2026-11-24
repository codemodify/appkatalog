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

// The page's line icons (24-unit drawings, stroked in the text's colour):
// the row's and the details' actions, the title bar's, the version pair.
const drawings = {
	cloud: "M17.5 19a4.5 4.5 0 1 0-1.4-8.78 6 6 0 0 0-11.6 2A4 4 0 0 0 5 19h12.5z",
	pc: "M3 4h18v13H3zM8 21h8M12 17v4",
	run: "M7 4.5v15l12-7.5z",
	download: "M12 3v12M7 11l5 5 5-5M5 21h14",
	// update: install's arrow onto a line (agoratool's download), tinted red
	// where it is used (the owner, 2026-11-24: the up arrow read as upload)
	update: "M12 3v12M7 11l5 5 5-5M5 21h14",
	copy: "M9 9h11v11H9zM5 15V5a2 2 0 0 1 2-2h10",
	info: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 16v-4M12 8h.01",
	terminal: "M3 4h18v16H3zM7 9l3 3-3 3M13 16h4",
	trash: "M3 6h18M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6M10 11v6M14 11v6",
	check: "M5 12l5 5L20 7",
	close: "M6 6l12 12M18 6L6 18",
	plus: "M12 5v14M5 12h14",
	external: "M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5",
	warning: "M12 3 2 20h20zM12 10v4M12 17h.01",
	verified: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM8 12l3 3 5-6",
	cross: "M7 7l10 10M17 7L7 17",
	up: "M12 19V5M6 11l6-6 6 6",
	down: "M12 5v14M6 13l6 6 6-6",
	stop: "M7 7h10v10H7z",
	refresh: "M20 11a8 8 0 0 0-14.3-4.9L4 8M4 4v4h4M4 13a8 8 0 0 0 14.3 4.9L20 16M20 20v-4h-4",
	gear: "M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z",
	updateAll: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 7.5v9M8.5 13 12 16.5l3.5-3.5",
} as const;

export type IconName = keyof typeof drawings;

// glyph is an icon's drawing alone, hidden from assistive technology (its
// button or its neighbour says what it is).
export function glyph(name: IconName): SVGSVGElement {
	const svg = document.createElementNS(SVG, "svg");
	svg.setAttribute("viewBox", "0 0 24 24");
	svg.setAttribute("aria-hidden", "true");
	svg.setAttribute("class", "glyph glyph-" + name);
	const path = document.createElementNS(SVG, "path");
	path.setAttribute("d", drawings[name]);
	svg.appendChild(path);
	return svg;
}

// icon is a small drawing that says something by itself ("cloud": in a
// registry, "pc": installed), named for assistive technology.
export function icon(name: IconName, title: string): SVGSVGElement {
	const svg = glyph(name);
	svg.removeAttribute("aria-hidden");
	svg.setAttribute("role", "img");
	svg.setAttribute("aria-label", title);
	const tip = document.createElementNS(SVG, "title");
	tip.textContent = title;
	svg.insertBefore(tip, svg.firstChild);
	return svg;
}

// iconButton is a button showing an icon: label is its accessible name,
// tip its tooltip (label when none).
export function iconButton(name: IconName, label: string, click: () => void, attrs: Attrs = {}, tip?: string): HTMLButtonElement {
	const made = h("button", { type: "button", class: "icon-btn", "aria-label": label, title: tip ?? label, ...attrs, onclick: (event: Event) => { event.stopPropagation(); click(); } });
	made.classList.add("icon-btn");
	made.append(glyph(name));
	return made;
}

// openLink is the small grey "external link" button after a URL's text:
// a link opening in a new window, which the WUI's browser opens in a tab
// and the GUI's desktop-web hands to the system's browser (its
// Permissions.External, platform.OpenURI). Only http and https.
export function openLink(url: string, attrs: Attrs = {}): HTMLElement | null {
	if (!/^https?:\/\//i.test(url)) return null;
	const made = h("a", { class: "icon-btn open-link", href: url, target: "_blank", rel: "noopener noreferrer", "aria-label": "Open " + url, title: "Open " + url, ...attrs });
	made.addEventListener("click", (event) => event.stopPropagation());
	made.append(glyph("external"));
	return made;
}

// urlText is a URL as plain text, then its open button.
export function urlText(url: string, attrs: Attrs = {}): HTMLElement {
	return h("span", { class: "url-text" }, h("span", { class: "url" }, url), openLink(url, attrs));
}

// tile is the picture of an app with no icon: two initials on a gradient
// picked from its ID (agoratool's appIcon), a dark inset holding them.
export function tile(id: string, title: string, className: string): HTMLElement {
	return h("span", { class: className + " tile", style: `background: ${gradientOf(id)}`, "aria-hidden": "true" }, h("span", { class: "mono" }, initialsOf(title)));
}

// picture is the daemon's PNG of a picture, or the initials' tile while
// it loads or where there is none.
export function picture(media: string | undefined, title: string, className: string, id = title): HTMLElement {
	const letters = tile(id, title, className);
	if (!media) return letters;
	const image = h("img", { class: className, alt: "", src: `/media/${media}.png`, loading: "lazy" });
	image.addEventListener("error", () => image.replaceWith(letters));
	return image;
}

// The gradients a tile is drawn on (agoratool's iconPalette).
export const gradients = [
	"conic-gradient(from 215deg at 65% 35%, #ff6b6b 0deg, #ff4e8a 100deg, #b056ff 200deg, #ff6b6b 360deg)",
	"conic-gradient(from 200deg at 60% 40%, #ffb547 0deg, #ff5f6d 110deg, #ff3b8b 220deg, #ffb547 360deg)",
	"conic-gradient(from 220deg at 60% 40%, #4f8eff 0deg, #ff7a59 110deg, #ff4f8b 220deg, #4f8eff 360deg)",
	"conic-gradient(from 230deg at 60% 40%, #00d4d4 0deg, #4f8eff 110deg, #b056ff 220deg, #00d4d4 360deg)",
	"conic-gradient(from 200deg at 60% 40%, #3ec480 0deg, #00d4d4 100deg, #4f8eff 220deg, #3ec480 360deg)",
	"conic-gradient(from 210deg at 60% 40%, #ffd84d 0deg, #ff8a4d 110deg, #ff4f8b 220deg, #ffd84d 360deg)",
	"conic-gradient(from 215deg at 60% 40%, #b056ff 0deg, #4f8eff 110deg, #00d4d4 220deg, #b056ff 360deg)",
	"conic-gradient(from 220deg at 60% 40%, #ff6b6b 0deg, #ffd84d 110deg, #3ec480 220deg, #ff6b6b 360deg)",
];

// gradientOf is the gradient an app ID always gets (FNV-1a of its UTF-8).
export function gradientOf(id: string): string {
	let hash = 0x811c9dc5;
	for (const byte of new TextEncoder().encode(id)) {
		hash ^= byte;
		hash = Math.imul(hash, 0x01000193) >>> 0;
	}
	return gradients[hash % gradients.length];
}

// initialsOf is a title's two initials: the first letters of its first
// two words, else its first two letters ("Search CLI" SC, "hello" HE).
export function initialsOf(title: string): string {
	const words = title.trim().split(/[\s._-]+/).filter(Boolean);
	if (!words.length) return "??";
	const letters = words.length >= 2 ? [...words[0]][0] + [...words[1]][0] : [...words[0]].slice(0, 2).join("");
	const two = [...letters].length === 1 ? letters + letters : letters;
	return two.toUpperCase();
}
