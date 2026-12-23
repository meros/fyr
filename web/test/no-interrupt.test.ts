// V0.no-interrupt: what the host or the clock does never takes over what the owner is doing.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { answerTakesComposer } from "../src/features/thread/compose.ts";
import { BUSY_SELECTOR, createActivity, type ActivityDoc } from "../src/features/thread/activity.ts";
import { ARRIVAL_GRACE_MS, TYPING_QUIET_MS, cardTakesKeys, framePage, moveOnAfterAnswer, ownerBusy, pushedValue, unpickedTab } from "../src/app/no-interrupt.ts";
import { cardHasProgress, chooseOther, initCard, openOther, pickStay, setOther, skip } from "../src/features/thread/question.ts";
import { DecisionCard } from "../src/features/thread/decision-card.tsx";
import { MAsk } from "../src/phone/phone-cards.tsx";
import type { Decision } from "../src/state/types/thread.ts";
import { defaultTab } from "../src/features/thread/view.ts";
import { withMount } from "./dom.ts";
import { declaration, sourceFiles } from "./source.ts";

test("V0.no-interrupt-rest (1): a view that appears while the thread is open does not take the owner off Conversation", () => {
  assert.equal(unpickedTab(true, true), "view", "there when opened: opens on View (V0.37)");
  assert.equal(unpickedTab(true, false), "conv");
  assert.equal(unpickedTab(false, false), "conv");
  const withView = { live: { pageId: "p1", state: {}, updatedAt: "", checkedAt: "", headline: "" }, liveView: true, pr: undefined } as unknown as Parameters<typeof defaultTab>[0];
  assert.equal(defaultTab(withView, undefined, false), "conv");
  assert.equal(defaultTab(withView, "view", false), "view", "a pick wins");
  assert.equal(defaultTab(withView, undefined), "view", "callers that do not say keep V0.37");
});

test("V0.no-interrupt-rest (2): a republished page waits while the owner is in the frame", () => {
  assert.equal(framePage("p1", "p2", true), "p1");
  assert.equal(framePage("p1", "p2", false), "p2");
  assert.equal(framePage("p2", "p2", true), "p2");
});

test("V0.no-interrupt-rest (3): a late yes to an answer moves on only if the owner stayed and pressed nothing", () => {
  assert.equal(moveOnAfterAnswer({ stillOpen: true, keyAfter: false }), true);
  assert.equal(moveOnAfterAnswer({ stillOpen: false, keyAfter: false }), false);
  assert.equal(moveOnAfterAnswer({ stillOpen: true, keyAfter: true }), false);
});

test("V0.no-interrupt (1): a question that arrives over a draft leaves the composer to the draft", () => {
  const asked = { text: "", chosen: false };
  assert.equal(answerTakesComposer("half a sentence", asked), false);
  assert.equal(answerTakesComposer("   ", asked), true, "an empty field is the answer field");
  assert.equal(answerTakesComposer("", asked), true);
  assert.equal(answerTakesComposer("draft", { text: "", chosen: true }), true, "Other… (0) takes the field on purpose");
  assert.equal(answerTakesComposer("draft", { text: "my answer", chosen: false }), true, "an answer begun stays the field's");
  assert.equal(answerTakesComposer("draft", null), false);
});

test("V0.no-interrupt (3): a card that just arrived takes no key; one shown since the thread opened does", () => {
  assert.equal(cardTakesKeys(0, 5), true, "there when the thread opened");
  assert.equal(cardTakesKeys(10_000, 10_000 + ARRIVAL_GRACE_MS - 1), false);
  assert.equal(cardTakesKeys(10_000, 10_000 + ARRIVAL_GRACE_MS), true);
  assert.equal(cardTakesKeys(null, 10_000), false);
});

test("V0.no-interrupt (4) & V0.no-interrupt-hardening: reload waits for forms, decision cards, field text and hidden tabs with unsaved work", () => {
  const idle = { hidden: false, dialogOpen: false, fieldText: null, lastKeyAt: 0, now: 100_000 };
  assert.equal(ownerBusy(idle), false);
  assert.equal(ownerBusy({ ...idle, fieldText: "" }), false, "an empty focused composer does not hold the update");
  assert.equal(ownerBusy({ ...idle, fieldText: "half" }), true);
  assert.equal(ownerBusy({ ...idle, dialogOpen: true }), true);
  assert.equal(ownerBusy({ ...idle, lastKeyAt: idle.now - TYPING_QUIET_MS + 1 }), true);
  assert.equal(ownerBusy({ ...idle, lastKeyAt: idle.now - TYPING_QUIET_MS }), false);
  // Switching tabs/apps while idle (only recent navigation/taps, no form or unsaved text) reloads at once.
  assert.equal(ownerBusy({ ...idle, hidden: true, lastKeyAt: idle.now }), false, "an idle hidden page reloads");
  // Switching tabs/apps while filling out a dialog/phone form/decision card or typing in a field defers reload.
  assert.equal(ownerBusy({ ...idle, hidden: true, dialogOpen: true }), true, "a hidden page with an open form/dialog/card defers");
  assert.equal(ownerBusy({ ...idle, hidden: true, fieldText: "unsaved" }), true, "a hidden page with unsaved field text defers");
  assert.equal(ownerBusy({ ...idle, hidden: true, dialogOpen: true, fieldText: "x", lastKeyAt: idle.now }), true);
});

test("V0.no-interrupt (5): a pushed value replaces a settings field only while the owner has not changed it", () => {
  assert.equal(pushedValue("old", "old", "new"), "new");
  assert.equal(pushedValue("mine", "old", "new"), "mine");
});

function fakeDoc() {
  const listeners = new Map<string, Set<() => void>>();
  let visibilityState = "visible";
  let activeElement: unknown = null;
  let busySurface = false;
  let lastSelector = "";
  const doc: ActivityDoc = {
    get activeElement() {
      return activeElement;
    },
    get visibilityState() {
      return visibilityState;
    },
    querySelector(sel: string) {
      lastSelector = sel;
      return busySurface ? {} : null;
    },
    addEventListener(type: string, fn: () => void) {
      if (!listeners.has(type)) listeners.set(type, new Set());
      listeners.get(type)!.add(fn);
    },
    removeEventListener(type: string, fn: () => void) {
      listeners.get(type)?.delete(fn);
    },
  };
  return {
    doc,
    emit(type: string) {
      for (const fn of [...(listeners.get(type) ?? [])]) fn();
    },
    listenerCount(type: string) {
      return listeners.get(type)?.size ?? 0;
    },
    setVisibility(v: string) {
      visibilityState = v;
      this.emit("visibilitychange");
    },
    setActive(el: unknown) {
      activeElement = el;
    },
    setBusySurface(b: boolean) {
      busySurface = b;
    },
    lastSelector: () => lastSelector,
  };
}

test("V0.no-interrupt-hardening: activity tracks keydown, pointerdown and input, checks data-fyr-busy, and defers hidden reload until clear", () => {
  const f = fakeDoc();
  let now = 50_000;
  const intervals = new Map<number, () => void>();
  let nextId = 1;
  const act = createActivity(f.doc, {
    now: () => now,
    setInterval: (fn) => {
      const id = nextId++;
      intervals.set(id, fn);
      return id as unknown as ReturnType<typeof setInterval>;
    },
    clearInterval: (id) => {
      intervals.delete(id as unknown as number);
    },
  });

  assert.equal(act.busyNow(), false);
  assert.equal(f.lastSelector(), BUSY_SELECTOR);
  assert.match(BUSY_SELECTOR, /\[data-fyr-busy\]/);

  // Pointer tap (touch/mouse) marks owner busy for TYPING_QUIET_MS
  f.emit("pointerdown");
  assert.equal(act.lastKeyAt(), 50_000);
  assert.equal(act.busyNow(), true);
  now += TYPING_QUIET_MS;
  assert.equal(act.busyNow(), false);

  // Mobile IME / voice input marks owner busy
  f.emit("input");
  assert.equal(act.lastKeyAt(), 50_000 + TYPING_QUIET_MS);
  assert.equal(act.busyNow(), true);
  now += TYPING_QUIET_MS;
  assert.equal(act.busyNow(), false);

  // Keydown still marks owner busy
  f.emit("keydown");
  assert.equal(act.busyNow(), true);

  // Phone form / Settings / decision card (data-fyr-busy) holds reload even when tab becomes hidden
  f.setBusySurface(true);
  let reloaded = 0;
  act.whenIdle(() => reloaded++);
  assert.equal(reloaded, 0);
  f.setVisibility("hidden");
  assert.equal(reloaded, 0, "hidden tab with data-fyr-busy surface must NOT reload");
  // Periodic poll while still busy also defers
  for (const fn of [...intervals.values()]) fn();
  assert.equal(reloaded, 0);

  // Once the form/card closes, reload fires on next check
  f.setBusySurface(false);
  for (const fn of [...intervals.values()]) fn();
  assert.equal(reloaded, 1);
  assert.equal(intervals.size, 0, "interval cleared after reload");
  assert.equal(f.listenerCount("visibilitychange"), 0, "visibilitychange listener removed after reload");

  // Cleanly idle hidden tab (only recent pointer tap, no busy surface, no field text) reloads immediately on hide
  f.setVisibility("visible");
  now += 1000;
  f.emit("pointerdown");
  assert.equal(act.busyNow(), true);
  act.whenIdle(() => reloaded++);
  assert.equal(reloaded, 1);
  f.setVisibility("hidden");
  assert.equal(reloaded, 2, "idle hidden tab reloads once switched away");

  act.dispose();
  assert.equal(f.listenerCount("keydown"), 0);
  assert.equal(f.listenerCount("pointerdown"), 0);
  assert.equal(f.listenerCount("input"), 0);
});

test("V0.no-interrupt-hardening: cardHasProgress detects in-memory multi-step card state", () => {
  const d: Decision = {
    id: "d1",
    kind: "ask",
    questions: [
      { question: "Q1?", options: [{ label: "A" }, { label: "B" }] },
      { question: "Q2?", options: [{ label: "C" }, { label: "D" }] },
    ],
  };
  const fresh = initCard(d);
  assert.equal(cardHasProgress(fresh), false);
  assert.equal(cardHasProgress(pickStay(fresh, d, 0)), true);
  assert.equal(cardHasProgress(chooseOther(fresh, d)), true);
  assert.equal(cardHasProgress(setOther(fresh, d, "custom")), true);
  assert.equal(cardHasProgress(skip(fresh, d)), true);
});

const ask2: Decision = {
  id: "d1",
  kind: "ask",
  questions: [
    { question: "Q1?", options: [{ label: "A" }, { label: "B" }] },
    { question: "Q2?", options: [{ label: "C" }, { label: "D" }] },
  ],
};
const noop = () => {};

test("V0.no-interrupt-hardening: a desktop question card holds a reload (data-fyr-busy) and takes no focus on mount, Other… open or not", () => {
  withMount(h(DecisionCard, { d: ask2, more: 0, card: openOther(initCard(ask2)), onCard: noop, onAllow: noop }), (m) => {
    const card = m.one(".ask");
    assert.equal(card.getAttribute("data-fyr-busy"), "", "the card holds the update while it is shown");
    assert.equal(m.document.activeElement, m.document.body, "the card took no focus");
  });
});

test("V0.no-interrupt-hardening: the phone's question card holds a reload while open or begun, and does not focus Other on mount", () => {
  const props = { d: ask2, onCard: noop, submit: noop, cancel: noop };
  // Back to a thread whose card already had Other… open: the field is there, the keyboard stays down.
  withMount(h(MAsk, { ...props, card: openOther(initCard(ask2)) }), (m) => {
    assert.equal(m.document.activeElement, m.document.body, "Other is not focused on mount");
    assert.equal(m.one(".m-ask").getAttribute("data-fyr-busy"), "", "an open card holds the update");
  });
  withMount(h(MAsk, { ...props, card: initCard(ask2), collapsed: true }), (m) => {
    assert.equal(m.one(".m-ask").getAttribute("data-fyr-busy"), null, "a folded card with nothing begun does not");
  });
  withMount(h(MAsk, { ...props, card: pickStay(initCard(ask2), ask2, 0), collapsed: true }), (m) => {
    assert.equal(m.one(".m-ask").getAttribute("data-fyr-busy"), "", "a folded card with an answer begun does");
  });
});

test("V0.no-interrupt-hardening: the phone's New thread and Settings screens hold a reload (data-fyr-busy)", () => {
  for (const screen of ["m-screen m-new", "m-screen m-settings"]) {
    const tags = sourceFiles(/\.tsx$/).flatMap((f) => [...f.code.matchAll(new RegExp(`<div class="${screen}"[^>]*>`, "g"))].map((x) => x[0]));
    assert.ok(tags.length > 0, `the ${screen} screen is drawn`);
    for (const tag of tags) assert.match(tag, /data-fyr-busy=""/, screen);
  }
});

test("V0.no-interrupt-hardening: what runs after an await reads the live state, not the render's", () => {
  // A new thread opens only if the owner stayed and pressed nothing since (moveOnAfterAnswer, above).
  assert.match(declaration("useProjectActions").code, /moveOnAfterAnswer\(\{ stillOpen, keyAfter: lastKeyAt\(\) > at \}\)/);
  // submitAsk goes to the next thread that needs the owner from the list as it is when the host's yes comes.
  assert.match(declaration("useAnswers").code, /secRef\.current\.needs/);
  // leaveGone picks where to go from the route, rows, selection and zone as they are when the command returns.
  const actions = declaration("useThreadActions").code;
  assert.match(actions, /afterSettle\(orderRef\.current, selRef\.current, ids, walkRowsRef\.current\)/);
  assert.match(actions, /const cur = routeRef\.current/);
  assert.match(actions, /const z = zoneRef\.current/);
});
