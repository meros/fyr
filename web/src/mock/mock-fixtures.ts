// The thread fixtures of ?mock=1 (the full stress set) and ?mock=2 (sparse: empty sections), the helpers that
// make a thread and a task, and &many's padding.

import type { Change } from "../state/types/change.ts";
import type { FyrEvent } from "../state/types/events.ts";
import type { TaskDTO, ThreadDTO } from "../state/types/thread.ts";
import { LONG_PROJECT, mockParam } from "./mock-util.ts";
import { LONG_BRANCH, LONG_TITLE, LONG_URL, askDecision, askEvents, assistantText, ev, iso, mergeFlowEvents, previewEvents, simpleEvents, tallEvents } from "./mock-events.ts";

export interface Fixture {
  threads: ThreadDTO[];
  events: Record<string, FyrEvent[]>;
}

export function base(id: string, title: string, now: number, ageMin: number, extra: Partial<ThreadDTO>): ThreadDTO {
  const at = iso(now - ageMin * 60_000);
  return {
    id,
    title,
    cwd: `/home/owner/src/${extra.project ?? "acme/web"}`,
    project: "acme/web",
    profile: "claude",
    model: "claude-opus-5-5",
    sessionId: `sess-${id}`,
    // V0.usage-ledger: every mock thread has counted tokens, so the layout test sees the header chip at its widest
    usage: { input: 120, output: 48_000, thinking: 9_000, cacheRead: 3_400_000, cacheWrite1h: 210_000, total: 3_658_120 },
    createdAt: iso(now - (ageMin + 30) * 60_000),
    updatedAt: at,
    running: false,
    runStartedAt: null,
    activity: "",
    subagents: 0,
    activityAt: at,
    summary: "",
    failure: null,
    decisions: [],
    pr: null,
    settledAt: null,
    archivedAt: null,
    settleWhenDone: false,
    settleWhenMerged: false,
    attention: { state: "seen", section: "seen", reason: "" },
    view: { seenAt: null, snoozeUntil: null },
    unavailable: extra.running ? {} : { "thread.snoozeWhenDone": "Nothing is working", "thread.settleWhenDone": "Nothing to wait for" },
    ...extra,
  };
}

export function task(id: string, description: string, status: TaskDTO["status"], now: number, startedMin: number, extra: Partial<TaskDTO> = {}): TaskDTO {
  return { id, description, type: "local_agent", status, activity: "", summary: "", toolUses: 0, tokens: 0, startedAt: iso(now - startedMin * 60_000), updatedAt: iso(now - Math.max(0, startedMin - 1) * 60_000), ...extra };
}

export const NOT_RUNNING = { "thread.interrupt": "No run is going", "thread.retry": "Nothing failed", "thread.snoozeWhenDone": "Nothing is working", "thread.settleWhenDone": "Nothing to wait for" };

export function fullFixture(now: number): Fixture {
  const threads: ThreadDTO[] = [];
  const events: Record<string, FyrEvent[]> = {};
  const add = (t: ThreadDTO, evs?: FyrEvent[]) => {
    threads.push(t);
    events[t.id] = evs ?? simpleEvents(t.id, now, `Work on: ${t.title}`, t.summary || "Done.", t.failure);
  };

  add(
    base("t_ask", "Fix map lasso on mobile", now, 2, {
      tasks: [
        task("k1", LONG_TITLE, "running", now, 14, { activity: "Bash yarn playwright test --project=mobile-safari " + LONG_BRANCH, toolUses: 9999, tokens: 12_345_678 }),
        task("k2", "Explore sheet gestures", "running", now, 3, { activity: "Read src/ui/Sheet.tsx", toolUses: 14, tokens: 143_218, toolUseId: "tu2" }),
        task("k3", "Check iPad popover", "completed", now, 20, { summary: "The popover already closes on swipe down.", toolUses: 6, tokens: 41_000 }),
        task("k4", "Run the visual diff", "failed", now, 25, { summary: "Playwright could not start: no display", toolUses: 2, tokens: 3_100 }),
        task("k5", "Översätt felmeddelanden", "stopped", now, 40, { activity: "Edit src/i18n/sv.json", toolUses: 1, tokens: 900 }),
      ],
      attention: { state: "asking", section: "needs", reason: "2 questions", group: "answer" },
      decisions: [askDecision(now)],
      summary: "The lasso no longer closes the sheet.",
      pr: { url: "https://github.com/acme/web/pull/1234", repo: "acme/web", number: 1234, state: "OPEN", checks: "pass", review: "", conflict: false },
      unavailable: { ...NOT_RUNNING, "thread.settle": "A question is open" },
    }),
    askEvents("t_ask", now),
  );
  add(
    base("t_fail", "Speed up e2e suite", now, 9, {
      attention: { state: "failed", section: "needs", reason: "API error", group: "unblock" },
      failure: { class: "api", message: "API error 529: overloaded, stopped after 14 min", at: iso(now - 9 * 60_000) },
      unavailable: { "thread.interrupt": "No run is going" },
    }),
  );
  add(
    base("t_block", "Listing cards v2", now, 21, {
      attention: { state: "blocked", section: "needs", reason: "CI failed", group: "unblock", word: "CI failed" },
      summary: "lint: 2 errors in CardGrid.tsx",
      pr: { url: "https://github.com/acme/web/pull/88", repo: "acme/web", number: 88, state: "OPEN", checks: "fail", conflict: false },
      unavailable: NOT_RUNNING,
    }),
  );
  const approvalKind = mockParam("approval") ?? "";
  add(
    base("t_approval", LONG_TITLE, now, 4, {
      project: LONG_PROJECT,
      attention: { state: "asking", section: "needs", reason: "Approval", group: "approve" },
      decisions: [
        approvalKind === "offer"
          ? {
              id: "d_appr",
              kind: "approval",
              createdAt: iso(now - 4 * 60_000),
              agent: "",
              tool: "mcp__fyr__offer_action",
              input: {
                id: "write-adr",
                label: "Write ADR and spec",
                on: "thread",
                prompt:
                  "Write an architecture decision record in docs/decisions/ and a spec change note for the per-project approval design we discussed, including lightweight model defaults, timeout handling, fallback rules when a check is uncertain, and how a declined card reads in the inbox once the agent moves on.",
              },
            }
          : approvalKind === "rule"
            ? {
                // V0.approval-rule-suggest: an escalated approval of a shape the owner allowed five times in a row
                id: "d_appr",
                kind: "approval",
                createdAt: iso(now - 4 * 60_000),
                agent: "",
                tool: "Bash",
                input: { command: "cd /home/owner/src/acme/web/.claude/worktrees/search-v2 && gh-local-mark review '{\"pr\":4170,\"result\":\"pass\"}'", cwd: "/home/owner/src/acme/web" },
                judgeNote: "self-attested review result that could gate merge",
                shape: { key: "gh-local-mark review", rule: "Allow `gh-local-mark review` with any further arguments when it runs alone, optionally after one `cd` into the thread's folder or one of its worktrees (nothing else chained, piped or redirected), only inside the sandbox." },
              }
            : {
              id: "d_appr",
              kind: "approval",
              createdAt: iso(now - 4 * 60_000),
              agent: "",
              tool: "Bash",
              input: { command: "terraform apply -auto-approve -target=module.opensearch " + LONG_BRANCH, cwd: "/home/owner/src/" + LONG_PROJECT },
            },
      ],
      unavailable: { ...NOT_RUNNING, "thread.settle": "A question is open" },
    }),
  );
  add(
    base("t_update", "Ship the Changes tab and the hardening", now, 3, {
      project: "Fyr",
      attention: { state: "asking", section: "needs", reason: "Update Fyr", group: "approve" },
      decisions: [
        {
          id: "d_upd",
          kind: "effect",
          createdAt: iso(now - 3 * 60_000),
          agent: "",
          effect: { action: "fyr.deploy", args: { dir: "/home/owner/git/fyr-deploy" }, reason: "Hardening (no more blank screens, no backwards deploys), the Changes tab and the UI polish batch; every test passes." },
        },
      ],
      unavailable: { ...NOT_RUNNING, "thread.settle": "A question is open" },
    }),
  );
  add(
    base("t_effect", "Åtgärda översättningar för sökfältet på ändringssidan", now, 6, {
      project: "acme/web",
      attention: { state: "asking", section: "needs", reason: "Merge", group: "approve" },
      decisions: [
        {
          id: "d_eff",
          kind: "effect",
          createdAt: iso(now - 6 * 60_000),
          agent: "",
          effect: { action: "pr.merge", args: { pr: "https://github.com/acme/web/pull/4170", method: "squash" }, reason: "CI is green and the review is approved; the översättningar are verified." },
        },
      ],
      pr: { url: "https://github.com/acme/web/pull/4170", repo: "acme/web", number: 4170, state: "OPEN", checks: "pass", review: "APPROVED", conflict: false },
      unavailable: { ...NOT_RUNNING, "thread.settle": "A question is open" },
    }),
  );
  add(
    base("t_done", "Triage sprint issues", now, 60, {
      project: "acme/ops",
      attention: { state: "blocked", section: "needs", reason: "Placement rows load in one read: Merge", group: "approve", word: "Merge", subject: "Placement rows load in one read" }, // V0.101: the host computes it from the Ready change below
      summary: "Filed 6 issues, closed 2 duplicates",
      unavailable: NOT_RUNNING,
    }),
  );
  // V0.pr-switcher-height: a thread that opened a stack of PRs across two repositories. The PR tab reads "PRs (3)" and
  // its switcher, open first, picks which PR the tab shows; each PR's long body makes the tab scroll on a phone.
  add(
    base("t_stack", "Ship the search index in four steps", now, 14, {
      project: "acme/api",
      branch: "stack/7203",
      summary: "Step 4 of 4 pushed; three PRs wait in their stack.",
      unavailable: NOT_RUNNING,
      changes: [
        {
          id: "c_stack1", key: "pr:acme/api#7200", kind: "code", title: "Search index: read in batches", targets: ["repo:github.com/acme/api"], phase: "landed", phaseBy: "observed",
          pr: { url: "https://github.com/acme/api/pull/7200", repo: "acme/api", number: 7200, state: "MERGED", checks: "pass" },
          evidence: [{ kind: "pr", url: "https://github.com/acme/api/pull/7200", title: "#7200" }],
          createdAt: iso(now - 300 * 60_000), updatedAt: iso(now - 200 * 60_000), done: { at: iso(now - 200 * 60_000), by: "observed", reason: "merged" },
        },
        {
          id: "c_stack2", key: "pr:acme/api#7201", kind: "code", title: "Search index: one write per batch", targets: ["repo:github.com/acme/api"], phase: "review", phaseBy: "observed",
          pr: { url: "https://github.com/acme/api/pull/7201", repo: "acme/api", number: 7201, state: "OPEN", checks: "pass", review: "APPROVED", mergeState: "CLEAN" },
          evidence: [{ kind: "pr", url: "https://github.com/acme/api/pull/7201", title: "#7201" }],
          createdAt: iso(now - 180 * 60_000), updatedAt: iso(now - 40 * 60_000),
        },
        {
          id: "c_stack3", key: "pr:acme/stack#7202", kind: "code", title: "Search index: retry a failed batch", targets: ["repo:github.com/acme/stack"], phase: "review", phaseBy: "observed",
          pr: { url: "https://github.com/acme/stack/pull/7202", repo: "acme/stack", number: 7202, state: "OPEN", checks: "pending" },
          evidence: [{ kind: "pr", url: "https://github.com/acme/stack/pull/7202", title: "#7202" }],
          createdAt: iso(now - 120 * 60_000), updatedAt: iso(now - 6 * 60_000),
        },
        {
          id: "c_stack4", key: "pr:acme/stack#7203", kind: "code", title: "Search index: the nightly switch", targets: ["repo:github.com/acme/stack"], phase: "review", phaseBy: "observed",
          pr: { url: "https://github.com/acme/stack/pull/7203", repo: "acme/stack", number: 7203, state: "OPEN", checks: "pass", review: "REVIEW_REQUIRED", mergeState: "BLOCKED" },
          evidence: [{ kind: "pr", url: "https://github.com/acme/stack/pull/7203", title: "#7203" }],
          createdAt: iso(now - 60 * 60_000), updatedAt: iso(now - 12 * 60_000),
        },
      ],
    }),
  );
  // V0.73 (2): the owner's phone screen: six changes, five of them ended, a missing main PR, 20 finished agents and a
  // git checkout without a diff. The diff section must flow after the cards (it was drawn over the last two).
  {
    const at = (min: number) => iso(now - min * 60_000);
    const deploy = (n: number, title: string, rev: string, summary: string): Change => ({
      id: `c_dep${n}`, key: `host:fyr deploy ${n}`, kind: "host", title, targets: ["host:fyr"], phase: "abandoned", phaseBy: "owner",
      revisions: [{ id: rev, summary, by: "agent", at: at(60 * n) }], createdAt: at(60 * n + 5), updatedAt: at(60 * n), done: { at: at(60 * n), by: "owner", reason: "abandoned" },
    });
    add(
      base("t_ended", "Fyr: review, plan and Solid core", now, 3, {
        project: "fyr",
        branch: "main",
        attention: { state: "done", section: "seen", reason: "" },
        summary: "Created a worktree for V0.73.",
        pr: { url: "https://github.com/acme/app/pull/88", repo: "acme/app", number: 88, state: "MISSING", checks: "none", conflict: false },
        tasks: Array.from({ length: 20 }, (_, i) => task(`te${i}`, `Solid core worker ${i + 1}`, "completed", now, 40 - i, { summary: "Done.", toolUses: 12, tokens: 40_000 })),
        changes: [
          deploy(1, "Deploy V0.72 on top of the running build (main 4302001)", "4302001", "V0.72 on top of the running build 98b15a2"),
          deploy(2, "Deploy Solid core part 2 (main ef103c7) with the layout test", "98b15a2", "Solid core complete (#48, #49) plus the layout test at about 42 s instead of 284 s; the pending request builds this"),
          deploy(3, "Deploy the review and cleanup merge with fifteen bug fixes", "0d4d81c", "15 bug fixes, safe cleanup, V0.67 one snooze list, plan docs"),
          deploy(4, "Deploy Solid core part 1 (main f8f97d8) plus a test fix", "a9a8ec0", "f8f97d8 plus a test fix: TestMergeOneGuard failed the deploy's make test under load"),
          {
            id: "c_app88", key: "pr:acme/app#88", kind: "code", title: "acme/app#88", targets: ["repo:github.com/acme/app"], phase: "abandoned", phaseBy: "observed", label: "the PR does not exist on GitHub",
            evidence: [{ kind: "pr", url: "https://github.com/acme/app/pull/88", title: "#88" }], createdAt: at(400), updatedAt: at(300), done: { at: at(300), by: "observed", reason: "abandoned" },
          },
          {
            id: "c_v073", key: "branch:v073-live-upkeep", kind: "code", title: "A live change needs no upkeep (V0.73)", branch: "v073-live-upkeep", phase: "working", phaseBy: "agent",
            revisions: [{ id: "262ec20", summary: "A live change needs no upkeep", by: "agent", at: at(4) }], createdAt: at(30), updatedAt: at(4),
          },
        ],
        unavailable: NOT_RUNNING,
      }),
    );
  }
  // V0.37: a thread with a live view; the log has an earlier press from the view.
  {
    const st = { headline: "E2e green on mobile; PR not opened yet", steps: [{ label: "Reproduce", state: "done" }, { label: "Fix the lasso", state: "done" }, { label: "E2e on mobile", state: "done" }, { label: "Open the PR", state: "now" }], next: "Open the PR when you say so" };
    const at = iso(now - 12 * 60_000);
    const evs = simpleEvents("t_view", now, "Fix the lasso on mobile and keep a live view", "Fixed; the mobile e2e run is green.");
    let s = evs.length;
    evs.push(
      ev(++s, now - 20 * 60_000, "t_view", "view.published", { pageId: "pv_view", state: st }),
      ev(++s, now - 14 * 60_000, "t_view", "user", { id: "m_v1", text: "Run the e2e suite again", from: "view" }),
      ev(++s, now - 14 * 60_000, "t_view", "message.state", { id: "m_v1", state: "read" }),
      ev(++s, now - 13 * 60_000, "t_view", "msg", assistantText("The mobile e2e run is green: 48 passed.")),
    );
    add(
      base("t_view", "Lasso fix with a live view", now, 12, {
        attention: { state: "done", section: "seen", reason: "" },
        summary: "The mobile e2e run is green: 48 passed.",
        liveView: true,
        live: { pageId: "pv_view", state: st, updatedAt: at, checkedAt: at, headline: st.headline },
        unavailable: NOT_RUNNING,
      }),
      evs,
    );
  }
  add(
    base("t_fix", "Fix", now, 75, {
      project: LONG_PROJECT,
      attention: { state: "done", section: "seen", reason: "" },
      summary: "Pushed " + LONG_BRANCH + " and opened " + LONG_URL,
      pr: { url: "https://github.com/acme/infra/pull/9999", repo: "acme/infra", number: 9999, state: "OPEN", checks: "pending", conflict: true },
      unavailable: NOT_RUNNING,
    }),
  );

  const working: [string, string, string, number, number][] = [
    ["t_w1", "Babysit PR #4170", "Bash git rebase origin/main", 0, 3],
    ["t_w2", "Map perf", "Bash yarn vitest src/map", 2, 12],
    ["t_w3", LONG_TITLE, "Read src/index/build.rs", 1, 22],
    ["t_w4", "Sök på svenska: å, ä och ö i rubriker", "Edit src/i18n/sv.json", 0, 30],
  ];
  for (const [id, title, act, subs, min] of working) {
    add(
      base(id, title, now, 0.2, {
        running: true,
        runStartedAt: iso(now - min * 60_000),
        activity: act,
        subagents: subs,
        // V0.agent-plan: the agent's own steps
        ...(id === "t_w2"
          ? {
              plan: [
                { text: "Profile the map render on a long listing", status: "done" as const },
                { text: "Memoize the marker layer", status: "done" as const },
                { text: "Running the map tests", status: "active" as const },
                { text: "Compare frame times before and after", status: "pending" as const },
                { text: "Open the PR", status: "pending" as const },
              ],
            }
          : {}),
        attention: { state: "working", section: "working", reason: "" },
        unavailable: { "thread.retry": "Nothing failed", "thread.markUnseen": "A run is going" },
      }),
    );
  }
  add(
    base("t_wait", "Översätt appen till svenska och verifiera alla skärmar", now, 0.5, {
      running: false,
      runStartedAt: null,
      attention: { state: "waiting", section: "working", reason: "2 agents" },
      tasks: [
        task("w1", "Design mobile translation", "running", now, 18, { activity: "Running build", toolUses: 14, tokens: 143_218 }),
        task("w2", LONG_TITLE, "running", now, 7, { activity: "Read src/i18n/sv.json", toolUses: 9999, tokens: 2_400_000 }),
        task("w3", "Collect strings", "completed", now, 30, { summary: "412 strings in 31 files", toolUses: 22, tokens: 88_000 }),
      ],
      unavailable: { "thread.retry": "Nothing failed", "thread.interrupt": "No run is going" },
    }),
  );

  add(
    base("t_s1", "Lasso polygon perf", now, 40, {
      summary: "Merged; the polygon is simplified before hit-testing.",
      pr: { url: "https://github.com/acme/web/pull/1201", repo: "acme/web", number: 1201, state: "MERGED", checks: "pass", conflict: false },
      unavailable: NOT_RUNNING,
    }),
    mergeFlowEvents("t_s1", now),
  );
  // V0.43: an open PR that is ready to merge (the PR tab's Merge dialog).
  add(
    base("t_s2", "Nix flake update", now, 115, {
      project: "dotfiles",
      summary: "Updated nixpkgs to 26.05.",
      branch: "chore/flake-update",
      pr: { url: "https://github.com/meros/dotfiles/pull/57", repo: "meros/dotfiles", number: 57, state: "OPEN", checks: "pass", review: "APPROVED", conflict: false },
      unavailable: NOT_RUNNING,
    }),
  );
  // V0.55: a thread with no project offers New project from its folder.
  add(
    base("t_s4", "Sketch the lasso tool", now, 320, {
      project: "",
      cwd: "/home/owner/src/lasso-app",
      summary: "Drew a first lasso over the map.",
      unavailable: NOT_RUNNING,
    }),
  );
  add(base("t_s3", "Rensa gamla grenar i förrådet", now, 300, { project: LONG_PROJECT, summary: "Tog bort 14 grenar; två är kvar för att de har öppna PR.", unavailable: NOT_RUNNING }));

  add(
    base("t_z1", "Follow up on Stripe webhook retries", now, 200, {
      attention: { state: "snoozed", section: "snoozed", reason: "until tomorrow 06:00" },
      view: { seenAt: null, snoozeUntil: iso(now + 20 * 3600_000) },
      unavailable: NOT_RUNNING,
    }),
  );
  add(
    base("t_z3", "Refactor the billing importer", now, 120, {
      attention: { state: "snoozed", section: "snoozed", reason: "until work is done" },
      running: true,
      view: { seenAt: null, snoozeUntil: iso(now + 22 * 3600_000), snoozeWhenDone: true },
    }),
  );
  add(
    base("t_z2", "Check deploy on Monday", now, 500, {
      project: "acme/ops",
      attention: { state: "snoozed", section: "snoozed", reason: "until Monday 06:00" },
      view: { seenAt: null, snoozeUntil: iso(now + 72 * 3600_000) },
      unavailable: NOT_RUNNING,
    }),
  );
  add(
    base("t_arch", "Archived thread", now, 900, {
      attention: { state: "archived", section: "archived", reason: "" },
      archivedAt: iso(now - 800 * 60_000),
      unavailable: NOT_RUNNING,
    }),
  );

  // 9999 settled threads: the count and the long list.
  for (let i = 0; i < 9999; i++) {
    const t = base(`t_set${i}`, i % 7 === 0 ? `Settled thread ${i} – ändrade översättningar` : `Settled thread ${i}`, now, 30 + i * 0.14, {
      project: i % 3 === 0 ? "acme/web" : "acme/api",
      attention: { state: "settled", section: "settled", reason: "" },
      settledAt: iso(now - (30 + i * 0.14) * 60_000),
      summary: "Settled.",
      unavailable: { ...NOT_RUNNING, "thread.settle": "Already settled" },
    });
    threads.push(t);
  }

  events.t_w3 = [...events.t_w3, ...previewEvents("t_w3", events.t_w3.length, now, true)];
  // V0.22 in the stress set: a long-titled parent, and a message from it.
  for (const t of threads) if (t.id === "t_w2") t.parent = "t_w3";
  events.t_w2 = [...events.t_w2, ev(events.t_w2.length + 1, now - 60_000, "t_w2", "user", { text: "Use the new index for the map tiles; " + LONG_URL, from: "t_w3" })];

  // V0.59, V0.60: changes that are not a PR, with actions, on one thread.
  const ops = threads.find((x) => x.id === "t_done");
  if (ops) {
    const iso = (min: number) => new Date(now - min * 60_000).toISOString();
    const dg = (s: string) => s.length.toString(16).padStart(16, "0");
    ops.changes = [
      // V0.65: the code change of the mock branch; its revision summaries show above the files.
      {
        id: "c_lasso", key: "branch:fix/map-lasso-mobile", kind: "code", title: "Lasso works on mobile", branch: "fix/map-lasso-mobile", phase: "working", phaseBy: "agent",
        revisions: [
          { id: "3f2a9c1", summary: "Lasso selects on touch; render skips features out of view", by: "agent", at: iso(200) },
          { id: "51d0aa3", summary: "Map tests for 20 render cases", by: "agent", at: iso(185) },
          { id: "7be1c0d", summary: "Optional cluster tier and warm nodes in the search module; thicker stroke for selected features", by: "agent", at: iso(20) },
        ],
        createdAt: iso(210), updatedAt: iso(20),
      },
      // V0.changes-code-only (4): changes that are not code, as an old record holds them: Fyr ended them at load, and
      // they stand under Done here.
      {
        id: "c_scale", key: "k8s:prod/api replicas", kind: "infra", title: "Raise api replicas to 4", targets: ["k8s:gke-prod/api"], phase: "abandoned", phaseBy: "observed", label: "Fyr no longer tracks changes that are not code",
        revisions: [{ id: "sha256:9f2c41d07aa1", summary: "replicas 2 → 4, readiness probe 5 s", by: "agent", at: iso(70) }],
        evidence: [{ kind: "log", url: "https://console.cloud.google.com/logs", title: "pod logs" }],
        createdAt: iso(80), updatedAt: iso(62), done: { at: iso(62), by: "observed", reason: "abandoned" },
      },
      {
        id: "c_runbook", key: "doc:runbook", kind: "doc", title: "Runbook for api scaling", phase: "abandoned", phaseBy: "observed", label: "Fyr no longer tracks changes that are not code",
        evidence: [{ kind: "doc", url: "https://docs.example/runbook", title: "draft" }],
        createdAt: iso(50), updatedAt: iso(40), done: { at: iso(40), by: "observed", reason: "abandoned" },
      },
      // V0.66: a PR whose checks fail, with annotations on the diff lines, and a merged PR that GitHub deployed.
      {
        id: "c_lasso", key: "pr:acme/web#4123", kind: "code", title: "Map: draw only visible features", branch: "fix/map-lasso-mobile", targets: ["repo:github.com/acme/web"],
        phase: "review", phaseBy: "observed",
        conditions: [{ type: "checks", status: "fail", reason: "CI failed", source: "observed", at: iso(20) }],
        need: { cause: "failure", text: "CI failed", head: "93a7e57c1d2b3a4f5e6d7c8b9a0f1e2d3c4b5a69" },
        evidence: [{ kind: "pr", url: "https://github.com/acme/web/pull/4123", title: "#4123" }],
        annotations: [
          { path: "web/src/map/render.ts", line: 44, level: "failure", title: "no-undef", message: "'stats' is not defined.", check: "lint" },
          { path: "web/src/map/render.ts", line: 210, level: "warning", message: "Function renderMap has a complexity of 14. Maximum allowed is 12.", check: "lint" },
          { path: "web/test/map.test.ts", line: 7, endLine: 9, level: "failure", message: "Snapshot `map case 7` mismatched\n- 3 features\n+ 2 features", check: "test" },
        ],
        createdAt: iso(40), updatedAt: iso(20),
      },
      {
        id: "c_cal", key: "pr:acme/web#4100", kind: "code", title: "Refactor booking calendar", targets: ["repo:github.com/acme/web"], phase: "live", phaseBy: "observed",
        conditions: [
          { type: "checks", status: "ok", source: "observed", at: iso(300) },
          { type: "deploy:staging", status: "ok", source: "observed", at: iso(200) },
          { type: "deploy", status: "ok", source: "observed", at: iso(180) },
        ],
        evidence: [
          { kind: "pr", url: "https://github.com/acme/web/pull/4100", title: "#4100" },
          { kind: "deployment", url: "https://example.com", title: "production" },
        ],
        createdAt: iso(600), updatedAt: iso(180), done: { at: iso(180), by: "observed", reason: "live" }, // V0.98
      },
      // V0.136: the agent asked to merge while CI runs; the ask is held, the card says so, and nobody is asked yet.
      {
        id: "c_nightly", key: "pr:acme/collector#846", kind: "code", title: "fix(nightly): run every source and alarm on a short night", targets: ["repo:github.com/acme/collector"],
        phase: "review", phaseBy: "observed",
        need: { cause: "waiting", ask: "d_nightly", action: "pr.merge", head: "7333251aa0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5", text: "Waiting for CI: 3 of 5 checks done", muted: true },
        pr: { url: "https://github.com/acme/collector/pull/846", repo: "acme/collector", number: 846, state: "OPEN", checks: "pending", head: "7333251aa0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5", mergeState: "BLOCKED" },
        conditions: [{ type: "checks", status: "pending", source: "observed", at: iso(3) }],
        evidence: [{ kind: "pr", url: "https://github.com/acme/collector/pull/846", title: "#846" }],
        createdAt: iso(8), updatedAt: iso(3),
      },
      // V0.97: a green PR the host reads as ready to merge; its Merge names the head, and Merge all green takes it.
      {
        id: "c_rows", key: "pr:acme/web#4131", kind: "code", title: "Placement rows load in one read", targets: ["repo:github.com/acme/web"],
        phase: "review", phaseBy: "observed", ready: "Merge", need: { cause: "ready", text: "Merge", head: "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678" },
        pr: { url: "https://github.com/acme/web/pull/4131", repo: "acme/web", number: 4131, state: "OPEN", checks: "pass", review: "APPROVED", head: "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678", mergeState: "CLEAN" },
        conditions: [{ type: "checks", status: "ok", source: "observed", at: iso(30) }],
        evidence: [{ kind: "pr", url: "https://github.com/acme/web/pull/4131", title: "#4131" }],
        offers: [{ id: "fyr.merge", label: "Merge", run: "fyr", effect: "pr.merge", primary: true, by: "observed", digest: dg("fyr.merge") }],
        createdAt: iso(60), updatedAt: iso(30),
      },
      // V0.sensitive-pr: a green promotion the agent marked sensitive: its reason with a lock (V0.board-view), a confirm on Merge, not in Merge all green.
      {
        id: "c_promote", key: "pr:acme/deploy#212", kind: "code", title: "Promote 2026.11.22 to production", targets: ["repo:github.com/acme/deploy"],
        phase: "review", phaseBy: "observed", ready: "Merge", need: { cause: "ready", text: "Merge", head: "e5f60718293a4b5c6d7e8f9012345678a1b2c3d4" },
        sensitive: "promotes to production",
        pr: { url: "https://github.com/acme/deploy/pull/212", repo: "acme/deploy", number: 212, state: "OPEN", checks: "pass", head: "e5f60718293a4b5c6d7e8f9012345678a1b2c3d4", mergeState: "CLEAN" },
        conditions: [{ type: "checks", status: "ok", source: "observed", at: iso(20) }],
        evidence: [{ kind: "pr", url: "https://github.com/acme/deploy/pull/212", title: "#212" }],
        offers: [{ id: "fyr.merge", label: "Merge", run: "fyr", effect: "pr.merge", primary: true, by: "observed", digest: dg("fyr.merge") }],
        createdAt: iso(50), updatedAt: iso(20),
      },
    ];
    // V0.68: a script in a scratch folder, as on the owner's phone: its confirmation shortens the paths.
    const scratch = "/home/owner/.local/share/fyr/scratch/20261115-130828-find-the-acme-claude-long-term-token";
    ops.offers = [
      { id: "smoke", on: "thread", label: "Run smoke tests", run: "script", argv: ["make", "smoke"], by: "agent", digest: dg("smoke") },
      { id: "token", on: "thread", label: "Set the Acme token", run: "script", argv: ["bash", `${scratch}/set-acme-token.sh`], cwd: scratch, by: "agent", digest: dg("token") },
    ];
  }
  return { threads, events };
}

export function sparseFixture(now: number): Fixture {
  const threads = [
    base("t_only", "Nix flake update", now, 30, { project: "dotfiles", summary: "Updated nixpkgs.", unavailable: NOT_RUNNING }),
    base("t_set", "Old work", now, 200, { attention: { state: "settled", section: "settled", reason: "" }, unavailable: NOT_RUNNING }),
  ];
  const events: Record<string, FyrEvent[]> = {};
  for (const t of threads) events[t.id] = simpleEvents(t.id, now, "Update the flake", "Updated nixpkgs.");
  return { threads, events };
}


export function withMany(fx: Fixture, n: number, tall = 0, now = Date.now()): Fixture {
  const open = (t: ThreadDTO) => !t.settledAt && !t.archivedAt && !t.shelvedAt && !t.view?.snoozeUntil;
  const base = fx.threads.filter((t) => open(t) && !t.decisions?.length);
  if (!n || !base.length) return fx;
  const more: ThreadDTO[] = [];
  for (let i = 0, have = fx.threads.filter(open).length; have + more.length < n; i++) {
    const t = base[i % base.length];
    more.push({ ...t, id: `${t.id}_m${i}`, title: `${t.title ?? "Thread"} (${i})` });
  }
  if (!tall) return { ...fx, threads: [...fx.threads, ...more] };
  // V0.fast-thread-switch: &tall gives the padded threads long timelines.
  const events = { ...fx.events };
  for (const t of more) events[t.id] = tallEvents(t.id, now, tall);
  return { ...fx, threads: [...fx.threads, ...more], events };
}
