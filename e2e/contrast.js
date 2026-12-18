// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// WCAG contrast as the page paints it, shared by contrast.spec.js (K7).
//
// ratio, textRuns and lowContrast are ported from the Phylax Syslog Viewer
// (e2e/contrast.js), which took them from TasmoFleet (e2e/support/contrast.ts,
// AGPL-3.0). The browser resolves the colours (any CSS syntax, opacity and
// background layers); the ratio is computed once, in Node. boundaries and
// focusRings measure the non-text contrast of WCAG 1.4.11.

const lum = ([r, g, b]) => {
  const f = (v) => ((v /= 255) <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4));
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
};

/** ratio is the WCAG contrast ratio of two opaque colours. */
function ratio(a, b) {
  const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

// Runs in the page: colour parsing and the ground behind an element (the
// stack of ancestor backgrounds, each group faded by its own opacity).
// Installed once per document as window.__contrast.
const pageHelpers = () => {
  if (window.__contrast) return;
  const cv = document.createElement('canvas').getContext('2d', { willReadFrequently: true });
  const parse = (col) => {
    cv.clearRect(0, 0, 1, 1);
    cv.fillStyle = '#000';
    cv.fillStyle = col;
    cv.fillRect(0, 0, 1, 1);
    const d = cv.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2], d[3] / 255];
  };
  const over = (top, base) => [
    top[0] * top[3] + base[0] * (1 - top[3]),
    top[1] * top[3] + base[1] * (1 - top[3]),
    top[2] * top[3] + base[2] * (1 - top[3]),
  ];
  const mix = (a, b, t) => [
    a[0] * (1 - t) + b[0] * t,
    a[1] * (1 - t) + b[1] * t,
    a[2] * (1 - t) + b[2] * t,
  ];
  // A modal dialog is painted over its ::backdrop, not over its ancestors.
  const chainOf = (el) => {
    const chain = [];
    for (let e = el; e; e = e.parentElement) {
      chain.unshift(e);
      if (e.tagName === 'DIALOG' && e.matches(':modal')) break;
    }
    return chain;
  };
  // Paints the chain onto the page ground; extra is drawn last (a text or border colour).
  const paint = (chain, extra) => {
    const layers = chain.map((e) => {
      const s = getComputedStyle(e);
      return { bg: parse(s.backgroundColor), o: parseFloat(s.opacity) };
    });
    const step = (i, backdrop) => {
      if (i === layers.length) return extra ? over(extra, backdrop) : backdrop;
      const L = layers[i];
      return mix(backdrop, step(i + 1, over(L.bg, backdrop)), L.o);
    };
    const html = parse(getComputedStyle(document.documentElement).backgroundColor);
    const body = parse(getComputedStyle(document.body).backgroundColor);
    return step(0, over(body, over(html, [255, 255, 255])));
  };
  const describe = (el) => {
    const id = el.id ? `#${el.id}` : '';
    const cls =
      typeof el.className === 'string' && el.className
        ? '.' + el.className.trim().split(/\s+/).join('.')
        : '';
    return `${el.tagName.toLowerCase()}${id}${cls}`.slice(0, 80);
  };
  const CONTROL = 'button, input, select, textarea, summary, a.button';
  const cannotAct = (el) => {
    const ctl = el.closest(CONTROL);
    if (!ctl) return false;
    return ctl.matches('[disabled], [aria-disabled="true"]') || ctl.closest('[inert]') !== null;
  };
  window.__contrast = { parse, over, paint, chainOf, describe, cannotAct };
};

/**
 * textRuns measures every visible text node inside the elements `roots`
 * matches. Text of a control that cannot act (disabled, aria-disabled,
 * inert) is skipped: WCAG exempts inactive components.
 */
async function textRuns(page, roots) {
  await page.evaluate(pageHelpers);
  return page.evaluate((sel) => {
    const { parse, paint, chainOf, describe, cannotAct } = window.__contrast;
    const out = [];
    for (const root of document.querySelectorAll(sel)) {
      const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
      for (let n = walker.nextNode(); n; n = walker.nextNode()) {
        const text = (n.textContent ?? '').replace(/\s+/g, ' ').trim();
        const el = n.parentElement;
        if (!text || !el || ['SCRIPT', 'STYLE', 'TITLE'].includes(el.tagName)) continue;
        if (!el.checkVisibility({ visibilityProperty: true })) continue;
        const range = document.createRange();
        range.selectNodeContents(n);
        const box = range.getBoundingClientRect();
        if (box.width <= 1 || box.height <= 1) continue; // sr-only or collapsed
        if (cannotAct(el)) continue;
        const chain = chainOf(el);
        const cs = getComputedStyle(el);
        out.push({
          text: text.slice(0, 60),
          where: describe(el),
          fg: paint(chain, parse(cs.color)),
          bg: paint(chain, null),
          px: parseFloat(cs.fontSize),
          bold: parseInt(cs.fontWeight, 10) >= 700,
        });
      }
    }
    return out;
  }, roots);
}

/** lowContrast lists the runs below WCAG AA: 4.5:1, or 3:1 for large text (24 px, or 18.66 px bold). */
function lowContrast(runs) {
  const out = [];
  for (const r of runs) {
    const large = r.px >= 24 || (r.px >= 18.66 && r.bold);
    const need = large ? 3 : 4.5;
    const got = ratio(r.fg, r.bg);
    if (got < need) out.push(`${r.where} "${r.text}" ${got.toFixed(2)}:1, needs ${need}:1`);
  }
  return out;
}

/**
 * boundaries measures the visual boundary of every visible control inside
 * `roots` that draws one (WCAG 1.4.11): the border against the ground around
 * the control, or the control's own fill against that ground, whichever is
 * stronger. A control with neither (a text link, a borderless button) is
 * named by its text and is not listed. Controls that cannot act are exempt.
 */
async function boundaries(page, roots, selector) {
  await page.evaluate(pageHelpers);
  return page.evaluate(
    ([sel, controls]) => {
      const { parse, paint, chainOf, describe, cannotAct } = window.__contrast;
      const out = [];
      for (const root of document.querySelectorAll(sel)) {
        for (const el of root.querySelectorAll(controls)) {
          if (!el.checkVisibility({ visibilityProperty: true })) continue;
          const rect = el.getBoundingClientRect();
          if (rect.width <= 1 || rect.height <= 1 || cannotAct(el)) continue;
          const cs = getComputedStyle(el);
          const width = parseFloat(cs.borderTopWidth) || parseFloat(cs.borderLeftWidth);
          const border =
            width > 0 && cs.borderTopStyle !== 'none' ? parse(cs.borderTopColor) : null;
          const chain = chainOf(el);
          const ground = paint(chain.slice(0, -1), null);
          const fill = paint(chain, null);
          const drawn = border && border[3] > 0;
          const same = (a, b) => a.every((v, i) => Math.abs(v - b[i]) < 1);
          if (!drawn && same(fill, ground)) continue;
          out.push({
            where: describe(el),
            text: (el.textContent || el.getAttribute('aria-label') || '')
              .replace(/\s+/g, ' ')
              .trim()
              .slice(0, 40),
            inSeg: el.parentElement?.classList.contains('seg') ?? false,
            ground,
            fill,
            border: drawn ? paint(chain.slice(0, -1), border) : null,
          });
        }
      }
      return out;
    },
    [roots, selector],
  );
}

/** weakBoundaries lists the controls whose boundary is below 3:1 (WCAG 1.4.11). */
function weakBoundaries(found, exempt = () => false) {
  const out = [];
  for (const b of found) {
    if (exempt(b)) continue;
    const got = Math.max(b.border ? ratio(b.border, b.ground) : 1, ratio(b.fill, b.ground));
    if (got < 3) out.push(`${b.where} "${b.text}" ${got.toFixed(2)}:1, needs 3:1`);
  }
  return out;
}

/**
 * focusRings walks the page with the Tab key (at most `limit` stops) and
 * measures the focus indicator of every stop: the outline colour against
 * the ground it is drawn on (outside the control for a positive offset,
 * on the control's own fill for a negative one). A stop without an outline
 * is listed with ratio 0, so a missing ring fails as well.
 */
async function focusRings(page, limit = 80) {
  await page.evaluate(pageHelpers);
  await page.evaluate(() => {
    document.activeElement?.blur();
    window.scrollTo(0, 0);
  });
  const seen = new Set();
  const out = [];
  for (let i = 0; i < limit; i++) {
    await page.keyboard.press('Tab');
    const stop = await page.evaluate(() => {
      const el = document.activeElement;
      if (!el || el === document.body) return null;
      const { parse, paint, chainOf, describe } = window.__contrast;
      const cs = getComputedStyle(el);
      const key =
        describe(el) +
        '|' +
        (el.textContent || '').trim().slice(0, 30) +
        '|' +
        el.getAttribute('href');
      const width = parseFloat(cs.outlineWidth);
      const visible = cs.outlineStyle !== 'none' && width > 0;
      const offset = parseFloat(cs.outlineOffset) || 0;
      const chain = chainOf(el);
      const ground = offset < 0 ? paint(chain, null) : paint(chain.slice(0, -1), null);
      return {
        key,
        where: describe(el),
        text: (el.textContent || el.getAttribute('aria-label') || '')
          .replace(/\s+/g, ' ')
          .trim()
          .slice(0, 40),
        ring: visible
          ? paint(offset < 0 ? chain : chain.slice(0, -1), parse(cs.outlineColor))
          : null,
        ground,
      };
    });
    if (!stop) continue;
    if (seen.has(stop.key)) break; // back at the start
    seen.add(stop.key);
    out.push(stop);
  }
  return out;
}

/** weakRings lists the focus indicators below 3:1 or missing. */
function weakRings(stops) {
  return stops
    .map((s) => ({ s, got: s.ring ? ratio(s.ring, s.ground) : 0 }))
    .filter(({ got }) => got < 3)
    .map(({ s, got }) => `${s.where} "${s.text}" focus ring ${got.toFixed(2)}:1, needs 3:1`);
}

module.exports = { ratio, textRuns, lowContrast, boundaries, weakBoundaries, focusRings, weakRings };
