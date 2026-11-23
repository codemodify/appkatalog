// The page's look, kept in this browser (the owner, 2026-11-22: agoratool's
// four themes and its corners, for the GUI and the WUI; the TUI keeps
// Light and Dark): data-theme and data-rounded on the root, the colours and
// radii in index.html's style.

export const themes = [
	["light", "Light"],
	["light-hi-contrast", "Light HC"],
	["dark", "Dark"],
	["dark-hi-contrast", "Dark HC"],
] as const;

export type Theme = (typeof themes)[number][0];

const themeKey = "appkatalog-theme";
const roundedKey = "appkatalog-rounded";

export function themeOf(value: string | null | undefined): Theme {
	return themes.some(([id]) => id === value) ? (value as Theme) : "light";
}

// currentTheme and currentRounded are what the page shows now.
export function currentTheme(): Theme {
	return themeOf(document.documentElement.dataset.theme);
}

export function currentRounded(): boolean {
	return document.documentElement.dataset.rounded === "true";
}

// show applies a look to the page (a preview or the kept one).
export function show(theme: Theme, rounded: boolean): void {
	document.documentElement.dataset.theme = theme;
	document.documentElement.dataset.rounded = rounded ? "true" : "false";
}

// keep stores a look in this browser.
export function keep(theme: Theme, rounded: boolean): void {
	try {
		localStorage.setItem(themeKey, theme);
		localStorage.setItem(roundedKey, rounded ? "true" : "false");
	} catch {
		// kept for this visit only
	}
}

// restore shows the look kept in this browser: Light and square corners
// until one is picked.
export function restore(): void {
	let theme: string | null = null;
	let rounded: string | null = null;
	try {
		theme = localStorage.getItem(themeKey);
		rounded = localStorage.getItem(roundedKey);
	} catch {
		// nothing kept
	}
	show(themeOf(theme), rounded === "true");
}
