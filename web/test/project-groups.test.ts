// Decision 0047 (PR 5), V0.project-groups-ui: Project Groups decoding, store/snapshot
// wiring, group-aware provider filtering (Provider.Groups + fail-closed StrictProviders),
// compact inheritance summaries, linked project groupAt sync, and Settings routing.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  decodeGroupProviders,
  decodeProjectGroups,
  deleteGroupAsk,
  groupPolicySummary,
  inheritedPrioritySummary,
  inheritedProvidersSummary,
  inheritedQuietSummary,
  inheritedWithoutAskingSummary,
  overrideCount,
  resolveProjectPolicy,
  sectionOverridden,
} from "../src/project-groups.ts";
import { chooseProject, forProject, initialForm, settleForm, type FormCtx } from "../src/new-thread.ts";
import { handoverTargets, handoverTargetsForHost } from "../src/handover.ts";
import { effectiveProviders, linkProjects, splitSharedPatch } from "../src/projects.ts";
import { strictEmptyError } from "../src/provider-policy.ts";
import { applySnapshot, initialStore, setGroupProviders, setProjectGroups, stateForCache, viewOf } from "../src/store.ts";
import { decodeFront, snapshotOf } from "../src/hostfeed.ts";
import { escapeTarget, pageUrl, parsePage } from "../src/settings/settings-nav.ts";
import { backTarget, parseUrl, urlFor } from "../src/nav.ts";
import type { Profile, Project, ProjectGroup, ProviderPolicy } from "../src/types.ts";
import { hid, thread } from "./helpers.ts";

const hostA = hid("HOST-A");
const hostB = hid("HOST-B");

const personal: ProjectGroup = {
  id: "g_0000000000000001",
  name: "Personal",
  priority: "high",
  agentSettle: "auto",
  toolApproval: "auto",
  quiet: [{ from: "18:00", to: "08:00", days: ["mon", "tue", "wed", "thu", "fri", "sun"] }],
  updatedAt: "2026-12-09T10:00:00Z",
};

const acme: ProjectGroup = {
  id: "g_0000000000000002",
  name: "Acme",
  strictProviders: true,
  updatedAt: "2026-12-09T10:00:00Z",
};

const profiles: Profile[] = [
  { id: "claude", name: "Claude A", color: "#000", models: ["opus", "sonnet"], defaultModel: "opus", authKind: "cli-login" },
  { id: "agy", name: "Antigravity", color: "#111", models: ["gemini-pro"], defaultModel: "gemini-pro", authKind: "cli-login" },
  { id: "acme-work", name: "Claude (Acme)", color: "#222", models: ["sonnet"], defaultModel: "sonnet", authKind: "cli-login", groups: [acme.id] },
  { id: "proj-only", name: "Beta Key", color: "#333", models: ["gpt-5"], defaultModel: "gpt-5", authKind: "api-key", projects: ["p_beta"] },
];

test("Decision 0047: decodeProjectGroups drops tombstones, sorts by name, and summarizes policies", () => {
  const gs = decodeProjectGroups([
    { id: "g_deleted000000000", name: "Deleted", deletedAt: "2026-12-09T12:00:00Z" },
    { id: personal.id, name: "Personal", priority: "high", agentSettle: "auto", toolApproval: "auto", quiet: personal.quiet },
    { id: acme.id, name: "Acme", strictProviders: true },
  ]);
  assert.deepEqual(
    gs.map((g) => g.name),
    ["Acme", "Personal"],
  );
  assert.equal(groupPolicySummary(personal), "Settle · Auto-judge · High · Quiet hours");
  assert.equal(groupPolicySummary(acme), "Strict");
  assert.equal(groupPolicySummary({ id: "g_plain", name: "Plain" }), "Default settings");

  const gp = decodeGroupProviders({
    [acme.id]: { primary: [{ profile: "acme-work" }], strict: true },
    invalid: null,
  });
  assert.deepEqual(gp[acme.id]?.primary, [{ profile: "acme-work" }]);
  assert.equal(gp["invalid"], undefined);
});

test("Decision 0047: forProject and handoverTargets honor Provider.Groups and fail-closed cross-host StrictProviders", () => {
  const pAcmeEmptyHostB: Project = {
    id: `${hostB}/p_acme`,
    rid: "p_acme",
    hostId: hostB,
    name: "Acme Web",
    groupId: acme.id,
    effective: { strictProviders: true, providers: { strict: true } },
  };
  assert.deepEqual(forProject(profiles, pAcmeEmptyHostB), [], "strict group with empty host-local providers fails closed");
  assert.equal(strictEmptyError(pAcmeEmptyHostB, acme), "No providers configured for Acme on this host");

  // Even without pre-populated `effective`, passing group + empty gp fails closed.
  const pAcmeNoEffective: Project = { id: `${hostB}/p_acme2`, rid: "p_acme2", hostId: hostB, name: "Acme API", groupId: acme.id };
  assert.deepEqual(forProject(profiles, pAcmeNoEffective, acme, undefined), []);
  assert.equal(strictEmptyError(pAcmeNoEffective, acme, undefined), "No providers configured for Acme on this host");

  // With host-local group_providers configured, Provider.Groups allows acme-work for Acme projects.
  const gpHostA: ProviderPolicy = { primary: [{ profile: "acme-work" }] };
  const pAcmeHostA: Project = {
    id: `${hostA}/p_acme`,
    rid: "p_acme",
    hostId: hostA,
    name: "Acme Web",
    groupId: acme.id,
    effective: { strictProviders: true, providers: { primary: [{ profile: "acme-work" }], strict: true } },
  };
  assert.deepEqual(
    forProject(profiles, pAcmeHostA, acme, gpHostA).map((p) => p.id),
    ["acme-work"],
  );

  // Provider limited to g_acme is NOT offered to an ungrouped project, another group, or scratch.
  const pPersonal: Project = { id: `${hostA}/p_pers`, rid: "p_pers", hostId: hostA, name: "Notes", groupId: personal.id };
  assert.deepEqual(
    forProject(profiles, pPersonal, personal).map((p) => p.id),
    ["claude", "agy"],
  );
  assert.deepEqual(
    forProject(profiles, undefined).map((p) => p.id),
    ["claude", "agy"],
    "scratch threads only see unlimited providers",
  );

  // Own providers override replaces group's strict policy.
  const pOwn: Project = {
    id: `${hostA}/p_own`,
    rid: "p_own",
    hostId: hostA,
    name: "Acme Sandbox",
    groupId: acme.id,
    ownProviders: true,
    providers: { primary: [{ profile: "claude" }] },
  };
  assert.deepEqual(effectiveProviders(pOwn, acme, undefined), { primary: [{ profile: "claude" }], fallback: [] });
  assert.deepEqual(
    forProject(profiles, pOwn, acme, undefined).map((p) => p.id),
    ["claude", "agy", "acme-work"],
  );

  // New thread chooseProject clears profile and reports fail-closed group error.
  const ctx: FormCtx = {
    projects: [pPersonal, pAcmeNoEffective],
    profiles: { [hostA]: profiles, [hostB]: profiles },
    hosts: [
      { name: "host-a", id: hostA, online: true },
      { name: "host-b", id: hostB, online: true },
    ],
    projectGroups: [personal, acme],
    groupProviders: { [hostA]: { [acme.id]: gpHostA }, [hostB]: {} },
  };
  let f = settleForm(initialForm(), ctx, pPersonal.id!, {});
  assert.equal(f.profile, "claude");
  f = chooseProject(f, pAcmeNoEffective, ctx);
  assert.equal(f.profile, "");
  assert.match(f.note, /No providers configured for Acme on this host/);

  // Handover targets respect Provider.Groups and group StrictProviders.
  const tAcme = thread(`${hostA}/t1`, "seen", "seen", { hostId: hostA, profile: "claude", projectId: pAcmeHostA.id });
  assert.deepEqual(
    handoverTargets(tAcme, profiles, pAcmeHostA, acme, gpHostA).map((p) => p.id),
    ["acme-work"],
  );
  assert.deepEqual(handoverTargetsForHost(tAcme, hostB, profiles, pAcmeNoEffective, acme, undefined), []);
});

test("Decision 0047: compact inheritance summaries, overrideCount, and Delete group confirmation", () => {
  const gpPersonal: ProviderPolicy = { primary: [{ profile: "claude" }, { profile: "agy" }] };
  const pClean: Project = { id: "p1", name: "Blog", groupId: personal.id };
  assert.equal(overrideCount(pClean), 0);
  assert.equal(sectionOverridden(pClean, "providers"), false);
  assert.equal(sectionOverridden(pClean, "withoutAsking"), false);
  assert.equal(sectionOverridden(pClean, "priority"), false);
  assert.equal(sectionOverridden(pClean, "quiet"), false);

  const res = resolveProjectPolicy(pClean, personal, gpPersonal);
  assert.equal(res.priority, "high");
  assert.equal(res.agentSettle, "auto");
  assert.equal(res.toolApproval, "auto");
  assert.equal(res.providers.primary.length, 2);

  assert.equal(inheritedProvidersSummary(personal, res.providers, profiles), "From Personal: Claude A, Antigravity");
  assert.equal(inheritedWithoutAskingSummary(personal), "From Personal: Settle, Auto-judge");
  assert.equal(inheritedPrioritySummary(personal), "From Personal: High");
  assert.equal(inheritedQuietSummary(personal), "From Personal: Weeknights 18:00–08:00");
  assert.equal(inheritedQuietSummary(acme), "From Acme: Off");
  assert.equal(inheritedProvidersSummary(acme, { primary: [], fallback: [], strict: true }, profiles), "From Acme: None on this host · Strict");

  const pMixed: Project = {
    id: "p2",
    name: "Docs",
    groupId: personal.id,
    own: { priority: true, toolApproval: true },
    ownProviders: true,
    priority: "low",
    providers: { primary: [{ profile: "claude" }] },
  };
  assert.equal(overrideCount(pMixed), 3);
  assert.equal(sectionOverridden(pMixed, "providers"), true);
  assert.equal(sectionOverridden(pMixed, "withoutAsking"), true);
  assert.equal(sectionOverridden(pMixed, "priority"), true);
  assert.equal(sectionOverridden(pMixed, "quiet"), false);

  const ask = deleteGroupAsk(personal, 4);
  assert.equal(ask.danger, true);
  assert.match(ask.title, /Personal/);
  assert.match(ask.text ?? "", /4 projects/);
  assert.match(ask.text ?? "", /independently/);
});

test("Decision 0047: store, hostfeed, linkProjects groupAt, and splitSharedPatch handle Project Groups cleanly", () => {
  const front = decodeFront({
    now: "2026-12-09T10:00:00Z",
    user: "owner",
    front: { id: hostA, name: "host-a" },
    hosts: [{ id: hostA, name: "host-a", online: true }],
    projectGroups: [personal, acme],
  });
  const snap = snapshotOf(front, [
    {
      host: { id: hostA, name: "host-a", online: true },
      state: {
        now: "2026-12-09T10:00:00Z",
        user: "owner",
        threads: [],
        actions: [],
        profiles,
        projects: [{ id: "p_1", name: "App", groupId: personal.id }],
        groupProviders: { [acme.id]: { primary: [{ profile: "acme-work" }] } },
      },
    },
  ]);

  let s = applySnapshot(initialStore(), snap, Date.now());
  let v = viewOf(s);
  assert.deepEqual(
    v.projectGroups.map((g) => g.name),
    ["Acme", "Personal"],
  );
  assert.deepEqual(v.groupProvidersByHost[hostA]?.[acme.id]?.primary, [{ profile: "acme-work" }]);

  // Live SSE updates replace groups and host-local groupProviders.
  s = setProjectGroups(s, [personal]);
  s = setGroupProviders(s, hostA, { [personal.id]: { primary: [{ profile: "claude" }] } });
  v = viewOf(s);
  assert.deepEqual(
    v.projectGroups.map((g) => g.id),
    [personal.id],
  );
  assert.deepEqual(v.groupProvidersByHost[hostA]?.[personal.id]?.primary, [{ profile: "claude" }]);

  // Cache round-trip preserves projectGroups and host-local groupProviders.
  const cached = stateForCache(s, "2026-12-09T10:05:00Z");
  const s2 = applySnapshot(initialStore(), cached, Date.now());
  assert.deepEqual(viewOf(s2).projectGroups.map((g) => g.id), [personal.id]);
  assert.deepEqual(viewOf(s2).groupProvidersByHost[hostA]?.[personal.id]?.primary, [{ profile: "claude" }]);

  // Linked projects merge groupId/own by newest groupAt, independent of sharedAt.
  const linked = linkProjects(
    [
      { id: `${hostA}/p1`, rid: "p1", hostId: hostA, name: "Newer Name", link: "l_1", sharedAt: "2026-12-09T12:00:00Z", groupId: acme.id, groupAt: "2026-12-09T09:00:00Z" },
      { id: `${hostB}/p2`, rid: "p2", hostId: hostB, name: "Older Name", link: "l_1", sharedAt: "2026-12-09T08:00:00Z", groupId: personal.id, own: { priority: true }, groupAt: "2026-12-09T11:00:00Z" },
    ],
    [
      { id: hostA, name: "host-a", online: true },
      { id: hostB, name: "host-b", online: true },
    ],
  );
  assert.equal(linked.length, 1);
  assert.equal(linked[0].name, "Newer Name");
  assert.equal(linked[0].groupId, personal.id);
  assert.deepEqual(linked[0].own, { priority: true });

  // splitSharedPatch sends groupId/own/ownProviders/reset to project.update (own), never front.projectShared.
  const split = splitSharedPatch({ name: "Renamed", groupId: personal.id, own: { quiet: true }, ownProviders: true, reset: "all" });
  assert.deepEqual(split.shared, { name: "Renamed" });
  assert.deepEqual(split.own, { groupId: personal.id, own: { quiet: true }, ownProviders: true, reset: "all" });
});

test("Decision 0047: settings-nav and phone nav route projects/group/<id> and projects/group/new", () => {
  const ref = parsePage(`projects/group/${personal.id}`);
  assert.deepEqual(ref, { page: "projects", sub: `group/${personal.id}` });
  assert.equal(pageUrl(ref), `projects/group/${personal.id}`);
  assert.deepEqual(escapeTarget(ref), { page: "projects" });

  const refNew = parsePage("projects/group/new");
  assert.deepEqual(refNew, { page: "projects", sub: "group/new" });
  assert.equal(pageUrl(refNew), "projects/group/new");

  const phoneNav = parseUrl(`?settings=projects/group/${personal.id}`);
  assert.deepEqual(phoneNav.screen, { name: "settings", page: "projects", sub: `group/${personal.id}` });
  assert.equal(urlFor(phoneNav), `/?settings=projects/group/${personal.id}`);
  assert.deepEqual(backTarget(phoneNav), { screen: { name: "settings", page: "projects" }, sheet: null });
});

test("Decision 0046 + 0047: chooseProject uses PickProvider with group-inherited balance policy and Provider.Groups", () => {
  const grpA: Profile = { id: "grp-a", name: "Group A", color: "#3b82f6", cli: "claude", models: ["opus"], defaultModel: "opus", groups: [acme.id] };
  const grpB: Profile = { id: "grp-b", name: "Group B", color: "#10b981", cli: "claude", models: ["opus"], defaultModel: "opus", groups: [acme.id] };
  const acmeProj: Project = { id: "p_acme", hostId: hostA, name: "Web", groupId: acme.id };
  const groupPol: ProviderPolicy = {
    primary: [{ profile: "grp-a" }, { profile: "grp-b" }],
    pickMode: "balance",
  };
  const now = Date.parse("2026-12-09T12:00:00Z");
  const ctx: FormCtx = {
    projects: [acmeProj],
    profiles: { [hostA]: [grpA, grpB] },
    hosts: [{ id: hostA, name: "host-a", online: true }],
    projectGroups: [acme],
    groupProviders: { [hostA]: { [acme.id]: groupPol } },
    quotas: [
      { profile: "grp-a", kind: "anthropic-oauth", updatedAt: "2026-12-09T11:58:00Z", windows: [{ name: "5 h", usedPct: 90, resetsAt: "2026-12-09T16:00:00Z" }] },
      { profile: "grp-b", kind: "anthropic-oauth", updatedAt: "2026-12-09T11:58:00Z", windows: [{ name: "5 h", usedPct: 10, resetsAt: "2026-12-09T16:00:00Z" }] },
    ],
    now,
  };
  const picked = chooseProject(initialForm(), acmeProj, ctx);
  assert.equal(picked.profile, "grp-b");
  assert.match(picked.note, /Group B/);
});
