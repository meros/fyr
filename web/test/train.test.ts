// SPEC 8.4, V0.merge-train, V0.train-home: a host's merge trains reach the Changes board and the rail's mark.
import { test } from "node:test";
import assert from "node:assert/strict";
import { boardTrains, decodeTrains, liveTrain, memberState, trainMark, trainState } from "../src/features/changes/train.ts";
import { applySnapshot, initialStore, setTrains, viewOf } from "../src/state/store.ts";
import { TH, hid, snapshot } from "./helpers.ts";

const m = (n: number) => ({ pr: `https://github.com/acme/app/pull/${n}`, number: n, head: "a".repeat(40), thread: `t_${n}`, askedAt: "" });
const running = { repo: "acme/app", name: "train-1", members: [m(1), m(2), m(3)], state: "testing", runs: 1, started: "2026-12-01T10:00:00Z", updated: "2026-12-01T10:01:00Z" };
const broke = { ...running, state: "broke", passed: [1, 2], left: [4], culprit: 3, note: "main + #1 #2 #3 fails the gate", runs: 3, updated: "2026-12-01T10:30:00Z" };

test("a host's trains are named by the host, from its state or a frame", () => {
  const [t] = decodeTrains([running], "desk");
  assert.equal(t.host, "desk");
  assert.deepEqual(t.members.map((x) => x.number), [1, 2, 3]);
  assert.equal(decodeTrains({ trains: [running] })[0].name, "train-1", "a frame is {trains}");
  assert.deepEqual(decodeTrains({ nope: 1 }), []);
  assert.deepEqual(decodeTrains([{ name: 1 }]), []);
});

test("the stream replaces a host's trains, and a running one shows before an ended one", () => {
  let s = applySnapshot(initialStore(), snapshot({ hosts: [{ name: "desk", id: TH, online: true }, { name: "lab", id: hid("L"), online: true }] }), 0);
  s = setTrains(s, TH, { trains: [broke] });
  assert.equal(viewOf(s).trains[0].host, "desk");
  s = setTrains(s, hid("L"), { trains: [{ ...running, repo: "acme/web" }] });
  assert.equal(viewOf(s).trains.length, 2, "each host keeps its own");
  assert.equal(boardTrains(viewOf(s).trains)[0].repo, "acme/web", "a train being tested shows first");
  assert.equal(liveTrain(viewOf(s).trains)?.repo, "acme/web", "the rail marks the running one");
  s = setTrains(s, hid("L"), { trains: [] });
  assert.equal(boardTrains(viewOf(s).trains)[0].state, "broke");
  assert.equal(liveTrain(viewOf(s).trains), null, "an ended train puts no mark on the rail");
  assert.deepEqual(boardTrains([]), []);
});

test("the mark names the repo, the PRs in order and where the train stands", () => {
  const [r] = decodeTrains([running]);
  assert.equal(trainMark(r, false), "Merge train app #1 #2 #3: gate running");
  assert.ok(trainState(r).busy && !trainState(r).fail);
  const [b] = decodeTrains([broke], "lab");
  assert.equal(trainMark(b, true), "Merge train app #1 #2 #3 on lab: broke on #3; #1 #2 passed");
  assert.ok(trainState(b).fail);
  assert.equal(trainState({ ...r, state: "passed", passed: [1, 2, 3] }).text, "passed; merges in order #1 #2 #3");
});

test("each member says its own place in the train", () => {
  const [b] = decodeTrains([{ ...broke, members: [m(1), m(2), m(3), m(4), m(5)] }]);
  assert.deepEqual([1, 2, 3, 4, 5].map((n) => memberState(b, n).text), ["passed", "passed", "breaks it", "conflict: rebase after it lands", "joins the next train"]);
  const [r] = decodeTrains([running]);
  assert.equal(memberState(r, 2).tone, "wait");
});
