// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later
// Semantic KNX Viewer - browser scripts

// Theme: the segmented control Light / Dark / Auto in the user menu. Light and
// Dark are stored in localStorage; Auto removes the key and follows the system
// (prefers-color-scheme), also when it changes while the page is open. The menu
// is rendered with Auto pressed; apply() marks the stored choice after every
// load and boosted navigation.
(() => {
	const root = document.documentElement;
	const key = "semantic-knx-theme";
	const system = window.matchMedia("(prefers-color-scheme: dark)");
	// Used when localStorage is unavailable: the choice lasts for this page.
	let memoryChoice = null;
	const stored = () => {
		if (memoryChoice) return memoryChoice;
		try {
			const value = localStorage.getItem(key);
			return value === "light" || value === "dark" ? value : "auto";
		} catch {
			return "auto";
		}
	};
	const apply = () => {
		const choice = stored();
		root.dataset.theme = choice === "auto" ? (system.matches ? "dark" : "light") : choice;
		for (const button of document.querySelectorAll("[data-theme-choice]")) {
			button.setAttribute("aria-pressed", String(button.dataset.themeChoice === choice));
		}
		for (const note of document.querySelectorAll("[data-theme-note]")) note.hidden = choice !== "auto";
	};

	apply();
	document.addEventListener("DOMContentLoaded", apply);
	document.addEventListener("htmx:afterSettle", apply);
	system.addEventListener("change", apply);
	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const button = target.closest("[data-theme-choice]");
		if (!button) return;
		try {
			if (button.dataset.themeChoice === "auto") localStorage.removeItem(key);
			else localStorage.setItem(key, button.dataset.themeChoice);
		} catch {
			// storage unavailable: keep the choice in memory for this page
			memoryChoice = button.dataset.themeChoice;
		}
		apply();
	});
})();

// Menus: <details data-menu> opens without JavaScript; this closes it on
// Escape (focus back on its button) and on a click outside it.
(() => {
	const openMenus = () => document.querySelectorAll("details[data-menu][open]");
	document.addEventListener("keydown", (event) => {
		if (event.key !== "Escape") return;
		for (const menu of openMenus()) {
			menu.open = false;
			menu.querySelector("summary")?.focus();
		}
	});
	document.addEventListener("click", (event) => {
		const target = event.target;
		for (const menu of openMenus()) {
			if (!(target instanceof Node) || !menu.contains(target)) menu.open = false;
		}
	});
})();

// Phone header: buttons with data-dialog open the navigation drawer or the
// account sheet as a modal <dialog>; [data-close] and a click on the backdrop
// close it, Escape closes it natively. An open user menu closes.
document.addEventListener("click", (event) => {
	const target = event.target;
	if (!(target instanceof Element)) return;
	const opener = target.closest("[data-dialog]");
	if (opener) {
		const dialog = document.getElementById(opener.dataset.dialog);
		if (dialog instanceof HTMLDialogElement && typeof dialog.showModal === "function") {
			event.preventDefault();
			for (const menu of document.querySelectorAll("details[data-menu][open]")) menu.open = false;
			dialog.showModal();
		}
		return;
	}
	if (target.closest("[data-close]")) {
		target.closest("dialog")?.close();
		return;
	}
	if (target instanceof HTMLDialogElement && target.open) target.close(); // the backdrop
});
// A boosted navigation from the drawer replaces the page; the modal must not
// outlive it (the inert page behind it would stay inert in some browsers).
document.addEventListener("htmx:beforeSwap", () => {
	for (const dialog of document.querySelectorAll("dialog[open]")) dialog.close();
});
