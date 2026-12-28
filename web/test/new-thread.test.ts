// #41: one New thread model for desktop and phone, with one remembered-defaults record.
import { test } from "node:test";
import assert from "node:assert/strict";
import { chooseHost, chooseProject, createArgs, forProject, GOAL_HELP, initialForm, loadRemembered, loadWsProject, NEW_THREAD_KEY, pickProfile, saveRemembered, saveWsProject, settleForm, setWorkspaceProjects, toggleWorkspaceProject, workspaceProjectIds, type FormCtx, type NewThreadForm } from "../src/features/new-thread/new-thread.ts";
import { applyFavorite, learnFavorites, matchesFavorite } from "../src/features/projects/favorites.ts";
import { decodeGoals } from "../src/features/goals/goal-decode.ts";
import type { Profile, Project } from "../src/state/types/project.ts";
import { hid, TH } from "./helpers.ts";

function memory(init: Record<string, string> = {}) {
  const m = new Map(Object.entries(init));
  return {
    m,
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
  };
}

const profiles: Profile[] = [
  { id: "claude", name: "Claude", color: "#000", models: ["opus", "sonnet"], defaultModel: "opus" },
  { id: "work", name: "Work", color: "#111", models: ["sonnet", "haiku"] },
  { id: "off", name: "Off", color: "#222", models: ["x"], unavailable: "needs a token" },
];
const projects: Project[] = [
  { id: "p_a", name: "a", folder: "/a", lastUsed: "2026-11-01" },
  { id: "p_b", name: "b", folder: "/b", lastUsed: "2026-11-10", profile: "work", model: "haiku" },
];
/** Slice 2b: one host, by its install id, with these profiles; the form starts on it (no default host otherwise). */
const one = (projects: Project[], ps: Profile[]): FormCtx => ({ projects, profiles: { [TH]: ps }, hosts: [{ name: "h1", id: TH, online: true }] });
const ctx: FormCtx = one(projects, profiles);

test("#41: the desktop's and the phone's remembered defaults migrate into one record", () => {
  const kv = memory({ "fyr.lastProject": "p_b", "fyr.newDefaults": '{"cwd":"/a","profile":"work","model":"sonnet"}' });
  assert.deepEqual(loadRemembered(kv), { projectId: "p_b", profile: "work", model: "sonnet" });
  assert.equal(kv.m.has("fyr.lastProject"), false, "the old desktop key is gone");
  assert.equal(kv.m.has("fyr.newDefaults"), false, "the old phone key is gone");
  assert.deepEqual(JSON.parse(kv.m.get(NEW_THREAD_KEY)!), { projectId: "p_b", profile: "work", model: "sonnet" });
  assert.deepEqual(loadRemembered(kv), { projectId: "p_b", profile: "work", model: "sonnet" }, "read back from the one record");
});

test("#41: an old key written after the record wins; broken JSON and blocked storage read as nothing", () => {
  const kv = memory({ [NEW_THREAD_KEY]: '{"projectId":"p_a","profile":"claude","model":"opus"}', "fyr.lastProject": "p_b" });
  assert.deepEqual(loadRemembered(kv), { projectId: "p_b", profile: "claude", model: "opus" });
  assert.deepEqual(loadRemembered(memory({ [NEW_THREAD_KEY]: "not json", "fyr.newDefaults": "{" })), {});
  assert.deepEqual(loadRemembered(null), {});
  const out = memory();
  saveRemembered(out, { projectId: "", profile: "work", model: "sonnet" });
  assert.deepEqual(loadRemembered(out), { projectId: "", profile: "work", model: "sonnet" });
});

test("#41, V0.121: the start project is the filter's, else the remembered one, else the first in the owner's order; none while projects load", () => {
  assert.equal(settleForm(initialForm(), one([], profiles), null, {}).projectId, null, "projects still loading");
  assert.equal(settleForm(initialForm(), ctx, "p_a", { projectId: "p_b" }).projectId, "p_a");
  assert.equal(settleForm(initialForm(), ctx, null, { projectId: "p_b" }).projectId, "p_b");
  assert.equal(settleForm(initialForm(), ctx, "gone", { projectId: "gone" }).projectId, "p_a", "V0.121: the first in the owner's order");
});

test("#41: the profile is the project's default, else the remembered one, else the first that can run", () => {
  const withDefaults = settleForm(initialForm(), ctx, "p_b", { profile: "claude", model: "sonnet" });
  assert.deepEqual([withDefaults.profile, withDefaults.model], ["work", "haiku"], "V0.23: the project's default wins");
  const remembered = settleForm(initialForm(), ctx, "p_a", { profile: "work", model: "sonnet" });
  assert.deepEqual([remembered.profile, remembered.model], ["work", "sonnet"]);
  const badModel = settleForm(initialForm(), ctx, "p_a", { profile: "work", model: "gone" });
  assert.deepEqual([badModel.profile, badModel.model], ["work", "sonnet"], "a model the profile lost: its default");
  const off = settleForm(initialForm(), one(projects, [profiles[2], ...profiles.slice(0, 2)]), "p_a", { profile: "off" });
  assert.deepEqual([off.profile, off.model], ["claude", "opus"], "V0.50: a profile that cannot run is not picked");
  const none = settleForm(initialForm(), one([], []), null, {});
  assert.equal(none.profile, "", "no profiles yet");
  assert.equal(settleForm(none, one([], profiles), null, {}).profile, "claude", "picked once they arrive");
});

test("#41: choosing a project takes its defaults; a host without the current profile picks one it has", () => {
  const hosts = [
    { name: "local", id: hid("local"), online: true },
    { name: "srv", id: hid("srv"), online: true },
  ];
  const c: FormCtx = { projects: [...projects.map((p) => ({ ...p, host: "local", hostId: hid("local") })), { id: "p_s", name: "s", host: "srv", hostId: hid("srv") }], profiles: { local: profiles, srv: [profiles[1]] }, hosts };
  let f = settleForm(initialForm(), c, "p_a", {});
  assert.deepEqual([f.profile, f.model], ["claude", "opus"]);
  f = chooseProject(f, c.projects[2], c);
  assert.deepEqual([f.projectId, f.profile, f.model], ["p_s", "work", "sonnet"]);
  f = chooseProject(f, null, c);
  assert.deepEqual([f.projectId, f.profile], [undefined, "work"], "No project keeps a profile the host has");
  // V0.139: No project stays on the host picked (srv); the owner picks local to get its providers back.
  f = chooseHost(f, hid("local"), c);
  f = pickProfile(f, "claude", c);
  assert.deepEqual([f.profile, f.model], ["claude", "opus"]);
});

test("#41: the command's arguments: a picked folder wins, a project being made starts in its folder", () => {
  const f = { ...settleForm(initialForm(), ctx, "p_a", {}), text: "go", title: "  ", liveView: true };
  assert.deepEqual(createArgs(f, ctx, { text: "go" }, "p_a"), { cwd: "/a", text: "go", attachments: undefined, profile: "claude", model: "opus", effort: undefined, title: undefined, projectId: "p_a", view: true, host: TH });
  assert.equal(createArgs({ ...f, picked: "/x" }, ctx, { text: "go" }, "p_a").cwd, "/x");
  const making = { ...f, creating: "new", draft: { name: "new", folder: "/n" } };
  assert.equal(createArgs(making, ctx, { text: "go" }, "p_new").cwd, "/n");
  assert.equal(createArgs({ ...making, draft: { name: "new", folder: "" } }, ctx, { text: "go" }, "p_new").cwd, undefined, "no folder: a scratch folder");
  assert.equal(createArgs({ ...f, goal: true }, ctx, { text: "go" }, "p_a").goal, true, "V0.goals-client: the thread leads a goal");
});

// V0.provider-projects: a provider limited to projects is offered to those only.
test("forProject offers a limited provider only to its projects", () => {
  const ps: Profile[] = [
    { id: "a", name: "A", color: "", models: [] },
    { id: "b", name: "B", color: "", models: [], projects: ["p1"] },
  ];
  assert.deepEqual(forProject(ps, { id: "ref", rid: "p1" }).map((p) => p.id), ["a", "b"]);
  assert.deepEqual(forProject(ps, { id: "ref", rid: "p2" }).map((p) => p.id), ["a"]);
  assert.deepEqual(forProject(ps, undefined).map((p) => p.id), ["a"]);
});

test("V0.workspace-ux: multi-project Workspace mode, 1-tap workspace project persistence, and learned multi-project favorites", () => {
  assert.equal(GOAL_HELP, "For one focused effort — close when done.");
  const wsProjects: Project[] = [
    { id: "p_wm", name: "acme-wm", folder: "/srv/acme-wm", host: "host-a", hostId: TH },
    { id: "p_bar", name: "acme-bar", folder: "/srv/acme-bar", host: "host-a", hostId: TH },
  ];
  const [ws] = decodeGoals(
    [{ id: "goal_1", title: "Protocol v1", lead: "", threads: [], projects: ["p_wm", "p_bar"], createdAt: "2026-11-10T10:00:00Z", updatedAt: "2026-11-10T12:00:00Z", activityAt: "2026-11-10T12:00:00Z" }],
    TH,
  );
  const wsCtx: FormCtx = { ...one(wsProjects, profiles), goals: [ws], now: Date.parse("2026-11-11T12:00:00Z") };

  // Multi-select toggle keeps projectId synced to ws.Projects[0] so Lead defaults to the first project.
  let f: NewThreadForm = { ...settleForm(initialForm(), wsCtx, "p_wm", {}), goal: true };
  f = toggleWorkspaceProject(f, wsProjects[1], wsCtx);
  assert.deepEqual(workspaceProjectIds(f), ["p_wm", "p_bar"]);
  assert.equal(f.projectId, "p_wm");
  const args = createArgs(f, wsCtx, { text: "Coordinate protocol" }, f.projectId ?? undefined, undefined, { canWorkspaces: true });
  assert.deepEqual(args.goal, { projects: ["p_wm", "p_bar"] });
  assert.equal(args.projectId, "p_wm");

  // Legacy host without capabilities.workspaces falls back to boolean goal: true.
  const legacyArgs = createArgs(f, wsCtx, { text: "Coordinate protocol" }, "p_wm", undefined, { canWorkspaces: false });
  assert.equal(legacyArgs.goal, true);

  // Starting a thread or Lead inside an existing workspace carries goalId and asLead.
  const leadArgs = createArgs(setWorkspaceProjects(f, ["p_wm"], wsCtx), wsCtx, { text: "Lead it" }, "p_wm", undefined, { canWorkspaces: true, goalId: ws.id, asLead: true });
  assert.deepEqual([leadArgs.goalId, leadArgs.asLead], [ws.id, true]);

  // 1-tap workspace project pill persistence.
  const kv = memory();
  saveWsProject(kv, ws.id, "p_bar");
  assert.equal(loadWsProject(kv, ws.id), "p_bar");

  // Learned multi-project workspace favorites appear in the single Favorites strip and apply cleanly.
  const favs = learnFavorites(wsCtx);
  const wsFav = favs.find((x) => x.projectIds?.length === 2);
  assert.ok(wsFav, "multi-project workspace combo learned");
  assert.equal(wsFav.projectName, "acme-wm · acme-bar");
  const applied = applyFavorite(settleForm(initialForm(), wsCtx, null, {}), wsFav, wsCtx);
  assert.equal(applied.goal, true);
  assert.deepEqual(workspaceProjectIds(applied), ["p_wm", "p_bar"]);
  assert.equal(matchesFavorite(applied, wsCtx, wsFav), true);
});
