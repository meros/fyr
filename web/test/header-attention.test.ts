import { test } from "node:test";
import assert from "node:assert/strict";
import { detailsSummary, headerAttention, prNeedsOwner } from "../src/features/thread/header-attention.ts";
import type { Change } from "../src/state/types/change.ts";
import type { PullRequest } from "../src/state/types/thread.ts";

const at = "2026-11-15T09:00:00Z";
const change = (p: Partial<Change>): Change => ({ id: "c_1", key: "k", kind: "infra", title: "api replicas", phase: "working", phaseBy: "agent", createdAt: at, updatedAt: at, ...p });
const pr = (n: number, p: Partial<PullRequest> = {}): PullRequest => ({ url: `https://github.com/acme/app/pull/${n}`, repo: "acme/app", number: n, state: "OPEN", checks: "pass", conflict: false, ...p }) as PullRequest;
const withPrs = (...prs: PullRequest[]) => ({ pr: null, host: "desk", hostOffline: undefined, changes: prs.map((p, i) => change({ id: `c_${i}`, key: `pr:${p.repo}#${p.number}`, pr: p, createdAt: `2026-11-15T09:0${i}:00Z` })) });

test("V0.quiet-header: a PR needs the owner when it is failing, in conflict, waiting for review or ready; running is not news", () => {
  assert.equal(prNeedsOwner(pr(1, { checks: "fail" })), true);
  assert.equal(prNeedsOwner(pr(1, { conflict: true })), true);
  assert.equal(prNeedsOwner(pr(1, { review: "CHANGES_REQUESTED" })), true);
  assert.equal(prNeedsOwner(pr(1)), true, "ready to merge");
  assert.equal(prNeedsOwner(pr(1, { checks: "pending" })), false);
  assert.equal(prNeedsOwner(pr(1, { state: "MERGED" })), false);
});

test("V0.quiet-header: one attention chip, the most urgent PR with +N for the others that need the owner", () => {
  const a = headerAttention(withPrs(pr(1, { checks: "pending" }), pr(2), pr(3, { checks: "fail" })), { offline: true });
  assert.equal(a?.kind, "pr");
  assert.equal(a?.kind === "pr" && a.pr.number, 3);
  assert.equal(a?.text, "#3 failing +1");
  // only running PRs: nothing needs the owner, so no chip
  assert.equal(headerAttention(withPrs(pr(1, { checks: "pending" })), { offline: true }), null);
  // PRs in two repos: the chip names the repo
  assert.equal(headerAttention(withPrs(pr(1), pr(2, { repo: "acme/api", url: "https://github.com/acme/api/pull/2", checks: "pending" })), { offline: true })?.text, "app #1 ready");
});

test("V0.quiet-header: a change without a PR takes the chip only when it needs the owner or failed", () => {
  const failing = change({ title: "Raise replicas", conditions: [{ type: "health", status: "fail", source: "agent", at }] });
  assert.equal(headerAttention({ pr: null, changes: [failing] }, { offline: true })?.kind, "change");
  assert.equal(headerAttention({ pr: null, changes: [change({ phase: "review" })] }, { offline: true }), null);
  assert.equal(headerAttention({ pr: null, changes: [change({ need: { cause: "ask", ask: "d1" } })] }, { offline: true })?.kind, "change");
  assert.equal(headerAttention({ pr: null, changes: [change({ need: { cause: "ask", ask: "d1" }, parked: { at, seen: "f" } })] }, { offline: true }), null);
});

test("V0.quiet-header: an offline host outranks a PR on the desktop; the phone says it in its own line", () => {
  const t = { ...withPrs(pr(1, { checks: "fail" })), host: "host-b", hostOffline: "2026-11-15T08:00:00Z" };
  assert.equal(headerAttention(t, { offline: true })?.kind, "offline");
  assert.match(headerAttention(t, { offline: true })?.text ?? "", /^host-b offline since \d\d:\d\d · read-only$/);
  assert.equal(headerAttention(t, { offline: false })?.kind, "pr");
});

test("V0.quiet-header: the details line is the model, where and the host with several", () => {
  assert.equal(detailsSummary({ model: "Opus 5.5", where: "acme/api" }), "Opus 5.5 · acme/api");
  assert.equal(detailsSummary({ model: "Opus 5.5", where: "acme/api", host: "desk" }), "Opus 5.5 · acme/api · desk");
  assert.equal(detailsSummary({ model: "", where: "scratch", host: "" }), "scratch");
});
