// Decision 0046, V0.provider-pick: TypeScript parity tests for PickProvider (same
// fixture as Go's TestPickProviderParityFixture) and New Thread integration tests.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { pickProvider, type PickThread } from "../src/features/providers/provider-pick.ts";
import { chooseProject, initialForm, pickProfile, settleForm, type FormCtx } from "../src/features/new-thread/new-thread.ts";
import type { Profile, Project, ProviderEntry, ProviderPolicy } from "../src/state/types/project.ts";
import type { Quota } from "../src/features/providers/quota.ts";
import { TH, thread } from "./helpers.ts";

interface FixtureThread {
  id: string;
  profile: string;
  running?: boolean;
  starting?: string | null;
  handover?: boolean;
  runEndedAt?: string | null;
  archivedAt?: string | null;
}

interface FixtureCase {
  name: string;
  project?: Project;
  policy: ProviderPolicy;
  profiles: Profile[];
  quotas: Quota[];
  threads: FixtureThread[];
  want: {
    found: boolean;
    entry: ProviderEntry;
    resolvedModel: string;
    reason: string;
  };
}

interface FixtureDoc {
  now: string;
  cases: FixtureCase[];
}

function utcClock(iso: string, nowMs: number): string {
  const a = new Date(Date.parse(iso));
  const n = new Date(nowMs);
  const hh = String(a.getUTCHours()).padStart(2, "0");
  const mm = String(a.getUTCMinutes()).padStart(2, "0");
  if (a.getUTCFullYear() === n.getUTCFullYear() && a.getUTCMonth() === n.getUTCMonth() && a.getUTCDate() === n.getUTCDate()) {
    return `${hh}:${mm}`;
  }
  const months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
  return `${a.getUTCDate()} ${months[a.getUTCMonth()]} ${hh}:${mm}`;
}

test("Decision 0046: PickProvider parity fixture matches Go identically", () => {
  const doc = JSON.parse(readFileSync(new URL("./fixtures/provider-pick-cases.json", import.meta.url), "utf8")) as FixtureDoc;
  const now = Date.parse(doc.now);
  assert.ok(doc.cases.length > 0);
  for (const tc of doc.cases) {
    const threads: PickThread[] = tc.threads.map((t) => ({
      id: t.id,
      profile: t.profile,
      running: !!t.running,
      starting: t.starting ?? null,
      handover: t.handover ? { to: "x", at: doc.now } : null,
      runEndedAt: t.runEndedAt ?? null,
      archivedAt: t.archivedAt ?? null,
    }));
    const got = pickProvider({
      policy: tc.policy,
      project: tc.project,
      profiles: tc.profiles,
      quotas: tc.quotas,
      threads,
      now,
      formatClock: utcClock,
    });
    assert.equal(got.found, tc.want.found, `${tc.name}: found`);
    assert.equal(got.entry.profile, tc.want.entry.profile, `${tc.name}: entry.profile`);
    assert.equal(got.entry.model ?? "", tc.want.entry.model ?? "", `${tc.name}: entry.model`);
    assert.equal(got.entry.effort ?? "", tc.want.entry.effort ?? "", `${tc.name}: entry.effort`);
    assert.equal(got.resolvedModel, tc.want.resolvedModel, `${tc.name}: resolvedModel`);
    assert.equal(got.reason, tc.want.reason, `${tc.name}: reason`);
  }
});

test("Decision 0046: New thread pre-selects via PickProvider with quiet reason and respects f.hand.agent", () => {
  const now = Date.parse("2026-12-09T16:00:00Z");
  const profiles: Profile[] = [
    { id: "claude-main", name: "Claude (main)", color: "#000", models: ["claude-opus-5-5"], defaultModel: "claude-opus-5-5", authKind: "cli-login" },
    { id: "claude-alt", name: "Claude (alt)", color: "#111", models: ["claude-opus-5-5"], defaultModel: "claude-opus-5-5", authKind: "cli-login" },
  ];
  const project: Project = {
    id: "p_acme",
    name: "acme",
    folder: "/acme",
    providers: {
      primary: [{ profile: "claude-main" }, { profile: "claude-alt" }],
      pickMode: "balance",
    },
  };
  const quotas: Quota[] = [
    { profile: "claude-main", kind: "anthropic-oauth", account: "a_main11111111", updatedAt: "2026-12-09T15:58:00Z", windows: [{ name: "5 h", usedPct: 74, resetsAt: "2026-12-09T19:00:00Z" }] },
    { profile: "claude-alt", kind: "anthropic-oauth", account: "a_alt222222222", updatedAt: "2026-12-09T15:58:00Z", windows: [{ name: "5 h", usedPct: 22, resetsAt: "2026-12-09T19:00:00Z" }] },
  ];
  const baseCtx: FormCtx = {
    projects: [project],
    profiles: { [TH]: profiles },
    hosts: [{ name: "host-a", id: TH, online: true }],
    threads: [thread("t1", "seen", "seen", { hostId: TH, profile: "claude-main", running: false })],
    now,
  };

  // 1. Before quotas arrive, settles on Primary #1 with empty note.
  let f = settleForm(initialForm(), { ...baseCtx, quotas: [] }, "p_acme", {});
  assert.equal(f.profile, "claude-main");
  assert.equal(f.note, "");

  // 2. When quotas arrive and owner has NOT manually picked an agent, rebalances and sets quiet 1-line note.
  const ctxWithQuotas: FormCtx = { ...baseCtx, quotas };
  f = settleForm(f, ctxWithQuotas, "p_acme", {});
  assert.equal(f.profile, "claude-alt");
  assert.equal(f.note, "Balanced to Claude (alt) · 22% vs 74% on Claude (main)");

  // 3. Owner manually picks claude-main (f.hand.agent = true): note clears, and subsequent quota refreshes NEVER overwrite it!
  f = { ...pickProfile(f, "claude-main", ctxWithQuotas), hand: { ...f.hand, agent: true } };
  assert.equal(f.profile, "claude-main");
  assert.equal(f.note, "");

  const hotterQuotas: Quota[] = [
    { profile: "claude-main", kind: "anthropic-oauth", account: "a_main11111111", updatedAt: "2026-12-09T15:59:00Z", windows: [{ name: "5 h", usedPct: 92, resetsAt: "2026-12-09T19:00:00Z" }] },
    { profile: "claude-alt", kind: "anthropic-oauth", account: "a_alt222222222", updatedAt: "2026-12-09T15:59:00Z", windows: [{ name: "5 h", usedPct: 10, resetsAt: "2026-12-09T19:00:00Z" }] },
  ];
  const afterRefresh = settleForm(f, { ...baseCtx, quotas: hotterQuotas }, "p_acme", {});
  assert.equal(afterRefresh.profile, "claude-main", "Never interrupt: quota refresh must not overwrite manual pick");
  assert.equal(afterRefresh.note, "");

  // 4. Choosing a project directly uses PickProvider synchronously.
  const picked = chooseProject({ ...initialForm(), host: TH }, project, ctxWithQuotas);
  assert.equal(picked.profile, "claude-alt");
  assert.equal(picked.note, "Balanced to Claude (alt) · 22% vs 74% on Claude (main)");
});
