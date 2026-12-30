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

// The version of this script (?v= of its URL) goes along with every boosted
// navigation: after an update the server answers a tab that still runs the old
// scripts with a full page load.
(() => {
	const version = new URL(document.currentScript.src).searchParams.get("v") ?? "";
	document.addEventListener("htmx:configRequest", (event) => {
		event.detail.headers["X-Viewer-Assets"] = version;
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

// The scrolling part of a page (.page-content, from tablet size on). The browser
// does two things for a window only, so they are done here: the keys scroll
// without a click into the page first, and Back, Forward and Reload return to
// the position. Positions stay in memory and in the history entry.
(() => {
	const box = () => document.querySelector(".page-content");
	const positions = new Map(); // address -> position, for pages swapped by htmx
	let restoring = false;
	let timer;

	const restore = (top) => {
		const el = box();
		if (el && top > 0) el.scrollTop = top;
	};

	document.addEventListener("scroll", (event) => {
		if (event.target !== box()) return;
		const top = event.target.scrollTop;
		event.target.classList.toggle("scrolled", top > 0); // a line below the heading
		if (restoring) return;
		const href = location.href;
		positions.set(href, top);
		// For Reload, which loses the memory. Browsers limit how often an entry
		// may change, and do not accept a change while the page is left.
		clearTimeout(timer);
		timer = setTimeout(() => {
			if (!restoring && location.href === href) history.replaceState({ ...history.state, pageTop: top }, "");
		}, 200);
	}, { capture: true, passive: true });

	const keys = new Set(["PageDown", "PageUp", " ", "ArrowDown", "ArrowUp", "Home", "End"]);
	document.addEventListener("keydown", (event) => {
		if (!keys.has(event.key) || event.ctrlKey || event.altKey || event.metaKey) return;
		const active = document.activeElement;
		if (active && active !== document.body && active.id !== "main") return;
		// The browser then scrolls what has the focus.
		box()?.focus({ preventScroll: true });
	});

	window.addEventListener("popstate", () => { restoring = true; });
	document.addEventListener("htmx:historyRestore", () => {
		restore(positions.get(location.href));
		restoring = false;
	});
	// A page opened by a link starts at the top, also when it was open before.
	document.addEventListener("htmx:pushedIntoHistory", () => {
		restoring = false;
		positions.delete(location.href);
	});

	restore(history.state?.pageTop);
})();

// Live page (#live): the value changes since the page was opened, fed by one
// EventSource. The server formats every text and time; this keeps the newest
// 500 events, filters, pauses and draws them. A hidden tab closes the stream.
// Whenever the stream was away, the next one is opened with "since", the time
// it went away by the viewer's clock, and the server marks the gap. The stream
// is reopened here and not by EventSource itself, which would repeat the old
// URL and cannot tell an ended session from a lost connection.
(() => {
	const maxEvents = 500;
	const maxItems = 700; // with the markers between the events
	const newFor = 5000;
	const silentAfter = 45_000; // three missed heartbeats
	const slowAfter = 5000; // the stream answers at once unless something holds it back
	const minDelay = 1000;
	const maxDelay = 30_000;

	let page = null; // the state of the open Live page

	const count = (n, noun) => `${n.toLocaleString("en-US")} ${noun}${n === 1 ? "" : "s"}`;
	const setText = (el, text) => {
		if (el.textContent !== text) el.textContent = text; // no repeated announcement
	};

	const start = (root) => {
		const part = (name) => root.querySelector(`[data-live-${name}]`);
		const input = root.querySelector("#live-q");
		const rows = part("rows");
		const params = new URLSearchParams(location.search);
		const dpts = new Set(params.getAll("dpt").filter(Boolean));
		let dptList = null;

		let items = []; // newest first: events and markers
		let held = []; // the same, received while paused
		let paused = false;
		let total = 0;
		let dropped = 0;

		let source = null;
		let timer = 0;
		let delay = minDelay;
		let lastContact = 0;
		let answered = false; // the open stream has sent something
		let clockOffset = 0; // viewer's clock minus the browser's
		let live = false; // changes arrived until now or until "interrupted"
		let interrupted = 0; // since when the gateway connection is gone
		let missedSince = 0; // begin of an interruption, in the viewer's time
		let stopped = false;

		// Filter

		const query = () => input.value.trim().toLowerCase();
		const matches = (item) => {
			if (item.marker) return true;
			if (dpts.size > 0 && !dpts.has(item.change.dpt)) return false;
			const q = query();
			return q === "" || item.search.includes(q);
		};

		const drawFilter = () => {
			const chosen = [...dpts];
			setText(part("dpt-label"), chosen.length === 0 ? "DPT: all" : chosen.length <= 2 ? `DPT: ${chosen.join(", ")}` : `DPT: ${chosen.length} selected`);
			part("reset").hidden = chosen.length === 0 && query() === "";
		};

		const drawDPTs = () => {
			if (!dptList) return;
			const list = [...dptList];
			for (const dpt of dpts) if (!list.some((d) => d.dpt === dpt)) list.push({ dpt, count: 0 });
			const focused = document.activeElement?.closest?.("[data-live-dpts]") ? document.activeElement.value : null;
			part("dpts").replaceChildren(
				...list.map(({ dpt, count: n }) => {
					const label = document.createElement("label");
					const box = document.createElement("input");
					box.type = "checkbox";
					box.value = dpt;
					box.checked = dpts.has(dpt);
					const name = document.createElement("span");
					name.className = "mono";
					name.textContent = dpt;
					const number = document.createElement("span");
					number.className = "live-dpt-count";
					number.textContent = count(n, "datapoint");
					label.append(box, name, number);
					return label;
				}),
			);
			if (focused !== null) for (const box of part("dpts").querySelectorAll("input")) if (box.value === focused) box.focus();
		};

		const filterChanged = () => {
			const url = new URL(location.href);
			url.searchParams.delete("q");
			url.searchParams.delete("dpt");
			if (input.value.trim() !== "") url.searchParams.set("q", input.value.trim());
			for (const dpt of dpts) url.searchParams.append("dpt", dpt);
			history.replaceState(history.state, "", url); // keeps htmx's own state
			drawFilter();
			drawAll();
		};

		// Rows

		const cell = (tag, label, className) => {
			const el = document.createElement(tag);
			if (label) el.dataset.label = label;
			if (className) el.className = className;
			return el;
		};
		const none = (text) => {
			const el = document.createElement("span");
			el.className = "dp-none";
			el.textContent = text;
			return el;
		};

		const rowOf = (item) => {
			if (item.row) return item.row;
			const row = document.createElement("tr");
			item.row = row;
			if (item.marker) {
				row.className = "live-marker";
				const td = document.createElement("td");
				td.colSpan = 5;
				td.textContent = item.marker;
				row.append(td);
				return row;
			}
			const c = item.change;
			const at = cell("td", "Time", "live-time");
			const time = document.createElement("time");
			time.dateTime = c.iso;
			time.title = c.full;
			time.textContent = c.time;
			at.append(time);

			const name = cell("th", "Name");
			name.scope = "row";
			if (c.href) {
				const link = document.createElement("a");
				link.href = c.href;
				link.textContent = c.name;
				name.append(link);
			} else {
				name.append(c.ga || c.id, " ", none(c.note));
			}
			if (Date.now() - item.at < newFor) {
				const badge = document.createElement("span");
				badge.className = "live-new";
				badge.textContent = "new";
				name.append(" ", badge);
				item.badge = badge;
			}

			const value = cell("td", "Value");
			if (c.value) {
				const text = document.createElement("span");
				text.className = "dp-value";
				text.textContent = c.value;
				value.append(text);
			} else {
				value.append(none("Not available"));
			}
			if (c.flag) {
				const flag = document.createElement("span");
				flag.className = "dp-flag";
				flag.title = c.flag;
				flag.textContent = "DPT changed";
				value.append(flag);
			}
			const type = cell("td", "Type", "mono");
			type.append(c.dpt || none("Not available"));
			const ga = cell("td", "Group address", "mono");
			ga.append(c.ga || none("Not available"));
			row.append(at, name, value, type, ga);
			return row;
		};

		const isEvent = (item) => !item.marker;

		const drawInfo = () => {
			setText(part("total"), `${count(total, "event")} since the page was opened`);
			const events = items.filter(isEvent);
			const shown = events.filter(matches).length;
			const notes = [];
			if (paused) notes.push(`Paused, ${count(held.filter((i) => isEvent(i) && matches(i)).length, "new event")}.`);
			if (shown < events.length) notes.push(`${shown.toLocaleString("en-US")} of ${count(events.length, "event")} match the filter.`);
			if (dropped > 0) notes.push(`Only the newest ${maxEvents} events are kept, ${count(dropped, "older event")} removed.`);
			part("info").hidden = notes.length === 0;
			setText(part("info"), notes.join(" "));

			part("table").hidden = rows.childElementCount === 0;
			part("empty").hidden = shown > 0;
			setText(part("empty-text"), events.length > 0 ? "No event matches the filter." : "Waiting for events");
		};

		const drawAll = () => {
			rows.replaceChildren(...items.filter(matches).map(rowOf));
			drawInfo();
		};

		// Drops the oldest of a list beyond the limits, markers included.
		const trim = (list) => {
			let events = list.filter(isEvent).length;
			while (events > maxEvents || list.length > maxItems) {
				const old = list.pop();
				old.row?.remove();
				if (isEvent(old)) {
					events--;
					dropped++;
				}
			}
		};

		const add = (item) => {
			if (isEvent(item)) total++;
			const list = paused ? held : items;
			list.unshift(item);
			if (!paused && matches(item)) rows.prepend(rowOf(item));
			trim(list);
			drawInfo();
		};

		const setPaused = (value) => {
			paused = value;
			setText(part("pause"), paused ? "Resume" : "Pause");
			if (!paused) {
				const now = Date.now();
				for (const item of held) item.at = now;
				items = [...held, ...items];
				held = [];
				trim(items);
			}
			drawAll();
		};

		// Connection

		const viewerNow = () => Date.now() + clockOffset;

		const drawState = ({ kind, text, reason }) => {
			part("dot").className = `status-indicator ${{ live: "", reconnecting: "degraded", unavailable: "fail" }[kind] ?? "muted"}`.trim();
			setText(part("state"), text);
			setText(part("reason"), reason ?? "");
			part("retry").hidden = kind !== "unavailable";
		};

		const close = () => {
			clearTimeout(timer);
			source?.close();
			source = null;
		};

		// The stream has gone; at is when, by the browser's clock.
		const lost = (at) => {
			close();
			if (live && missedSince === 0) missedSince = interrupted || Math.round(at + clockOffset);
			live = false;
			interrupted = 0;
		};

		const broken = (at) => {
			lost(at);
			drawState({ kind: "reconnecting", text: "Reconnecting", reason: "The connection to the viewer was lost." });
			timer = setTimeout(reopen, delay);
			delay = Math.min(delay * 2, maxDelay);
		};

		// Asks first whether the session still exists: an EventSource only says
		// that it failed. Marked as a poll, so it does not renew the session.
		const reopen = async () => {
			try {
				const answer = await fetch(root.dataset.liveCheckUrl, { headers: { "X-Viewer-Poll": "1" }, cache: "no-store" });
				if (stopped || document.hidden) return;
				if (answer.status === 401 || answer.status === 403) {
					location.reload(); // shows the sign-in page
					return;
				}
				if (!answer.ok) throw new Error("not ready");
				open();
			} catch {
				if (!stopped && !document.hidden) broken(Date.now());
			}
		};

		const open = () => {
			close();
			const url = missedSince > 0 ? `${root.dataset.liveUrl}?since=${missedSince}` : root.dataset.liveUrl;
			const stream = new EventSource(url);
			source = stream;
			lastContact = Date.now();
			answered = false;
			const on = (name, handle) =>
				stream.addEventListener(name, (event) => {
					if (source !== stream) return;
					lastContact = Date.now();
					answered = true;
					handle(JSON.parse(event.data));
				});
			on("ping", ({ now }) => {
				clockOffset = now - Date.now();
				delay = minDelay;
			});
			on("state", (state) => {
				if (state.kind === "live") {
					live = true;
					missedSince = 0; // the server marks it now
					interrupted = 0;
				} else if (state.lost) {
					interrupted = state.lost;
				}
				drawState(state);
			});
			on("dpts", (list) => {
				dptList = list;
				drawDPTs();
			});
			on("change", (change) => {
				const search = [change.name ?? "", change.ga ?? "", change.id].join("\n").toLowerCase();
				add({ change, search, at: Date.now() });
			});
			on("marker", ({ text }) => add({ marker: text }));
			on("ended", () => location.reload());
			stream.onerror = () => {
				if (source === stream) broken(Date.now());
			};
		};

		const hide = () => lost(Date.now());
		const show = () => {
			delay = minDelay;
			if (!source) reopen();
		};

		const tick = () => {
			const now = Date.now();
			for (const item of items) {
				if (item.badge && now - item.at >= newFor) {
					item.badge.remove();
					item.badge = null;
				}
			}
			if (source && !answered && now - lastContact > slowAfter) {
				drawState({ kind: "connecting", text: "Connecting", reason: "No answer from the viewer yet. A proxy in front of it may be holding the events back." });
			}
			// A path that died without closing: the gap begins at the last message.
			if (source && now - lastContact > silentAfter) broken(lastContact);
		};

		// Controls

		root.addEventListener("submit", (event) => event.preventDefault());
		input.addEventListener("input", filterChanged);
		part("dpts").addEventListener("change", (event) => {
			const box = event.target;
			if (box.checked) dpts.add(box.value);
			else dpts.delete(box.value);
			filterChanged();
		});
		part("reset").addEventListener("click", () => {
			input.value = "";
			dpts.clear();
			drawDPTs();
			filterChanged();
			input.focus(); // the button is gone
		});
		part("pause").addEventListener("click", () => setPaused(!paused));
		part("clear").addEventListener("click", () => {
			items = [];
			dropped = 0;
			drawAll();
		});
		part("retry").addEventListener("click", async () => {
			part("pause").focus(); // Retry disappears with the next state
			const answer = await fetch(root.dataset.liveRetryUrl, { method: "POST" }).catch(() => null);
			if (answer?.status === 401) location.reload();
		});

		drawFilter();
		drawInfo();
		if (!document.hidden) open();
		return {
			root,
			hide,
			show,
			tick,
			stop: () => {
				stopped = true;
				close();
			},
		};
	};

	// The page comes and goes with boosted navigation, which replaces <body>.
	const sync = () => {
		const root = document.getElementById("live");
		if (page?.root === root) return;
		page?.stop();
		page = root ? start(root) : null;
	};
	document.addEventListener("DOMContentLoaded", sync);
	document.addEventListener("htmx:afterSettle", sync);
	document.addEventListener("htmx:historyRestore", sync);
	setInterval(() => {
		sync();
		page?.tick();
	}, 1000);
	document.addEventListener("visibilitychange", () => (document.hidden ? page?.hide() : page?.show()));
	// The back/forward cache keeps the page but not its stream.
	window.addEventListener("pagehide", () => page?.hide());
	window.addEventListener("pageshow", (event) => {
		if (event.persisted) page?.show();
	});
})();
