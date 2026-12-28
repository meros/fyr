// docs/INFORMATION.md: the rules for what the owner reads, where a test can hold them. Each test names its principle.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { describeEffect } from "../src/app/effects.ts";
import { rowDetail, rowState, stateChip } from "../src/features/inbox/rows.ts";
import { runningLine } from "../src/features/inbox/home.ts";
import { activityBarModel } from "../src/features/thread/activity-bar.ts";
import { agentsSummary, liveLine, workingLine } from "../src/features/thread/tasks.ts";
import { groupSummary } from "../src/features/thread/conversation.ts";
import { decodeGoals, goalLine } from "../src/features/goals/goals.ts";
import { pointLine } from "../src/features/goals/goal-lines.ts";
import { FromThreadMessage } from "../src/features/projects/project-ui.tsx";
import { RunCardAt, RunCards } from "../src/features/thread/runcard-ui.tsx";
import { applySnapshot, initialStore, setConn, stillLoading } from "../src/state/store.ts";
import type { Decision, TaskDTO, Thread } from "../src/state/types/thread.ts";
import type { Offer } from "../src/state/types/change.ts";
import { TH, needsThread, snapshot, thread } from "./helpers.ts";
import { withMount } from "./dom.ts";

const merge = (effect: object = {}): Decision => ({ id: "d1", kind: "effect", effect: { action: "pr.merge", args: { pr: "https://github.com/acme/web/pull/12", head: "a1b2c3d4e5f6", method: "squash" }, ...effect } }) as Decision;

test("principle 2: what a moving thread does is the agent's own line, and only then the tool call that happens to run", () => {
  const t = thread("a", "working", "working", { running: true, said: "Moving the orders to the new table.", activity: "Running tests" });
  assert.equal(workingLine(t), "Moving the orders to the new table.");
  assert.equal(runningLine(t), "Moving the orders to the new table.");
  assert.equal(workingLine({ ...t, said: undefined }), "Running tests");
});

test("principle 3: a merge names no commit on its button; the commit stands in the details", () => {
  const e = describeEffect(merge());
  assert.equal(e.yes, "Merge");
  assert.match(e.happens, /a1b2c3d/);
});

test("principle 4 & 12: a workspace's row puts the subject before the count", () => {
  const q = needsThread("t2", "asking", "answer", { title: "Checkout", decisions: [{ id: "q", kind: "ask", questions: [{ question: "Which store?", options: [] }] } as Decision] });
  const [g] = decodeGoals([{ id: "goal_1", title: "Shop", lead: q.id, section: "needs", needs: { answer: 1, merge: 1 } }], TH);
  assert.equal(goalLine(g, { [q.id]: q }), "Which store? · 1 choice, 1 to merge");
});

test("principle 4: a goal's point says how far its work is, not only that it is not done", () => {
  const [g] = decodeGoals([{ id: "goal_1", title: "Shop", lead: "t1", points: [{ id: "p1", text: "Orders are fast", state: "open", begun: true, landed: 5, work: 7, missing: "2 changes have not landed" }] }], TH);
  assert.deepEqual(pointLine(g, g.points[0], {}, 0), ["5 of 7 changes landed", "2 changes have not landed"]);
});

test("principle 6: helpers that ended leave the strip, also one that failed", () => {
  const task = (status: string): TaskDTO => ({ id: status, description: "Explore", type: "local_agent", status, activity: "", summary: "", toolUses: 0, tokens: 0, startedAt: "", updatedAt: "" }) as TaskDTO;
  assert.equal(activityBarModel(undefined, [task("failed"), task("completed")], false), null);
  assert.ok(activityBarModel(undefined, [task("failed"), task("running")], true));
});

test("principle 7: a command that succeeded is one line with its result; a press opens it; a failed one stays whole", () => {
  const o = { id: "r1", label: "Restart the shop", why: "Restart the shop on the new build", kind: "script", request: true, command: "systemctl restart shop --no-block" } as unknown as Offer;
  const card = (ok: boolean) => {
    const t = thread("a", "seen", "seen", { offers: [o], runs: [{ action: "r1", label: o.label, running: false, ok, exit: ok ? 0 : 3, output: "all good", at: "2026-12-01T10:00:00Z" }] as unknown as Thread["runs"] });
    return h(RunCards.Provider, { value: { t, onRun() {} }, children: h(RunCardAt, { id: "r1" }) });
  };
  withMount(card(true), (m) => {
    assert.match(m.text(), /Restart the shop on the new build.*Succeeded/);
    assert.doesNotMatch(m.text(), /systemctl/);
    m.fire(".runc-anchor", "click");
    assert.match(m.text(), /systemctl restart shop/);
    assert.match(m.text(), /all good/);
  });
  withMount(card(false), (m) => assert.match(m.text(), /systemctl restart shop[\s\S]*Failed[\s\S]*all good/, "the result before the output"));
});

test("principle 9: a finished thread's chip says what it delivered", () => {
  const t = thread("a", "seen", "seen", { settledAt: "2026-12-01T10:00:00Z", settle: { delivery: { kind: "merged", ref: "PR #12" } } } as Partial<Thread>);
  assert.deepEqual(stateChip(t), { word: "Finished", why: "Merged PR #12" });
});

test("principle 10: a message between threads is one line, and one press shows all of it", () => {
  withMount(h(FromThreadMessage, { fromId: "t_x", text: "The schema is on main.\n\nPlease rebase before you go on." }), (m) => {
    assert.match(m.text(), /Another thread.*wrote.*The schema is on main\./);
    assert.doesNotMatch(m.text(), /Please rebase/);
    m.fire(".fth", "click");
    assert.match(m.text(), /Please rebase before you go on\./);
  });
});

test("principle 11: while threads still come, one that is not here is loading, not gone", () => {
  assert.equal(stillLoading(initialStore()), true);
  const live = setConn(initialStore(), "live");
  assert.equal(stillLoading(applySnapshot(live, { ...snapshot({}), filling: true }, 0)), true);
  assert.equal(stillLoading(applySnapshot(live, snapshot({}), 0)), false);
});

test("principle 12: a row asks before it explains", () => {
  const long = "The orders table has two indexes on the same column, and the migration that removes one takes ten minutes on the large shop. Remove the old one now?";
  const t = needsThread("a", "asking", "answer", { decisions: [{ id: "q", kind: "ask", questions: [{ question: long, options: [] }] } as Decision] });
  assert.equal(rowState(t), "1 question");
  assert.ok(rowDetail(t).startsWith("Remove the old one now?"));
});

test("principle 3: a fold says what the agent did with Fyr's own tools, not the tools' names", () => {
  assert.equal(groupSummary([{ name: "mcp__fyr__pr_create" }, { name: "mcp__fyr__change_request" }, { name: "mcp__fyr__thread_send" }, { name: "mcp__fyr__thread_send" }]), "Opened a PR · asked for a merge · messaged another thread 2 times");
});

test("principle 3: Fyr's asks and shows have words too", () => {
  assert.equal(groupSummary([{ name: "mcp__fyr__run_request" }, { name: "mcp__fyr__show" }]), "Asked you to run a command · showed you something");
});

test("principle 8: the command a run waits for is not an agent, nor said twice", () => {
  const cmd = { id: "c1", type: "local_bash", description: "Running a script", status: "running", startedAt: "2026-12-01T10:00:00Z", updatedAt: "2026-12-01T10:00:00Z" } as TaskDTO;
  const t = thread("t_1", "working", "working", { running: true, runStartedAt: "2026-12-01T10:00:00Z", activity: "Running a script", tasks: [cmd] });
  assert.equal(workingLine(t), "Running a script");
  assert.doesNotMatch(liveLine(t, Date.parse("2026-12-01T10:01:00Z")), /agent/);
  assert.equal(activityBarModel(undefined, [cmd], true), null);
  assert.equal(agentsSummary([{ ...cmd, background: true }]), "1 background command", "one left in the background is still named");
});
