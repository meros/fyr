// V0.ux-action-card-and-merge: Decision 0049 Wave B, Pillar 4 — unified ActionCard & ActionRow,
// single Merge confirmation flow (SensitiveCallout, MergeBrief, MergeMethodPicker), scrollable
// phone card dock with +N more parity, SPEC U26 guards, and reconciled ui/FyrCards.tsx.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { findMergeDecision } from "../src/pr.ts";
import type { Decision } from "../src/types.ts";

const srcDir = new URL("../src/", import.meta.url).pathname;
const read = (f: string) => readFileSync(join(srcDir, f), "utf8");

test("ActionCard and ActionRow are exported from ui/index.ts with all four kinds and unified ActionRow features", () => {
  const idx = read("ui/index.ts");
  for (const name of ["ActionCard", "ActionRow", "RuleOfferBox", "OptionGrid", "StageTrack"]) {
    assert.ok(idx.includes(name), `ui/index.ts exports ${name}`);
  }
  const ac = read("ui/ActionCard.tsx");
  assert.match(ac, /export type ActionCardKind = "question" \| "approval" \| "merge" \| "command"/);
  assert.match(ac, /useGitHubMergeRefresh/);
  assert.match(ac, /<CopyButton\b/);
  assert.match(ac, /<ChangeLine\b/);
  assert.match(ac, /<RuleOfferBox\b/);
  assert.match(ac, /\+\{more\} more/);
  assert.match(ac, /data-action-kind=\{kind\}/);
  assert.match(ac, /data-fyr-busy=\{fyrBusy\}/);
});

test("all five action surfaces route through ActionCard and ActionRow without DockRun chip reuse", () => {
  const decUi = read("decision-ui.tsx");
  const decCard = read("decision-card.tsx");
  const phoneCards = read("phone-cards.tsx");
  const runCard = read("runcard-ui.tsx");
  const offers = read("offers-ui.tsx");

  // 1. DecisionActions delegates to ActionRow.
  assert.match(decUi, /<ActionRow\b/);
  assert.doesNotMatch(decUi, /useGitHubMergeRefresh/);

  // 2. Desktop DecisionCard / AskCard and Phone MAsk / MAllow share ActionCard + OptionGrid.
  assert.match(decCard, /<ActionCard[\s\S]*?kind=\{kind\}/);
  assert.match(decCard, /<ActionCard[\s\S]*?kind="question"/);
  assert.match(decCard, /<OptionGrid\b/);
  assert.match(phoneCards, /<ActionCard[\s\S]*?kind="question"/);
  assert.match(phoneCards, /<ActionCard[\s\S]*?kind=\{kind\}/);
  assert.match(phoneCards, /<OptionGrid\b/);

  // 3. Inline RunCard, docked DockRun, NextSteps CompactRunCard, and ProseCommand all use ActionCard kind="command" + ActionRow.
  assert.match(runCard, /<ActionCard[\s\S]*?kind="command"/);
  assert.match(runCard, /<ActionRow\b/);
  assert.match(runCard, /function CompactRunCard\b/);
  assert.match(runCard, /<CompactRunCard\b/);
  assert.doesNotMatch(runCard, /<DockRun\s+chip\b/);

  // 4. ChangeCard NeedLine & OfferBar embed ActionRow and StageTrail backs onto StageTrack.
  assert.match(offers, /<ActionRow[\s\S]*?inline/);
  assert.match(offers, /<ActionRow[\s\S]*?rowClass="offb"/);
  assert.doesNotMatch(offers, /useGitHubMergeRefresh/);
  assert.doesNotMatch(offers, /<ChangeLine\b/);
  assert.match(offers, /<StageTrack\b/);
});

test("single Merge confirmation flow unifies SensitiveCallout, MergeBrief, and MergeMethodPicker across all 4 surfaces", () => {
  const mergeUi = read("merge-ui.tsx");
  const decCard = read("decision-card.tsx");
  const offers = read("offers-ui.tsx");
  const prUi = read("pr-ui.tsx");
  const appCards = read("app-cards.tsx");

  assert.match(mergeUi, /export function SensitiveCallout\b/);
  assert.match(mergeUi, /<Callout tone="err" role="note" class=\{cx\("chsens", cls\)\}>/);
  assert.match(mergeUi, /export function MergeMethodPicker\b/);
  assert.match(mergeUi, /<SensitiveCallout\b/);
  assert.match(mergeUi, /<MergeBrief\b/);
  assert.match(mergeUi, /<MergeMethodPicker\b/);

  assert.match(decCard, /<SensitiveCallout\b/);
  assert.match(offers, /<SensitiveCallout\b/);
  assert.match(offers, /<MergeBrief\b/);
  assert.match(prUi, /<SensitiveCallout\b/);
  assert.match(prUi, /<MergeBrief\b/);
  assert.match(prUi, /decision:\s*mergeDec/);
  assert.match(appCards, /decision:\s*d/);
});

test("findMergeDecision matches open pr.merge decisions by change id or PR URL", () => {
  const prUrl = "https://github.com/acme/app/pull/42";
  const d1 = { id: "d1", kind: "approval", tool: "Bash", input: {} } as unknown as Decision;
  const d2 = { id: "d2", kind: "effect", effect: { action: "fyr.deploy", args: {} } } as unknown as Decision;
  const d3 = { id: "d3", kind: "effect", effect: { action: "pr.merge", args: { change: "c_42", pr: prUrl } } } as unknown as Decision;

  assert.equal(findMergeDecision([d1, d2, d3], { changeId: "c_42" })?.id, "d3");
  assert.equal(findMergeDecision([d1, d2, d3], { prUrl })?.id, "d3");
  assert.equal(findMergeDecision([d1, d2, d3], { changeId: "c_other", prUrl: "https://github.com/acme/app/pull/99" }), undefined);
  assert.equal(findMergeDecision(undefined, { changeId: "c_42" }), undefined);
});

test("phone card dock keeps thread tabs and ThreadTabBody scrollable above collapsible ActionCard and preserves SPEC U26 guards", () => {
  const phone = read("phone.tsx");
  const phoneCards = read("phone-cards.tsx");
  const phoneCss = read("phone.css");
  const compCss = read("ui/components.css");

  assert.doesNotMatch(phone, /m-peekc/);
  assert.doesNotMatch(phone, /\{!cardOpen && \(\s*<div class="m-tabs"/);
  assert.match(phone, /<DockRun[\s\S]*?phone[\s\S]*?collapsed=\{collapsed\}/);
  assert.match(phoneCss, /\.m-thread>:is\(\.convo,\.prv,\.chtab\)\{min-height:clamp\(84px,20%,140px\)\}/);
  assert.match(compCss, /\.ui-card\.m-ask\s*\{[\s\S]*?flex:\s*0 1 auto;[\s\S]*?max-height:/);
  // SPEC U26 guards preserved on MAsk and MAllow
  assert.match(phoneCards, /data-fyr-busy=\{!collapsed \|\| cardHasProgress\(card\) \? "" : undefined\}/);
  assert.match(phoneCards, /focusOtherRef\.current/);
});

test("ui/FyrCards.tsx keeps only production-backed OptionGrid and StageTrack and deletes unused showcase duplicates", () => {
  const fyrCards = read("ui/FyrCards.tsx");
  const idx = read("ui/index.ts");
  const wb = read("ui/workbench.tsx");

  assert.match(fyrCards, /export function OptionGrid\b/);
  assert.match(fyrCards, /export function StageTrack\b/);
  for (const removed of ["CommandBlock", "OfferBar", "MessageBubble"]) {
    assert.doesNotMatch(fyrCards, new RegExp(`export function ${removed}\\b`), `FyrCards.tsx removes ${removed}`);
    assert.doesNotMatch(idx, new RegExp(`\\b${removed}\\b`), `ui/index.ts no longer exports ${removed}`);
    assert.doesNotMatch(wb, new RegExp(`\\b${removed}\\b`), `workbench.tsx no longer imports ${removed}`);
  }
  assert.match(wb, /<ActionCard\b/);
  assert.match(wb, /<ActionRow\b/);
});
