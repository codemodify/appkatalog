// The Remove… dialog (spec 6.4): which versions (all by default), and
// "Also delete its data (12 MB)", off by default.

import { button, h } from "./dom.ts";
import { call, toast } from "./store.ts";
import { sizeText, titleOf } from "./words.ts";

const dialog = document.getElementById("remove") as HTMLDialogElement;

export async function openRemove(id: string, only?: string): Promise<void> {
	const details = await call((k) => k.App(id));
	if (!details) return;
	const installed = (details.installed ?? []).slice().reverse();
	if (!installed.length) return;
	if (details.runtime && details.needed_by?.length) {
		// a runtime goes with the last app needing it (spec 2.5)
		toast(`${titleOf(details)} is needed by ${details.needed_by.join(", ")}: it goes when they do`);
		return;
	}
	const title = titleOf(details);
	const boxes = installed.map((version) => {
		const box = h("input", { type: "checkbox", value: version, id: "remove-version-" + version.replace(/[^a-zA-Z0-9_-]/g, "_") }) as HTMLInputElement;
		box.checked = only ? version === only : true;
		return box;
	});
	const data = h("input", { type: "checkbox", id: "remove-data" }) as HTMLInputElement;
	const dataLabel = details.data?.length ? `Also delete its data${details.data_size ? " (" + sizeText(details.data_size) + ")" : ""}` : "";
	const go = button("Remove", () => remove(), { class: "danger", id: "remove-confirm" });
	const cancel = button("Cancel", () => dialog.close(), { id: "remove-cancel" });
	const sync = () => {
		const all = boxes.every((box) => box.checked);
		go.disabled = !boxes.some((box) => box.checked);
		data.disabled = !all;
		if (!all) data.checked = false;
	};
	for (const box of boxes) box.addEventListener("change", sync);
	dialog.replaceChildren(
		h("div", { class: "dialog-head" }, h("h2", { id: "remove-title" }, `Remove ${title}`)),
		h("div", { class: "dialog-body" },
			h("p", {}, "Versions to remove:"),
			...boxes.map((box) => h("p", {}, h("label", {}, box, " " + box.value + (box.value === details.active ? " (active)" : "")))),
			dataLabel ? h("p", {}, h("label", { title: (details.data ?? []).join(", ") }, data, " " + dataLabel)) : null),
		h("div", { class: "dialog-foot" }, cancel, go));
	sync();

	async function remove(): Promise<void> {
		const chosen = boxes.filter((box) => box.checked).map((box) => box.value);
		dialog.close();
		if (chosen.length === boxes.length) {
			await call((k) => k.Remove({ id, data: data.checked }));
		} else {
			for (const version of chosen) await call((k) => k.Remove({ id, version }));
		}
		toast(`Removing ${title}`);
	}
	if (!dialog.open) dialog.showModal();
	cancel.focus(); // a destructive confirm defaults to Cancel: Enter removes nothing (goframework R211)
}
