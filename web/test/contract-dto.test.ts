// V0.dto-contract-fixtures: the client survives every DTO endpoint as the host really sends it, as contract.test.ts
// does for /api/state. The Go tests TestDTOContractFixtures (internal/server, internal/front) write
// test/fixtures/dto/<endpoint>.json from the Go type each handler sends: "full" (every field filled), "zero" (the
// type's zero value), and the paths Go may leave out ("optional", omitempty) or send as null ("nullable", a nil slice,
// map or pointer). Each endpoint's reader below is what api.ts does with the reply (its decoder) and then the screens'
// pure functions; it runs on full as sent, on zero, and once per optional path removed and per nullable path null.
// contract-dto-keys.test.ts checks the other way, at typecheck time: every key the client's types read is sent.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { decodeAuthState, decodeCommands, decodeDirs, decodeFileStats, decodeFsListing, decodeHits, decodeObject, decodePeerState, decodePrReply, decodeProviders, decodeSetup, decodeSystemAgents, decodeUpdates } from "../src/api/decode.ts";
import { sortRepos, type AutoDeploySetting, type AutoMergeRepo } from "../src/features/changes/automerge.ts";
import { jobLine, jobProviderOptions, jobShowsModel, jobsSummary, modelOptions, providerOptions } from "../src/features/providers/system-agents.ts";
import { setupBadge, setupCardLabel, setupFoldLine, setupNeedsCard, setupSummary, setupSummaryHosts, stepPill } from "../src/features/hosts/setup.ts";
import { changeLines, changesLabel, githubPause, githubRows, githubState, releaseSource, updateRow, updateState, versionLabel } from "../src/features/hosts/updates.ts";
import { checkLine, importable, keySetLine, listLine, loginButton, modelParts, modelsFoot, needsCheck, newCount, startEffort, effortsFor, whereText, type FoundDTO } from "../src/features/providers/providers.ts";
import { cardState, quotaCard, quotaSummary, type Quota } from "../src/features/providers/quota.ts";
import { cardLines } from "../src/ui/card.ts";
import { loadCard, normalizeLoad, railBudget, railLabel, threadUse, type HostLoad } from "../src/features/hosts/host-load.ts";
import { guardChart, guardLine, guardLog, guardSummary } from "../src/features/hosts/guard.ts";
import { hostLeftovers, leftoverRows, tempRows } from "../src/features/hosts/leftovers.ts";
import { decodeThreadLoad, headerMeters, procRows, procsEmpty, threadRow } from "../src/features/thread/thread-load.ts";
import { groupChecks, mergeStatus, reviewMessage, threadsByFile, type PrDetail } from "../src/features/changes/pr.ts";
import { parsePlan } from "../src/features/thread/handover.ts";
import { argHint, browseCommands, matchCommands, pickText } from "../src/features/thread/slash.ts";
import { decodeChanges, decodeFilePatch, defaultMode, sinceLabel, sinceLine, sortFiles, statusMark, summaryLine } from "../src/features/changes/changes.ts";
import { buildQuotaCalib, decodeOverhead, decodeUsage, decodeUsageQuota, estimateQuotaShare, flattenQuotaAccounts, mergeOverhead, mergeUsage, overheadKinds } from "../src/features/providers/usage.ts";
import { blockedLine, deviceLine, devicesNeed, devicesSummary, sessionLines, splitDevices } from "../src/features/hosts/devices.ts";
import { candidateWarn, candidateWords, configNote, memberLink, others, viaWords } from "../src/features/hosts/peers.ts";
import type { Profile } from "../src/state/types/project.ts";

const NOW = Date.parse("2026-01-01T00:00:00Z");

interface Fixture {
  full: unknown;
  zero: unknown;
  optional: string[];
  nullable: string[];
}

const load = (name: string): Fixture => JSON.parse(readFileSync(new URL(`./fixtures/dto/${name}.json`, import.meta.url), "utf8"));

/** Sets or deletes the key a path names, at every place it matches ("[]" is each item of a list, "*" each value of a
 *  map). */
function apply(v: unknown, keys: string[], op: "delete" | "null"): void {
  if (!v || typeof v !== "object") return;
  const [k, ...more] = keys;
  if (k === "[]") {
    if (Array.isArray(v)) for (const x of v) apply(x, more, op);
    return;
  }
  const o = v as Record<string, unknown>;
  if (k === "*") {
    for (const x of Object.values(o)) apply(x, more, op);
    return;
  }
  if (!more.length) {
    if (!(k in o)) return;
    if (op === "delete") delete o[k];
    else o[k] = null;
    return;
  }
  apply(o[k], more, op);
}

const keysOf = (path: string): string[] => path.replace(/\[\]/g, ".[]").split(".").filter(Boolean);

/** The fixture as sent, the zero value, and each optional path removed and each nullable path null. */
function variants(f: Fixture): { label: string; raw: unknown }[] {
  const out = [
    { label: "as sent", raw: structuredClone(f.full) },
    { label: "zero", raw: structuredClone(f.zero) },
  ];
  for (const [paths, op] of [[f.optional, "delete"], [f.nullable, "null"]] as const) {
    for (const p of paths) {
      const raw = structuredClone(f.full);
      apply(raw, keysOf(p), op);
      out.push({ label: `${p} ${op === "delete" ? "missing" : "null"}`, raw });
    }
  }
  return out;
}

/** The endpoint's reader survives every variant of its Go fixture. */
function survives(name: string, read: (raw: unknown) => void) {
  const f = load(name);
  const failed: string[] = [];
  for (const v of variants(f)) {
    try {
      read(v.raw);
    } catch (e) {
      failed.push(`${name}, ${v.label}: ${(e as Error).message}`);
    }
  }
  assert.deepEqual(failed, []);
}

/** A list endpoint as eachOne/arr reads it in api.ts: anything but a list is an empty one. */
const list = <T>(raw: unknown): T[] => (Array.isArray(raw) ? (raw as T[]) : []);

test("autoDeploy and autoMerge", () => {
  survives("autoDeploy", (raw) => assert.equal(typeof (decodeObject<AutoDeploySetting>(raw).on ?? false), "boolean"));
  survives("autoMerge", (raw) => sortRepos(list<AutoMergeRepo>(raw)));
});

test("systemAgents", () => {
  survives("systemAgents", (raw) => {
    const v = decodeSystemAgents(raw);
    providerOptions(v);
    jobsSummary(v);
    for (const j of v.jobs ?? []) {
      modelOptions(v, j.profile ?? "");
      jobProviderOptions(v, j);
      jobShowsModel(j);
      jobLine(v, j);
    }
  });
});

test("setup", () => {
  survives("setup", (raw) => {
    const r = decodeSetup(raw);
    setupSummary(r);
    setupBadge(r);
    setupNeedsCard(r);
    setupCardLabel(r);
    setupFoldLine(r);
    setupSummaryHosts([r]);
    for (const s of r.steps ?? []) stepPill(s);
  });
});

test("updates", () => {
  survives("updates", (raw) => {
    const v = decodeUpdates(raw);
    releaseSource(v);
    updateState(v);
    versionLabel({ version: v.version, build: v.live, channel: v.channel });
    for (const u of v.updates ?? []) {
      updateRow(u, NOW);
      changesLabel(u);
      changeLines(u, v.repo);
    }
    if (v.github) {
      githubState(v.github);
      githubRows(v.github);
      githubPause(v.github);
    }
  });
});

test("providers, found providers and profiles", () => {
  survives("providers", (raw) => {
    for (const p of decodeProviders(raw)) {
      whereText(p);
      keySetLine(p);
      loginButton(p);
      listLine(p);
      modelParts(p);
      newCount(p);
      checkLine(p, NOW);
      needsCheck(p, NOW);
      modelsFoot(p, NOW);
    }
  });
  survives("providersFound", (raw) => importable(list<FoundDTO>(raw)));
  survives("profiles", (raw) => {
    for (const p of list<Profile>(raw)) for (const m of p.models ?? []) effortsFor(p, m), startEffort(p, m);
  });
});

test("quota", () => {
  survives("quota", (raw) => {
    for (const q of list<Quota>(raw)) {
      cardLines(quotaCard(q, q.profile, NOW));
      assert.equal(typeof quotaSummary(q, q.profile), "string");
      cardState(q);
    }
  });
});

test("load, its guard and its leftovers", () => {
  survives("load", (raw) => {
    const norm = normalizeLoad(list<HostLoad>(raw));
    for (const h of norm) {
      cardLines(loadCard(h));
      railBudget(h);
      railLabel(h, true);
      for (const t of h.threads ?? []) threadUse(norm, t.id), threadRow(norm, t.id);
      const g = h.slots?.guard;
      guardChart(g, NOW, (id) => id);
      guardSummary(g, NOW);
      guardLine(g, "x", NOW);
      guardLog(g, (id) => id, (iso) => iso);
      hostLeftovers(h);
      leftoverRows(h, (id) => ({ title: id }), NOW);
      tempRows(h, (id) => ({ title: id }), NOW);
    }
  });
});

test("thread load", () => {
  survives("threadLoad", (raw) => {
    const r = decodeThreadLoad(raw);
    headerMeters(null, r);
    if (r.procs) procRows(r.procs);
    procsEmpty(r.procs, false);
  });
});

test("PR detail", () => {
  survives("prDetail", (raw) => {
    const d = decodePrReply(raw) as PrDetail;
    mergeStatus(d);
    groupChecks(d.checks ?? []);
    reviewMessage(d.threads ?? []);
    threadsByFile(d.threads ?? []);
  });
});

test("handover plan", () => {
  // The fixture's strings are "x"; the rung is one of three, and parsePlan refuses another (api.ts then says so).
  survives("handoverPlan", (raw) => assert.ok(parsePlan({ ...(raw as object), rung: "adopt" }), "a plan"));
});

test("slash commands, folders, search hits and file stats", () => {
  survives("commands", (raw) => {
    const l = decodeCommands(raw);
    matchCommands(l, "x");
    browseCommands(l);
    argHint("/x ", l);
    for (const c of l) pickText(c);
  });
  survives("fsList", (raw) => assert.ok(Array.isArray(decodeFsListing(raw, "/x").dirs)));
  survives("fsDirs", (raw) => assert.ok(Array.isArray(decodeDirs(raw))));
  survives("search", (raw) => assert.ok(Array.isArray(decodeHits(raw))));
  survives("filesStat", (raw) => assert.ok(Array.isArray(decodeFileStats(raw))));
});

test("changes and a file's patch", () => {
  survives("changes", (raw) => {
    const c = decodeChanges(raw);
    summaryLine(c);
    defaultMode(c);
    for (const f of sortFiles(c.files ?? [])) statusMark(f.status);
    if (c.since) sinceLabel(c.since), sinceLine(c.since, NOW);
  });
  survives("filePatch", (raw) => assert.equal(typeof decodeFilePatch(raw, "x").patch, "string"));
});

test("usage and its overhead", () => {
  survives("usage", (raw) => {
    const u = decodeUsage(raw, "h_1", "desk");
    mergeUsage([u], "project");
    mergeUsage([u], "day");
  });
  survives("usageOverhead", (raw) => {
    for (const l of mergeOverhead([decodeOverhead(raw, "h_1", "desk")]).lines) overheadKinds(l);
  });
  survives("usageQuota", (raw) => {
    const q = decodeUsageQuota(raw, "h_1", "desk");
    flattenQuotaAccounts([q]);
    const calib = buildQuotaCalib([q]);
    estimateQuotaShare({ "h_1/x": 100 }, calib);
  });
});

test("devices (auth state) and hosts (peer state)", () => {
  survives("authState", (raw) => {
    const s = decodeAuthState(raw);
    splitDevices(s);
    devicesSummary(s);
    devicesNeed(s);
    for (const d of s.devices ?? []) deviceLine(d, NOW), sessionLines(d, NOW);
    for (const b of s.blocked ?? []) blockedLine(b, NOW);
  });
  survives("peerState", (raw) => {
    const s = decodePeerState(raw);
    configNote(s);
    others(s);
    for (const m of s.members) memberLink(m, NOW), viaWords(m);
    for (const c of s.candidates) candidateWords(c), candidateWarn(c);
  });
});

// ---- the lists the host omits when empty (Go omitempty), through the decoders ----

import { changeList, changeChip } from "../src/features/thread/offers.ts";
import { decodeThread } from "../src/api/decode.ts";
import { mockLoad } from "../src/mock/mock-load.ts";
import { stampSlots } from "../src/api/hostfeed.ts";
import { TH } from "./helpers.ts";

test("changes: a reply with no files, no since.files, null or garbage reads as empty lists", () => {
  for (const raw of [{ git: true }, { git: true, since: {} }, { git: true, files: null, since: { files: null, mode: "x" } }, null, [], "x", 3]) {
    const c = decodeChanges(raw);
    assert.deepEqual(c.files, [], JSON.stringify(raw));
    if (c.since) assert.deepEqual(c.since.files, []);
    assert.equal(defaultMode(c), "whole");
    assert.equal(summaryLine(c).length > 0, true);
  }
  const c = decodeChanges({ git: true, since: { head: "abc", at: "2026-01-01T00:00:00Z", commits: 1 } });
  assert.equal(c.since?.mode, "ancestor");
  assert.equal(sinceLabel(c.since!), "New since you looked · 0");
  assert.equal(typeof sinceLine(c.since!, NOW), "string");
});

test("changes: a file keeps its path and gets counts and a status when the host left them out", () => {
  const c = decodeChanges({ git: true, files: [{ path: "a.go" }, { nope: 1 }, null, { path: "b.go", additions: 2, status: "added" }] });
  assert.deepEqual(c.files!.map((f) => [f.path, f.status, f.additions, f.deletions, f.binary]), [["a.go", "modified", 0, 0, false], ["b.go", "added", 2, 0, false]]);
});

test("file patch: an empty or null body is an empty patch of the asked path", () => {
  for (const raw of [null, {}, []]) assert.deepEqual(decodeFilePatch(raw, "a.go"), { path: "a.go", patch: "", binary: false, truncated: false });
});

test("thread: changes, offers and runs missing fields or items decode to what the lists read", () => {
  const t = decodeThread({ id: "t1", changes: [{ id: "c1" }, null, 4, { id: "c2", updatedAt: "2026-01-02T00:00:00Z", offers: [{ id: "o" }, null], runs: [{}] }] }, TH);
  assert.deepEqual(t.changes.map((c) => [c.id, c.phase, c.updatedAt]), [["c1", "working", ""], ["c2", "working", "2026-01-02T00:00:00Z"]]);
  assert.deepEqual(t.changes[1].offers!.map((o) => o.label), [""]);
  assert.equal(t.changes[1].runs![0].ok, false);
  assert.equal(changeList(t)[0].id, "c2"); // newest first, with no updatedAt to compare on c1
});

test("thread: the change lists survive any optional field removed from a change", () => {
  const raw = { id: "t1", changes: [{ id: "c1", key: "k", kind: "code", title: "T", phase: "review", phaseBy: "agent", createdAt: "2026-01-01T00:00:00Z", updatedAt: "2026-01-02T00:00:00Z", offers: [{ id: "o", label: "L", run: "fyr", by: "agent", digest: "d" }], runs: [{ action: "a", label: "L", by: "agent", at: "2026-01-02T00:00:00Z", ok: true }] }] };
  const walk = (v: unknown, at: (string | number)[], out: (string | number)[][]) => {
    if (!v || typeof v !== "object") return;
    for (const [k, x] of Object.entries(v)) {
      const p = [...at, Array.isArray(v) ? Number(k) : k];
      if (!Array.isArray(v) && k !== "id") out.push(p);
      walk(x, p, out);
    }
  };
  const paths: (string | number)[][] = [];
  walk(raw, [], paths);
  for (const p of paths) {
    const r = structuredClone(raw) as any;
    let o = r;
    for (const x of p.slice(0, -1)) o = o[x];
    delete o[p[p.length - 1]];
    try {
      const t = decodeThread(r, TH);
      changeList(t);
      changeChip(t);
    } catch (e) {
      assert.fail(`change without ${p.join(".")}: ${(e as Error).message}`);
    }
  }
});

test("load: a pool whose lists arrive as null (a Go nil slice) reads as empty", () => {
  const [h] = mockLoad();
  const raw = { ...h, slots: { ...h.slots!, held: null, waiting: null } } as unknown as typeof h;
  const [n] = normalizeLoad([raw]);
  assert.deepEqual([n.slots!.held, n.slots!.waiting], [[], []]);
  assert.equal(stampSlots({ ...h.slots!, held: null, waiting: null } as never, "h_1" as never).held.length, 0);
  cardLines(loadCard(n));
});
