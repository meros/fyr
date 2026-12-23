// V0.thread-favorites: learned favorites for project + provider/model combinations in New thread.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  applyFavorite,
  FAVORITES_HALF_LIFE_DAYS,
  favoriteTitle,
  learnFavorites,
  matchesFavorite,
  visibleFavorites,
} from "../src/features/projects/favorites.ts";
import { initialForm, settleForm, type FormCtx } from "../src/features/new-thread/new-thread.ts";
import type { Profile, Project } from "../src/state/types/project.ts";
import type { Thread } from "../src/state/types/thread.ts";
import { hid, TH, thread as mkThread } from "./helpers.ts";

const NOW = Date.parse("2026-12-18T12:00:00Z");
const DAY = 86_400_000;
const ago = (days: number) => new Date(NOW - days * DAY).toISOString();

const claude: Profile = {
  id: "claude",
  name: "Claude",
  color: "#d97757",
  models: ["claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"],
  defaultModel: "claude-opus-5-5",
  defaultEffort: "high",
  modelCaps: [
    { id: "claude-opus-5-5", name: "Opus 5.5", efforts: ["low", "medium", "high", "max"] },
    { id: "claude-sonnet-5-5", name: "Sonnet 5.5", efforts: ["low", "medium", "high"] },
    { id: "claude-haiku-5-5", name: "Haiku 5.5" },
  ],
};

const deepseek: Profile = {
  id: "deepseek",
  name: "DeepSeek",
  color: "#2f6fb0",
  models: ["deepseek-chat", "deepseek-reasoner"],
  defaultModel: "deepseek-chat",
};

const workClaude: Profile = {
  id: "work",
  name: "Claude (work)",
  color: "#3b7a58",
  models: ["claude-sonnet-5-5"],
  defaultModel: "claude-sonnet-5-5",
  modelCaps: [{ id: "claude-sonnet-5-5", name: "Sonnet 5.5", efforts: ["low", "medium", "high"] }],
};

const offProvider: Profile = {
  id: "off",
  name: "Off",
  color: "#666",
  models: ["x"],
  unavailable: "needs a token",
};

const projWeb: Project = {
  id: "p_web",
  name: "acme/web",
  folder: "/src/acme/web",
  profile: "claude",
  model: "claude-sonnet-5-5",
};

const projApi: Project = {
  id: "p_api",
  name: "acme/api",
  folder: "/src/acme/api",
};

function th(id: string, extra: Partial<Thread>): Thread {
  return mkThread(id, "seen", "seen", {
    hostId: TH,
    createdAt: ago(0.1),
    updatedAt: ago(0.1),
    profile: "claude",
    model: "claude-opus-5-5",
    project: "acme/web",
    projectId: "p_web",
    ...extra,
  });
}

function singleCtx(threads: Thread[], projects: Project[] = [projWeb, projApi], profiles: Profile[] = [claude, deepseek]): FormCtx {
  return {
    projects,
    profiles: { [TH]: profiles },
    hosts: [{ id: TH, name: "host-a", online: true }],
    threads,
    now: NOW,
  };
}

test("V0.thread-favorites: ranks combinations by exponential frecency (recency + frequency)", () => {
  const threads: Thread[] = [
    // 4 threads 60 days ago -> 4 * 2^(-60/14) ≈ 0.205
    ...Array.from({ length: 4 }, (_, i) => th(`old_${i}`, { projectId: "p_api", project: "acme/api", profile: "deepseek", model: "deepseek-chat", createdAt: ago(60) })),
    // 2 threads today -> ~2.0
    th("rec_1", { projectId: "p_web", project: "acme/web", profile: "claude", model: "claude-sonnet-5-5", createdAt: ago(0.1) }),
    th("rec_2", { projectId: "p_web", project: "acme/web", profile: "claude", model: "claude-sonnet-5-5", createdAt: ago(0.2) }),
    // 5 threads over the last 10 days -> > 3.5 (most frequent + recent)
    ...Array.from({ length: 5 }, (_, i) => th(`top_${i}`, { projectId: "p_web", project: "acme/web", profile: "claude", model: "claude-opus-5-5", createdAt: ago(i * 2) })),
    // 1 thread today -> ~1.0 (beats 4 threads from 60 days ago)
    th("fresh_1", { projectId: "p_api", project: "acme/api", profile: "claude", model: "claude-haiku-5-5", createdAt: ago(0.05) }),
  ];

  const favs = learnFavorites(singleCtx(threads));
  assert.deepEqual(
    favs.map((f) => `${f.projectName}:${f.model}`),
    [
      "acme/web:claude-opus-5-5",
      "acme/web:claude-sonnet-5-5",
      "acme/api:claude-haiku-5-5",
      "acme/api:deepseek-chat",
    ],
  );
  assert.equal(favs[0].count, 5);
  assert.ok(favs[2].score > favs[3].score, "1 recent thread outranks 4 stale 60-day-old threads");
  // Verify exact half-life decay behavior
  const singleHalf = learnFavorites(singleCtx([th("h", { createdAt: ago(FAVORITES_HALF_LIFE_DAYS) })]));
  assert.ok(Math.abs(singleHalf[0].score - 0.5) < 1e-6);
});

test("V0.thread-favorites: skips agent-spawned, handover, archived/unknown projects, unavailable/disallowed providers, and off models", () => {
  const limitedProf: Profile = { id: "limited", name: "Limited", color: "#999", models: ["m1"], projects: ["p_api"] };
  const strictProj: Project = {
    id: "p_strict",
    name: "strict-app",
    folder: "/src/strict",
    providers: { strict: true, primary: [{ profile: "deepseek", model: "deepseek-chat" }], fallback: [] },
  };
  const threads: Thread[] = [
    th("parented", { parent: "t_root" }),
    th("handover", { handedOverFrom: { hostId: "other", threadId: "t_old" } }),
    th("archived_proj", { projectId: "p_archived", project: "ArchivedApp" }),
    th("off_prof", { profile: "off", model: "x" }),
    th("off_model", { profile: "claude", model: "claude-opus-5-4" }),
    th("disallowed_limit", { projectId: "p_web", project: "acme/web", profile: "limited", model: "m1" }),
    th("disallowed_strict", { projectId: "p_strict", project: "strict-app", profile: "claude", model: "claude-opus-5-5" }),
    // Valid ones:
    th("ok_strict", { projectId: "p_strict", project: "strict-app", profile: "deepseek", model: "deepseek-chat" }),
    th("ok_none", { projectId: undefined, project: "", profile: "claude", model: "claude-sonnet-5-5" }),
  ];

  const favs = learnFavorites(singleCtx(threads, [projWeb, projApi, strictProj], [claude, deepseek, offProvider, limitedProf]));
  assert.deepEqual(
    favs.map((f) => `${f.projectName}:${f.profile}:${f.model}`),
    [
      "No project:claude:claude-sonnet-5-5",
      "strict-app:deepseek:deepseek-chat",
    ],
  );
  assert.equal(favs[0].projectId, undefined);
});

test("V0.thread-favorites: learns highest-scored valid effort and flags non-default effort", () => {
  const threads: Thread[] = [
    th("e1", { effort: "max", createdAt: ago(0.1) }),
    th("e2", { effort: "max", createdAt: ago(0.2) }),
    th("e3", { effort: "low", createdAt: ago(10) }),
    // Effort unsupported on haiku -> ignored (normalized to "")
    th("e4", { model: "claude-haiku-5-5", effort: "max", createdAt: ago(0.1) }),
    // Matches provider defaultEffort ("high") -> showEffort false
    th("e5", { projectId: "p_api", project: "acme/api", effort: "high", createdAt: ago(0.1) }),
  ];
  const favs = learnFavorites(singleCtx(threads));
  const webOpus = favs.find((f) => f.projectId === "p_web" && f.model === "claude-opus-5-5")!;
  assert.equal(webOpus.effort, "max");
  assert.equal(webOpus.showEffort, true);

  const webHaiku = favs.find((f) => f.projectId === "p_web" && f.model === "claude-haiku-5-5")!;
  assert.equal(webHaiku.effort, "");
  assert.equal(webHaiku.showEffort, false);

  const apiOpus = favs.find((f) => f.projectId === "p_api")!;
  assert.equal(apiOpus.effort, "high");
  assert.equal(apiOpus.showEffort, false);
});

test("V0.thread-favorites: disambiguates provider names when two providers share a model label", () => {
  const threads: Thread[] = [
    th("a", { profile: "claude", model: "claude-sonnet-5-5" }),
    th("b", { profile: "work", model: "claude-sonnet-5-5" }),
    th("c", { profile: "claude", model: "claude-opus-5-5" }),
  ];
  const favs = learnFavorites(singleCtx(threads, [projWeb], [claude, workClaude]));
  const cSonnet = favs.find((f) => f.profile === "claude" && f.model === "claude-sonnet-5-5")!;
  const wSonnet = favs.find((f) => f.profile === "work" && f.model === "claude-sonnet-5-5")!;
  const cOpus = favs.find((f) => f.profile === "claude" && f.model === "claude-opus-5-5")!;
  assert.equal(cSonnet.showProfile, true);
  assert.equal(wSonnet.showProfile, true);
  assert.equal(cOpus.showProfile, false);
});

test("V0.thread-favorites: multi-host skips offline hosts, resolves linked members, and badges non-default host", () => {
  const hDesk = hid("desk");
  const hOff = hid("host-b");
  const hLab = hid("lab");
  const pDesk: Project = { id: "desk/p1", rid: "p1", name: "acme/web", host: "desk", hostId: hDesk, folder: "/d/web" };
  const pLab: Project = { id: "lab/p1", rid: "p1", name: "acme/web", host: "lab", hostId: hLab, folder: "/l/web" };
  const linked: Project = { ...pDesk, link: "lnk1", members: [pDesk, pLab] };
  const pLabOnly: Project = { id: "lab/p2", rid: "p2", name: "ml-exp", host: "lab", hostId: hLab, folder: "/l/exp" };
  const zai: Profile = { id: "zai", name: "Z.ai", color: "#5b6bd6", models: ["glm-5"], defaultModel: "glm-5" };

  const ctx: FormCtx = {
    hosts: [
      { id: hDesk, name: "desk", online: true },
      { id: hOff, name: "host-b", online: false },
      { id: hLab, name: "lab", online: true },
    ],
    projects: [linked, pLabOnly],
    profiles: { [hDesk]: [claude], [hOff]: [claude], [hLab]: [claude, zai] },
    threads: [
      th("d1", { hostId: hDesk, projectId: "desk/p1", project: "acme/web", profile: "claude", model: "claude-opus-5-5" }),
      th("off1", { hostId: hOff, projectId: "off/p1", project: "acme/web", profile: "claude", model: "claude-opus-5-5" }),
      th("l1", { hostId: hLab, projectId: "lab/p1", project: "acme/web", profile: "zai", model: "glm-5" }),
      th("l2", { hostId: hLab, projectId: "lab/p2", project: "ml-exp", profile: "zai", model: "glm-5" }),
    ],
    now: NOW,
  };

  const favs = learnFavorites(ctx);
  assert.equal(favs.length, 3, "offline host thread excluded");
  const fDesk = favs.find((f) => f.host === hDesk)!;
  const fLabLinked = favs.find((f) => f.host === hLab && f.projectId === "lab/p1")!;
  assert.equal(fDesk.showHost, false, "default host is quiet");
  assert.equal(fLabLinked.showHost, true, "non-default host carries badge");
  assert.equal(fLabLinked.hostName, "lab");
  assert.match(favoriteTitle(fLabLinked, NOW), /on lab/);

  // Applying a favorite on another host switches host, project, provider, model, and marks picks manual
  let form = settleForm(initialForm(), ctx, null, {});
  form = { ...form, text: "Keep my typed prompt", title: "My title", liveView: true };
  const applied = applyFavorite(form, fLabLinked, ctx);
  assert.equal(applied.host, hLab);
  assert.equal(applied.projectId, "lab/p1");
  assert.equal(applied.profile, "zai");
  assert.equal(applied.model, "glm-5");
  assert.equal(applied.text, "Keep my typed prompt");
  assert.equal(applied.title, "My title");
  assert.equal(applied.liveView, true);
  assert.equal(applied.hand?.host, true);
  assert.equal(applied.hand?.project, true);
  assert.equal(applied.hand?.agent, true);
  assert.equal(matchesFavorite(applied, ctx, fLabLinked), true);
  assert.equal(matchesFavorite(applied, ctx, fDesk), false);
});

test("V0.thread-favorites: applyFavorite overrides project default model and visibleFavorites hides lone redundant match", () => {
  const threads: Thread[] = [
    // projWeb default is claude-sonnet-5-5, but owner uses claude-opus-5-5 + max
    th("t1", { projectId: "p_web", profile: "claude", model: "claude-opus-5-5", effort: "max" }),
  ];
  const ctx = singleCtx(threads);
  const favs = learnFavorites(ctx);
  const settled = settleForm(initialForm(), ctx, "p_web", {});
  // Initial settled picked projWeb's default (sonnet), so the 1 favorite (opus) differs and IS shown
  assert.equal(settled.model, "claude-sonnet-5-5");
  assert.equal(visibleFavorites(favs, settled, ctx).length, 1);

  const applied = applyFavorite(settled, favs[0], ctx);
  assert.equal(applied.projectId, "p_web");
  assert.equal(applied.profile, "claude");
  assert.equal(applied.model, "claude-opus-5-5");
  assert.equal(applied.effortPick, "max");
  assert.equal(matchesFavorite(applied, ctx, favs[0]), true);

  // If the only favorite already matches initial settled form, visibleFavorites hides it
  const sameCtx = singleCtx([th("t2", { projectId: "p_web", profile: "claude", model: "claude-sonnet-5-5" })]);
  const sameFavs = learnFavorites(sameCtx);
  const sameSettled = settleForm(initialForm(), sameCtx, "p_web", {});
  assert.equal(visibleFavorites(sameFavs, sameSettled, sameCtx).length, 0);
});

test("V0.thread-favorites: respects limit option and formats accessible tooltip", () => {
  const threads: Thread[] = [
    th("1", { projectId: "p_web", profile: "claude", model: "claude-opus-5-5" }),
    th("2", { projectId: "p_web", profile: "claude", model: "claude-sonnet-5-5" }),
    th("3", { projectId: "p_web", profile: "claude", model: "claude-haiku-5-5" }),
    th("4", { projectId: "p_api", project: "acme/api", profile: "claude", model: "claude-opus-5-5" }),
    th("5", { projectId: "p_api", project: "acme/api", profile: "deepseek", model: "deepseek-chat" }),
    th("6", { projectId: "p_api", project: "acme/api", profile: "deepseek", model: "deepseek-reasoner" }),
  ];
  const favs = learnFavorites(singleCtx(threads));
  assert.equal(favs.length, 5, "default limit is 5");
  assert.match(favoriteTitle(favs[0], NOW), /1 thread, last 2h ago/);
});
