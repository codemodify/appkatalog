// appkatalog.net: the copy buttons and the category tabs. Every page reads
// the same without it: the buttons and tabs show only when it runs.
"use strict";
(function () {
	for (const button of document.querySelectorAll("button.copy")) {
		const target = document.getElementById(button.dataset.copy);
		if (!target || !navigator.clipboard) continue;
		button.hidden = false;
		button.addEventListener("click", () => {
			navigator.clipboard.writeText(target.textContent.trim()).then(() => {
				button.textContent = "Copied";
				setTimeout(() => (button.textContent = "Copy"), 1500);
			}, () => {
				const range = document.createRange();
				range.selectNodeContents(target);
				const selection = window.getSelection();
				selection.removeAllRanges();
				selection.addRange(range);
			});
		});
	}
	for (const tabs of document.querySelectorAll("nav.tabs")) {
		let list = tabs.nextElementSibling;
		while (list && !list.hasAttribute("data-list")) list = list.nextElementSibling;
		if (!list) continue;
		const buttons = [...tabs.querySelectorAll("button[data-tab]")];
		const pick = (slug, remember) => {
			if (!buttons.some((b) => b.dataset.tab === slug)) slug = "all";
			for (const b of buttons) b.setAttribute("aria-pressed", String(b.dataset.tab === slug));
			let n = 0;
			for (const item of list.children) {
				const shown = slug === "all" || item.dataset.cat === slug;
				item.hidden = !shown;
				if (shown) {
					n++;
					const num = item.querySelector(".num");
					if (num) num.textContent = String(n).padStart(2, "0");
				}
			}
			if (remember) history.replaceState(null, "", slug === "all" ? location.pathname : "#" + slug);
		};
		for (const b of buttons) b.addEventListener("click", () => pick(b.dataset.tab, true));
		tabs.hidden = false;
		pick(decodeURIComponent(location.hash.slice(1)), false);
	}
})();
