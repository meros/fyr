// V0.idle-cpu: an idle window costs near no CPU. Nothing loops for ever by itself, except a spinner shown while a short
// operation of the owner's or the host's runs. A looping motion on rows (the state glyphs) kept an idle window busy.
// The stylesheets are read by selector in whichever file holds them (test/source.ts); the load poll and the list's
// motion are rendered (test/dom.ts) with the window away and back.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { cssFor, cssRules, selectorParts, sourceFiles } from "./source.ts";
import { FakeElement, FakeEvent, mount } from "./dom.ts";
import { ApiContext } from "../src/api/api-context.ts";
import type { Api } from "../src/api/contract.ts";
import { useLoad } from "../src/features/hosts/load-ui.tsx";
import { useListAnchor } from "../src/features/inbox/still-list-ui.ts";

/** Spinners that loop while something runs and go away when it ends; each is an HTML box turned with a transform,
 *  which the compositor draws without the page's main thread. */
const SPINNERS = new Set([".spin", ".dbn-spin", ".ui-spin"]);
const INFINITE = /\banimation(-iteration-count)?\s*:[^;]*\binfinite\b/;

test("no animation loops for ever outside the spinners", () => {
  const loops: string[] = [];
  for (const f of sourceFiles(/\.css$/)) {
    for (const m of f.code.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      if (!INFINITE.test(m[2])) continue;
      const sel = m[1].trim();
      if (!SPINNERS.has(sel)) loops.push(`${f.path}: ${sel}`);
    }
  }
  assert.deepEqual(loops, []);
});

test("the state glyphs move a few rounds, not for ever", () => {
  const n = cssFor(".gl")
    .map((r) => /--gl-n:\s*(\d+)/.exec(r.body)?.[1])
    .filter(Boolean);
  assert.equal(n.length, 1, ".gl sets its rounds once");
  assert.ok(Number(n[0]) >= 1 && Number(n[0]) <= 5, `--gl-n is a few rounds (${n[0]})`);
  const glyphs = cssRules().filter((r) => selectorParts(r.selector).some((s) => /^\.gl[-\s]/.test(s)) && /\banimation\s*:\s*(?!none)/.test(r.body));
  assert.ok(glyphs.length > 0, "the glyphs have their motions");
  for (const r of glyphs) {
    assert.match(r.body, /var\(--gl-n\)/, `${r.selector} plays --gl-n rounds`);
    assert.doesNotMatch(r.body, /infinite/, `${r.selector} loops for ever`);
  }
});

test("the state copy is written 2 s after the load, then no more often than every few minutes", async () => {
  const { cacheSaveDelay, CACHE_SAVE_MS } = await import("../src/state/cache.ts");
  assert.equal(cacheSaveDelay(0, 1_000_000), 2000);
  assert.equal(cacheSaveDelay(1_000_000, 1_000_500), CACHE_SAVE_MS - 500);
  assert.equal(cacheSaveDelay(1_000_000, 1_000_000 + CACHE_SAVE_MS + 9), 2000);
  assert.ok(CACHE_SAVE_MS >= 60_000);
});

test("every loop and the state glyphs hold still while the owner is away", () => {
  const rules = cssRules().filter((r) => /^animation-play-state:\s*paused\s*!important;?$/.test(r.body));
  assert.ok(rules.length > 0, "a rule pauses the loops under html[data-away]");
  const parts = rules.flatMap((r) => selectorParts(r.selector));
  for (const p of parts) assert.match(p, /^html\[data-away\]\s/, `${p} pauses only while away`);
  const paused = parts.map((s) => s.replace(/^html\[data-away\]\s+/, ""));
  for (const sel of [...SPINNERS, ".gl *", ".ui-dot.pulse"]) assert.ok(paused.includes(sel), `${sel} pauses while away`);
});

test("the away mark follows the focus and the page's visibility", async () => {
  const { installAway, isAway } = await import("../src/app/away.ts");
  const on: Record<string, () => void> = {};
  const doc = {
    hidden: false,
    focus: true,
    hasFocus() {
      return this.focus;
    },
    documentElement: { dataset: {} as Record<string, string> },
    addEventListener: (k: string, f: () => void) => (on[k] = f),
    removeEventListener: (k: string) => delete on[k],
  };
  const win = { addEventListener: (k: string, f: () => void) => (on[k] = f), removeEventListener: (k: string) => delete on[k] };
  const stop = installAway(doc as never, win as never);
  assert.equal("away" in doc.documentElement.dataset, false);
  doc.focus = false;
  on.blur();
  await new Promise((r) => setTimeout(r, 1));
  assert.equal("away" in doc.documentElement.dataset, true);
  doc.focus = true;
  on.focus();
  assert.equal("away" in doc.documentElement.dataset, false);
  doc.hidden = true;
  on.visibilitychange();
  assert.equal("away" in doc.documentElement.dataset, true);
  assert.equal(isAway({ hidden: false, hasFocus: () => true }), false);
  stop();
  assert.deepEqual(Object.keys(on), []);
});

// V0.idle-cpu-away: a window the owner is not in rebuilds its lists at most every few seconds and reads the load rarely.
test("while away, updates wait a few seconds and the load is read rarely", async () => {
  const { AWAY_FLUSH_MS, AWAY_POLL_MS } = await import("../src/app/away.ts");
  assert.ok(AWAY_FLUSH_MS >= 5000);
  assert.ok(AWAY_POLL_MS >= 30_000);
});

test("the load is read every 5 s while the owner is here, every 30 s while away, and at once when the focus comes back", (t) => {
  t.mock.timers.enable({ apis: ["setInterval", "Date"], now: 1_000_000 });
  let reads = 0;
  const api = { load: () => (reads++, Promise.resolve([])) } as unknown as Api;
  function Probe() {
    useLoad();
    return null;
  }
  const m = mount(h(ApiContext.Provider, { value: api }, h(Probe, {})));
  try {
    assert.equal(reads, 1, "the first use reads the load");
    t.mock.timers.tick(5_000);
    assert.equal(reads, 2, "every 5 s while the owner is here");
    let focus = false;
    m.document.hasFocus = () => focus;
    t.mock.timers.tick(25_000);
    assert.equal(reads, 2, "away: the 5 s ticks read nothing");
    t.mock.timers.tick(5_000);
    assert.equal(reads, 3, "away: once the last read is 30 s old");
    t.mock.timers.tick(10_000);
    assert.equal(reads, 3);
    focus = true;
    (globalThis as unknown as { window: { dispatchEvent(e: FakeEvent): void } }).window.dispatchEvent(new FakeEvent("focus"));
    assert.equal(reads, 4, "the focus coming back reads the load at once");
  } finally {
    m.unmount();
  }
});

test("the list plays no motion while the owner is away; it lands in its new order at once", () => {
  const proto = FakeElement.prototype as unknown as { animate?: unknown };
  const g = globalThis as unknown as { CSS?: unknown };
  const hadCss = "CSS" in g;
  let played = 0;
  proto.animate = () => {
    played++;
    const finished = Promise.resolve();
    return { finished, cancel() {} };
  };
  if (!hadCss) g.CSS = { escape: (s: string) => s };
  function List({ ids }: { ids: string[] }) {
    useListAnchor(ids.join(","), null);
    return h(
      "div",
      { class: "list" },
      ids.map((id) => h("div", { key: id, "data-id": id, "data-mk": `row:${id}` }, id)),
    );
  }
  try {
    const m = mount(h(List, { ids: ["a", "b"] }));
    try {
      m.rerender(h(List, { ids: ["a", "b", "c"] }));
      assert.ok(played > 0, "here: a row that arrives plays its entrance");
      played = 0;
      m.document.hasFocus = () => false;
      m.rerender(h(List, { ids: ["a", "b", "c", "d"] }));
      assert.equal(played, 0, "away: nothing moves");
      assert.equal(m.all("[data-id]").length, 4, "the new row is in the list");
    } finally {
      m.unmount();
    }
  } finally {
    delete proto.animate;
    if (!hadCss) delete g.CSS;
  }
});
