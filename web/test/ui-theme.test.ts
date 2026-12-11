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

test("customTokensToStyle emits bounded CSS variables and rejects invalid colors", () => {
  const vars = customTokensToStyle({
    accent: "#2563eb",
    radius: "pill",
    borderWidth: "1.5px",
    cardStripe: "3.5px",
  });
  assert.equal(vars["--ui-accent"], "#2563eb");
  assert.equal(vars["--ui-btn-radius"], RADIUS_PRESETS.pill.btn);
  assert.equal(vars["--ui-border-w"], "1.5px");
  assert.equal(vars["--ui-card-stripe"], "3.5px");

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

function resolveColor(val: string | undefined, p: Record<string, string>, depth = 0): number[] | null {
  if (!val || depth > 5) return null;
  const v = val.trim();
  const vm = v.match(/^var\((--[\w-]+)(?:,\s*([^)]+))?\)$/);
  if (vm) return resolveColor(p[vm[1].slice(2)] ?? vm[2], p, depth + 1);
  if (/^#[0-9a-f]{6}$/i.test(v)) return [1, 3, 5].map((i) => parseInt(v.slice(i, i + 2), 16));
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
    }
  }
  assert.deepEqual(failures, []);
});

test("primary button cascade rules exclude .danger and .commit in warm.css and themes.css", () => {
  const warm = stripComments(readFileSync(join(web, "src/warm.css"), "utf8"));
  const themes = stripComments(readFileSync(join(web, "src/ui/themes.css"), "utf8"));
  const warmPrimary = [...warm.matchAll(/:is\(\.btn:not\(\.ui-btn\)\.p[^)]*\)[^{]*\{/g)];
  assert.equal(warmPrimary.length, 3, "warm.css has light + 2 dark primary button rules");
  for (const m of warmPrimary) {
    assert.ok(m[0].includes(":not(.danger)"), `warm.css primary rule excludes .danger: ${m[0]}`);
    assert.ok(m[0].includes(":not(.commit)"), `warm.css primary rule excludes .commit: ${m[0]}`);
  }
  const themePrimary = [...themes.matchAll(/:is\(\.btn:not\(\.ui-btn\)\.p[^)]*\)[^{]*\{/g)];
  assert.ok(themePrimary.length >= 2, "themes.css has primary button rules");
  for (const m of themePrimary) {
    assert.ok(m[0].includes(":not(.danger)"), `themes.css primary rule excludes .danger: ${m[0]}`);
    assert.ok(m[0].includes(":not(.commit)"), `themes.css primary rule excludes .commit: ${m[0]}`);
  }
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
