// V0.merged-card-goes: a PR merged on GitHub: which cards a return reads, what the card says, and a press that is late.
import { test } from "node:test";
import assert from "node:assert/strict";
import type { Api } from "../src/api/contract.ts";
import type { HostId } from "../src/state/hostid.ts";
import type { Thread } from "../src/state/types/thread.ts";
import { dueReads, mergeCards, mergedElsewhere, mergedElsewhereText, mergesEndWell, pressedMerge, READ_GAP_MS, READ_MAX, setMergeWitness } from "../src/features/changes/merged-elsewhere.ts";

const pr = (n: number) => `https://github.com/acme/app/pull/${n}`;
const thread = (id: string, n: number, state = "OPEN", over: Record<string, unknown> = {}): Thread =>
  ({
    id,
    hostId: "h1",
    decisions: state === "OPEN" ? [{ id: `d${n}`, kind: "effect", effect: { action: "pr.merge", args: { pr: pr(n), change: `c${n}` } } }] : [],
    changes: [{ id: `c${n}`, pr: { url: pr(n), number: n, state }, offers: [{ id: "fyr.merge", effect: "pr.merge" }] }],
    ...over,
  }) as unknown as Thread;

test("one card per PR and host, for a merge ask or a PR ready to merge", () => {
  const ready = thread("t3", 3, "OPEN", { decisions: [] });
  ready.changes[0].need = { cause: "ready" };
  const waiting = thread("t4", 4, "OPEN", { decisions: [] });
  waiting.changes[0].need = { cause: "waiting", muted: true };
  const cards = mergeCards([thread("t1", 1), thread("t2", 1), undefined, ready, waiting, thread("t5", 5, "MERGED"), thread("t6", 1, "OPEN", { hostId: "h2" })]);
  assert.deepEqual(cards.map((c) => c.thread), ["t1", "t3", "t6"]);
});

test("a PR is read at most once in the gap, and a card just read by the host is not read when it opens", () => {
  const now = Date.parse("2026-12-29T12:00:00Z");
  const [a] = mergeCards([thread("t1", 1)]);
  assert.equal(dueReads([a], new Map(), now).length, 1);
  assert.equal(dueReads([a], new Map([[a.key, now - READ_GAP_MS + 1]]), now).length, 0);
  assert.equal(dueReads([a], new Map([[a.key, now - READ_GAP_MS]]), now).length, 1);
  const just = { ...a, checkedAt: "2026-12-29T11:59:55Z" };
  assert.equal(dueReads([just], new Map(), now, true).length, 0);
  assert.equal(dueReads([just], new Map(), now).length, 1, "the owner may have merged in those 5 seconds");
  const many = Array.from({ length: 30 }, (_, i) => ({ ...a, key: `k${i}` }));
  assert.equal(dueReads(many, new Map(), now).length, READ_MAX);
});

test("the card says why it no longer waits only when its PR ended", () => {
  const d = thread("t1", 12).decisions[0];
  assert.equal(mergedElsewhere(d, thread("t1", 12)), null, "still asked");
  assert.equal(mergedElsewhere(d, thread("t1", 12, "OPEN", { decisions: [] })), null, "the owner's own press: the merge runs");
  assert.equal(mergedElsewhereText(mergedElsewhere(d, thread("t1", 12, "MERGED"))!), "#12 is already merged on GitHub.");
  assert.equal(mergedElsewhereText(mergedElsewhere(d, thread("t1", 12, "CLOSED"))!), "#12 was closed on GitHub. There is nothing to merge.");
});

test("which commands press a merge", () => {
  const t = thread("t1", 1);
  assert.equal(pressedMerge(t, "thread.answer", { decisionId: "d1", allow: true }), "c1");
  assert.equal(pressedMerge(t, "thread.answer", { decisionId: "d1", allow: false }), undefined);
  assert.equal(pressedMerge(t, "action.run", { on: "c1", action: "fyr.merge" }), "c1");
  assert.equal(pressedMerge(t, "action.run", { on: "c1", action: "other" }), undefined);
  assert.equal(pressedMerge(t, "pr.merge", { pr: pr(1) }), "c1");
  assert.equal(pressedMerge(t, "thread.settle", {}), undefined);
});

async function press(error: string, after: Thread) {
  let now = thread("t1", 12);
  const said: string[] = [];
  let slept = 0;
  setMergeWitness({ thread: () => now, notify: (x) => said.push(x) });
  const api = mergesEndWell({ command: async () => ({ ok: false, error }) } as unknown as Api, async () => {
    if (++slept === 2) now = after; // the host's news comes a moment after its refusal
  });
  const r = await api.command("h1" as HostId, "thread.answer", "t1", { decisionId: "d12", allow: true });
  setMergeWitness(null);
  return { r, said, slept };
}

test("a press on a PR merged meanwhile ends well", async () => {
  for (const error of ["Nothing to answer", 'no open decision "d12"', "The PR is already merged", "The action changed since you saw it; look at it again."]) {
    const { r, said } = await press(error, thread("t1", 12, "MERGED"));
    assert.equal(r.ok, true, error);
    assert.deepEqual(said, ["#12 is already merged on GitHub."]);
  }
});

test("any other refusal stays an error", async () => {
  const conflict = await press("The PR has merge conflicts", thread("t1", 12, "MERGED"));
  assert.equal(conflict.r.ok, false);
  assert.equal(conflict.slept, 0, "and is told at once");
  const open = await press("Nothing to answer", thread("t1", 12));
  assert.equal(open.r.error, "Nothing to answer");
  assert.deepEqual(open.said, []);
});
