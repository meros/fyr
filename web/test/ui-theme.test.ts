import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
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

const web = new URL("..", import.meta.url).pathname;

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

test("themes.css defines light and dark blocks for every skin id", () => {
  const css = readFileSync(join(web, "src/ui/themes.css"), "utf8");
  for (const id of SKIN_IDS) {
    assert.ok(css.includes(`[data-skin="${id}"]`), `themes.css defines [data-skin="${id}"]`);
    if (id !== "warm") {
      assert.ok(css.includes(`[data-skin="${id}"][data-theme="dark"]`), `themes.css defines dark block for ${id}`);
    }
  }
  const requiredTokens = [
    "--ui-surface",
    "--ui-raised",
    "--ui-sunken",
    "--ui-ink",
    "--ui-accent",
    "--ui-beam",
    "--ui-ok",
    "--ui-err",
    "--ui-btn-radius",
    "--ui-border-w",
    "--ui-card-stripe",
  ];
  for (const tok of requiredTokens) {
    assert.ok(css.includes(tok), `themes.css defines ${tok}`);
  }
});

test("migrated cards and inbox controls use web/src/ui/ primitives on desktop and phone", () => {
  const migrated = [
    "src/runcard-ui.tsx",
    "src/decision-card.tsx",
    "src/phone-cards.tsx",
    "src/offers-ui.tsx",
    "src/inbox.tsx",
    "src/phone.tsx",
  ];
  for (const rel of migrated) {
    const src = readFileSync(join(web, rel), "utf8");
    assert.match(src, /from ["']\.\/ui\/index\.ts["']/, `${rel} imports from ./ui/index.ts`);
  }
  const phoneSrc = readFileSync(join(web, "src/phone.tsx"), "utf8");
  assert.ok(phoneSrc.includes("m-app ui-touch"), "phone shell enables ui-touch density");

  const compCss = readFileSync(join(web, "src/ui/components.css"), "utf8");
  for (const sel of [".ui-card.runc", ".ui-card.ask", ".ui-card.m-ask", ".ui-card.chc", ".ui-badge.nstep", ".ui-badge.hft", ".pfb", ".ui-search.search", ".ui-search.m-sfield"]) {
    assert.ok(compCss.includes(sel), `components.css styles ${sel}`);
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

const stripComments = (s: string) => s.replace(/\/\*[\s\S]*?\*\//g, "");

function cssBlock(css: string, sel: string): Record<string, string> {
  const s = stripComments(css);
  const idx = s.indexOf(sel + " {") >= 0 ? s.indexOf(sel + " {") : s.indexOf(sel + "{");
  if (idx < 0) return {};
  const body = s.slice(s.indexOf("{", idx) + 1, s.indexOf("}", idx));
  return Object.fromEntries([...body.matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)].map((m) => [m[1].slice(2), m[2].trim()]));
}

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
  const base = readFileSync(join(web, "src/base.css"), "utf8");
  const themes = readFileSync(join(web, "src/ui/themes.css"), "utf8");
  const baseLight = cssBlock(base, ":root");
  const baseDark = { ...baseLight, ...cssBlock(base, ':root[data-theme="dark"]') };
  const warmLight = cssBlock(themes, '[data-skin="warm"]');
  const warmDark = { ...warmLight, ...cssBlock(themes, '[data-theme="dark"] [data-skin="warm"]') };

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
              ...cssBlock(themes, `[data-skin="${skin}"]`),
              ...(dark ? cssBlock(themes, `[data-theme="dark"] [data-skin="${skin}"]`) : {}),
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
      const railScope = skin === "meadow" ? cssBlock(themes, ':root[data-skin="meadow"] .rail') : {};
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

test("primary buttons converge on .ui-btn with no :not(.ui-*) patch layers and intact .danger/.commit overrides", () => {
  const warm = stripComments(readFileSync(join(web, "src/warm.css"), "utf8"));
  const refresh = stripComments(readFileSync(join(web, "src/refresh.css"), "utf8"));
  const phone = stripComments(readFileSync(join(web, "src/phone.css"), "utf8"));
  const themes = stripComments(readFileSync(join(web, "src/ui/themes.css"), "utf8"));
  const comp = stripComments(readFileSync(join(web, "src/ui/components.css"), "utf8"));
  const dialogs = stripComments(readFileSync(join(web, "src/dialogs.css"), "utf8"));

  // Pillar 6: zero :not(.ui-*) exclusion patch layers remain in polish, phone, or skin stylesheets.
  for (const [name, text] of [
    ["warm.css", warm],
    ["refresh.css", refresh],
    ["phone.css", phone],
    ["ui/themes.css", themes],
  ] as const) {
    assert.doesNotMatch(text, /:not\(\.ui-/, `${name} must not contain :not(.ui-*) patch exclusions`);
  }

  // Destructive primary buttons use --ui-err across all skins in components.css.
  assert.match(comp, /\.ui-btn\.primary\.danger\s*\{[^}]*background:\s*var\(--ui-err\)/, "components.css styles .ui-btn.primary.danger");
  // Outlined merge commit buttons sit in phone/polish layers after components and exclude .danger.
  assert.match(dialogs, /\.prv-df\s+\.btn\.p\.commit:not\(\.danger\)\s*\{/, "dialogs.css keeps outlined .commit:not(.danger)");
  assert.match(phone, /\.m-sheet\.m-merge\s+\.m-mergef\s+\.m-bt\.p\.commit:not\(\.danger\):not\(:disabled\)\s*\{/, "phone.css keeps outlined .commit:not(.danger)");
});

test("Warm Paper is still on hover and prefers-reduced-motion disables motion in themes.css and components.css", () => {
  const themes = readFileSync(join(web, "src/ui/themes.css"), "utf8");
  const comp = readFileSync(join(web, "src/ui/components.css"), "utf8");
  const warmTokens = cssBlock(themes, '[data-skin="warm"]');
  assert.equal(warmTokens["ui-hover-y"], "0px", "Warm Paper buttons do not lift on hover");
  assert.match(comp, /\[data-skin="warm"\]\s+\.ui-btn\.primary::after[\s\S]*?display:\s*none;/, "Warm Paper hides button sheen");
  assert.match(comp, /@media \(prefers-reduced-motion:\s*reduce\)[\s\S]*?transform:\s*none;/, "components.css disables transforms under reduced motion");
  assert.match(themes, /@media \(prefers-reduced-motion:\s*reduce\)[\s\S]*?transform:\s*none;/, "themes.css disables transforms under reduced motion");
});

test("all non-warm skins bridge lift-1/2/3 in light & dark, keep opaque --ui-raised, and glass dark cards are >= 0.8 opaque", () => {
  const themes = readFileSync(join(web, "src/ui/themes.css"), "utf8");
  for (const skin of SKIN_IDS.filter((s) => s !== "warm")) {
    const light = cssBlock(themes, `[data-skin="${skin}"]`);
    const dark = cssBlock(themes, `[data-theme="dark"] [data-skin="${skin}"]`);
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
  const warmDark = cssBlock(themes, '[data-theme="dark"] [data-skin="warm"]');
  assert.ok(warmDark["ui-accent-glow"], "Warm dark defines --ui-accent-glow");
  assert.ok(warmDark["ui-shadow-active"], "Warm dark defines --ui-shadow-active");
  assert.ok(warmDark["ui-ok-wash"]?.includes("#6cc39a"), "Warm dark mixes dark ok hue");
  assert.ok(warmDark["ui-err-wash"]?.includes("#ff8f7f"), "Warm dark mixes dark err hue");
});

test("no .chev collision in changes.css and no invalid var(--ui-tab-bg) padding in components.css", () => {
  const changes = stripComments(readFileSync(join(web, "src/changes.css"), "utf8"));
  const comp = stripComments(readFileSync(join(web, "src/ui/components.css"), "utf8"));
  assert.doesNotMatch(changes, /(^|[\s}])\.chev\s*\{/, "changes.css must not redefine .chev (belongs to settings.css)");
  assert.match(changes, /\.chevid\s*\{/, "changes.css uses .chevid for change evidence links");
  assert.doesNotMatch(comp, /padding:\s*var\(--ui-tab-bg/, "components.css must not use color token --ui-tab-bg as padding");
});

test("CSS cascade layers, view-transition scoping, press motion, select chevron, z-index scale, and portaled menus", () => {
  const appCss = stripComments(readFileSync(join(web, "src/app.css"), "utf8"));
  const baseCss = stripComments(readFileSync(join(web, "src/base.css"), "utf8"));
  const refreshCss = stripComments(readFileSync(join(web, "src/refresh.css"), "utf8"));
  const phoneCss = stripComments(readFileSync(join(web, "src/phone.css"), "utf8"));
  const compCss = stripComments(readFileSync(join(web, "src/ui/components.css"), "utf8"));
  const warmCss = stripComments(readFileSync(join(web, "src/warm.css"), "utf8"));
  const layoutCss = stripComments(readFileSync(join(web, "src/layout.css"), "utf8"));
  const railInboxCss = stripComments(readFileSync(join(web, "src/rail-inbox.css"), "utf8"));
  const themesCss = stripComments(readFileSync(join(web, "src/ui/themes.css"), "utf8"));
  const chromeCss = stripComments(readFileSync(join(web, "src/chrome.css"), "utf8"));
  const threadCss = stripComments(readFileSync(join(web, "src/thread.css"), "utf8"));
  const changesCss = stripComments(readFileSync(join(web, "src/changes.css"), "utf8"));
  const menuTsx = readFileSync(join(web, "src/menu-ui.tsx"), "utf8");

  // 1. Explicit @layer declaration & every @import assigned to a layer.
  assert.match(appCss, /@layer\s+tokens,\s*reset,\s*layout,\s*components,\s*phone,\s*polish,\s*skins,\s*utilities;/);
  const imports = [...appCss.matchAll(/@import\s+[^;]+;/g)].map((m) => m[0]);
  assert.equal(imports.length, 18, "all 18 stylesheets are imported");
  for (const imp of imports) assert.match(imp, /layer\((tokens|reset|layout|components|phone|polish|skins|utilities)\);$/, `layered import: ${imp}`);

  // 2. Phone data-nav slide transitions are not clobbered by refresh.css.
  assert.match(refreshCss, /html:not\(\[data-nav\]\)::view-transition-old\(root\),\s*html:not\(\[data-nav\]\)::view-transition-new\(root\)\s*\{\s*animation:\s*none\s*\}/);
  assert.match(phoneCss, /::view-transition-old\(root\),::view-transition-new\(root\)\{animation-duration:\.36s/);

  // 3. .ui-btn:active:not(:disabled) does not layer translate on top of scale press physics.
  const activeBlock = compCss.match(/\.ui-btn:active:not\(:disabled\)\s*\{([^}]*)\}/);
  assert.ok(activeBlock, "components.css defines .ui-btn:active:not(:disabled)");
  assert.doesNotMatch(activeBlock[1], /translate\(/, ".ui-btn:active must not translate");
  assert.match(activeBlock[1], /transform:\s*none;/);

  // 4. warm.css has no !important on .m-bnew.
  const mbnewRules = [...warmCss.matchAll(/\.m-bnew\s*\{[^}]*\}/g)].map((m) => m[0]);
  assert.ok(mbnewRules.length >= 3);
  for (const r of mbnewRules) assert.doesNotMatch(r, /!important/, `warm.css .m-bnew must not use !important: ${r}`);

  // 5. "Your move" section header uses --beam-ink (AA text contrast), not --beam-icon.
  assert.match(railInboxCss, /\.sti\.att,\.sti\.att \.stc\{color:var\(--beam-ink\)\}/);

  // 6. Translucent non-warm rails don't double-composite background: var(--ui-rail-bg).
  const railRule = themesCss.match(/:root\[data-skin\]:not\(\[data-skin="warm"\]\)\s+\.rail\s*\{([^}]*)\}/);
  assert.ok(railRule);
  assert.match(railRule[1], /background:\s*transparent;/);

  // 7. Select chevron uses theme tokens / currentColor, no hardcoded Warm Paper hexes.
  assert.doesNotMatch(layoutCss, /--sel-chev(?:-inv)?:/, "hardcoded Warm Paper SVG data-URLs removed");
  assert.match(layoutCss, /:root select:not\(\[multiple\]\)[^}]*var\(--sel-chev-color\)/);
  assert.match(layoutCss, /:root select\.ug-by\.on\{--sel-chev-color:currentColor\}/);

  // 8. Formal z-index scale in base.css, strictly ascending, and overlay selectors wired to it.
  const zOrder = ["z-sticky", "z-bar", "z-toast", "z-sheet", "z-dialog", "z-confirm", "z-fullscreen", "z-popover", "z-tooltip"];
  const rootTokens = cssBlock(baseCss, ":root");
  let prev = 0;
  for (const k of zOrder) {
    const n = Number(rootTokens[k]);
    assert.ok(Number.isFinite(n) && n > prev, `--${k} (${rootTokens[k]}) must be strictly greater than ${prev}`);
    prev = n;
  }
  assert.match(threadCss, /\.toast\{[^}]*z-index:var\(--z-toast\)/);
  assert.match(changesCss, /\.cfm-scrim\{z-index:var\(--z-confirm\)\}/);
  assert.match(phoneCss, /\.m-scrim\{[^}]*z-index:var\(--z-sheet\)/);
  assert.match(phoneCss, /\.m-scrim\.cfm-scrim\{z-index:var\(--z-confirm\)\}/);
  assert.match(chromeCss, /\.scrim\{[^}]*z-index:var\(--z-dialog\)/);
  assert.match(chromeCss, /\.tmenu-l\{position:fixed;z-index:var\(--z-popover\)/);

  // 9. MenuDrop portals to document.body anchored via getBoundingClientRect().
  const dropSection = menuTsx.slice(menuTsx.indexOf("export function MenuDrop"), menuTsx.indexOf("export function MoreMenu"));
  assert.match(dropSection, /createPortal\(/);
  assert.match(dropSection, /document\.body/);
  assert.match(dropSection, /getBoundingClientRect\(/);
});

test("bar Tabs use a flat sliding underline instead of a curved rounded border-bottom", () => {
  const compCss = stripComments(readFileSync(join(web, "src/ui/components.css"), "utf8"));
  const navTsx = readFileSync(join(web, "src/ui/Navigation.tsx"), "utf8");
  const tabRule = compCss.match(/(^|\n)\.ui-tab\s*\{([^}]*)\}/);
  assert.ok(tabRule, "components.css defines .ui-tab");
  assert.doesNotMatch(tabRule[2], /border-radius:\s*var\(--ui-tab-radius\)/, ".ui-tab must not inherit rounded --ui-tab-radius on bar tabs");
  assert.doesNotMatch(tabRule[2], /border-bottom:/, ".ui-tab must not draw a border-bottom that curves with border-radius");
  assert.match(compCss, /\.ui-tabs\.bar\s*>\s*\.slide\.under\s*\{[^}]*background:\s*var\(--ui-tab-indicator\)/);
  assert.match(navTsx, /variant === "bar" && <SlideMark under at=\{value\} \/>/);
});
