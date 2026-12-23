import { test } from "node:test";
import assert from "node:assert/strict";
import { PALETTE, moveToast, PALETTE_NAMES, colorName, lineName, matchProjects, monogram, orderProjects, projectDefaults, projectName, projectOf, projectSubtitle, resolveIcon } from "../src/features/projects/projects.ts";
import type { Project } from "../src/state/types/project.ts";
import { filterByProject, thread, TH, snapshot, view } from "./helpers.ts";
import { applySnapshot, initialStore, upsertProject } from "../src/state/store.ts";
import { cssFor } from "./source.ts";

test("a thread without a project shows No project (a thread in the home folder, V0.23)", () => {
  assert.equal(projectName({ project: "", projectId: undefined }, []), "No project");
  const app = { id: "p1", name: "App", color: "teal", icon: { kind: "monogram" }, threads: 1, lastUsed: "", folder: "" } as unknown as Project;
  assert.equal(projectName({ project: "app", projectId: "p1" }, [app]), "App");
});

const hue = (hex: string) => {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255);
  const max = Math.max(r, g, b), min = Math.min(r, g, b), d = max - min;
  if (!d) return -1;
  const h = max === r ? ((g - b) / d) % 6 : max === g ? (b - r) / d + 2 : (r - g) / d + 4;
  return (h * 60 + 360) % 360;
};

test("ten hues, light and dark, never amber", () => {
  assert.equal(PALETTE_NAMES.length, 10);
  assert.ok(!("amber" in PALETTE) && !("orange" in PALETTE) && !("yellow" in PALETTE));
  assert.notEqual(colorName("amber", "fyr"), "amber", "an unknown colour falls back to a palette hue");
  assert.equal(colorName("amber", "fyr"), colorName(undefined, "fyr"), "picked from the name, stable");
  const beam = hue("#e8960f");
  for (const [n, c] of Object.entries(PALETTE)) {
    for (const v of [c.light, c.dark]) {
      const h = hue(v);
      if (h < 0 || n === "slate") continue;
      const dist = Math.min(Math.abs(h - beam), 360 - Math.abs(h - beam));
      assert.ok(dist > 12, `${n} ${v} is too close to the beam amber (${dist.toFixed(0)}°)`);
    }
  }
});

test("the palette tokens in the stylesheets match the palette, light and dark", () => {
  /** The custom properties the rules for exactly `sel` set (inside `media` when given, else outside any @media). */
  const tokens = (sel: string, media?: RegExp) => {
    const out: Record<string, string> = {};
    for (const r of cssFor(sel)) if (media ? media.test(r.media ?? "") : !r.media) for (const m of r.body.matchAll(/(--[\w-]+)\s*:\s*([^;]+);?/g)) out[m[1]] = m[2].trim();
    return out;
  };
  const light = tokens(":root");
  const dark = tokens(':root[data-theme="dark"]');
  const systemDark = tokens(':root:not([data-theme="light"])', /prefers-color-scheme:\s*dark/);
  for (const [n, c] of Object.entries(PALETTE)) {
    assert.equal(light[`--p-${n}`], c.light, `light --p-${n}`);
    assert.equal(dark[`--p-${n}`], c.dark, `dark --p-${n}`);
    assert.equal(systemDark[`--p-${n}`], c.dark, `system dark --p-${n}`);
  }
});

test("monogram: 1 or 2 letters", () => {
  assert.equal(monogram("acme/web"), "AW");
  assert.equal(monogram("fyr"), "F");
  assert.equal(monogram("Bokföring åt Åsa"), "BÅ");
  assert.equal(monogram("öl-listan"), "ÖL");
  assert.equal(monogram("—"), "?");
});

test("icons: emoji, curated line icons (lucide aliases too), else the monogram", () => {
  assert.deepEqual(resolveIcon({ kind: "emoji", value: "🏡 hem" }, "Garden"), { kind: "emoji", value: "🏡" });
  // The host omits an empty value (Go omitempty): {"kind":"monogram"} must not crash.
  for (const kind of ["monogram", "emoji", "line"] as const) assert.deepEqual(resolveIcon(JSON.parse(`{"kind":"${kind}"}`), "acme"), { kind: "monogram", value: "A" });
  assert.deepEqual(resolveIcon({ kind: "line", value: "FolderGit2" }, "x"), { kind: "line", value: "folder-git-2" });
  assert.deepEqual(resolveIcon({ kind: "line", value: "Home" }, "x"), { kind: "line", value: "house" });
  assert.deepEqual(resolveIcon({ kind: "line", value: "no-such-icon" }, "acme/infra"), { kind: "monogram", value: "AI" });
  assert.deepEqual(resolveIcon(undefined, "fyr"), { kind: "monogram", value: "F" });
  assert.deepEqual(resolveIcon({ kind: "emoji", value: "  " }, "fyr"), { kind: "monogram", value: "F" });
  assert.equal(lineName("bar_chart"), "chart-column");
});

const projects: Project[] = [
  { id: "p_web", name: "acme/web", folder: "/home/o/src/web", lastUsed: "2026-11-14T10:00:00Z", profile: "claude", model: "sonnet" },
  { id: "p_fyr", name: "fyr", folder: "/home/owner/git/fyr", lastUsed: "2026-11-10T10:00:00Z" },
  { id: "p_home", name: "Garden", lastUsed: "2026-11-13T10:00:00Z" },
  { id: "p_old", name: "archive" },
];

test("subtitles, and search that filters without reordering (V0.121: amends V0.30's order by last use)", () => {
  assert.deepEqual(matchProjects(projects, "").map((p) => p.id), ["p_web", "p_fyr", "p_home", "p_old"], "the order given, not by last use");
  assert.equal(projectSubtitle(projects[0]), "~/src/web");
  assert.equal(projectSubtitle({ name: "x", folder: "/home/owner/src/x" }), "~/src/x");
  assert.equal(projectSubtitle(projects[1]), "~/git/fyr");
  assert.equal(projectSubtitle(projects[2]), "No folder: filed by hand");
  assert.deepEqual(matchProjects(projects, "git/fyr").map((p) => p.id), ["p_fyr"]);
  assert.deepEqual(matchProjects(projects, "by hand").map((p) => p.id), ["p_home", "p_old"]);
});

test("project filter and a thread's project", () => {
  const ts = {
    a: thread("a", "seen", "seen", { project: "acme/web", projectId: "p_web" }),
    b: thread("b", "seen", "seen", { project: "Garden", projectId: "p_home" }),
    c: thread("c", "seen", "seen", { project: "acme/web" }),
  };
  assert.deepEqual(Object.keys(filterByProject(ts, "p_web", projects)).sort(), ["a", "c"], "by id, else by name");
  assert.equal(filterByProject(ts, null, projects), ts);
  assert.equal(projectOf(ts.b, projects)?.name, "Garden");
});

test("picking a project fills its folder and default profile and model", () => {
  const profiles = [{ id: "claude", name: "Claude", color: "#000", models: ["opus", "sonnet"], defaultModel: "opus" }];
  assert.deepEqual(projectDefaults(projects[0], profiles), { cwd: "/home/o/src/web", profile: "claude", model: "sonnet" });
  assert.deepEqual(projectDefaults(projects[2], profiles), { cwd: undefined, profile: undefined, model: undefined });
});

test("SPEC 0.5 V0.55: New project from this thread starts from the host's folder, else a name only", async () => {
  const { newProjectDraft } = await import("../src/features/projects/projects.ts");
  assert.deepEqual(newProjectDraft({ newProject: { name: "Garden", folder: "/home/o/Garden" } }), { name: "Garden", folder: "/home/o/Garden" });
  // A scratch folder, the home folder or a folder a project has: just a name field.
  assert.deepEqual(newProjectDraft({}), { name: "", folder: "" });
});

test("SPEC 0.5 V0.55: one folder, its words, the scratch default", async () => {
  const projects = await import("../src/features/projects/projects.ts");
  const { newThreadFolder, NO_FOLDER_LINE, FOLDER_LINE, localProject } = projects;
  assert.equal(FOLDER_LINE, "Threads started in this folder or below land here.");
  assert.deepEqual(newThreadFolder("", undefined), { label: "A fresh scratch folder", scratch: true });
  assert.deepEqual(newThreadFolder("", { folder: "/home/owner/src/a" }), { cwd: "/home/owner/src/a", label: "~/src/a", scratch: false });
  assert.deepEqual(newThreadFolder(" /home/owner/x ", { folder: "/home/owner/src/a" }), { cwd: "/home/owner/x", label: "~/x", scratch: false });
  assert.match(NO_FOLDER_LINE, /by hand/);
  assert.doesNotMatch(NO_FOLDER_LINE + FOLDER_LINE, /source|main|clones/i);
  assert.equal(localProject("p", "A", "/home/owner/src/a").folder, "/home/owner/src/a");
  assert.equal(localProject("p", "A", "").folder, undefined);
  // The model of several folders, the main star and the repo line is gone.
  for (const gone of ["projectFolders", "projectRepos", "repoLine", "sourceText", "MAIN_LINE", "FOLDERS_LINE", "createFolderLine", "suggestionFor", "makeProjectLabel"]) assert.ok(!(gone in projects), gone);
});

test("SPEC 0.5 V0.30, V0.61: the picker's first row names what it makes", async () => {
  const { newRowLabel } = await import("../src/features/projects/projects.ts");
  assert.equal(newRowLabel("", false, true), "New project from this thread");
  assert.equal(newRowLabel("", false, false), "New project");
  assert.equal(newRowLabel("hem", false, true), "New project “hem”", "a partial match still names the new project");
  assert.equal(newRowLabel("Garden", true, true), "New project from this thread", "an exact name is the existing project");
  assert.equal(newRowLabel("Kök ", false, false), "New project “Kök”");
});

test("SPEC 0.5 V0.61 as amended by V0.dialogs-review (2): Enter takes the first row; it makes a project only when nothing matches", async () => {
  const { enterAction, matchProjects } = await import("../src/features/projects/projects.ts");
  const list = [{ id: "p1", name: "fyr", folder: "/home/me/git/fyr" }, { id: "p2", name: "Garden" }] as Project[];
  const enter = (q: string, canCreate = true) => enterAction(matchProjects(list, q), q, canCreate);
  assert.deepEqual(enter("fyr2"), { create: "fyr2" });
  assert.equal((enter("fy") as { pick: Project }).pick.id, "p1", "a partial match is picked (V0.61 made a project named fy)");
  assert.equal((enter("git") as { pick: Project }).pick.id, "p1", "a folder match is picked");
  assert.equal((enter(" GARDEN ") as { pick: Project }).pick.id, "p2");
  assert.equal((enter("fy", false) as { pick: Project }).pick.id, "p1", "the filter has no New project row: first match");
  assert.equal(enter("   "), null);
});

test("SPEC 0.5 V0.30, V0.121: a new thread starts on the inbox filter, else the last project used, else the first in the owner's order", async () => {
  const { startProject } = await import("../src/features/projects/projects.ts");
  const ps = [
    { id: "a", name: "A", lastUsed: "2026-11-10T00:00:00Z" },
    { id: "b", name: "B", lastUsed: "2026-11-14T00:00:00Z" },
  ] as Project[];
  assert.equal(startProject(ps, "a", "b"), "a");
  assert.equal(startProject(ps, null, "a"), "a");
  assert.equal(startProject(ps, "gone", "gone"), "a", "the first in the order given");
  assert.equal(startProject([], null, null), undefined);
});

test("a deleted project leaves the store (V0.58)", () => {
  const a = { id: "p1", name: "App", hostId: TH } as Project;
  const b = { id: "p2", name: "Garden", hostId: TH } as Project;
  let s = upsertProject(upsertProject(initialStore(), a), b);
  s = upsertProject(s, { id: "p1", hostId: TH, deleted: true } as unknown as Project);
  assert.deepEqual(view(s).projects.map((p) => p.id), ["p2"]);
  assert.equal(view(upsertProject(s, { id: "p9", hostId: TH, deleted: true } as unknown as Project)).projects.length, 1, "an unknown id changes nothing");
  assert.equal(upsertProject(s, { id: "p2", deleted: true } as unknown as Project), s, "slice 2b: a frame that names no host changes nothing");
});

// #42: a project frame that crossed the snapshot in flight keeps its newer copy; an older frame changes nothing.
test("projects keep the copy with the higher rev", () => {
  const frame = { id: "p1", name: "New name", rev: 20, hostId: TH } as Project;
  let s = upsertProject(initialStore(), frame);
  s = applySnapshot(s, snapshot({ projects: [{ id: "p1", name: "Old name", rev: 10 } as Project, { id: "p2", name: "B", rev: 10 } as Project] }), Date.now());
  assert.deepEqual(view(s).projects.map((p) => p.name), ["B", "New name"], "V0.121: with no order set, by name");
  s = upsertProject(s, { id: "p2", name: "Older", rev: 5, hostId: TH } as Project);
  const p2 = () => view(s).projects.find((x) => x.id === "p2")?.name;
  assert.equal(p2(), "B", "an older frame is ignored");
  s = upsertProject(s, { id: "p2", name: "Same rev", rev: 10, hostId: TH } as Project);
  assert.equal(p2(), "Same rev", "an equal rev replaces");
  s = applySnapshot(s, snapshot({ projects: [{ id: "p1", name: "Newest", rev: 30 } as Project] }), Date.now());
  assert.deepEqual(view(s).projects.map((p) => p.name), ["Newest"], "a newer snapshot wins and drops what it lacks");
  s = upsertProject(s, { id: "p1", name: "No rev", hostId: TH } as Project);
  assert.equal(view(s).projects[0].name, "No rev", "without a rev on both sides the frame replaces");
});

test("SPEC 0.5 V0.63: while New project is open, the new-thread chip shows the project being made", async () => {
  const { projectChip } = await import("../src/features/projects/projects.ts");
  const old = { id: "p1", name: "fyr", folder: "/home/me/git/fyr" } as Project;
  assert.equal(projectChip(old, null).name, "fyr");
  assert.equal(projectChip(old, null).isNew, false);
  const c = projectChip(old, { name: "Kök", folder: "" });
  assert.equal(c.name, "Kök");
  assert.equal(c.isNew, true);
  assert.equal(c.sub, "New · no folder");
  assert.equal(projectChip(old, { name: "  ", folder: "" }).name, "New project");
  assert.equal(projectChip(undefined, null).name, "No project");
});

// review 2026-11-15: a failed move shows its error on both shells (the phone showed nothing).
test("moveToast says where the threads went, or the error", () => {
  assert.deepEqual(moveToast(1, "App", null), { text: "Filed in App", error: false });
  assert.deepEqual(moveToast(1, null, null), { text: "No project now", error: false });
  assert.deepEqual(moveToast(3, "App", null), { text: "Filed 3 threads in App", error: false });
  assert.deepEqual(moveToast(2, null, null), { text: "2 threads have no project now", error: false });
  assert.deepEqual(moveToast(2, "App", "No such project"), { text: "No such project", error: true });
});

// V0.119: Settings → Projects and the project page.
import { nameError, patchFor, projectSearchLine, searchProjects, settingsProjects, splitSharedPatch, toolApprovalOf } from "../src/features/projects/projects.ts";

test("each save sends only its own field", () => {
  assert.deepEqual(patchFor("color", "teal"), { color: "teal" });
  assert.deepEqual(patchFor("name", "  Fyr "), { name: "Fyr" });
  assert.deepEqual(patchFor("icon", { kind: "emoji", value: "🏡" }), { icon: { kind: "emoji", value: "🏡" } });
  assert.deepEqual(patchFor("providers", { primary: [{ profile: "claude" }] }), { providers: { primary: [{ profile: "claude" }] } });
  assert.deepEqual(patchFor("quiet", []), { quiet: null }, "no windows turns quiet hours off");
  assert.deepEqual(patchFor("quiet", [{ from: "17:00", to: "06:00", days: ["mon"] }]), { quiet: [{ from: "17:00", to: "06:00", days: ["mon"] }] });
  assert.deepEqual(patchFor("toolApproval", "auto"), { toolApproval: "auto" });
  assert.deepEqual(patchFor("toolApproval", "ask"), { toolApproval: null });
  assert.equal(toolApprovalOf(undefined), "ask");
  assert.equal(toolApprovalOf({ toolApproval: "auto" }), "auto");
  assert.deepEqual(splitSharedPatch({ toolApproval: "auto", providers: null }), { shared: { toolApproval: "auto" }, own: { providers: null } });
  assert.equal(nameError("  "), "A project needs a name.");
  assert.equal(nameError("x"), null);
});

test("V0.121: the Settings list keeps the given order (the owner's), drops unsaved projects, filters over name and folder", () => {
  const ps = [
    { id: "b", name: "beta", folder: "/home/u/src/acme/web" },
    { id: "a", name: "Alpha", folder: "/home/u/fyr" },
    { id: "", name: "unsaved" },
    { id: "c", name: "acme/api" },
  ] as Project[];
  assert.deepEqual(settingsProjects(ps).map((p) => p.id), ["b", "a", "c"]);
  assert.deepEqual(searchProjects(settingsProjects(ps), "ACME").map((p) => p.id), ["b", "c"], "the name or the folder");
  assert.deepEqual(searchProjects(settingsProjects(ps), " ").map((p) => p.id), ["b", "a", "c"]);
  assert.equal(projectSearchLine(5, 43), "5 of 43 match.");
  assert.equal(projectSearchLine(0, 43), "None of 43 match.");
});

// ---- V0.121: one project order ----
import { setProjectOrder } from "../src/state/store.ts";
import { createProjects } from "../src/features/snooze-quiet/quiet.ts";

const ordered: Project[] = [
  { id: "p1", name: "beta", createdAt: "2026-11-01T00:00:00Z" },
  { id: "p2", name: "Alpha", createdAt: "2026-11-03T00:00:00Z" },
  { id: "p3", name: "gamma", createdAt: "2026-11-02T00:00:00Z" },
  { id: "p4", name: "delta", createdAt: "2026-11-05T00:00:00Z" },
];

test("V0.121: listed projects first in the owner's order, then the rest by creation time; unknown ids ignored", () => {
  assert.deepEqual(orderProjects(ordered, ["p4", "gone", "p2"]).map((p) => p.id), ["p4", "p2", "p1", "p3"]);
  assert.deepEqual(orderProjects(ordered, []).map((p) => p.id), ["p1", "p3", "p2", "p4"], "an empty order: by creation time, a new project last");
  assert.deepEqual(orderProjects(ordered, null).map((p) => p.id), ["p2", "p1", "p4", "p3"], "no order set: by name");
  assert.deepEqual(ordered.map((p) => p.id), ["p1", "p2", "p3", "p4"], "the input is not changed");
});

test("V0.121: the store keeps its projects in the owner's order: the snapshot, a frame, the order event", () => {
  let s = applySnapshot(initialStore(), snapshot({ projects: ordered, projectOrder: ["p3", "p1"] }), 0);
  assert.deepEqual(view(s).projects.map((p) => p.id), ["p3", "p1", "p2", "p4"]);
  s = upsertProject(s, { id: "p5", name: "aaa", createdAt: "2026-11-09T00:00:00Z", hostId: TH } as Project);
  assert.deepEqual(view(s).projects.map((p) => p.id), ["p3", "p1", "p2", "p4", "p5"], "a new project lands last");
  s = upsertProject(s, { id: "p3", name: "zzz renamed", createdAt: "2026-11-02T00:00:00Z", hostId: TH } as Project);
  assert.equal(view(s).projects[0].id, "p3", "a rename keeps its place");
  s = setProjectOrder(s, ["p4", "p5"]);
  assert.deepEqual(view(s).projects.map((p) => p.id), ["p4", "p5", "p1", "p3", "p2"], "the rest by creation time");
  assert.deepEqual(s.projectOrder, ["p4", "p5"]);
});

test("V0.121: hiding quiet projects keeps the order of the rest", () => {
  const now = Date.parse("2026-11-16T22:00:00Z");
  const ps = orderProjects([...ordered.slice(0, 2), { ...ordered[2], quietUntil: "2026-11-17T06:00:00Z" }, ordered[3]], ["p4", "p3", "p2", "p1"]);
  assert.deepEqual(createProjects(ps, now).map((p) => p.id), ["p4", "p2", "p1"]);
});

// V0.approval-rules: the owner's approval rules are trimmed, cleared as null, shared across a link, and bounded.
import { approvalRulesError, MAX_APPROVAL_RULES } from "../src/features/projects/projects.ts";
test("V0.approval-rules: approval rules patch, link split and limit", () => {
  assert.deepEqual(patchFor("approvalRules", "  allow scripts/status.sh \n"), { approvalRules: "allow scripts/status.sh" });
  assert.deepEqual(patchFor("approvalRules", "   "), { approvalRules: null });
  assert.deepEqual(splitSharedPatch({ approvalRules: "x" }), { shared: { approvalRules: "x" }, own: {} });
  assert.equal(approvalRulesError("x".repeat(MAX_APPROVAL_RULES)), null);
  assert.match(approvalRulesError("x".repeat(MAX_APPROVAL_RULES + 1)) ?? "", /At most/);
});
