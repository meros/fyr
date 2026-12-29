// V0.ux-primitives-and-notices: Decision 0049 Pillar 1 — shared UI primitives (AnchoredOverlay, Disclosure,
// CopyButton, NoticeBar), 3-slot notices (SystemBanner, ThreadNoticeSlot, ActivityBar, ComposerStatusBar),
// and targeted cleanups (LiveViewPanel, WakeChip, SkillsButton in PhoneComposer, settleWhenDone Cancel), the
// components rendered in test/dom.ts.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h, type ComponentChild } from "preact";
import { selectSystemBanner } from "../src/features/hosts/system-banner.ts";
import { pickThreadNotice } from "../src/features/thread/thread-notice.ts";
import { activityBarModel } from "../src/features/thread/activity-bar.ts";
import { primaryComposerStatus, scheduledRulesOf } from "../src/features/thread/composer-status.ts";
import type { HostInfo } from "../src/features/hosts/hosts.ts";
import type { StallInfo } from "../src/features/thread/stall.ts";
import type { FyrEvent } from "../src/state/types/events.ts";
import type { TaskDTO, ThreadDTO } from "../src/state/types/thread.ts";
import type { Api } from "../src/api/contract.ts";
import { ApiContext } from "../src/api/api-context.ts";
import * as ui from "../src/ui/index.ts";
import { LiveViewPanel } from "../src/features/thread/view-ui.tsx";
import { WakeChip } from "../src/features/thread/wake-ui.tsx";
import { PhoneComposer } from "../src/features/thread/composer.tsx";
import { ThreadDetails } from "../src/features/thread/thread-details.tsx";
import { Conversation } from "../src/features/thread/conversation-ui.tsx";
import { thread } from "./helpers.ts";
import { mount, withMount } from "./dom.ts";
import { filesMatching } from "./source.ts";

test("Global System Slot queues banners by urgency: frozen > stall > deploy action", () => {
  const now = Date.parse("2026-12-17T15:00:00Z");
  const frozenHost: HostInfo = { name: "host-a", online: true, freeze: { on: true, since: "2026-12-17T14:50:00Z" } };
  const okHost: HostInfo = { name: "host-b", online: true };
  const stall: StallInfo = { host: "host-a", at: "2026-12-17T14:55:00Z", what: "lock held 12s", file: "/tmp/s.txt", exiting: false };
  const deployLine = { text: "The update failed: tests failed", tone: "fail" as const, more: "FAIL" };

  const first = selectSystemBanner({ now, hosts: [frozenHost, okHost], stalls: [stall], dismissedStall: null, deployOnTop: true, deployLine });
  assert.equal(first?.kind, "frozen");
  assert.equal(first?.extraCount, 2);

  const second = selectSystemBanner({ now, hosts: [okHost], stalls: [stall], dismissedStall: null, deployOnTop: true, deployLine });
  assert.equal(second?.kind, "stall");
  assert.equal(second?.extraCount, 1);

  const third = selectSystemBanner({ now, hosts: [okHost], stalls: [stall], dismissedStall: stall.at, deployOnTop: true, deployLine });
  assert.equal(third?.kind, "deploy");
  assert.equal(third?.extraCount, 0);

  // Non-urgent update progress (deployOnTop === false) stays off the global slot (handled by DeployMark).
  const none = selectSystemBanner({ now, hosts: [okHost], stalls: [], dismissedStall: null, deployOnTop: false, deployLine: { text: "Updating…", tone: "busy" } });
  assert.equal(none, null);

  // V0.owner-words: a stall that is over leaves by itself; Settings keeps it.
  const old = selectSystemBanner({ now: now + 3600_000, hosts: [okHost], stalls: [stall], dismissedStall: null, deployOnTop: false, deployLine });
  assert.equal(old, null);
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

test("the UI kit exports the shared primitives", () => {
  for (const name of ["AnchoredOverlay", "Disclosure", "CopyButton", "NoticeBar", "useDismissedKey"] as const) {
    assert.equal(typeof ui[name], "function", `ui/index.ts exports ${name}`);
  }
});

type Ran = { action: string; args?: Record<string, unknown> };
const fakeApi = { previewUrl: (_h: unknown, page: string) => `/preview/${page}`, fullEvent: async () => null, quota: async () => [] } as unknown as Api;
const withApi = (v: ComponentChild) => h(ApiContext.Provider, { value: fakeApi }, v);

test("the live view is always full height: no collapse control and no stored height", () => {
  const t = thread("t_v", "seen", "seen", { liveView: true, live: { pageId: "pg_1", state: {}, updatedAt: "2026-12-17T14:00:00Z" } } as Partial<ThreadDTO>);
  withMount(withApi(h(LiveViewPanel, { t, now: Date.parse("2026-12-17T15:00:00Z"), onPress: async () => true })), (m) => {
    const panel = m.one('[data-testid="live-view"]');
    assert.ok(panel.classList.contains("full"));
    assert.equal(m.all("[aria-expanded]").length, 0, "nothing folds the view");
    assert.equal(panel.style.getPropertyValue("height"), "");
    assert.equal(localStorage.length, 0, "no height or collapse is kept");
    assert.equal(m.one("iframe.lv-f").getAttribute("src"), "/preview/pg_1");
  });
});

test("the wake-up chip is read-only: no button, no cancel (that lives in the composer bar and the details)", () => {
  const t = { wakes: [{ rule: "w_1", at: "2026-12-17T18:00:00Z", note: "Check CI" }] };
  withMount(h(WakeChip, { t, now: Date.parse("2026-12-17T12:00:00Z"), cls: "pr" }), (m) => {
    assert.ok(m.one(".wake").text.length > 0);
    assert.equal(m.all("button").length, 0);
  });
});

test("the phone composer has the compact Skills button beside the field", () => {
  const t = thread("t_c", "seen", "seen");
  withMount(
    withApi(h(PhoneComposer, { t, now: Date.now(), onSend: async () => true, onStop() {}, onRestart() {} })),
    (m) => {
      const b = m.one(".m-cmp button.skills");
      assert.ok(b.classList.contains("b44"), "the compact (44 px) Skills button");
    },
    { touch: true, width: 390 },
  );
});

test("the details' settle line has Cancel, which runs thread.unsettle", () => {
  const t = thread("t_s", "working", "working", { settleWhenDone: true });
  for (const phone of [false, true]) {
    const ran: Ran[] = [];
    withMount(
      withApi(
        h(ThreadDetails, {
          t,
          profiles: {},
          projects: [],
          multiHost: false,
          events: [],
          now: Date.now(),
          run: (action: string, args?: Record<string, unknown>) => void ran.push({ action, args }),
          onAgent() {},
      onProject() {},
          onOpenPr() {},
          onChanges() {},
          onShowPreviews() {},
        }),
      ),
      (m) => {
        m.fire('button[aria-label="Cancel settle when done"]', "click");
        assert.deepEqual(ran, [{ action: "thread.unsettle", args: undefined }]);
      },
      { touch: phone, front: phone ? "phone" : "desktop" },
    );
  }
});

let seq = 0;
const ev = (type: string, data: unknown) => ({ seq: ++seq, at: new Date(1_700_000_000_000 + seq * 1000).toISOString(), subject: "t", type, data });
const msg = (type: string, content: unknown[]) => ev("msg", { type, parent_tool_use_id: null, message: { content } });

test("tool calls and folded steps open with real buttons (Disclosure), never a div with role=button", async () => {
  // A source rule: the old key handler for a div that played a button is gone everywhere.
  assert.deepEqual(filesMatching(/\bkeyActivate\b/), []);
  const events = [
    ev("user", { text: "hi" }),
    msg("assistant", [{ type: "tool_use", id: "t1", name: "Bash", input: { command: "yarn test" } }]),
    msg("user", [{ type: "tool_result", tool_use_id: "t1", is_error: true }]),
    ev("effect.result", { action: "cache.clear", ok: true, text: "Cleared" }),
    msg("assistant", [{ type: "tool_use", id: "t2", name: "Read", input: { file_path: "a.ts" } }]),
    msg("user", [{ type: "tool_result", tool_use_id: "t2" }]),
    msg("assistant", [{ type: "text", text: "Done it all" }]),
    ev("run.ended", { interrupted: false }),
  ] as unknown as FyrEvent[];
  const m = mount(withApi(h(Conversation, { events, threadId: "t", onAtEnd() {}, now: Date.now() })));
  try {
    await new Promise((r) => setTimeout(r, 20));
    const fold = m.one("button.tl.fold");
    assert.equal(fold.getAttribute("aria-expanded"), "false");
    m.fire(fold, "click");
    assert.equal(m.one("button.tl.fold").getAttribute("aria-expanded"), "true");
    const grp = m.all("button.tl.grp");
    assert.ok(grp.length >= 2, "the fold shows its tool groups");
    m.fire(grp[0], "click");
    assert.ok(m.all("button.tl.row").length >= 1, "a group opens its call rows");
    assert.deepEqual(
      m.all("[role=button]").map((e) => e.outerHTML),
      [],
    );
  } finally {
    m.unmount();
  }
});
