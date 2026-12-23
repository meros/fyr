// V0.ux-action-card-and-merge: Decision 0049 Wave B, Pillar 4 — one ActionCard and ActionRow behind every owner
// action surface (decision cards, Run cards, the change card), one Merge confirmation flow (SensitiveCallout,
// MergeBrief, MergeMethodPicker), the phone's collapsible card dock with +N more, SPEC U26 guards, and the UI kit's
// OptionGrid and StageTrack. The surfaces render in test/dom.ts; a rule a render cannot show finds its code by symbol.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h, type ComponentChild } from "preact";
import { findMergeDecision, type MergeAsk } from "../src/features/changes/pr.ts";
import type { Change, Offer } from "../src/state/types/change.ts";
import type { Decision, ThreadDTO } from "../src/state/types/thread.ts";
import type { Api } from "../src/api/contract.ts";
import { ApiContext } from "../src/api/api-context.ts";
import * as ui from "../src/ui/index.ts";
import * as fyrCards from "../src/ui/FyrCards.tsx";
import { ActionCard, ActionRow, type ActionCardKind } from "../src/ui/ActionCard.tsx";
import { DecisionActions } from "../src/features/thread/decision-ui.tsx";
import { DecisionCard } from "../src/features/thread/decision-card.tsx";
import { MAllow, MAsk } from "../src/phone/phone-cards.tsx";
import { DockRun, NextSteps, ProseCommand, RunCardAt, RunCards } from "../src/features/thread/runcard-ui.tsx";
import { ChangeCard } from "../src/features/thread/offers-ui.tsx";
import { MergeDialog, MergeMethodPicker, MergeProvider, SensitiveCallout } from "../src/features/changes/merge-ui.tsx";
import { initCard, type CardState } from "../src/features/thread/question.ts";
import { mount, withMount, type Mounted } from "./dom.ts";
import { cssFor, declaration, filesMatching } from "./source.ts";
import { thread } from "./helpers.ts";

const prUrl = "https://github.com/acme/app/pull/42";
const fakeApi = {
  attachmentUrl: (_h: unknown, id: string) => `/att/${id}`,
  previewUrl: (_h: unknown, id: string) => `/preview/${id}`,
  command: async () => ({ ok: true }),
  quota: async () => [],
  load: async () => [],
} as unknown as Api;
const app = (v: ComponentChild, merge?: (a: MergeAsk) => Promise<boolean>) => h(ApiContext.Provider, { value: fakeApi }, merge ? h(MergeProvider, { value: merge }, v) : v);
const kindOf = (m: Mounted) => m.all("[data-action-kind]").map((e) => e.getAttribute("data-action-kind"));

const approval: Decision = { id: "d_ap", kind: "approval", tool: "Bash", input: { command: "rm -rf build" } };
const mergeDec: Decision = {
  id: "d_m",
  kind: "effect",
  effect: { action: "pr.merge", args: { change: "c_42", pr: prUrl, sensitive: "It changes the sign-in" }, brief: { what: "Adds a sign-in check", risk: "medium", riskWhy: "touches sign-in" } },
} as unknown as Decision;
const askDec: Decision = { id: "d_q", kind: "ask", questions: [{ question: "Which colour?", options: [{ label: "Red" }, { label: "Blue" }] }] };
const req = (id: string): Offer => ({ id, on: "thread", label: "Run", run: "script", request: true, command: `echo ${id}`, why: `Check ${id}`, by: "agent", digest: id });

test("the UI kit exports ActionCard, ActionRow, RuleOfferBox, OptionGrid and StageTrack", () => {
  for (const name of ["ActionCard", "ActionRow", "RuleOfferBox", "OptionGrid", "StageTrack"] as const) assert.equal(typeof ui[name], "function", `ui/index.ts exports ${name}`);
});

test("ActionCard has four kinds and marks its kind, its busy state and +N more on the card", () => {
  // Exactly these four kinds: a kind added or dropped fails the typecheck here.
  const kinds: Record<ActionCardKind, true> = { question: true, approval: true, merge: true, command: true };
  for (const kind of Object.keys(kinds) as ActionCardKind[]) {
    withMount(h(ActionCard, { kind, header: "Head", more: 2, "data-fyr-busy": "" }, "Body"), (m) => {
      const card = m.one(".ui-card");
      assert.equal(card.getAttribute("data-action-kind"), kind);
      assert.equal(card.getAttribute("data-fyr-busy"), "");
      assert.match(m.text(), /\+2 more/);
    });
  }
  withMount(h(ActionCard, { kind: "command", header: "Head" }), (m) => {
    assert.equal(m.one(".ui-card").hasAttribute("data-fyr-busy"), false);
    assert.doesNotMatch(m.text(), /more/);
  });
});

test("ActionRow carries GitHub merge with Check now, a copy button, the Change line and the rule offer", () => {
  const refreshed: string[] = [];
  const ruled: [string, boolean][] = [];
  withMount(
    h(ActionRow, {
      actions: [{ id: "yes", kind: "primary", label: "Allow", onClick() {} }],
      copy: "echo hi",
      githubMerge: { url: prUrl, why: "Only GitHub can merge this one", change: "c_42" },
      onRefresh: (c: string) => void refreshed.push(c),
      changeLine: { value: "", onInput() {}, onSend() {}, onCancel() {} },
      ruleOffer: { offer: { key: "k", words: "rm", allows: 3, rule: "allow rm", outside: false }, onRule: (k: string, a: boolean) => void ruled.push([k, a]) },
    } as Parameters<typeof ActionRow>[0]),
    (m) => {
      assert.equal(m.one("a.ghm").getAttribute("href"), prUrl);
      m.fire('button[data-action="check-github"]', "click");
      assert.deepEqual(refreshed, ["c_42"], "Check now asks the host to re-read the change");
      assert.equal(m.all(".ui-copy").length, 1, "the copy button");
      assert.ok(m.find(".rule-offer"), "the rule offer box");
      assert.ok(m.find(".decl-chg input"), "the Change line");
    },
  );
});

test("decision cards on both fronts are ActionCards: approval, merge and question, with their choices in an ActionRow", () => {
  const base = { more: 0, card: null, onCard() {}, onAllow() {} };
  // desktop
  withMount(app(h(DecisionCard, { ...base, d: approval })), (m) => {
    assert.deepEqual(kindOf(m), ["approval"]);
    assert.ok(m.find(".ui-card .ui-ar.dec"), "DecisionActions is an ActionRow");
  });
  withMount(app(h(DecisionCard, { ...base, d: mergeDec })), (m) => assert.deepEqual(kindOf(m), ["merge"]));
  withMount(app(h(DecisionCard, { ...base, d: askDec, card: initCard(askDec) })), (m) => {
    assert.deepEqual(kindOf(m), ["question"]);
    assert.ok(m.find(".ui-card .ui-opt-grid"), "the options are an OptionGrid");
  });
  // phone
  const t = thread("t_1", "asking", "needs", { decisions: [approval] } as Partial<ThreadDTO>);
  withMount(app(h(MAllow, { d: approval, t, host: "host-a", commit() {} })), (m) => {
    assert.deepEqual(kindOf(m), ["approval"]);
    assert.ok(m.find(".ui-card .ui-ar"));
  }, { touch: true, width: 390 });
  withMount(app(h(MAllow, { d: mergeDec, t, host: "host-a", commit() {} })), (m) => assert.deepEqual(kindOf(m), ["merge"]), { touch: true, width: 390 });
  withMount(app(h(MAsk, { d: askDec, card: initCard(askDec), onCard() {}, submit() {}, cancel() {} })), (m) => {
    assert.deepEqual(kindOf(m), ["question"]);
    assert.ok(m.find(".ui-card .ui-opt-grid"));
  }, { touch: true, width: 390 });
  // DecisionActions is the ActionRow itself.
  withMount(app(h(DecisionActions, { choices: [{ id: "yes", label: "Allow", primary: true }, { id: "no", label: "Not now" }], onChoose() {} } as unknown as Parameters<typeof DecisionActions>[0])), (m) => {
    assert.ok(m.find(".ui-ar.dec > .ui-ar-row"));
  });
});

test("every Run card is an ActionCard of kind command with an ActionRow: inline, docked, from a next-step chip, and a command in prose", () => {
  const t = thread("t_r", "waiting", "needs", { offers: [req("a")], runs: [] } as Partial<ThreadDTO>);
  const ctx = (v: ComponentChild) => app(h(RunCards.Provider, { value: { t, onRun() {} } }, v));
  // docked (desktop and phone): the full card, not a chip
  for (const phone of [false, true]) {
    withMount(
      app(h(DockRun, { o: req("a"), t, more: 1, onRun() {}, onShow() {} })),
      (m) => {
        assert.deepEqual(kindOf(m), ["command"]);
        assert.ok(m.find(".ui-card.dockrun .ui-ar"));
        assert.match(m.text(), /\+1 more/);
      },
      { front: phone ? "phone" : "desktop" },
    );
  }
  // inline in the conversation, once the card is not the docked one
  const t2 = thread("t_r2", "waiting", "needs", { offers: [req("a"), req("b")], runs: [] } as Partial<ThreadDTO>);
  withMount(app(h(RunCards.Provider, { value: { t: t2, onRun() {} } }, h(RunCardAt, { id: "a" }))), (m) => {
    assert.deepEqual(kindOf(m), ["command"]);
    // its ActionRow is inline in the card's footer: Run and Copy
    assert.ok(m.all(".ui-card .ui-ac-f.runc-b button").length >= 2);
    assert.equal(m.all(".ui-card .ui-ac-f .ui-copy").length, 1);
  });
  // a next-step chip opens a compact card of its own
  const tc = thread("t_c", "seen", "seen", { offers: [{ ...req("n"), optional: true }], runs: [] } as Partial<ThreadDTO>);
  withMount(app(h(RunCards.Provider, { value: { t: tc, onRun() {} } }, h(NextSteps, {}))), (m) => {
    assert.deepEqual(kindOf(m), [], "a chip, no card yet");
    m.fire("button.nstep.run", "click");
    assert.deepEqual(kindOf(m), ["command"]);
    assert.ok(m.find(".ui-card.chiprun .ui-ar"));
  });
  // a command in the agent's prose: copy only
  withMount(ctx(h(ProseCommand, { text: "make deploy" })), (m) => {
    assert.deepEqual(kindOf(m), ["command"]);
    assert.equal(m.all(".ui-card .ui-copy").length, 1);
  });
});

test("the change card's need line and offer bar are ActionRows, and its stages a StageTrack", () => {
  const c = {
    id: "c_42",
    key: "k",
    kind: "code",
    title: "Sign-in check",
    phase: "review",
    phaseBy: "agent",
    need: { cause: "ask", ask: "d_m", text: "Merge?" },
    sensitive: "It changes the sign-in",
    offers: [{ id: "o1", on: "change", label: "Deploy preview", run: "script", command: "make preview", by: "agent", digest: "o1" }],
    runs: [],
  } as unknown as Change;
  withMount(
    app(h(ChangeCard, { c, onRun() {}, thread: { id: "t_1", hostId: thread("t_1", "seen", "seen").hostId, decisions: [mergeDec] }, stages: [] })),
    (m) => {
      assert.ok(m.find(".chneed"), "the need line");
      assert.ok(m.find(".chneed .chdecl"), "its buttons come from ActionRow (inline)");
      assert.ok(m.find(".offers .ui-ar-row.offb"), "the offer bar is an ActionRow");
      assert.ok(m.find(".chsens"), "a sensitive merge says so");
      assert.ok(m.find(".mb"), "and shows its merge brief");
    },
  );
  assert.match(declaration("StageTrail").code, /<StageTrack\b/, "the playbook's stage trail is the UI kit's StageTrack");
});

test("one GitHub merge refresh and one Change line: both live in ActionRow only", () => {
  // Source rules: a second copy would show the same, so the render cannot tell.
  const row = declaration("ActionRow").path;
  const hook = declaration("useGitHubMergeRefresh").path;
  assert.deepEqual(filesMatching(/\buseGitHubMergeRefresh\(/).filter((p) => p !== hook), [row]);
  assert.deepEqual(filesMatching(/<ChangeLine\b/), [row]);
});

test("one Merge confirmation: the dialog has the sensitive callout, the brief and the method picker", () => {
  withMount(h(SensitiveCallout, { sensitive: "It changes the sign-in", class: "x" }), (m) => {
    const c = m.one(".chsens");
    assert.equal(c.getAttribute("role"), "note");
    assert.ok(c.classList.contains("x"));
    assert.match(c.className, /err/);
  });
  withMount(h(SensitiveCallout, null), (m) => assert.equal(m.all(".chsens").length, 0));
  const picked: string[] = [];
  withMount(h(MergeMethodPicker, { value: "squash", onChange: (x: string) => void picked.push(x) }), (m) => {
    const radios = m.all('input[type="radio"]');
    assert.ok(radios.length >= 2);
    m.fire(radios.find((r) => r.getAttribute("value") !== "squash")!, "change");
    assert.equal(picked.length, 1);
  });
  const a: MergeAsk = { number: 42, title: "Sign-in check", repo: "acme/app", sensitive: "It changes the sign-in", decision: mergeDec, choose: true, run: async () => null };
  // The dialog's body (callout, brief, picker) is the same on both fronts; only its frame differs (a dialog on the
  // desktop, a sheet with a Back layer on the phone, which test/dom.ts has no history for).
  withMount(app(h(MergeDialog, { a, onDone() {} })), (m) => {
    const body = m.one(".prv-dlg");
    assert.ok(body.querySelector(".chsens"));
    assert.ok(body.querySelector(".mb"));
    assert.ok(body.querySelector('[role="radiogroup"][aria-label="Merge method"]'));
    assert.match(m.document.activeElement.text, /^Cancel/, "a sensitive merge starts on Cancel");
  });
  // The decision card's merge shows the same callout and brief.
  withMount(app(h(DecisionCard, { more: 0, card: null, onCard() {}, onAllow() {}, d: mergeDec })), (m) => {
    assert.ok(m.find(".chsens"));
    assert.ok(m.find(".mb"));
  });
  // The PR tab and the agent's merge ask hand their merge decision to the dialog, so it shows the brief too.
  assert.match(declaration("PrView").code, /<SensitiveCallout\b/);
  assert.match(declaration("PrView").code, /<MergeBrief\b/);
  assert.match(declaration("PrView").code, /decision:\s*mergeDec\b/);
  assert.match(declaration("useAnswers").code, /decision:\s*d\b/);
});

test("findMergeDecision matches open pr.merge decisions by change id or PR URL", () => {
  const d1 = { id: "d1", kind: "approval", tool: "Bash", input: {} } as unknown as Decision;
  const d2 = { id: "d2", kind: "effect", effect: { action: "fyr.deploy", args: {} } } as unknown as Decision;
  const d3 = { id: "d3", kind: "effect", effect: { action: "pr.merge", args: { change: "c_42", pr: prUrl } } } as unknown as Decision;

  assert.equal(findMergeDecision([d1, d2, d3], { changeId: "c_42" })?.id, "d3");
  assert.equal(findMergeDecision([d1, d2, d3], { prUrl })?.id, "d3");
  assert.equal(findMergeDecision([d1, d2, d3], { changeId: "c_other", prUrl: "https://github.com/acme/app/pull/99" }), undefined);
  assert.equal(findMergeDecision(undefined, { changeId: "c_42" }), undefined);
});

test("the phone's docked card folds to its head and keeps the conversation and tabs in view", () => {
  // The phone's dock passes its fold to the Run card, and the tabs stand whether the card is open or not.
  const mthread = declaration("MThread").code;
  assert.match(mthread, /<DockRun\b[\s\S]*?collapsed=\{collapsed\}/);
  assert.doesNotMatch(mthread, /\{!cardOpen && \(\s*<div class="m-tabs"/);
  assert.deepEqual(filesMatching(/m-peekc/), [], "no peek strip");
  // A folded card shows its head only; its toggle is a 44 px button on the phone.
  let collapsed = false;
  const t = thread("t_r", "waiting", "needs", { offers: [req("a")], runs: [] } as Partial<ThreadDTO>);
  const m = mount(app(h(DockRun, { o: req("a"), t, more: 0, collapsed, onCollapse: () => (collapsed = !collapsed), onRun() {}, onShow() {} })), { touch: true, width: 390, front: "phone" });
  try {
    assert.ok(m.find(".ui-ac-b"), "open: the body shows");
    m.fire(".ui-ac-h button.b44", "click");
    assert.equal(collapsed, true);
    m.rerender(app(h(DockRun, { o: req("a"), t, more: 0, collapsed, onCollapse() {}, onRun() {}, onShow() {} })));
    assert.equal(m.all(".ui-ac-b").length, 0, "folded: the head only");
  } finally {
    m.unmount();
  }
  // The conversation keeps a floor of height above the card, and the card shrinks before it does.
  assert.ok(
    cssFor(".m-thread>:is(.convo,.prv,.chtab)").some((r) => /min-height:\s*clamp\(84px,\s*20%,\s*140px\)/.test(r.body)),
    "the thread's body keeps 84 to 140 px",
  );
  assert.ok(
    cssFor(".ui-card.m-ask").some((r) => /flex:\s*0 1 auto/.test(r.body) && /max-height:/.test(r.body)),
    "the phone's card shrinks and has a cap",
  );
});

test("SPEC U26 on the phone's question card: busy while open or answered in part, and Other takes the focus only on the owner's press", () => {
  const props = (card: CardState, collapsed: boolean) => ({ d: askDec, card, collapsed, onCollapse() {}, onCard() {}, submit() {}, cancel() {} });
  const fresh = initCard(askDec);
  withMount(app(h(MAsk, props(fresh, false))), (m) => assert.equal(m.one(".ui-card").getAttribute("data-fyr-busy"), ""), { touch: true });
  withMount(app(h(MAsk, props(fresh, true))), (m) => assert.equal(m.one(".ui-card").hasAttribute("data-fyr-busy"), false), { touch: true });
  const picked: CardState = { ...fresh, picks: [["Red"]] };
  withMount(app(h(MAsk, props(picked, true))), (m) => assert.equal(m.one(".ui-card").getAttribute("data-fyr-busy"), ""), { touch: true });
  // A card that comes back with Other open does not take the focus (no keyboard pops up unasked).
  const other: CardState = { ...fresh, otherOpen: true };
  withMount(app(h(MAsk, props(other, false))), (m) => {
    assert.ok(m.find(".m-otherf"), "the Other field shows");
    assert.equal(m.document.activeElement, m.document.body);
  }, { touch: true });
  // The owner's tap on Other… opens the field and puts the focus in it.
  let card = fresh;
  const m = mount(app(h(MAsk, { ...props(card, false), onCard: (f: (c: CardState) => CardState) => void (card = f(card)) })), { touch: true });
  try {
    m.fire(m.all("button.m-op").find((b) => /Other/.test(b.text))!, "click");
    m.rerender(app(h(MAsk, { ...props(card, false), onCard: (f: (c: CardState) => CardState) => void (card = f(card)) })));
    assert.equal(m.document.activeElement, m.one(".m-otherf"));
  } finally {
    m.unmount();
  }
});

test("the UI kit keeps OptionGrid and StageTrack, and the workbench shows the action surfaces as ActionCard and ActionRow", () => {
  withMount(h(ui.OptionGrid, { options: [{ id: "a", label: "Red" }, { id: "b", label: "Blue" }], selected: ["a"], onSelect() {} } as Parameters<typeof ui.OptionGrid>[0]), (m) => {
    assert.equal(m.all(".ui-opt-grid .ui-opt").length, 2);
  });
  withMount(h(ui.StageTrack, { steps: [{ id: "s", label: "on staging", state: "done" }, { id: "p", label: "prod next", state: "pending" }], ariaLabel: "Stages" } as Parameters<typeof ui.StageTrack>[0]), (m) => {
    assert.equal(m.all(".ui-stages .ui-stage").length, 2);
  });
  // The showcase-only components are gone from the kit; the workbench shows the production ones.
  for (const removed of ["CommandBlock", "OfferBar", "MessageBubble"]) {
    assert.equal(removed in ui, false, `the UI kit does not export ${removed}`);
    assert.equal(removed in fyrCards, false, `FyrCards does not export ${removed}`);
  }
  const wb = declaration("Workbench").code;
  assert.match(wb, /<ActionCard\b/);
  assert.match(wb, /<ActionRow\b/);
});
