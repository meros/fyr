// V0.phone-ergonomics: on the phone a docked decision card leaves the thread's tabs and conversation in view and folds
// with its answer bar; its buttons hold still while an answer is on its way; a toast plays again for a new message;
// scrolls follow reduced motion; a row's long press and swipe ignore its own buttons and its hint stays its full time;
// the section lens, the merge dialog and a change's ⋯ menu are bottom sheets that Back closes; touch targets are 44 px
// and a phone text field 16 px (CSS rules, found by selector); the theme picker and tabs move by arrow keys with one
// tab stop.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h, type ComponentChild, type VNode } from "preact";
import { act } from "preact/test-utils";
import { mount, withMount, type Mounted } from "./dom.ts";
import { fakeApi, phoneApp, phoneProps, PHONE, threadDTO, type Calls } from "./phone-props.ts";
import { cssFor, declaration, sourceFiles } from "./source.ts";
import { initCard, type CardState } from "../src/features/thread/question.ts";
import { MAllow, MAsk } from "../src/phone/phone-cards.tsx";
import { DecisionPendingContext } from "../src/features/thread/decision-ui.tsx";
import { MRow } from "../src/phone/phone-row.tsx";
import { LONG_PRESS_MS } from "../src/ui/gesture.ts";
import { SectionLens } from "../src/features/inbox/lens-ui.tsx";
import { MergeDialog } from "../src/features/changes/merge-ui.tsx";
import { ChangeMoreSheet } from "../src/features/thread/offers-ui.tsx";
import { AnchoredOverlay } from "../src/ui/AnchoredOverlay.tsx";
import { layers } from "../src/app/back-layer.ts";
import { ApiContext } from "../src/api/api-context.ts";
import { ThemePicker } from "../src/ui/ThemePicker.tsx";
import { SKINS } from "../src/ui/theme.ts";
import { Tabs } from "../src/ui/Navigation.tsx";
import { sections } from "../src/features/inbox/inbox-order.ts";
import type { Decision } from "../src/state/types/thread.ts";
import { needsThread, thread } from "./helpers.ts";

const ask = (n = 1, id = "d1"): Decision => ({
  id,
  kind: "ask",
  questions: Array.from({ length: n }, (_, i) => ({ question: `Question ${i + 1}?`, multiSelect: i === 0 && n > 1, options: [{ label: `A${i}` }, { label: `B${i}` }] })),
});
const URL = "https://example.com/acme/x/pull/7";
const merge: Decision = { id: "m1", kind: "effect", effect: { action: "pr.merge", args: { pr: URL } } };

/** A promise the test resolves. */
function later() {
  let resolve!: () => void;
  const p = new Promise<void>((r) => (resolve = r));
  return { p, resolve };
}
const tick = () => new Promise((r) => setTimeout(r, 0));

// ---- the thread screen ----

test("a docked question leaves the thread's tabs and conversation on screen, with no one-line peek stub in their place", () => {
  const d = ask();
  const { p, calls } = phoneProps({
    threads: [threadDTO("t1", "asking", "needs", { summary: "Wrote the parser", decisions: [d] })],
    at: { screen: { name: "thread", id: "t1" }, sheet: null },
    over: { open: { card: initCard(d) } },
  });
  withMount(
    phoneApp(p, fakeApi(calls)),
    (m) => {
      assert.ok(m.find(".m-ask"), "the question card is docked");
      const tabs = m.one(".m-tabs");
      assert.equal(tabs.getAttribute("role"), "tablist");
      assert.ok(tabs.querySelectorAll('[role="tab"]').length >= 1);
      assert.ok(m.find(".convo"), "the conversation is drawn under the card");
      assert.equal(m.find(".m-peekc"), null);
      assert.doesNotMatch(m.text(), /Claude: Wrote the parser/);
    },
    PHONE,
  );
});

test("a docked question card folds with its answer bar; the bar's button is off while nothing is picked or an answer is on its way", async () => {
  const d = ask();
  let card: CardState = initCard(d);
  const sent = later();
  let submits = 0;
  const draw = (collapsed: boolean, pending = false) =>
    h(DecisionPendingContext.Provider, { value: pending }, h(MAsk, { d, card, onCard: (fn) => (card = fn(card)), collapsed, submit: () => (submits++, sent.p), cancel: () => undefined }));
  const m = mount(draw(true), PHONE);
  try {
    assert.equal(m.find(".m-abar"), null, "a folded card has no answer bar");
    m.rerender(draw(false));
    const bar = () => m.one(".m-abar button");
    assert.equal(bar().disabled, true, "nothing picked yet");
    m.fire(m.all(".m-op")[0], "click");
    m.rerender(draw(false));
    assert.equal(bar().disabled, false);
    m.rerender(draw(false, true));
    assert.equal(bar().disabled, true, "an answer of this thread is on its way (DecisionPendingContext)");
    assert.equal(bar().getAttribute("aria-busy"), "true");
    m.rerender(draw(false));
    m.fire(bar(), "click");
    assert.equal(submits, 1);
    assert.equal(bar().disabled, true, "its own answer is on its way");
    m.fire(bar(), "click");
    assert.equal(submits, 1, "a second press sends nothing");
    sent.resolve();
    await sent.p;
    await tick();
    m.rerender(draw(false));
    assert.equal(bar().disabled, false);
  } finally {
    m.unmount();
  }
});

test("an approval card's choices hold still while its answer is on its way", async () => {
  const sent = later();
  const answers: unknown[] = [];
  const t = thread("t1", "asking", "needs", { decisions: [merge] });
  const draw = (pending = false) => h(DecisionPendingContext.Provider, { value: pending }, h(MAllow, { d: merge, t, host: "", commit: (ok, change) => (answers.push([ok, change]), sent.p) }));
  const m = mount(draw(), PHONE);
  try {
    const choices = () => m.all(".dec-op");
    assert.ok(choices().length >= 2);
    assert.ok(choices().every((b) => !b.disabled));
    m.fire(m.one('.dec-op[data-choice="yes"]'), "click");
    assert.deepEqual(answers, [[true, undefined]]);
    assert.ok(choices().every((b) => b.disabled), "every choice is off while the answer is on its way");
    m.fire(m.one('.dec-op[data-choice="no"]'), "click");
    assert.equal(answers.length, 1);
    sent.resolve();
    await sent.p;
    await tick();
    m.rerender(draw());
    assert.ok(choices().every((b) => !b.disabled));
    m.rerender(draw(true));
    assert.ok(choices().every((b) => b.disabled), "an answer of this thread from elsewhere (DecisionPendingContext)");
  } finally {
    m.unmount();
  }
});

test("a new toast with the same words plays again: the phone keys its toast by when it came", () => {
  const calls: Calls = [];
  const api = fakeApi(calls);
  const withToast = (at: number) => phoneApp(phoneProps({ threads: [threadDTO("t1", "done", "seen")], over: { commands: { toast: { text: "Settled", undo: false, at } } } }, calls).p, api);
  const m = mount(withToast(1), PHONE);
  try {
    const first = m.one(".m-toast");
    m.rerender(withToast(1));
    assert.equal(m.one(".m-toast"), first, "the same toast stays the same element");
    m.rerender(withToast(2));
    assert.notEqual(m.one(".m-toast"), first, "the same words at a new time are a new toast");
  } finally {
    m.unmount();
  }
});

// ---- motion ----

test("the phone's tap on Inbox scrolls the list to the top, smoothly only when the owner allows motion", () => {
  for (const reduce of [true, false]) {
    const { p, calls } = phoneProps({ threads: [threadDTO("t1", "done", "seen")] });
    withMount(
      phoneApp(p, fakeApi(calls)),
      (m) => {
        const real = globalThis.matchMedia;
        globalThis.matchMedia = ((q: string) => (/prefers-reduced-motion/.test(q) ? { ...real(q), matches: reduce } : real(q))) as typeof matchMedia;
        const scrolls: unknown[] = [];
        (m.one(".m-list") as unknown as { scrollTo(o: unknown): void }).scrollTo = (o) => scrolls.push(o);
        m.fire(m.one(".m-bi.on"), "click");
        assert.deepEqual(scrolls, [{ top: 0, behavior: reduce ? "auto" : "smooth" }]);
      },
      PHONE,
    );
  }
});

test("no scroll in the client is smooth by itself: every smooth scroll asks reducedMotion first", () => {
  const asked = /reducedMotion\(\)\s*\?\s*"auto"\s*:\s*"smooth"/g;
  assert.deepEqual(
    sourceFiles(/\.tsx?$/)
      .filter((f) => /[bB]ehavior:[^,}\n]*"smooth"/.test(f.code.replace(asked, "")))
      .map((f) => f.path),
    [],
  );
});

// ---- the inbox row ----

/** The phone's row of a Your move thread; `lead` is drawn before its title (the queue's "#2" is one). */
function rowHarness(extra: Parameters<typeof thread>[3] = {}, lead?: VNode) {
  const calls: Calls = [];
  const t = needsThread("t1", "done", "settle", extra);
  const live = { current: { list: { selecting: false, picked: new Set() }, nav: { at: { screen: { name: "inbox" }, sheet: null }, go: (n: unknown) => calls.push({ path: "nav.go", args: [n] }) }, actions: { settle: (ids: string[]) => calls.push({ path: "actions.settle", args: [ids] }) } } };
  const vnode = h(ApiContext.Provider, { value: fakeApi([]) }, h(MRow, { t, density: "needs", lead, now: Date.parse("2026-11-14T09:00:00Z"), selecting: false, picked: false, live: live as never }));
  return { vnode, calls };
}
const pointer = (x: number, extra: Record<string, unknown> = {}) => ({ clientX: x, clientY: 100, pointerType: "touch", button: 0, pointerId: 1, timeStamp: 0, ...extra });

test("a long press on a row opens its actions, but not when it starts on a button or the need's slot inside the row", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const wait = (ms: number) => act(() => t.mock.timers.tick(ms));
  const owns = [h("button", { class: "own" }, "Answer"), h("span", { class: "rneed" }, h("i", { class: "own" }))] as VNode[];
  for (const own of owns) {
    const { vnode, calls } = rowHarness({}, own);
    withMount(
      vnode,
      (m) => {
        m.fire(".own", "pointerdown", pointer(50));
        wait(LONG_PRESS_MS + 50);
        assert.equal(calls.length, 0, "a press on the row's own control is the control's");
        m.fire(".m-mv", "pointerdown", pointer(50));
        wait(LONG_PRESS_MS + 50);
        assert.deepEqual(calls.map((c) => (c.args[0] as { sheet: unknown }).sheet), [{ kind: "actions", ids: ["t1"] }]);
      },
      PHONE,
    );
  }
});

test("a swipe the row cannot take says why for its full time, also when a second swipe comes before the first hint is gone", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const wait = (ms: number) => act(() => t.mock.timers.tick(ms));
  const { vnode } = rowHarness({ unavailable: { "thread.snooze": "Busy now" } });
  withMount(
    vnode,
    (m) => {
      m.one(".m-mv").offsetWidth = 390;
      const swipeLeft = () => {
        m.fire(".m-mv", "pointerdown", pointer(300));
        m.fire(".m-mv", "pointermove", pointer(260));
        m.fire(".m-mv", "pointermove", pointer(150));
        m.fire(".m-mv", "pointerup", pointer(150));
      };
      const hint = () => m.find(".m-under.show")?.text ?? null;
      swipeLeft();
      assert.equal(hint(), "Busy now");
      wait(1000);
      swipeLeft();
      wait(600);
      assert.equal(hint(), "Busy now", "the first hint's timer does not cut the second short");
      wait(900);
      assert.equal(hint(), null);
    },
    PHONE,
  );
});

// ---- sheets that Back closes ----

/** Runs `f` and returns how many Back layers (history entries) it left open. */
function layersOpened(f: () => void): number {
  const ls = layers()!;
  const before = ls.depth();
  f();
  return ls.depth() - before;
}

/** Mounts `v` on the phone, runs `f`, then takes the tree down and lets the Back layers' history settle (a closed
 *  layer steps the history back after a microtask; the step lands here) before the fake document goes. */
async function withSheet(v: ComponentChild, f: (m: Mounted) => void): Promise<void> {
  const m = mount(v, PHONE);
  try {
    f(m);
  } finally {
    m.rerender(h("div", null));
    await Promise.resolve();
    layers()!.popped(null);
    await tick();
    m.unmount();
  }
}

test("the phone's section lens opens its menu as a bottom sheet that is a Back layer", async () => {
  await withSheet(h("div", { class: "m-app" }, h(SectionLens, { sec: sections({}), yours: 0, active: null, fmt: String, onJump: () => undefined })), (m) => {
    assert.equal(m.find(".m-sheet"), null, "nothing opens by itself");
    assert.equal(
      layersOpened(() => m.fire(".m-lensb", "click")),
      1,
    );
    const sheet = m.one(".m-sheet");
    assert.ok(sheet.classList.contains("lensm") && sheet.classList.contains("phone"));
    assert.equal(sheet.getAttribute("role"), "dialog");
  });
});

test("the merge dialog on the phone is a bottom sheet that is a Back layer", async () => {
  await withSheet(h("div", { class: "m-app" }), (m) => {
    assert.equal(
      layersOpened(() => m.rerender(h("div", { class: "m-app" }, h(MergeDialog, { a: { number: 7, title: "Fix", repo: "acme/x", run: async () => null }, onDone: () => undefined })))),
      1,
    );
    assert.ok(m.one(".m-sheet").classList.contains("m-merge"));
    assert.equal(m.find(".dlg"), null, "no desktop dialog on the phone");
  });
});

test("a change's ⋯ menu on the phone opens as a bottom sheet that is a Back layer, on the owner's press only", async () => {
  await withSheet(h("div", { class: "m-app" }, h(ChangeMoreSheet, { items: [{ id: "park", label: "Park" }], label: "More", title: "Fix the parser", onPick: () => undefined })), (m) => {
    assert.equal(m.find(".m-sheet"), null);
    assert.equal(
      layersOpened(() => m.fire(".mmenu-b", "click")),
      1,
    );
    const sheet = m.one(".m-sheet");
    assert.ok(sheet.classList.contains("lensm") && sheet.classList.contains("phone"));
    assert.match(sheet.text, /Fix the parser/);
  });
});

test("AnchoredOverlay on the phone is a bottom sheet with a Back layer unless the caller says layer false", async () => {
  for (const layer of [undefined, false]) {
    await withSheet(h("div", { class: "m-app" }), (m) => {
      const props = { open: true, label: "Pick", onClose: () => undefined, children: h("p", null, "body"), ...(layer === undefined ? {} : { layer }) };
      const opened = layersOpened(() => m.rerender(h("div", { class: "m-app" }, h(AnchoredOverlay, props))));
      assert.equal(opened, layer === false ? 0 : 1);
      assert.ok(m.find(".m-sheet"));
    });
  }
});

test("a sheet's choice runs after the sheet has left the history: at once with nothing over the screen, else when the Back step lands", async () => {
  for (const over of [false, true]) {
    const { p, calls } = phoneProps({ threads: [threadDTO("t1", "done", "seen")], at: { screen: { name: "inbox" }, sheet: { kind: "snooze", ids: ["t1"] } } });
    const m = mount(phoneApp(p, fakeApi([])), PHONE);
    try {
      const ls = layers()!;
      let closed = false;
      if (over) ls.open(() => (closed = true));
      const preset = m.all(".m-sheet .m-mi").find((b) => !b.disabled)!;
      m.fire(preset, "click");
      const paths = () => calls.map((c) => c.path).filter((x) => x === "nav.back" || x === "actions.snooze");
      if (!over) {
        assert.deepEqual(paths(), ["nav.back", "actions.snooze"], "no timer between the sheet's Back and the snooze");
        continue;
      }
      assert.equal(closed, true, "the layer over the screen closes first");
      assert.deepEqual(paths(), ["nav.back"], "the snooze waits for the history");
      await Promise.resolve();
      assert.deepEqual(paths(), ["nav.back"]);
      ls.popped(null);
      await tick();
      assert.deepEqual(paths(), ["nav.back", "actions.snooze"]);
    } finally {
      m.unmount();
    }
  }
});

test("the snooze sheet's choices are keyed by their label, so a choice keeps its row while the list changes around it", () => {
  assert.match(declaration("SnoozeOverlay").code, /<Item key=\{s\.label\}/);
});

// ---- touch sizes (CSS rules, by selector) ----

/** The declarations of the rules for `selector` (in `media` when given), as one string. */
function decls(selector: string, media?: RegExp): string {
  const rules = cssFor(selector).filter((r) => (media ? media.test(r.media ?? "") : true));
  assert.ok(rules.length, `a CSS rule for ${selector}${media ? ` in ${media}` : ""}`);
  return rules.map((r) => r.body.replace(/\s+/g, "")).join(";");
}

test("the phone's touch targets are at least 44 px and a phone text field is 16 px (no zoom on focus)", () => {
  const size44: [string, RegExp][] = [
    [".m-sclear", /width:44px;height:44px/],
    [".m-lensb", /(^|;)height:44px/],
    [".m-lens .pfb", /(^|;)height:44px/],
    [".m-screen .hft", /(^|;)height:44px/],
    [".m-app .m-screen .ui-badge.hft", /(^|;)height:44px/],
    [".m-app .dlb", /min-height:44px/],
    [".m-from .from.link", /min-height:44px/],
    [".m-app .fth", /min-height:44px/],
    [".m-app .chg-ref", /min-height:44px/],
    [".fsheet .fcrumb", /min-height:44px/],
    [".m-app .offb .btn", /min-height:44px/],
    [".m-app .rw .rneed .btn", /min-height:44px/],
    [".m-app .m-screen .lv .lv-h", /min-height:44px/],
    [".m-app .vw-zoom .fz-reset", /(^|;)height:44px;min-height:44px/],
  ];
  for (const [sel, want] of size44) assert.match(decls(sel), want, sel);
  assert.match(decls(".fv .fv-cp", /pointer:\s*coarse/), /min-height:44px/, "the file viewer's copy button on a touch screen");
  assert.match(decls(".set.phone .pbarea textarea.mono"), /font-family:var\(--mono\);font-size:var\(--fs-16\)/);
  assert.match(decls(".ui-touch .ui-btn.icon-only"), /width:44px;min-width:44px;.*padding:0/, "an icon-only button on a touch front");
});

test("installed as an app, the shell keeps clear of the notch (safe-area padding in standalone mode)", () => {
  assert.match(decls(".shell", /display-mode:\s*standalone/), /^padding:env\(safe-area-inset-top\)/);
});

// ---- keys ----

const tabStops = (m: Mounted, sel: string) => m.all(sel).map((b) => b.getAttribute("tabIndex") ?? b.getAttribute("tabindex"));

test("the theme picker is one tab stop that arrow keys move, and follows the system's dark mode as it changes", () => {
  let value = SKINS[0].id;
  const draw = (mode: "light" | "system") => h(ThemePicker, { value, mode, onChange: (v) => (value = v) });
  const m = mount(draw("light"));
  try {
    const radios = () => m.all('[role="radio"]');
    assert.equal(radios().length, SKINS.length);
    assert.deepEqual(tabStops(m, '[role="radio"]'), SKINS.map((_, i) => (i === 0 ? "0" : "-1")));
    if (SKINS.length > 1) {
      m.fire('[role="radiogroup"]', "keydown", { key: "ArrowRight" });
      assert.equal(value, SKINS[1].id);
      assert.equal(m.document.activeElement, radios()[1], "the focus follows the arrow");
      m.rerender(draw("light"));
      assert.deepEqual(tabStops(m, '[role="radio"]'), SKINS.map((_, i) => (i === 1 ? "0" : "-1")));
    }
    // the system's colour scheme, as a query whose answer changes
    let dark = false;
    const listeners = new Set<() => void>();
    globalThis.window.matchMedia = ((q: string) => ({ get matches() { return /prefers-color-scheme:\s*dark/.test(q) && dark; }, media: q, addEventListener: (_: string, f: () => void) => listeners.add(f), removeEventListener: (_: string, f: () => void) => listeners.delete(f) })) as unknown as typeof matchMedia;
    m.rerender(draw("system"));
    const swatch = () => (m.all(".ui-tswatch > span")[0] as unknown as { style: { background: string } }).style.background;
    assert.equal(swatch(), SKINS[0].swatches.light.rail);
    assert.equal(listeners.size, 1, "it listens for the system's change");
    dark = true;
    for (const f of listeners) f();
    m.rerender(draw("system"));
    assert.equal(swatch(), SKINS[0].swatches.dark.rail);
  } finally {
    m.unmount();
  }
});

test("tabs are one tab stop that arrow keys move", () => {
  let value = "a";
  const items = [{ id: "a", label: "A" }, { id: "b", label: "B" }, { id: "c", label: "C" }];
  const draw = () => h(Tabs, { items, value, label: "Views", onChange: (v: string) => (value = v) });
  withMount(draw(), (m) => {
    assert.deepEqual(tabStops(m, '[role="tab"]'), ["0", "-1", "-1"]);
    m.fire('[role="tablist"]', "keydown", { key: "ArrowRight" });
    assert.equal(value, "b");
    assert.equal(m.document.activeElement, m.all('[role="tab"]')[1]);
    m.rerender(draw());
    assert.deepEqual(tabStops(m, '[role="tab"]'), ["-1", "0", "-1"]);
    m.fire('[role="tablist"]', "keydown", { key: "ArrowLeft" });
    assert.equal(value, "a");
  });
});
