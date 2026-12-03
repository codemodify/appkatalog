// appkatalog.net: copy buttons, the search field, the grids' filters, the
// visitor's system for "Get App Katalog", Escape for the dialogs. Every
// page reads the same without it; nothing here writes markup from data
// (text only, through textContent and attributes).
"use strict";
(function () {
	const $ = (s, root = document) => root.querySelector(s);
	const $$ = (s, root = document) => [...root.querySelectorAll(s)];
	const el = (tag, attrs = {}, ...kids) => {
		const node = document.createElement(tag);
		for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
		for (const kid of kids) node.append(kid);
		return node;
	};

	// copy buttons
	for (const button of $$("button.copy")) {
		const target = document.getElementById(button.dataset.copy);
		if (!target || !navigator.clipboard) continue;
		button.hidden = false;
		const label = button.querySelector("span");
		button.addEventListener("click", () => {
			navigator.clipboard.writeText(target.textContent.trim()).then(() => {
				button.classList.add("done");
				label.textContent = "Copied";
				setTimeout(() => { button.classList.remove("done"); label.textContent = "Copy"; }, 1600);
			}, () => {
				const range = document.createRange();
				range.selectNodeContents(target);
				getSelection().removeAllRanges();
				getSelection().addRange(range);
			});
		});
	}

	// the visitor's system
	const ua = navigator.userAgent;
	const os = /Windows/.test(ua) ? "windows"
		: /Mac OS X|Macintosh/.test(ua) && !/iPhone|iPad/.test(ua) ? "darwin"
		: /FreeBSD/.test(ua) ? "freebsd"
		: /Linux|X11/.test(ua) && !/Android/.test(ua) ? "linux" : "";
	const names = { windows: "Windows", darwin: "macOS", linux: "Linux", freebsd: "FreeBSD" };
	if (os) {
		const card = $(`.system[data-os="${os}"]`);
		if (card) {
			card.classList.add("mine");
			const tag = $(".yourtag", card);
			if (tag) tag.hidden = false;
			const line = $("code", card);
			const hero = document.getElementById("hero-line");
			if (line && hero) hero.textContent = line.textContent;
		}
		for (const link of $$("a.btn[data-get]")) {
			const span = $("span", link);
			if (span && !link.closest(".bar")) span.textContent = `Get App Katalog for ${names[os]}`;
		}
	}

	// the search field: publishers and apps from /store/search.json
	const field = $("#q"), box = $("#results");
	let index = null, selected = -1;
	const load = () => index || (index = fetch("/store/search.json").then((r) => r.json()).catch(() => []));
	const show = async () => {
		const q = field.value.trim().toLowerCase();
		if (!q) { box.hidden = true; return; }
		const words = q.split(/\s+/);
		const rows = (await load()).filter((row) => words.every((w) => row.x.includes(w))).slice(0, 8);
		box.textContent = "";
		selected = -1;
		for (const row of rows) {
			const icon = row.i ? el("img", { src: row.i, alt: "", width: "36", height: "36" })
				: el("span", { class: "avatar h0", "aria-hidden": "true" }, row.t.slice(0, 1).toUpperCase());
			const sub = row.k === "publisher" ? `Publisher · ${row.s}` : row.s;
			box.append(el("a", { href: row.u }, icon, el("span", {}, el("span", { class: "t" }, row.t), el("span", { class: "s" }, sub))));
		}
		if (!rows.length) box.append(el("p", { class: "empty" }, "Nothing matches. Press Enter to search every app."));
		box.hidden = false;
	};
	if (field && box) {
		field.addEventListener("focus", load, { once: true });
		field.addEventListener("input", show);
		field.addEventListener("keydown", (event) => {
			const links = $$("a", box);
			if (event.key === "ArrowDown" || event.key === "ArrowUp") {
				event.preventDefault();
				if (!links.length) return;
				selected = (selected + (event.key === "ArrowDown" ? 1 : -1) + links.length) % links.length;
				links.forEach((a, i) => a.classList.toggle("sel", i === selected));
			} else if (event.key === "Enter" && selected >= 0 && links[selected]) {
				event.preventDefault();
				location.href = links[selected].href;
			} else if (event.key === "Escape") {
				box.hidden = true;
			}
		});
		document.addEventListener("click", (event) => { if (!event.target.closest(".search")) box.hidden = true; });
	}

	// the grids: category chips and a filter field, in place
	const grid = $("[data-grid]");
	if (grid) {
		const cards = $$(":scope > .card", grid);
		const after = grid.nextElementSibling;
		const none = after && after.matches("[data-none]") ? after : null;
		const chipBar = $("[data-chips]");
		const filter = $("[data-filter]");
		const input = filter && $("input", filter);
		let category = "all";
		const apply = () => {
			const words = (input ? input.value : "").trim().toLowerCase().split(/\s+/).filter(Boolean);
			let shown = 0;
			for (const card of cards) {
				const text = (card.dataset.text || "").toLowerCase();
				const ok = (category === "all" || card.dataset.cat === category) && words.every((w) => text.includes(w));
				card.hidden = !ok;
				if (ok) shown++;
			}
			if (none) none.hidden = shown > 0;
			if (chipBar) for (const chip of $$("[data-chip]", chipBar)) chip.classList.toggle("on", chip.dataset.chip === category);
		};
		if (chipBar) {
			for (const chip of $$("[data-chip]", chipBar)) {
				chip.hidden = false;
				chip.addEventListener("click", (event) => {
					event.preventDefault();
					category = chip.dataset.chip;
					history.replaceState(null, "", category === "all" ? location.pathname + location.search : "#" + category);
					apply();
				});
			}
			const wanted = decodeURIComponent(location.hash.slice(1));
			if ($$("[data-chip]", chipBar).some((c) => c.dataset.chip === wanted)) category = wanted;
		}
		if (input) {
			filter.hidden = false;
			input.value = new URLSearchParams(location.search).get("q") || "";
			input.addEventListener("input", apply);
		}
		apply();
	}

	// Escape closes a dialog or a picture (they open by the address's #)
	document.addEventListener("keydown", (event) => {
		if (event.key === "Escape" && document.querySelector(".modal:target, .lightbox:target")) {
			location.hash = "";
		}
	});
})();
