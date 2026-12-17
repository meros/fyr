// V0.ux-primitives-and-notices: Decision 0049 Pillar 1 — shared UI primitives (AnchoredOverlay, Disclosure,
// CopyButton, NoticeBar), 3-slot notices (SystemBanner, ThreadNoticeSlot, ActivityBar, ComposerStatusBar),
// and targeted cleanups (LiveViewPanel, WakeChip, SkillsButton in PhoneComposer, settleWhenDone Cancel).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { selectSystemBanner } from "../src/system-banner.ts";
import { pickThreadNotice } from "../src/thread-notice.ts";
import { activityBarModel } from "../src/activity-bar.ts";
import { primaryComposerStatus, scheduledRulesOf } from "../src/composer-status.ts";
import type { HostInfo } from "../src/hosts.ts";
import type { StallInfo } from "../src/stall.ts";
import type { TaskDTO } from "../src/types.ts";
import { thread } from "./helpers.ts";

const srcDir = new URL("../src/", import.meta.url).pathname;
const read = (f: string) => readFileSync(join(srcDir, f), "utf8");

test("Global System Slot queues banners by urgency: frozen > stall > deploy action", () => {
  const now = Date.parse("2026-12-17T15:00:00Z");
  const frozenHost: HostInfo = { name: "host-a", online: true, freeze: { on: true, since: "2026-12-17T14:50:00Z" } };
  const okHost: HostInfo = { name: "host-b", online: true };
  const stall: StallInfo = { host: "host-a", at: "2026-12-17T14:55:00Z", what: "lock held 12s", file: "/tmp/s.txt", exiting: false };
  const deployLine = { text: "The update failed: tests failed", tone: "fail" as const, more: "FAIL" };

  const first = selectSystemBanner({ hosts: [frozenHost, okHost], stalls: [stall], dismissedStall: null, deployOnTop: true, deployLine });
  assert.equal(first?.kind, "frozen");
  assert.equal(first?.extraCount, 2);

  const second = selectSystemBanner({ hosts: [okHost], stalls: [stall], dismissedStall: null, deployOnTop: true, deployLine });
  assert.equal(second?.kind, "stall");
  assert.equal(second?.extraCount, 1);

  const third = selectSystemBanner({ hosts: [okHost], stalls: [stall], dismissedStall: stall.at, deployOnTop: true, deployLine });
  assert.equal(third?.kind, "deploy");
  assert.equal(third?.extraCount, 0);

  // Non-urgent update progress (deployOnTop === false) stays off the global slot (handled by DeployMark).
  const none = selectSystemBanner({ hosts: [okHost], stalls: [], dismissedStall: null, deployOnTop: false, deployLine: { text: "Updating…", tone: "busy" } });
  assert.equal(none, null);
  assert.ok(now > 0);
});

test("Thread Notice Slot shows at most one priority-ordered bar: undeclared > leftovers > handover > arrived", () => {
  assert.equal(pickThreadNotice({ hasUndeclared: true, hasLeftovers: true, hasHandover: true, hasArrived: true }), "undeclared");
  assert.equal(pickThreadNotice({ hasUndeclared: false, hasLeftovers: true, hasHandover: true, hasArrived: true }), "leftovers");
  assert.equal(pickThreadNotice({ hasUndeclared: false, hasLeftovers: false, hasHandover: true, hasArrived: true }), "handover");
  assert.equal(pickThreadNotice({ hasUndeclared: false, hasLeftovers: false, hasHandover: false, hasArrived: true }), "arrived");
  assert.equal(pickThreadNotice({ hasUndeclared: false, hasLeftovers: false, hasHandover: false, hasArrived: false }), null);
  // Phone cardOpen: only ArrivedBar shows under the header.
  assert.equal(pickThreadNotice({ hasUndeclared: true, hasLeftovers: true, hasHandover: true, hasArrived: true, cardOpen: true }), "arrived");
  assert.equal(pickThreadNotice({ hasUndeclared: true, hasLeftovers: true, hasHandover: true, hasArrived: false, cardOpen: true }), null);
});

test("ActivityBar merges Plan and Subagents into one compact summary", () => {
  const steps = [
    { text: "Step 1", status: "done" as const },
    { text: "Step 2", status: "done" as const },
    { text: "Step 3", status: "active" as const },
    { text: "Step 4", status: "pending" as const },
    { text: "Step 5", status: "pending" as const },
  ];
  const mkTask = (id: string, status: TaskDTO["status"]): TaskDTO => ({
    id,
    description: `Worker ${id}`,
    status,
    startedAt: "2026-12-17T14:50:00Z",
    updatedAt: "2026-12-17T14:55:00Z",
  });

  const both = activityBarModel(steps, [mkTask("a", "running"), mkTask("b", "running"), mkTask("c", "completed")], true);
  assert.ok(both);
  assert.equal(both.summary, "Plan · 2/5 · 2 subagents");
  assert.equal(both.progressPct, 40);
  assert.equal(both.icon, "working");

  const planOnly = activityBarModel(steps, [], true);
  assert.ok(planOnly);
  assert.equal(planOnly.hasPlan, true);
  assert.equal(planOnly.hasTasks, false);
  assert.match(planOnly.summary, /Step 3/);

  const tasksOnly = activityBarModel(undefined, [mkTask("a", "running")], false);
  assert.ok(tasksOnly);
  assert.equal(tasksOnly.hasPlan, false);
  assert.equal(tasksOnly.hasTasks, true);
  assert.equal(tasksOnly.progressPct, null);

  assert.equal(activityBarModel(undefined, [], false), null);
});

test("ComposerStatusBar merges watches, wakes (deduped by rule id), and settleWhenDone without string-prefix dedup", () => {
  const now = Date.parse("2026-12-17T12:00:00Z");
  const later = "2026-12-17T18:00:00Z";
  const t = thread("t_1", "waiting", "working", {
    attention: { state: "waiting", section: "working", kind: "watch", reason: "different wording than watch text" },
    waits: [{ rule: "w_1", text: "wakes 18:00", at: later }],
    wakes: [
      { rule: "w_1", at: later, note: "duplicate rule id already in waits" },
      { rule: "w_q", at: later, provider: "claude", window: "5 h", note: "Continue work" },
    ],
    settleWhenDone: true,
    unavailable: {},
  });

  // Primary status is suppressed by structured attention.kind === "watch", NOT string prefix matching.
  assert.equal(primaryComposerStatus(t, now), null);

  const rules = scheduledRulesOf(t, now);
  assert.equal(rules.length, 3);
  assert.equal(rules[0].kind, "watch");
  assert.equal(rules[0].rule, "w_1");
  assert.equal(rules[1].kind, "wake");
  assert.equal(rules[1].rule, "w_q");
  assert.match(rules[1].text, /when the 5 h window resets/);
  assert.equal(rules[2].kind, "settle");
  assert.equal(rules[2].text, "Settles when done");
  assert.equal(rules[2].canCancel, true);
});

test("ComposerStatusBar still shows non-watch waiting reasons (e.g. quota wait) even when waits exist", () => {
  const now = Date.parse("2026-12-17T12:00:00Z");
  const t = thread("t_2", "waiting", "working", {
    attention: { state: "waiting", section: "working", kind: "quota", reason: "Quota resets at 18:00" },
    quotaAccount: "acct-1",
    waits: [{ rule: "w_ci", text: "waits for CI" }],
  });
  const st = primaryComposerStatus(t, now);
  assert.ok(st && st.kind === "wait");
  assert.equal(st.quota, true);
  assert.equal(st.line, "Quota resets at 18:00");
});

test("Pillar 1 shared primitives are exported from ui/index.ts and targeted cleanups are complete", () => {
  const idx = read("ui/index.ts");
  for (const name of ["AnchoredOverlay", "Disclosure", "CopyButton", "NoticeBar", "useDismissedKey"]) {
    assert.ok(idx.includes(name), `ui/index.ts exports ${name}`);
  }
  const viewUi = read("view-ui.tsx");
  assert.doesNotMatch(viewUi, /COLLAPSED_KEY|setCollapsed|viewHeight/);
  const wakeUi = read("wake-ui.tsx");
  assert.doesNotMatch(wakeUi, /onCancel|<button/);
  const composer = read("composer.tsx");
  assert.match(composer, /<SkillsButton s=\{c\.slash\} compact \/>/);
  const details = read("thread-details.tsx");
  assert.match(details, /Cancel settle when done/);
  assert.match(details, /p\.run\("thread\.unsettle"\)/);
  const tools = read("tool-calls-ui.tsx");
  assert.doesNotMatch(tools, /function keyActivate|role="button"/);
  const conv = read("conversation-ui.tsx");
  assert.doesNotMatch(conv, /keyActivate|role="button"/);
});
