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
document.addEventListener("htmx:beforeSwap", (event) => {
	// Only a page change (boosted navigation replaces the body) closes dialogs;
	// the live reloads below must not.
	if (event.detail && event.detail.target !== document.body) return;
	for (const dialog of document.querySelectorAll("dialog[open]")) dialog.close();
});

// Location tree: the toggle buttons (data-tree-toggle) show and hide the list
// of their node (aria-controls); Expand all and Collapse all (data-tree-all)
// do it for every node. A live reload replaces the tree, so the state of the
// toggles is taken before and put back after it. A tree opened at a node
// (aria-current="true") scrolls to it.
(() => {
	const setOpen = (button, open) => {
		button.setAttribute("aria-expanded", String(open));
		button.setAttribute("aria-label", `${open ? "Collapse" : "Expand"} ${button.dataset.name ?? ""}`.trim());
		const list = document.getElementById(button.getAttribute("aria-controls") ?? "");
		if (list) list.hidden = !open;
	};
	const toggles = (root) => root.querySelectorAll("[data-tree-toggle]");

	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element)) return;
		const toggle = target.closest("[data-tree-toggle]");
		if (toggle) {
			setOpen(toggle, toggle.getAttribute("aria-expanded") !== "true");
			return;
		}
		const all = target.closest("[data-tree-all]");
		if (all) for (const button of toggles(document)) setOpen(button, all.dataset.treeAll === "expand");
	});

	const saved = new WeakMap();
	document.addEventListener("htmx:beforeSwap", (event) => {
		const target = event.detail?.target;
		if (!(target instanceof Element) || target === document.body) return;
		const state = new Map();
		for (const button of toggles(target)) state.set(button.getAttribute("aria-controls"), button.getAttribute("aria-expanded") === "true");
		if (state.size > 0) saved.set(target, state);
	});
	document.addEventListener("htmx:afterSwap", (event) => {
		const target = event.target;
		const state = target instanceof Element ? saved.get(target) : undefined;
		if (!state) return;
		saved.delete(target);
		for (const button of toggles(target)) {
			const open = state.get(button.getAttribute("aria-controls"));
			if (open !== undefined) setOpen(button, open);
		}
	});

	const showFocus = () => document.querySelector('.tree-name[aria-current="true"]')?.scrollIntoView({ block: "center" });
	document.addEventListener("DOMContentLoaded", showFocus);
	document.addEventListener("htmx:afterSettle", (event) => {
		if (event.target === document.body) showFocus();
	});
})();

// Live parts: every [data-refresh-url] element (the overview, the service page,
// the status bar) reloads itself every data-poll seconds of .app-shell, only
// while the tab is visible. A [data-pending] child means the gateway data was
// still loading, so the part asks again soon. [data-refresh-now] (Retry)
// reloads all parts and asks the viewer to query the gateway again. Open
// <details> and the focus survive a reload. A reload on the timer (or when the
// tab becomes visible) is marked with X-Viewer-Poll and does not renew the idle
// timeout of the sign-in session; when the session has ended, the viewer answers
// with HX-Refresh and the browser shows the sign-in page.
(() => {
	const lastLoad = new WeakMap();
	// busy maps a part with a request in flight to whether it is a Retry.
	const busy = new WeakMap();
	// A Retry that comes while a part is reloading on the timer aborts that
	// reload and is sent at once: the click is never lost, renews the idle
	// timeout of the session right away, and the focus stays on Retry because
	// the aborted reload swaps nothing.
	const forceNext = new WeakSet();
	const pendingDelay = 1500;

	const pollMs = () => {
		const seconds = Number.parseInt(document.querySelector(".app-shell")?.dataset.poll ?? "", 10);
		return (seconds > 0 ? seconds : 30) * 1000;
	};

	const focusKey = (el) => {
		const active = document.activeElement;
		if (!(active instanceof Element) || !el.contains(active)) return null;
		const details = active.tagName === "SUMMARY" ? active.parentElement : null;
		if (details?.id) return `#${CSS.escape(details.id)} > summary`;
		if (active.id) return `#${CSS.escape(active.id)}`;
		if (active.hasAttribute("data-tree-toggle")) {
			return `[aria-controls="${CSS.escape(active.getAttribute("aria-controls"))}"]`;
		}
		if (active.hasAttribute("data-refresh-now")) {
			return `[data-refresh-now="${CSS.escape(active.getAttribute("data-refresh-now"))}"]`;
		}
		const href = active.getAttribute("href");
		if (href) return `a[href="${CSS.escape(href)}"]`;
		return null;
	};

	const refresh = (el, force) => {
		if (!window.htmx) return;
		if (busy.has(el)) {
			// A second Retry while one is in flight changes nothing.
			if (force && !busy.get(el) && !forceNext.has(el)) {
				forceNext.add(el);
				window.htmx.trigger(el, "htmx:abort"); // done() then sends the Retry
			}
			return;
		}
		const base = el.dataset.refreshUrl;
		if (!base) return;
		busy.set(el, force);
		const open = [...el.querySelectorAll("details[id][open]")].map((d) => d.id);
		const focus = focusKey(el);
		const url = force ? `${base}${base.includes("?") ? "&" : "?"}force=1` : base;
		const done = () => {
			busy.delete(el);
			lastLoad.set(el, Date.now());
			for (const id of open) {
				const details = document.getElementById(id);
				if (details instanceof HTMLDetailsElement) details.open = true;
			}
			if (focus && (!document.activeElement || document.activeElement === document.body)) {
				el.querySelector(focus)?.focus({ preventScroll: true });
			}
			if (forceNext.delete(el)) refresh(el, true);
		};
		// Each part is its own source: otherwise htmx queues the requests on
		// <body> and drops all but the last when several parts reload at once.
		// A reload the page starts itself is marked, so it does not count as
		// the user's activity for the idle timeout of the session; Retry is.
		const headers = force ? {} : { "X-Viewer-Poll": "1" };
		window.htmx.ajax("GET", url, { source: el, target: el, swap: "innerHTML", headers }).then(done, done);
	};

	const due = (el, now) => {
		const last = lastLoad.get(el);
		if (last === undefined) {
			lastLoad.set(el, now); // first seen: it was rendered just now
			return false;
		}
		const wait = el.querySelector("[data-pending]") ? pendingDelay : pollMs();
		return now - last >= wait;
	};

	setInterval(() => {
		if (document.hidden) return;
		const now = Date.now();
		for (const el of document.querySelectorAll("[data-refresh-url]")) {
			if (due(el, now)) refresh(el, false);
		}
	}, 1000);

	document.addEventListener("visibilitychange", () => {
		if (document.hidden) return;
		for (const el of document.querySelectorAll("[data-refresh-url]")) refresh(el, false);
	});

	document.addEventListener("click", (event) => {
		const target = event.target;
		if (!(target instanceof Element) || !target.closest("[data-refresh-now]")) return;
		event.preventDefault();
		for (const el of document.querySelectorAll("[data-refresh-url]")) refresh(el, true);
	});
})();
