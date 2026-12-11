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
