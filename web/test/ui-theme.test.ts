import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import {
  DEFAULT_SKIN,
  RADIUS_PRESETS,
  SKIN_IDS,
  SKIN_KEY,
  SKINS,
  applySkin,
  customTokensToStyle,
  isSkinId,
  readSkin,
  skinById,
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
  for (const sel of [".ui-card.runc", ".ui-card.ask", ".ui-card.m-ask", ".ui-card.chc", ".ui-badge.nstep", ".ui-badge.hft", ".ui-badge.pfc", ".ui-search.search", ".ui-search.m-sfield"]) {
    assert.ok(compCss.includes(sel), `components.css styles ${sel}`);
  }
});
