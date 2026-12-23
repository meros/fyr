// The theme kit (web/src/ui): the skin registry and its storage, custom tokens, the browser's theme colour, and the
// stylesheet rules every skin relies on: AA contrast in light and dark, the cascade layers, motion, the z-index scale
// and the overlays. The stylesheets are read by selector wherever a rule lives (test/source.ts); the components are
// rendered (test/dom.ts).
import { test } from "node:test";
import assert from "node:assert/strict";
import { posix } from "node:path";
import { h } from "preact";
import { useRef } from "preact/hooks";
import { cssFor, cssRules, declaration, selectorParts, sourceFiles, type CssRule } from "./source.ts";
import { withMount } from "./dom.ts";
import { MenuDrop } from "../src/ui/menu-ui.tsx";
import { Disclosure } from "../src/ui/Disclosure.tsx";
import { Tabs } from "../src/ui/Navigation.tsx";
import {
  DEFAULT_SKIN,
  RADIUS_PRESETS,
  SKIN_IDS,
  SKIN_KEY,
  SKIN_SURFACES,
  SKINS,
  applySkin,
  contrastInkForHex,
  customTokensToStyle,
  isSkinId,
  readSkin,
  skinById,
  syncThemeColor,
} from "../src/ui/theme.ts";
import { cx } from "../src/ui/cx.ts";
import { memoryStorage, withStorage } from "./helpers.ts";

/** The custom properties the rules for exactly `sel` set outside any @media, later rules over earlier ones (names
 *  without the leading --). */
function cssBlock(sel: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const r of cssFor(sel)) if (!r.media) for (const m of r.body.matchAll(/(--[\w-]+)\s*:\s*([^;]+);?/g)) out[m[1].slice(2)] = m[2].trim();
  return out;
}

/** The rules (outside @media) one of whose selector parts is `part`. */
const plain = (part: string): CssRule[] => cssFor(part).filter((r) => !r.media);
/** Whether some rule for exactly `part` (outside @media) has a body that matches `re`. */
const styles = (part: string, re: RegExp) => plain(part).some((r) => re.test(r.body));

test("cx joins truthy class names and ignores falsy entries", () => {
  assert.equal(cx("ui-btn", false, null, undefined, "primary", "sm"), "ui-btn primary sm");
  assert.equal(cx(false, undefined, ""), "");
});

test("skin registry lists every skin id with unique metadata and hex swatches", () => {
  assert.deepEqual(
    SKINS.map((s) => s.id),
    [...SKIN_IDS],
  );
  const hex = /^#[0-9a-f]{6}$/i;
  for (const skin of SKINS) {
    assert.ok(skin.name.length > 0);
    assert.ok(skin.tagline.length > 0);
    for (const mode of ["light", "dark"] as const) {
      const sw = skin.swatches[mode];
      assert.match(sw.rail, hex);
      assert.match(sw.surface, hex);
      assert.match(sw.accent, hex);
      assert.match(sw.beam, hex);
    }
  }
  assert.equal(skinById("unknown").id, DEFAULT_SKIN);
  assert.equal(skinById("ceramic").id, "ceramic");
  assert.equal(isSkinId("aurora"), true);
  assert.equal(isSkinId("nope"), false);
});

test("readSkin and applySkin persist non-default skins and clear storage for default warm", () => {
  const ls = memoryStorage();
  const attrs = new Map<string, string>();
  const fakeRoot = {
    setAttribute: (k: string, v: string) => void attrs.set(k, v),
    removeAttribute: (k: string) => void attrs.delete(k),
  } as unknown as HTMLElement;

  withStorage(ls, () => {
    assert.equal(readSkin(), DEFAULT_SKIN);

    applySkin("ceramic", fakeRoot);
    assert.equal(attrs.get("data-skin"), "ceramic");
    assert.equal(ls.getItem(SKIN_KEY), "ceramic");
    assert.equal(readSkin(), "ceramic");

    applySkin("warm", fakeRoot);
    assert.equal(attrs.has("data-skin"), false);
    assert.equal(ls.getItem(SKIN_KEY), null);
    assert.equal(readSkin(), "warm");

    ls.setItem(SKIN_KEY, "invalid-skin");
    assert.equal(readSkin(), DEFAULT_SKIN);
  });
});

test("customTokensToStyle emits bounded CSS variables, readable primary ink, and rejects invalid colors", () => {
  const vars = customTokensToStyle({
    accent: "#2563eb",
    radius: "pill",
    borderWidth: "1.5px",
    cardStripe: "3.5px",
  });
  assert.equal(vars["--ui-accent"], "#2563eb");
  assert.equal(vars["--ui-btn-primary-ink"], "#ffffff");
  assert.equal(vars["--ui-on-accent"], "#ffffff");
  assert.equal(vars["--ui-btn-radius"], RADIUS_PRESETS.pill.btn);
  assert.equal(vars["--ui-border-w"], "1.5px");
  assert.equal(vars["--ui-card-stripe"], "3.5px");

  // Bright custom accents compute dark ink instead of hardcoding white.
  for (const bright of ["#facc15", "#5eead4", "#fbbf24", "#a5b4fc", "#38bdf8"]) {
    assert.equal(contrastInkForHex(bright), "#111318", `bright accent ${bright} gets dark ink`);
    const bv = customTokensToStyle({ accent: bright });
    assert.equal(bv["--ui-btn-primary-ink"], "#111318");
    assert.equal(bv["--ui-on-accent"], "#111318");
  }
  for (const dark of ["#046348", "#7e22ce", "#be123c", "#1e293b"]) {
    assert.equal(contrastInkForHex(dark), "#ffffff", `dark accent ${dark} gets white ink`);
  }

  const bad = customTokensToStyle({ accent: "red; background:url(x)" });
  assert.equal(bad["--ui-accent"], undefined);
});

test("the skins' stylesheet defines light and dark blocks for every skin id, with the kit's tokens", () => {
  const parts = new Set(cssRules().flatMap((r) => selectorParts(r.selector)));
  for (const id of SKIN_IDS) {
    assert.ok([...parts].some((p) => p.includes(`[data-skin="${id}"]`)), `a rule for [data-skin="${id}"]`);
    if (id !== "warm") assert.ok(parts.has(`[data-skin="${id}"][data-theme="dark"]`), `a dark block for ${id}`);
  }
  const skinTokens = new Set(
    cssRules()
      .filter((r) => r.selector.includes("[data-skin"))
      .flatMap((r) => [...r.body.matchAll(/(--[\w-]+)\s*:/g)].map((m) => m[1])),
  );
  for (const tok of ["--ui-surface", "--ui-raised", "--ui-sunken", "--ui-ink", "--ui-accent", "--ui-beam", "--ui-ok", "--ui-err", "--ui-btn-radius", "--ui-border-w", "--ui-card-stripe"]) {
    assert.ok(skinTokens.has(tok), `the skins define ${tok}`);
  }
});

test("migrated cards and inbox controls use web/src/ui/ primitives on desktop and phone", () => {
  // the module that declares each migrated surface draws it with the kit
  for (const sym of ["DockRun", "DecisionCard", "MAsk", "ChangeCard", "Rail", "PhoneApp"]) {
    const at = declaration(sym).path;
    const code = sourceFiles().find((f) => f.path === at)!.code;
    assert.match(code, /from ["'](?:\.\.?\/)+ui\/index\.ts["']/, `${sym} (${at}) draws with the kit`);
  }
  assert.match(declaration("PhoneApp").code, /class=\{`m-app ui-touch\b/, "the phone shell enables ui-touch density");
  const selectors = cssRules().map((r) => r.selector);
  for (const sel of [".ui-card.runc", ".ui-card.ask", ".ui-card.m-ask", ".ui-card.chc", ".ui-badge.nstep", ".ui-badge.hft", ".pfb", ".ui-search.search", ".ui-search.m-sfield"]) {
    assert.ok(selectors.some((x) => x.includes(sel)), `the kit styles ${sel}`);
  }
});

test("syncThemeColor updates theme-color, removes media duplicates, and syncs iOS status bar across all skins and themes", () => {
  type FakeMeta = {
    attrs: Map<string, string>;
    removed: boolean;
    getAttribute(k: string): string | null;
    setAttribute(k: string, v: string): void;
    removeAttribute(k: string): void;
    remove(): void;
  };
  const makeMeta = (init: Record<string, string>): FakeMeta => {
    const attrs = new Map(Object.entries(init));
    return {
      attrs,
      removed: false,
      getAttribute: (k) => attrs.get(k) ?? null,
      setAttribute: (k, v) => void attrs.set(k, v),
      removeAttribute: (k) => void attrs.delete(k),
      remove() {
        this.removed = true;
      },
    };
  };

  const rootAttrs = new Map<string, string>();
  const rootStyle: Record<string, string> = {};
  const metas: FakeMeta[] = [
    makeMeta({ name: "theme-color", content: "#f9f6f1", media: "(prefers-color-scheme: light)" }),
    makeMeta({ name: "theme-color", content: "#161412", media: "(prefers-color-scheme: dark)" }),
    makeMeta({ name: "apple-mobile-web-app-status-bar-style", content: "default" }),
  ];
  const fakeDoc = {
    documentElement: {
      getAttribute: (k: string) => rootAttrs.get(k) ?? null,
      style: rootStyle,
    },
    head: {
      appendChild: (m: FakeMeta) => metas.push(m),
    },
    querySelectorAll: (sel: string) => (sel.includes("theme-color") ? metas.filter((m) => !m.removed && m.getAttribute("name") === "theme-color") : []),
    querySelector: (sel: string) => (sel.includes("apple-mobile-web-app-status-bar-style") ? metas.find((m) => !m.removed && m.getAttribute("name") === "apple-mobile-web-app-status-bar-style") ?? null : null),
    createElement: () => makeMeta({}),
  } as unknown as Document;

  // Explicit dark override on warm skin collapses duplicates to one non-media meta and switches iOS status bar.
  rootAttrs.set("data-theme", "dark");
  assert.equal(syncThemeColor(fakeDoc, false), SKIN_SURFACES.warm.dark);
  const active = metas.filter((m) => !m.removed && m.getAttribute("name") === "theme-color");
  assert.equal(active.length, 1);
  assert.equal(active[0].getAttribute("media"), null);
  assert.equal(active[0].getAttribute("content"), "#161412");
  assert.equal(metas[2].getAttribute("content"), "black-translucent");
  assert.equal(rootStyle.colorScheme, "dark");

  // Every skin in light and dark system modes resolves to its exact --surface token.
  rootAttrs.delete("data-theme");
  for (const id of SKIN_IDS) {
    if (id === DEFAULT_SKIN) rootAttrs.delete("data-skin");
    else rootAttrs.set("data-skin", id);
    assert.equal(syncThemeColor(fakeDoc, false), SKIN_SURFACES[id].light, `${id} light`);
    assert.equal(metas[2].getAttribute("content"), "default");
    assert.equal(syncThemeColor(fakeDoc, true), SKIN_SURFACES[id].dark, `${id} dark`);
    assert.equal(metas[2].getAttribute("content"), "black-translucent");
  }
});

// ---- V0.polish-visual-skins: 6-skin AA contrast, cascade guards, hover motion & bridging ----

function resolveColor(val: string | undefined, p: Record<string, string>, bgFallback?: number[], depth = 0): number[] | null {
  if (!val || depth > 8) return null;
  const v = val.trim();
  const vm = v.match(/^var\((--[\w-]+)(?:,\s*([^)]+))?\)$/);
  if (vm) return resolveColor(p[vm[1].slice(2)] ?? vm[2], p, bgFallback, depth + 1);
  if (/^#[0-9a-f]{6}$/i.test(v)) return [1, 3, 5].map((i) => parseInt(v.slice(i, i + 2), 16));
  const rm = v.match(/^rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)(?:\s*,\s*([\d.]+))?\s*\)$/);
  if (rm) {
    const rgb = [+rm[1], +rm[2], +rm[3]];
    const a = rm[4] !== undefined ? +rm[4] : 1;
    if (a >= 1 || !bgFallback) return rgb;
    return rgb.map((c, i) => a * c + (1 - a) * bgFallback[i]);
  }
  const cm = v.match(/^color-mix\(in srgb,\s*(.+?)\s+([\d.]+)%,\s*(.+)\)$/);
  if (cm) {
    const c1 = resolveColor(cm[1], p, bgFallback, depth + 1);
    const pct = +cm[2] / 100;
    const c2Raw = cm[3].trim();
    const c2 = c2Raw === "transparent" ? (bgFallback ?? null) : resolveColor(c2Raw, p, bgFallback, depth + 1);
    if (!c1 || !c2) return null;
    return c1.map((x, i) => pct * x + (1 - pct) * c2[i]);
  }
  return null;
}

const lum = (c: number[]) => {
  const [r, g, b] = c.map((v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};

const contrastRatio = (a: number[], b: number[]) => {
  const [x, y] = [lum(a), lum(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
};

test("all 6 skins meet WCAG AA (>= 4.5:1 text/solid, >= 3:1 icons) in both light and dark modes", () => {
  const baseLight = cssBlock(":root");
  const baseDark = { ...baseLight, ...cssBlock(':root[data-theme="dark"]') };
  const warmLight = cssBlock('[data-skin="warm"]');
  const warmDark = { ...warmLight, ...cssBlock('[data-theme="dark"] [data-skin="warm"]') };

  const failures: string[] = [];
  for (const skin of SKIN_IDS) {
    for (const dark of [false, true]) {
      const mode = dark ? "dark" : "light";
      const p: Record<string, string> =
        skin === "warm"
          ? { ...(dark ? baseDark : baseLight), ...(dark ? warmDark : warmLight) }
          : {
              ...(dark ? baseDark : baseLight),
              ...warmLight,
              ...(dark ? warmDark : {}),
              ...cssBlock(`[data-skin="${skin}"]`),
              ...(dark ? cssBlock(`[data-theme="dark"] [data-skin="${skin}"]`) : {}),
            };

      const textPairs: [string, string, string][] = [
        ["ink/surface", p.ink, p.surface],
        ["ink/raised", p.ink, p.raised],
        ["ink-muted/surface", p["ink-muted"], p.surface],
        ["ink-muted/raised", p["ink-muted"], p.raised],
        ["signal-ink/surface", p["signal-ink"], p.surface],
        ["signal-ink/raised", p["signal-ink"], p.raised],
        ["harbour/surface", p.harbour, p.surface],
        ["harbour/raised", p.harbour, p.raised],
        ["calm/surface", p.calm, p.surface],
        ["calm/raised", p.calm, p.raised],
        ["beam-ink/surface", p["beam-ink"], p.surface],
        ["beam-ink/raised", p["beam-ink"], p.raised],
        ["ui-accent/surface", p["ui-accent"], p.surface],
        ["ui-accent/raised", p["ui-accent"], p.raised],
        ["ui-ok/surface", p["ui-ok"], p.surface],
        ["ui-ok/raised", p["ui-ok"], p.raised],
        ["ui-err/surface", p["ui-err"], p.surface],
        ["ui-err/raised", p["ui-err"], p.raised],
        ["ui-info/surface", p["ui-info"], p.surface],
        ["ui-info/raised", p["ui-info"], p.raised],
        ["on-night/night", p["on-night"], p.night],
        ["on-beam/beam", p["on-beam"], p.beam],
        ["on-signal/signal-ink", p["on-signal"], p["signal-ink"]],
        ["on-harbour/harbour", p["on-harbour"], p.harbour],
        ["on-calm/calm", p["on-calm"], p.calm],
        ["ui-on-accent/ui-accent", p["ui-on-accent"], p["ui-accent"]],
        ["ui-on-beam/ui-beam", p["ui-on-beam"], p["ui-beam"]],
        ["ui-on-ok/ui-ok", p["ui-on-ok"], p["ui-ok"]],
        ["ui-on-err/ui-err", p["ui-on-err"], p["ui-err"]],
        ["ui-on-info/ui-info", p["ui-on-info"], p["ui-info"]],
      ];
      for (const [label, fg, bg] of textPairs) {
        const cf = resolveColor(fg, p);
        const cb = resolveColor(bg, p);
        if (!cf || !cb) {
          failures.push(`${skin} ${mode} ${label}: unresolved (${fg} / ${bg})`);
          continue;
        }
        const r = contrastRatio(cf, cb);
        if (r < 4.5) failures.push(`${skin} ${mode} ${label}: ${r.toFixed(2)} (${fg} on ${bg})`);
      }

      // Check every hex stop in --ui-btn-primary-bg against --ui-btn-primary-ink
      const btnInk = resolveColor(p["ui-btn-primary-ink"], p);
      const btnBg = p["ui-btn-primary-bg"] ?? "";
      const stops = [...btnBg.matchAll(/#[0-9a-f]{6}/gi)].map((m) => m[0]);
      if (skin !== "warm") {
        assert.ok(btnInk && stops.length > 0, `${skin} ${mode}: primary button stops and ink are defined`);
        for (const stop of stops) {
          const r = contrastRatio(btnInk!, resolveColor(stop, p)!);
          if (r < 4.5) failures.push(`${skin} ${mode} ui-btn-primary-ink/${stop}: ${r.toFixed(2)}`);
        }
      }

      // Icons & faint marks >= 3:1 on surface and raised
      for (const [label, fg, bg] of [
        ["ink-faint/surface", p["ink-faint"], p.surface],
        ["ink-faint/raised", p["ink-faint"], p.raised],
        ["beam-icon/surface", p["beam-icon"], p.surface],
        ["beam-icon/raised", p["beam-icon"], p.raised],
        // V0.ui-marks: the "?" and "!" cut out of a state icon on a beam wash
        ["beam-icon/ui-beam-knock", p["beam-icon"], p["ui-beam-knock"]],
      ] as [string, string, string][]) {
        const cf = resolveColor(fg, p);
        const cb = resolveColor(bg, p);
        if (!cf || !cb) {
          failures.push(`${skin} ${mode} ${label}: unresolved`);
          continue;
        }
        const r = contrastRatio(cf, cb);
        if (r < 3.0) failures.push(`${skin} ${mode} ${label}: ${r.toFixed(2)} (${fg} on ${bg})`);
      }

      // Wash pairs >= 4.5:1 over both surface and raised (including translucent washes and color-mix)
      const surfRgb = resolveColor(p.surface, p)!;
      const raisedRgb = resolveColor(p.raised, p)!;
      const washPairs: [string, string, string][] = [
        ["ui-accent/ui-accent-wash", p["ui-accent"], p["ui-accent-wash"]],
        ["ui-beam-ink/ui-beam-wash", p["ui-beam-ink"], p["ui-beam-wash"]],
        ["ui-ok/ui-ok-wash", p["ui-ok"], p["ui-ok-wash"]],
        ["ui-err/ui-err-wash", p["ui-err"], p["ui-err-wash"]],
        ["ui-info/ui-info-wash", p["ui-info"], p["ui-info-wash"]],
        ["beam-ink/beam-wash", p["beam-ink"], p["beam-wash"]],
        ["signal-ink/signal-wash", p["signal-ink"], p["signal-wash"]],
        ["harbour/harbour-wash", p.harbour, p["harbour-wash"]],
        ["calm/calm-wash", p.calm, p["calm-wash"]],
      ];
      for (const [label, fg, wash] of washPairs) {
        for (const [bgName, bgRgb] of [
          ["surface", surfRgb],
          ["raised", raisedRgb],
        ] as [string, number[]][]) {
          const cf = resolveColor(fg, p, bgRgb);
          const cb = resolveColor(wash, p, bgRgb);
          if (!cf || !cb) {
            failures.push(`${skin} ${mode} ${label} on ${bgName}: unresolved (${fg} / ${wash})`);
            continue;
          }
          const r = contrastRatio(cf, cb);
          if (r < 4.5) failures.push(`${skin} ${mode} ${label} on ${bgName}: ${r.toFixed(2)} (${fg} on ${wash})`);
        }
      }

      // Aurora dark "suggested" badge (.dec-sugg) sits on button surface as well as raised card surface.
      if (skin === "aurora" && dark) {
        const btnBg = resolveColor(p["ui-btn-bg"], p, raisedRgb)!;
        const cf = resolveColor(p.harbour, p, btnBg)!;
        const cb = resolveColor(p["harbour-wash"], p, btnBg)!;
        const r = contrastRatio(cf, cb);
        if (r < 4.5) failures.push(`aurora dark suggested badge on button: ${r.toFixed(2)}`);
      }

      // Rail text (--ui-rail-ink, --ui-rail-muted) and effective rail --ink / --ink-muted on --ui-rail-bg
      const railBgRaw = p["ui-rail-bg"] ?? "";
      const railStops = railBgRaw.includes("gradient")
        ? [...railBgRaw.matchAll(/#[0-9a-f]{6}/gi)].map((m) => resolveColor(m[0], p, surfRgb))
        : [resolveColor(railBgRaw, p, surfRgb)];
      const railScope = skin === "meadow" ? cssBlock(':root[data-skin="meadow"] .rail') : {};
      const railPalette = { ...p, ...railScope };
      for (const [label, fg] of [
        ["ui-rail-ink", railPalette["ui-rail-ink"]],
        ["ui-rail-muted", railPalette["ui-rail-muted"]],
        ["rail --ink", railPalette.ink],
        ["rail --ink-muted", railPalette["ink-muted"]],
      ] as [string, string][]) {
        const cf = resolveColor(fg, railPalette, surfRgb);
        if (!cf || railStops.length === 0 || railStops.some((s) => !s)) {
          failures.push(`${skin} ${mode} ${label}/ui-rail-bg: unresolved (${fg} on ${railBgRaw})`);
          continue;
        }
        for (const cb of railStops) {
          const r = contrastRatio(cf, cb!);
          if (r < 4.5) failures.push(`${skin} ${mode} ${label}/ui-rail-bg: ${r.toFixed(2)} (${fg} on ${railBgRaw})`);
        }
      }
    }
  }
  assert.deepEqual(failures, []);
});

test("a cut-out on a beam wash is opaque in every skin: a translucent one shows the icon's own fill (V0.ui-marks)", () => {
  for (const sel of [":root", ...SKIN_IDS.map((id) => `[data-skin="${id}"]`), ...SKIN_IDS.map((id) => `[data-skin="${id}"][data-theme="dark"]`)]) {
    const p = cssBlock(sel);
    for (const token of ["ui-beam", "ui-raised"]) {
      const v = p[token];
      if (v) assert.doesNotMatch(v, /^rgba|transparent/, `${sel} --${token}, which --ui-beam-knock mixes, is opaque`);
    }
  }
});

test("Disclosure draws its chevron and turns it when it opens (V0.ui-marks)", () => {
  withMount(h(Disclosure, { summary: "Details", children: "body" }), (m) => {
    assert.equal(m.all("svg.ui-chev").length, 1);
    assert.equal(m.all("svg.ui-chev.open").length, 0);
    m.fire("button", "click");
    assert.equal(m.all("svg.ui-chev.open").length, 1);
    assert.doesNotMatch(m.text(), /[▸▾›]/, "no typed mark");
  });
});

test("primary buttons converge on .ui-btn with no :not(.ui-*) patch layers and intact .danger/.commit overrides", () => {
  // Pillar 6: a :not(.ui-*) exclusion only refines a kit element; no polish, phone or skin rule patches around the kit.
  /** The compound a `:not(` at `i` is attached to: back to the last combinator outside parentheses. */
  const compoundAt = (sel: string, i: number) => {
    let depth = 0;
    let j = i - 1;
    for (; j >= 0; j--) {
      if (sel[j] === ")") depth++;
      else if (sel[j] === "(") depth--;
      else if (depth === 0 && /[\s>+~]/.test(sel[j])) break;
    }
    return sel.slice(j + 1, i);
  };
  const patches = cssRules()
    .flatMap((r) => selectorParts(r.selector))
    .filter((p) => [...p.matchAll(/:not\(\.ui-/g)].some((m) => !/(^|[^\w-])\.ui-[\w-]/.test(compoundAt(p, m.index!))));
  assert.deepEqual(patches, [], "no :not(.ui-*) patch exclusions");

  // Destructive primary buttons use --ui-err across all skins.
  assert.ok(styles(".ui-btn.primary.danger", /background:\s*var\(--ui-err\)/), "the kit styles .ui-btn.primary.danger");
  // Outlined merge commit buttons sit in the phone and polish layers and exclude .danger.
  assert.ok(plain(".prv-df .btn.p.commit:not(.danger)").length > 0, "the desktop merge dialog keeps outlined .commit:not(.danger)");
  assert.ok(plain(".m-sheet.m-merge .m-mergef .m-bt.p.commit:not(.danger):not(:disabled)").length > 0, "the phone merge sheet keeps outlined .commit:not(.danger)");
});

test("Warm Paper is still on hover and prefers-reduced-motion stops the kit's and the skins' hover lift", () => {
  const warmTokens = cssBlock('[data-skin="warm"]');
  assert.equal(warmTokens["ui-hover-y"], "0px", "Warm Paper buttons do not lift on hover");
  assert.ok(styles('[data-skin="warm"] .ui-btn.primary::after', /display:\s*none/), "Warm Paper hides button sheen");
  const still = new Set(
    cssRules()
      .filter((r) => /prefers-reduced-motion:\s*reduce/.test(r.media ?? "") && /transform:\s*none/.test(r.body))
      .flatMap((r) => selectorParts(r.selector)),
  );
  for (const sel of [".ui-btn:hover:not(:disabled)", ".ui-btn:active:not(:disabled)", ':root[data-skin]:not([data-skin="warm"]) :is(.m-send, .m-bnew):hover']) {
    assert.ok(still.has(sel), `reduced motion: ${sel} does not move`);
  }
});

test("all non-warm skins bridge lift-1/2/3 in light & dark, keep opaque --ui-raised, and glass dark cards are >= 0.8 opaque", () => {
  for (const skin of SKIN_IDS.filter((s) => s !== "warm")) {
    const light = cssBlock(`[data-skin="${skin}"]`);
    const dark = cssBlock(`[data-theme="dark"] [data-skin="${skin}"]`);
    for (const lift of ["lift-1", "lift-2", "lift-3"]) {
      assert.ok(light[lift], `${skin} light defines --${lift}`);
      assert.ok(dark[lift], `${skin} dark defines --${lift}`);
    }
    assert.match(light["ui-raised"] ?? "", /^#[0-9a-f]{6}$/i, `${skin} light --ui-raised is an opaque hex (valid --knock)`);
    assert.match(dark["ui-raised"] ?? "", /^#[0-9a-f]{6}$/i, `${skin} dark --ui-raised is an opaque hex (valid --knock)`);
    assert.ok(dark["ui-shadow-active"], `${skin} dark defines --ui-shadow-active`);
    assert.ok(dark["ui-btn-primary-shadow"], `${skin} dark defines --ui-btn-primary-shadow`);
    assert.ok(dark["ui-bubble-owner-bg"], `${skin} dark defines --ui-bubble-owner-bg`);
    if (skin !== "ceramic") {
      const m = (dark["ui-raised-bg"] ?? "").match(/rgba\([^,]+,[^,]+,[^,]+,\s*([\d.]+)\)/);
      assert.ok(m && Number(m[1]) >= 0.8, `${skin} dark --ui-raised-bg opacity >= 0.8 (got ${dark["ui-raised-bg"]})`);
    }
  }
  const warmDark = cssBlock('[data-theme="dark"] [data-skin="warm"]');
  assert.ok(warmDark["ui-accent-glow"], "Warm dark defines --ui-accent-glow");
  assert.ok(warmDark["ui-shadow-active"], "Warm dark defines --ui-shadow-active");
  assert.ok(warmDark["ui-ok-wash"]?.includes("#6cc39a"), "Warm dark mixes dark ok hue");
  assert.ok(warmDark["ui-err-wash"]?.includes("#ff8f7f"), "Warm dark mixes dark err hue");
});

test("no .chev collision between stylesheets and no invalid var(--ui-tab-bg) padding", () => {
  // .chev alone is the settings row's chevron: one stylesheet styles it; a change's evidence links are .chevid
  const own = cssRules().filter((r) => !r.media && selectorParts(r.selector).includes(".chev") && !/rotate|transition/.test(r.body));
  assert.deepEqual([...new Set(own.map((r) => r.path))].length, 1, `.chev is styled in one place: ${own.map((r) => `${r.path} ${r.selector}`).join("; ")}`);
  assert.ok(plain(".chevid").length > 0, "change evidence links use .chevid");
  const bad = cssRules().filter((r) => /padding:\s*var\(--ui-tab-bg/.test(r.body)).map((r) => `${r.path} ${r.selector}`);
  assert.deepEqual(bad, [], "the colour token --ui-tab-bg is never a padding");
});

test("CSS cascade layers, view-transition scoping, press motion, select chevron, z-index scale, and portaled menus", () => {
  // 1. One entry stylesheet declares the layer order and imports every other stylesheet into a layer.
  const css = sourceFiles(/\.css$/);
  const entries = css.filter((f) => /@import\b/.test(f.code));
  assert.equal(entries.length, 1, "one stylesheet imports the others");
  const entry = entries[0];
  assert.match(entry.code, /@layer\s+tokens,\s*reset,\s*layout,\s*components,\s*phone,\s*polish,\s*skins,\s*utilities;/);
  const imports = [...entry.code.matchAll(/@import\s+[^;]+;/g)].map((m) => m[0]);
  for (const imp of imports) assert.match(imp, /layer\((tokens|reset|layout|components|phone|polish|skins|utilities)\);$/, `layered import: ${imp}`);
  const dir = entry.path.includes("/") ? entry.path.slice(0, entry.path.lastIndexOf("/") + 1) : "";
  const imported = imports.map((imp) => posix.normalize(dir + /["']([^"']+)["']/.exec(imp)![1])).sort();
  assert.deepEqual(imported, css.filter((f) => f !== entry).map((f) => f.path).sort(), "every stylesheet is imported, once");

  // 2. Phone data-nav slide transitions are not clobbered by the desktop's "no page transition".
  assert.ok(styles("html:not([data-nav])::view-transition-old(root)", /^animation:\s*none$/) && styles("html:not([data-nav])::view-transition-new(root)", /^animation:\s*none$/));
  assert.ok(styles("::view-transition-old(root)", /animation-duration:\.36s/) && styles("::view-transition-new(root)", /animation-duration:\.36s/), "the phone's slide keeps its timing");

  // 3. .ui-btn:active:not(:disabled) does not layer translate on top of scale press physics.
  const active = plain(".ui-btn:active:not(:disabled)");
  assert.ok(active.length > 0, "the kit styles .ui-btn:active:not(:disabled)");
  for (const r of active) assert.doesNotMatch(r.body, /translate\(/, ".ui-btn:active must not translate");
  assert.ok(active.some((r) => /transform:\s*none;?/.test(r.body)));

  // 4. No .m-bnew rule needs !important.
  const mbnew = cssRules().filter((r) => selectorParts(r.selector).includes(".m-bnew"));
  assert.ok(mbnew.length >= 3);
  for (const r of mbnew) assert.doesNotMatch(r.body, /!important/, `.m-bnew must not use !important: ${r.path} ${r.body}`);

  // 5. "Your move" section header uses --beam-ink (AA text contrast), not --beam-icon.
  for (const sel of [".sti.att", ".sti.att .stc"]) assert.ok(styles(sel, /^color:var\(--beam-ink\)$/), sel);

  // 6. Translucent non-warm rails don't double-composite background: var(--ui-rail-bg).
  const rail = plain(':root[data-skin]:not([data-skin="warm"]) .rail');
  assert.ok(rail.length > 0);
  assert.ok(rail.some((r) => /background:\s*transparent;/.test(r.body)));

  // 7. Select chevron uses theme tokens / currentColor, no hardcoded Warm Paper hexes.
  const chevs = cssRules().filter((r) => /--sel-chev(?:-inv)?\s*:/.test(r.body)).map((r) => `${r.path} ${r.selector}`);
  assert.deepEqual(chevs, [], "hardcoded Warm Paper SVG data-URLs removed");
  assert.ok(styles(":root select:not([multiple])", /var\(--sel-chev-color\)/));
  assert.ok(styles(":root select.ug-by.on", /^--sel-chev-color:currentColor$/));

  // 8. Formal z-index scale on the root, strictly ascending, and overlay selectors wired to it.
  const zOrder = ["z-sticky", "z-bar", "z-toast", "z-sheet", "z-dialog", "z-confirm", "z-fullscreen", "z-popover", "z-tooltip"];
  const rootTokens = cssBlock(":root");
  let prev = 0;
  for (const k of zOrder) {
    const n = Number(rootTokens[k]);
    assert.ok(Number.isFinite(n) && n > prev, `--${k} (${rootTokens[k]}) must be strictly greater than ${prev}`);
    prev = n;
  }
  for (const [sel, z] of [
    [".toast", "z-toast"],
    [".cfm-scrim", "z-confirm"],
    [".m-scrim", "z-sheet"],
    [".m-scrim.cfm-scrim", "z-confirm"],
    [".scrim", "z-dialog"],
    [".tmenu-l", "z-popover"],
  ]) {
    assert.ok(styles(sel, new RegExp(`z-index:var\\(--${z}\\)`)), `${sel} sits at --${z}`);
  }
  assert.ok(styles(".tmenu-l", /position:fixed/), "the menu is placed against the viewport");
});

test("MenuDrop portals to document.body and is placed from its anchor's box", () => {
  // the fake document has no layout: the anchor gets the box it would have, before the menu is placed from it
  const box = { x: 900, y: 100, left: 900, top: 100, right: 980, bottom: 130, width: 80, height: 30, toJSON: () => ({}) } as DOMRect;
  function Host() {
    const anchor = useRef<HTMLButtonElement | null>(null);
    const setAnchor = (el: HTMLButtonElement | null) => {
      if (el) el.getBoundingClientRect = () => box;
      anchor.current = el;
    };
    return h("div", { class: "host" }, [
      h("button", { ref: setAnchor, class: "anchor" }, "More"),
      h(MenuDrop, { label: "Actions", items: [{ id: "a", label: "Archive" }], anchor, onPick() {}, onClose() {} }),
    ]);
  }
  withMount(h(Host, {}), (m) => {
    const menu = m.one(".tmenu-l");
    assert.equal(menu.parentNode, m.document.body, "the menu is a child of document.body");
    assert.equal(m.root.querySelector(".tmenu-l"), null, "not inside the tree that opened it");
    assert.equal(menu.getAttribute("role"), "menu");
    assert.equal(menu.style.top, "134px", "4 px below its anchor");
  });
});

test("bar Tabs use a flat sliding underline instead of a curved rounded border-bottom", () => {
  const tab = plain(".ui-tab");
  assert.ok(tab.length > 0, "the kit styles .ui-tab");
  for (const r of tab) {
    assert.doesNotMatch(r.body, /border-radius:\s*var\(--ui-tab-radius\)/, ".ui-tab must not inherit rounded --ui-tab-radius on bar tabs");
    assert.doesNotMatch(r.body, /border-bottom:/, ".ui-tab must not draw a border-bottom that curves with border-radius");
  }
  assert.ok(styles(".ui-tabs.bar > .slide.under", /background:\s*var\(--ui-tab-indicator\)/));
  const items = [
    { id: "a", label: "A" },
    { id: "b", label: "B" },
  ];
  withMount(h(Tabs, { items, value: "a", onChange() {}, label: "Pages" }), (m) => {
    assert.equal(m.all(".ui-tabs.bar > .slide.under").length, 1, "a bar draws its sliding underline");
  });
  withMount(h(Tabs, { items, value: "a", onChange() {}, label: "Pages", variant: "pill" }), (m) => {
    assert.equal(m.all(".slide").length, 0, "a pill has no underline");
  });
});
