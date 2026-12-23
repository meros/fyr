// The fixture of ?mock=rail (the rail direction's first frame, decision 0006) and the ?query switches that only
// change it.

import type { Decision, Delivery, ThreadDTO } from "../state/types/thread.ts";
import type { FyrEvent } from "../state/types/events.ts";
import type { Offer } from "../state/types/change.ts";
import { mockParam } from "./mock-util.ts";
import { MOCK_UNDECLARED, UNDECLARED_NOTICE } from "./mock-load.ts";
import { LONG_TITLE, assistantText, calmTurn, ev, iso, simpleEvents, toolResult, toolUse } from "./mock-events.ts";
import { type Fixture, NOT_RUNNING, base, task } from "./mock-fixtures.ts";

// V0.195: ?bgwait=1: the waiting thread of ?mock=rail waits for a background command that went quiet.
const MOCK_BGWAIT = mockParam("bgwait") === "1";
const MOCK_LONGTITLE = mockParam("longtitle") === "1";
const MOCK_QUOTAW = mockParam("quotaw") === "1";
const MOCK_OVERLOADW = mockParam("overloadw") === "1";
const OVERLOAD_MSG = "API Error: 529 Overloaded. This is a server-side issue, usually temporary — try again in a moment.";
const MOCK_RUNS = mockParam("runs") === "1";
export const MOCK_JUMPS = mockParam("jumps") === "1";
// V0.catch-up: &since=1 (with &jumps=1): the owner last looked before the end of the long conversation; since then the
// agent said three things, CI turned red on one PR and another merged.
const MOCK_SINCE = mockParam("since") === "1";
const MOCK_ROOTPROMPT = mockParam("rootprompt") === "no";
// V0.settle-subgroup: ?settle=1 adds an Approve run request and two Settle offers (?settle=pin adds a pinned Settle offer too).
const MOCK_SETTLE = mockParam("settle");
/** V0.hold-and-stopped: ?hold=1: threads a lead put on hold, one the owner did, and two that stopped. */
const MOCK_HOLD = mockParam("hold") === "1";

// V0.35: a table that squeezed on the phone (a commit column, long change text).
const TRIAGE_TABLE =
  "Filed 6 issues, closed 2 duplicates.\n\n| Commit | Change |\n|---|---|\n| `3d0a470` | Finished in 14 min in place of the lone check; a live working line on the desktop |\n| `a0e8242` | Drafts survive a new message, a screen change and a reload |\n| `20d4939` | Fyr's own right-click menu; text fields keep the browser menu |\n";

export function railFixture(now: number): Fixture {
  const min = (m: number) => iso(now - m * 60_000);
  const at = (h: number, m: number) => {
    const d = new Date(now);
    d.setHours(h, m, 0, 0);
    return d.toISOString();
  };
  const threads: ThreadDTO[] = [];
  const events: Record<string, FyrEvent[]> = {};
  const quiet = { ...NOT_RUNNING };
  const ask: Decision = {
    id: "d_rail",
    kind: "ask",
    createdAt: min(2),
    agent: "explore gestures",
    questions: [
      {
        question: "Which gesture should close the filter sheet?",
        header: "Close gesture",
        multiSelect: false,
        options: [
          { label: "Swipe down", description: "Matches the iOS sheet the app already uses.", recommended: true },
          { label: "Tap outside", description: "Simpler; conflicts with the lasso on small screens." },
          { label: "Both", description: "Most forgiving; two code paths to test." },
        ],
      },
      {
        question: "Which devices should the new test cover?",
        header: "Devices",
        multiSelect: true,
        options: [
          { label: "iPhone mini", description: "The device from the bug report." },
          { label: "Pixel 8", description: "The most common Android phone." },
          { label: "iPad", description: "The sheet is a popover there." },
        ],
      },
    ],
  };
  threads.push(
    base("t_lasso", "Fix map lasso on mobile", now, 2, {
      summary: "The lasso no longer closes the sheet, and the tests pass. Before I wire the close gesture, two choices for you.",
      tasks: [
        task("lt0", "Explore sheet gestures on iPad", "running", now, 2, { activity: "Read src/ui/Sheet.tsx", toolUses: 9, tokens: 61_400 }),
        task("lt1", "explore gestures", "completed", now, 4, { summary: "All other sheets close on swipe down.", toolUses: 14, tokens: 143_218 }),
        task("lt2", "explore gestures", "completed", now, 4, { summary: "iOS uses swipe down for sheets.", toolUses: 6, tokens: 52_000 }),
        task("lt3", "explore gestures", "completed", now, 4, { summary: "The lasso uses pointer capture.", toolUses: 4, tokens: 31_000 }),
      ],
      model: "claude-sonnet-5-5",
      branch: "fix/map-lasso-mobile",
      attention: { state: "asking", section: "needs", reason: "", group: "answer" },
      decisions: [ask],
      pr: { url: "https://github.com/acme/web/pull/1234", repo: "acme/web", number: 1234, state: "OPEN", checks: "pass", conflict: false },
      unavailable: { ...quiet, "thread.settle": "A question is open" },
    }),
    base("t_e2e", "Speed up e2e suite", now, 9, {
      attention: { state: "failed", section: "needs", reason: "API error", group: "unblock" },
      failure: { class: "api", message: "stopped after 14 min", at: min(9) },
      unavailable: { "thread.interrupt": "No run is going" },
    }),
    base("t_cards", "Listing cards v2", now, 21, {
      attention: { state: "blocked", section: "needs", reason: "CI failed", group: "unblock", word: "CI failed" },
      summary: "lint: 2 errors in CardGrid.tsx",
      pr: { url: "https://github.com/acme/web/pull/88", repo: "acme/web", number: 88, state: "OPEN", checks: "fail", conflict: false },
      unavailable: quiet,
    }),
    base("t_triage", "Triage sprint issues", now, 60, {
      project: "acme/ops",
      // V0.wakeups-via-watch: the agent set a wake-up for tomorrow 06:00; the row and the header show it
      waits: [{ rule: "w_triage", text: "wakes 06:00", at: iso(new Date(new Date(now).setHours(30, 0, 0, 0)).getTime()) }, { rule: "w_ci", text: "waits for checks ok on PR #88" }],
      wakes: [{ rule: "w_triage", at: iso(new Date(new Date(now).setHours(30, 0, 0, 0)).getTime()), note: "Check which of the 6 issues got an owner\nand ping the rest" }],
      // V0.120 (5): its model was turned off since; it shows as "opus 5.4 (off)" until another is picked.
      model: "claude-opus-5-4",
      attention: { state: "done", section: "seen", reason: "" },
      summary: "Filed 6 issues, closed 2 duplicates",
      unavailable: quiet,
    }),
  );
  // V0.143: a live agent that takes nothing Fyr writes; Needs you, with Restart above the composer.
  threads.push(
    base("t_stuck", "Area tree production switch", now, 38, {
      project: "acme/web",
      running: true,
      runStartedAt: min(39),
      activity: "Starting",
      tasks: [task("st1", "Run Cloud SQL proxy to the clone", "running", now, 120)],
      outbox: [{ id: "m_stuck", state: "sent" }],
      unresponsive: { since: min(51), at: min(38), reason: "it did not take a message within 1 min; a background task holds the process: Run Cloud SQL proxy to the clone" },
      attention: { state: "blocked", section: "needs", reason: "Agent not responding: it did not take a message within 1 min", group: "unblock", word: "Not responding", subject: "it did not take a message within 1 min" },
      unavailable: { "thread.retry": "The last run did not fail", "thread.markUnseen": "A run is going" },
    }),
  );
  // V0.settle-subgroup: ?settle=1 / ?settle=pin puts Approve and Settle sub-groups in Your move alongside Answer and Unblock.
  if (MOCK_SETTLE === "1" || MOCK_SETTLE === "pin") {
    threads.push(
      base("t_run_app", "Deploy staging build", now, 12, {
        project: "acme/ops",
        attention: { state: "blocked", section: "needs", reason: "Run: Deploy staging", group: "approve", word: "Run", subject: "Deploy staging" },
        unavailable: quiet,
      }),
      base("t_settle1", "Clean up feature flags", now, 4, {
        project: "acme/web",
        attention: { state: "blocked", section: "needs", reason: "Settle: PR #1204 merged", group: "settle", word: "Settle", subject: "PR #1204 merged" },
        settleAsk: { at: min(4), why: "PR #1204 merged" },
        unavailable: quiet,
      }),
      base("t_settle2", "Update cache TTL docs", now, 6, {
        project: "acme/api",
        attention: { state: "blocked", section: "needs", reason: "Settle: PR #1205 merged", group: "settle", word: "Settle", subject: "PR #1205 merged" },
        settleAsk: { at: min(6), why: "PR #1205 merged" },
        unavailable: quiet,
      }),
    );
    if (MOCK_SETTLE === "pin") {
      threads.push(
        base("t_settle_pin", "Keep release checklist", now, 8, {
          project: "acme/ops",
          pinnedAt: min(10),
          attention: { state: "blocked", section: "needs", reason: "Settle: the agent is done", group: "settle", word: "Settle", subject: "the agent is done" },
          settleAsk: { at: min(8) },
          unavailable: quiet,
        }),
      );
    }
  }
  if (MOCK_HOLD) {
    const held = (id: string, title: string, m: number, hold: NonNullable<ThreadDTO["hold"]>) =>
      base(id, title, now, m, {
        project: "acme/web",
        hold,
        attention: { state: "waiting", section: "working", group: "hold", kind: "hold", reason: `On hold${hold.fromTitle ? ` by ${hold.fromTitle}` : ""}${hold.why ? `: ${hold.why}` : ""}` },
        unavailable: { ...quiet, "thread.hold": "Already on hold" },
      });
    const lead = { at: min(40), by: "agent", from: "t_lead", fromTitle: "Release 4 lead", why: "the host is short on memory, one at a time" };
    threads.push(
      held("t_held1", "Move the billing page to the new grid", 42, lead),
      held("t_held2", "Translate the checkout", 44, lead),
      held("t_held3", "Drop the old search index", 47, lead),
      held("t_held4", "Clean up feature flags", 90, { at: min(90), by: "owner" }),
      base("t_stop1", "Upgrade the image service", now, 18, { project: "acme/api", attention: { state: "done", section: "seen", reason: "", group: "stopped" }, summary: "The upgrade is on the branch.", unavailable: quiet }),
      base("t_stop2", "Look into slow map tiles", now, 95, { project: "acme/web", attention: { state: "seen", section: "seen", reason: "", group: "stopped" }, summary: "Read the traces.", unavailable: quiet }),
    );
  }
  // V0.header-one-block: a thread with a long title (the header test opens it).
  if (MOCK_LONGTITLE)
    threads.push(
      base("t_longtitle", LONG_TITLE, now, 12, {
        project: "acme/web",
        attention: { state: "done", section: "seen" },
      }),
    );
  // V0.quota-wait, V0.quota-handover-buttons: the provider's quota stopped the run; the thread waits for
  // the reset rather than needing the owner, its end of turn says so, and peer threads on the same account
  // expose both "Hand over…" and "Hand over all 3…" above the composer.
  if (MOCK_QUOTAW) {
    const reset = "Out of quota until " + new Date(Date.now() + 35 * 60_000).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }) + " · nothing to do";
    threads.push(
      base("t_quotaw", "Migrate the billing tables", now, 5, {
        project: "acme/web",
        failure: { class: "quota", message: "Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 35m47s.", at: min(5) },
        attention: { state: "waiting", section: "working", reason: reset },
        quotaAccount: "acct_mock_claude",
        unavailable: { "thread.retry": "The last run did not fail" },
      }),
      base("t_quotaw2", "Backfill invoice tax columns", now, 7, {
        project: "acme/web",
        failure: { class: "quota", message: "Individual quota reached. Resets in 35m47s.", at: min(7) },
        attention: { state: "waiting", section: "working", reason: reset },
        quotaAccount: "acct_mock_claude",
        unavailable: { "thread.retry": "The last run did not fail" },
      }),
      base("t_quotaw3", "Verify payout webhook retries", now, 9, {
        project: "acme/api",
        failure: { class: "quota", message: "Individual quota reached. Resets in 35m47s.", at: min(9) },
        attention: { state: "waiting", section: "working", reason: reset },
        quotaAccount: "acct_mock_claude",
        unavailable: { "thread.retry": "The last run did not fail" },
      }),
    );
  }
  // V0.overload-retry: the provider failed in passing; Fyr retries by itself and the thread waits meanwhile.
  if (MOCK_OVERLOADW)
    threads.push(
      base("t_overloadw", "Rename the invoice fields", now, 1, {
        project: "acme/web",
        failure: { class: "overloaded", message: OVERLOAD_MSG, at: min(1) },
        attention: { state: "waiting", section: "working", reason: "The provider is overloaded · retrying at " + new Date(Date.now() + 60_000).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }) + " (2 of 7)" },
      }),
    );
  // V0.owner-words: `said` is the first sentence of what the agent wrote last in its run; the row shows it before the
  // tool call. Babysit has said nothing yet, so its row shows the call.
  const working: [string, string, string, number, number, "working" | "waiting", string?][] = [
    ["t_babysit", "Babysit PR #4170", "Bash git rebase origin/main", 0, 3, "working"],
    ["t_mapperf", "Map perf", "Bash yarn vitest src/map", 2, 12, "working"],
    ["t_deploy", "Deploy check", "waiting on monitor: deploy", 0, 9, "waiting"],
    ["t_search", "Search index", "Read src/index/build.rs", 1, 22, "working", "The build reads every shard twice; I am moving the check before the first read."],
  ];
  for (const [id, title, act, subs, m, state, said] of working) {
    const waiting = state === "waiting";
    threads.push(
      base(id, title, now, 0.1, {
        running: !waiting,
        runStartedAt: waiting ? null : min(m),
        activity: waiting ? "" : act,
        ...(said ? { said } : {}),
        subagents: subs,
        tasks: waiting && MOCK_BGWAIT
          ? [task("dq1", "Wait for both experiments to finish", "running", now, 35.5, { type: "local_bash", background: true, tool: "Bash", quietSince: min(12.5) })] // 35.5 and 12.5: mid-minute, so the front's clock (the host's, less the reply's delay) reads "35 min", not "34" under load (V0.fix-flakes)
          : waiting
          ? [
              task("dt1", "Design mobile translation", "running", now, m, { activity: "Running build", toolUses: 14, tokens: 143_218 }),
              task("dt2", "Watch the deploy", "running", now, m - 2, { activity: act, toolUses: 3, tokens: 12_000 }),
            ]
          : id === "t_mapperf"
            ? [task("mt1", "Profile the map render", "running", now, 6, { activity: "Bash yarn vitest src/map --reporter=verbose", toolUses: 21, tokens: 310_000 })]
            : [],
        attention: { state, section: "working", reason: waiting ? (MOCK_BGWAIT ? "Waiting on Wait for both experiments to finish: no progress" : "2 agents") : "" },
        unavailable: { "thread.retry": "Nothing failed", "thread.markUnseen": "A run is going" },
      }),
    );
  }
  const seen: [string, string, string, number, number, boolean][] = [
    ["t_poly", "Lasso polygon perf", "acme/web", 14, 20, true],
    ["t_nix", "Nix flake update", "dotfiles", 13, 5, false],
    ["t_pw", "Bump Playwright to 1.58", "acme/web", 11, 48, false],
    ["t_copy", "Rewrite onboarding copy", "acme/web", 10, 12, false],
    ["t_snap", "Fix flaky map snapshot test", "acme/web", 9, 30, false],
    ["t_dish", "Pick a dishwasher under 8 000 kr", "Garden", 8, 5, false],
  ];
  for (const [id, title, project, h, m, merged] of seen) {
    const t = base(id, title, now, 0, { project, summary: "Done.", unavailable: quiet });
    t.activityAt = at(h, m);
    t.updatedAt = at(h, m);
    if (merged) t.pr = { url: "https://github.com/acme/web/pull/1201", repo: "acme/web", number: 1201, state: "MERGED", checks: "pass", conflict: false };
    // V0.delivery-row: an answer Fyr settles once the owner has read it; it is not Your move
    if (id === "t_dish") Object.assign(t, { settleWhenDone: true, settleAsk: { at: at(h, m), why: "question answered", delivery: { kind: "answered" }, auto: true }, view: { seenAt: at(h - 1, m) } });
    threads.push(t);
  }
  const tomorrow6 = new Date(now);
  tomorrow6.setDate(tomorrow6.getDate() + 1);
  tomorrow6.setHours(6, 0, 0, 0);
  for (let i = 0; i < 3; i++) {
    threads.push(
      base(`t_snz${i}`, ["Follow up on Stripe webhook retries", "Check deploy on Monday", "Renew the staging certificate"][i], now, 200 + i * 100, {
        attention: { state: "snoozed", section: "snoozed", reason: "" },
        view: { seenAt: null, snoozeUntil: new Date(tomorrow6.getTime() + i * 86400_000).toISOString() },
        unavailable: quiet,
      }),
    );
  }
  for (let i = 0; i < 11; i++) {
    threads.push(
      base(`t_set${i}`, `Settled thread ${i + 1}`, now, 90 + i * 60, {
        attention: { state: "settled", section: "settled", reason: "" },
        settledAt: min(90 + i * 60),
        unavailable: { ...quiet, "thread.settle": "Already settled" },
        // V0.settle-keeps-wake: the first settled thread keeps its wake-up in three days at 09:00; the row shows when it returns
        ...(i === 0 ? settledWake(now) : {}),
        // V0.delivery-row: what each delivered and where, one of every kind
        ...(SETTLED_DELIVERY[i] ? { settle: { delivery: SETTLED_DELIVERY[i] } } : {}),
        ...(i === 2 ? { runs: [{ action: "run-install", label: "install it", by: "owner", at: min(95), ok: true, exit: 0, endedAt: min(94) }] } : {}),
      }),
    );
  }
  for (const t of threads) if (t.id !== "t_lasso") events[t.id] = simpleEvents(t.id, now, `Work on: ${t.title}`, t.id === "t_triage" ? TRIAGE_TABLE : t.summary || "Done.", t.failure);

  // The conversation of the design's thread.
  const ev2: FyrEvent[] = [];
  let seq = 0;
  const T = now - 6 * 60_000;
  const push = (sec: number, type: string, data: unknown) => ev2.push(ev(++seq, T + sec * 1000, "t_lasso", type, data));
  push(0, "user", { text: "The lasso tool closes the filter sheet on iPhone mini. Fix it and open a PR.", images: 0 });
  push(0, "run.started", {});
  push(5, "msg", assistantText("I traced it to `FilterSheet.tsx`: the sheet closes on `pointerdown` on the backdrop, and the lasso starts on the same event."));
  push(6, "msg", toolUse("r1", "Read", { file_path: "src/map/FilterSheet.tsx" }));
  push(6.4, "msg", toolResult("r1"));
  push(10, "msg", toolUse("a1", "Task", { description: "explore gestures", prompt: "How do other sheets close?" }));
  push(10, "msg", toolUse("a2", "Task", { description: "explore gestures", prompt: "Which gestures does iOS use?" }));
  push(10, "msg", toolUse("a3", "Task", { description: "explore gestures", prompt: "Does the lasso use pointer capture?" }));
  push(30, "msg", toolUse("a1r", "Grep", { pattern: "onPointerDown" }, "a1"));
  push(31, "msg", toolResult("a1r", false, "a1"));
  push(60, "msg", assistantText("All other sheets close on swipe down.", "a1"));
  push(80, "msg", toolResult("a2"));
  push(95, "msg", toolResult("a3"));
  push(110, "msg", toolResult("a1"));
  const lines = (n: number) => Array.from({ length: n }, (_, i) => `line ${i}`).join("\n");
  push(112, "msg", toolUse("e1", "Edit", { file_path: "src/map/FilterSheet.tsx", old_string: lines(18), new_string: lines(42) }));
  push(113, "msg", toolResult("e1"));
  push(115, "msg", toolUse("b1", "Bash", { command: "yarn test src/map/lasso" }));
  push(127, "msg", toolResult("b1"));
  push(130, "msg", assistantText("The lasso no longer closes the sheet, and the tests pass. Before I wire the close gesture, two choices for you."));
  push(131, "decision.opened", { decision: ask });
  events.t_lasso = ev2;
  events.t_mapperf = calmTurn("t_mapperf", now);
  if (MOCK_OVERLOADW) {
    const T = now - 4 * 60_000;
    events.t_overloadw = [
      ev(1, T, "t_overloadw", "user", { id: "m_ow1", text: "Rename the invoice fields to the new names.", images: 0 }),
      ev(2, T, "t_overloadw", "run.started", {}),
      ev(3, T + 20_000, "t_overloadw", "msg", assistantText("I will start with the model.")),
      // V0.error-voice: the first stop is history (Fyr retried); the second is the live wait the status line says.
      ev(4, T + 40_000, "t_overloadw", "run.ended", { failure: { class: "overloaded", message: OVERLOAD_MSG, at: iso(T + 40_000) }, interrupted: false, durationMs: 40_000 }),
      ev(5, T + 100_000, "t_overloadw", "run.started", {}),
      ev(6, T + 120_000, "t_overloadw", "msg", assistantText("Picking up where I stopped: the model first.")),
      ev(7, T + 180_000, "t_overloadw", "run.ended", { failure: { class: "overloaded", message: OVERLOAD_MSG, at: iso(T + 180_000) }, interrupted: false, durationMs: 80_000 }),
    ];
  }
  // V0.quota-wait: ?quotaw=1 has a thread whose run the provider's quota
  // stopped: its end of turn reads as a wait, on both fronts.
  if (MOCK_QUOTAW) {
    const T = now - 6 * 60_000;
    events.t_quotaw = [
      ev(1, T, "t_quotaw", "user", { id: "m_qw1", text: "Migrate the billing tables to the new schema.", images: 0 }),
      ev(2, T, "t_quotaw", "run.started", {}),
      ev(3, T + 20_000, "t_quotaw", "msg", assistantText("I will start with the invoices table.")),
      ev(4, T + 40_000, "t_quotaw", "run.ended", { failure: { class: "quota", message: "Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 35m47s.", at: iso(T + 40_000) }, interrupted: false, durationMs: 40_000 }),
    ];
  }
  // V0.164: ?undeclared= has the host tell Map perf's agent about the heavy work it did not ask for (N9).
  if (MOCK_UNDECLARED) {
    const last = events.t_mapperf[events.t_mapperf.length - 1];
    events.t_mapperf.push(ev(last.seq + 1, now - 150_000, "t_mapperf", "slot", UNDECLARED_NOTICE));
  }
  // V0.22: Search index was started by Map perf's agent, which also wrote to Babysit PR #4170.
  for (const t of threads) if (t.id === "t_search") t.parent = "t_mapperf";
  for (const t of threads) if (t.id === "t_dish") t.cwd = "/home/owner/scratch/2026-11-14-dishwasher";
  // V0.folder-chip: Map perf works in its folder on a branch; Fix flaky map snapshot test works in a worktree Fyr made for its change, so
  // its folder chip reads the repo and the worktree's branch.
  for (const t of threads) if (t.id === "t_mapperf") t.branch = "map-perf";
  for (const t of threads)
    if (t.id === "t_snap") {
      const at = new Date(now - 20 * 60_000).toISOString();
      t.branch = "main";
      t.changes = [
        {
          id: "c_snap", key: "fix-map-snapshot", kind: "code", title: "Fix the map snapshot test", branch: "fix-map-snapshot", phase: "working", phaseBy: "agent",
          workspace: { repo: "github.com/acme/web", path: "/home/owner/src/acme/web/.claude/worktrees/fix-map-snapshot", branch: "fix-map-snapshot", base: "origin/main", madeByFyr: true },
          createdAt: at, updatedAt: at,
        },
      ];
    }
  // V0.149: &runs=1 adds a thread whose agent asked the owner to run two commands (a root one with a Nix store path,
  // one that ran and failed) and wrote a third in prose; &rootprompt=no says no polkit agent runs on its host.
  if (MOCK_RUNS) {
    const mint = "/nix/store/prc4lv5v5kppd7rgz3h2fh9wq3n4zj9y-nfc-mint-0.3.1/bin/nfc-mint --device /dev/sdc1 --profile lab-badge --out /run/media/owner/SD/badges";
    const req = (id: string, command: string, why: string, root: boolean): Offer => ({ id, on: "thread", label: root ? "Run as root" : "Run", run: "script", argv: ["bash", "-euo", "pipefail", "-c", command], cwd: "/home/owner/src/badges", request: true, command, why, root, by: "agent", digest: `d-${id}` });
    const t = base("t_run", "Mint the lab badges", now, 1, {
      project: "acme/ops",
      cwd: "/home/owner/src/badges",
      summary: "The minting needs the SD card mounted and root for the NFC device.",
      attention: { state: "blocked", section: "needs", reason: "Run: Mount the SD card and mint the badge onto it", group: "approve", word: "Run", subject: "Mount the SD card and mint the badge onto it" },
      offers: [
        req("run-1", `udisksctl mount -b /dev/sdc1\n${mint}`, "Mount the SD card and mint the badge onto it", true),
        req("run-2", "nix build .#badges --print-build-logs", "Build the badge images", false),
        // V0.next-step-chips: a prompt chip and an optional command under the newest message
        { id: "fix-build", on: "thread", label: "Fix the badge build", run: "agent", prompt: "Fix the failing badge build.", in: "this", by: "agent", digest: "d-fix" },
        { ...req("run-3", "nix flake check\nnix run .#badges -- --dry-run", "Dry-run the minting against a copy of the badge database before the real run, and keep its log", false), optional: true },
        // V0.nstep-wrap: the long why above wraps to three lines on a phone; its chip grows with them
      ],
      runs: [{ action: "run-2", label: "Run", by: "owner", at: min(4), ok: false, exit: 1, endedAt: min(3), output: Array.from({ length: 16 }, (_, i) => `badges> building layer ${i + 1}/16`).join("\n") + "\nerror: builder for '/nix/store/x3k9-badges.drv' failed with exit code 1" }],
      ...(MOCK_ROOTPROMPT ? { rootPrompt: "no polkit authentication agent runs in your session" } : {}),
      unavailable: quiet,
    });
    threads.unshift(t);
    events.t_run = [
      ev(1, now - 6 * 60_000, "t_run", "user", { text: "Mint the lab badges onto the SD card.", images: 0 }),
      ev(2, now - 6 * 60_000 + 1000, "t_run", "run.started", {}),
      ev(3, now - 5 * 60_000 - 2000, "t_run", "run.requested", { on: "thread", action: "run-1" }),
      ev(4, now - 5 * 60_000 - 1000, "t_run", "run.requested", { on: "thread", action: "run-2" }),
      ev(5, now - 5 * 60_000, "t_run", "msg", assistantText("The minting needs a device:\n\n```\n! sudo " + mint + "\n! udisksctl mount -b /dev/sdc1\n```\n\nThe minting runs in a bwrap sandbox, so it cannot open the device itself.")),
      ev(6, now - 5 * 60_000 + 1000, "t_run", "run.ended", { failure: null, interrupted: false, durationMs: 60_000 }),
    ];
  }
  // V0.conversation-jumps: &jumps=1 adds a long conversation: six messages of the owner, each answered after work that
  // folds, and a Run card in the middle that waits for him.
  if (MOCK_JUMPS) {
    const t = base("t_jumps", "Move the search index to the new cluster", now, 1, {
      project: "acme/ops",
      cwd: "/home/owner/src/search",
      summary: "The reindex needs the old cluster read-only first.",
      attention: { state: "blocked", section: "needs", reason: "Run: Make the old cluster read-only", group: "approve", word: "Run", subject: "Make the old cluster read-only" },
      offers: [{ id: "ro-1", on: "thread", label: "Run", run: "script", argv: ["bash", "-euo", "pipefail", "-c", "searchctl freeze --cluster old"], cwd: "/home/owner/src/search", request: true, command: "searchctl freeze --cluster old", why: "Make the old cluster read-only", by: "agent", digest: "d-ro-1" }],
      unavailable: quiet,
    });
    threads.unshift(t);
    const list: FyrEvent[] = [];
    let s = 0;
    const T = now - 50 * 60_000;
    const e = (type: string, data: unknown) => list.push(ev(++s, T + s * 20_000, "t_jumps", type, data));
    const asks = ["Move the search index to the new cluster.", "Which mapping does the new cluster use?", "Keep the old analyzers.", "Go ahead with the reindex.", "How long did the reindex take?", "Write it up in the runbook."];
    const para = (i: number) => Array.from({ length: 4 }, (_, k) => `Step ${i + 1}.${k + 1}: the index has its shards on three nodes, and the copy keeps the old one serving until the alias moves.`).join("\n\n");
    asks.forEach((text, i) => {
      e("user", { text, images: 0 });
      e("run.started", {});
      for (let k = 0; k < 3; k++) {
        e("msg", toolUse(`j${i}-${k}`, k === 1 ? "Bash" : "Read", k === 1 ? { command: "searchctl status" } : { file_path: `deploy/search/cluster-${k}.yaml` }));
        e("msg", toolResult(`j${i}-${k}`));
        if (k === 0) e("msg", assistantText("Checking the cluster next."));
      }
      // A step after the calls, so each run keeps a stretch that folds beside its messages (V0.runs-fold).
      e("effect.result", { action: "cache.clear", ok: true, text: "Cleared the status cache" });
      e("msg", assistantText(para(i)));
      if (i === 2 && !MOCK_SINCE) e("run.requested", { on: "thread", action: "ro-1" });
      e("run.ended", { failure: null, interrupted: false, durationMs: 60_000 });
    });
    if (MOCK_SINCE) {
      const looked = T + s * 20_000 + 10_000;
      e("run.started", {});
      e("msg", assistantText("The runbook has a new section on the cluster move: the freeze, the reindex and the alias swap."));
      e("msg", toolUse("j-since", "Bash", { command: "gh pr create --fill" }));
      e("msg", toolResult("j-since"));
      e("msg", assistantText("Opened #851 with the runbook. CI fails on the link check; I am fixing the two dead links."));
      e("msg", assistantText("Pushed the fix to #851; waiting for CI."));
      e("run.ended", { failure: null, interrupted: false, durationMs: 60_000 });
      const at = (ms: number) => new Date(ms).toISOString();
      t.view = { seenAt: at(looked) };
      // Nothing waits in the dock: over a docked card the block stays away (V0.owner-words).
      t.offers = [];
      t.attention = { state: "blocked", section: "needs", reason: "CI failed", group: "unblock", word: "CI failed" };
      t.changes = [
        {
          id: "c_since1", key: "pr:acme/ops#848", kind: "code", title: "Freeze the old cluster before a reindex", phase: "landed", phaseBy: "observed",
          pr: { url: "https://github.com/acme/ops/pull/848", repo: "acme/ops", number: 848, state: "MERGED", checks: "pass", mergedAt: at(looked + 40_000) },
          createdAt: at(T), updatedAt: at(looked + 40_000), touchedAt: at(looked + 40_000),
        },
        {
          id: "c_since2", key: "pr:acme/ops#851", kind: "code", title: "Runbook: moving the search index", phase: "review", phaseBy: "observed",
          pr: { url: "https://github.com/acme/ops/pull/851", repo: "acme/ops", number: 851, state: "OPEN", checks: "fail" },
          createdAt: at(looked + 60_000), updatedAt: at(looked + 100_000), touchedAt: at(looked + 100_000),
        },
      ];
    }
    events.t_jumps = list;
  }
  events.t_babysit = [
    ...events.t_babysit,
    ev(events.t_babysit.length + 1, now - 2 * 60_000, "t_babysit", "user", { text: "The map tests pass on map-perf now. Rebase on it before you merge #4170.", from: "t_mapperf" }),
  ];
  return { threads, events };
}

/** V0.settle-keeps-wake: a wake-up that stays armed on a settled thread, as the host sends it. */
/** V0.delivery-row: the settled threads' deliveries, one of every kind (Delivery, V0.delivered). */
const SETTLED_DELIVERY: (Delivery | undefined)[] = [
  { kind: "merged", ref: "PR #1188", proof: "landed" },
  { kind: "pushed", ref: "3f9c2ab1d", proof: "3f9c2ab on origin/main" },
  { kind: "ran", ref: "run-install", proof: "exit 0" },
  { kind: "wrote", ref: "docs/notes.md", proof: "1.2 kB" },
  { kind: "handoff", ref: "t_poly" },
  { kind: "sent", ref: "https://github.com/acme/web/issues/12" },
  { kind: "answered" },
  { kind: "cancelled" },
];

function settledWake(now: number): Pick<ThreadDTO, "wakes" | "waits"> {
  const d = new Date(now);
  d.setDate(d.getDate() + 3);
  d.setHours(9, 0, 0, 0);
  const at = iso(d.getTime());
  return { wakes: [{ rule: "w_release", at, note: "Check that the release went out" }], waits: [{ rule: "w_release", text: `wakes ${d.getDate()} ${d.toLocaleString("en-GB", { month: "short" })} 09:00`, at }] };
}
