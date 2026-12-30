// Decision 0054, V0.workspace-stacks-ui: unit tests for Stacks Settings UI, EnvSlug validation, Save as stack…,
// saved Stacks in New → Workspace, Live on <host> & stale commits, Try dirty/conflict handling, Close live-rollback
// warning, selective per-branch Ship sheet, and enforced CondAfter dependency badges.

import test from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { withMount } from "./dom.ts";
import { hid, snapshot, TH, thread } from "./helpers.ts";
import { stampLiveSlots, stampStacks } from "../src/api/hostfeed.ts";
import { ApiContext } from "../src/api/api-context.ts";
import type { Api } from "../src/api/contract.ts";
import { applySnapshot, initialStore, moveHostInStore, setLiveSlots, setStacks, viewOf } from "../src/state/store.ts";
import {
  buildStackProjects,
  decodeLiveSlots,
  decodeStacks,
  deleteStackAsk,
  envVarName,
  hostDisplayName,
  stackNameError,
  stackNotesError,
  rollbackCommandHelp,
  stackNameProblems,
  stackNamesOpen,
  stackProjectsError,
  stackSampleCommand,
  stackSummary,
  tryCommandHelp,
  suggestEnvSlug,
  validEnvSlug,
  type Stack,
} from "../src/features/projects/stacks.ts";
import { parsePage, pageUrl } from "../src/settings/settings-nav.ts";
import { StackPage, NewStackPage } from "../src/settings/settings-stack.tsx";
import { SetContext } from "../src/settings/settings-rows.tsx";
import { SaveStackOverlay } from "../src/features/goals/stack-save-ui.tsx";
import { ShipSheetOverlay } from "../src/features/goals/ship-ui.tsx";
import { shipCandidates, shipOrderLabel, shipOrderNames } from "../src/features/goals/ship.ts";
import {
  decodeGoals,
  parseTryError,
  tryButtonLabel,
  tryRunSummary,
  workspaceLiveLabel,
  workspaceMetaLine,
  workspaceReadyMerges,
  type Goal,
} from "../src/features/goals/goals.ts";
import { goalKicker } from "../src/features/goals/goal-ui.tsx";
import { createArgs, initialForm, pickWorkspaceStack, toggleWorkspaceProject, type FormCtx } from "../src/features/new-thread/new-thread.ts";
import { afterCondition } from "../src/features/thread/offers.ts";
import { ChangeCard } from "../src/features/thread/offers-ui.tsx";
import { greenMerges } from "../src/features/changes/board.ts";
import { ConfirmDialog } from "../src/ui/confirm-ui.tsx";
import { ConfirmProvider } from "../src/ui/confirm-ui.tsx";
import type { Change } from "../src/state/types/change.ts";
import type { Project } from "../src/state/types/project.ts";
import type { Thread } from "../src/state/types/thread.ts";
import type { HostInfo } from "../src/features/hosts/hosts.ts";

const H1 = hid("HOST-A");
const H2 = hid("HOST-B");

const HOSTS: HostInfo[] = [
  { id: H1, name: "host-a", online: true },
  { id: H2, name: "host-b", online: true },
];

const PROJECTS: Project[] = [
  { id: `${H1}/p_wm`, rid: "p_wm", hostId: H1, host: "host-a", name: "acme-wm", folder: "/srv/acme/acme-wm" },
  { id: `${H1}/p_bar`, rid: "p_bar", hostId: H1, host: "host-a", name: "acme-bar", folder: "/srv/acme/acme-bar" },
  { id: `${H1}/p_cfg`, rid: "p_cfg", hostId: H1, host: "host-a", name: "acme-host-config", folder: "/srv/acme/acme-host-config" },
];

const STACK: Stack = {
  id: `${H1}/stk_01`,
  hostId: H1,
  name: "acme-wm + acme-bar",
  projects: [
    { projectId: `${H1}/p_wm`, envSlug: "ACME_WM" },
    { projectId: `${H1}/p_bar`, envSlug: "ACME_BAR" },
  ],
  tryCmd: 'cd "$FYR_WS_DIR_ACME_WM" && ./scripts/try.sh',
  tryAllowed: true,
  rollbackCmd: "./scripts/rollback.sh",
  rollbackAllowed: true,
  notes: "Build acme-wm before acme-bar.",
  updatedAt: "2026-12-28T10:00:00Z",
};

const makeGoal = (o: Record<string, unknown> = {}): Goal =>
  decodeGoals(
    [
      {
        id: `${H1}/goal_1`,
        title: "Protocol v1",
        projects: [`${H1}/p_wm`, `${H1}/p_bar`],
        stackId: STACK.id,
        lead: "",
        threads: [`${H1}/t1`, `${H1}/t2`],
        points: [],
        createdAt: "2026-12-28T09:00:00Z",
        updatedAt: "2026-12-28T10:00:00Z",
        activityAt: "2026-12-28T10:00:00Z",
        section: "seen",
        needs: {},
        moving: 0,
        ...o,
      },
    ],
    H1,
  )[0];

const makeChange = (o: Partial<Change> = {}): Change => ({
  id: "c1",
  key: "acme-wm:feat/proto",
  kind: "code",
  title: "Wire protocol",
  branch: "feat/proto",
  phase: "working",
  phaseBy: "observed",
  createdAt: "2026-12-28T09:00:00Z",
  updatedAt: "2026-12-28T10:00:00Z",
  ...o,
});

// ---- 1. Stack decoding, store, ref stamping & Settings nav ----

test("stacks & liveSlots decode with host refs, preserve identity in store, and rotate with host id", () => {
  const rawStacks = stampStacks({ stacks: [{ id: "stk_01", name: "acme-wm + acme-bar", projects: [{ projectId: "p_wm", envSlug: "ACME_WM" }], tryCmd: "./try.sh", tryAllowed: true, updatedAt: "2026-12-28T10:00:00Z" }] }, H1);
  const rawSlots = stampLiveSlots({ liveSlots: [{ stackId: "stk_01", workspaceId: "goal_1", heads: { p_wm: "abc123" }, at: "2026-12-28T10:05:00Z" }] }, H1);
  const [st] = decodeStacks(rawStacks, H1);
  const [slot] = decodeLiveSlots(rawSlots, H1);
  assert.equal(st.id, `${H1}/stk_01`);
  assert.equal(st.projects[0].projectId, `${H1}/p_wm`);
  assert.equal(slot.stackId, `${H1}/stk_01`);
  assert.equal(slot.workspaceId, `${H1}/goal_1`);
  assert.equal(slot.heads?.[`${H1}/p_wm`], "abc123");

  let s = applySnapshot(initialStore(), snapshot({ hosts: [HOSTS[0]], per: { [H1]: { stacks: rawStacks, liveSlots: rawSlots } } }), 0);
  const before = viewOf(s);
  assert.equal(before.stacks.length, 1);
  assert.equal(before.liveSlots.length, 1);
  assert.equal(setStacks(s, H1, rawStacks), s, "unchanged stacks keep store identity");
  assert.equal(setLiveSlots(s, H1, rawSlots), s, "unchanged liveSlots keep store identity");

  const moved = moveHostInStore(s, H1, H2);
  assert.equal(moved.hosts[H2].stacks[0].id, `${H2}/stk_01`);
  assert.equal(moved.hosts[H2].stacks[0].projects[0].projectId, `${H2}/p_wm`);
  assert.equal(moved.hosts[H2].liveSlots[0].workspaceId, `${H2}/goal_1`);
});

test("Settings nav parses and serializes projects/stack/* routes", () => {
  assert.deepEqual(parsePage("projects/stack/new"), { page: "projects", sub: "stack/new" });
  assert.deepEqual(parsePage("projects/stack/host-a/new"), { page: "projects", sub: "stack/new", host: "host-a" });
  assert.deepEqual(parsePage("projects/stack/HOST-A/stk_01"), { page: "projects", sub: "stack/HOST-A/stk_01", host: "HOST-A" });
  assert.deepEqual(parsePage("projects/stack/stk_01"), { page: "projects", sub: "stack/stk_01" });
  assert.equal(pageUrl({ page: "projects", sub: "stack/new" }), "projects/stack/new");
  assert.equal(pageUrl({ page: "projects", sub: "stack/new", host: "host-a" }), "projects/stack/host-a/new");
  assert.equal(pageUrl({ page: "projects", sub: "stack/HOST-A/stk_01" }), "projects/stack/HOST-A/stk_01");
});

// ---- 2. EnvSlug & Stack validation ----

test("EnvSlug validation, unique auto-suggestion, envVarName, and Stack field validation", () => {
  assert.equal(validEnvSlug("ACME_WM"), true);
  assert.equal(validEnvSlug("A1_B2"), true);
  assert.equal(validEnvSlug("acme_wm"), false);
  assert.equal(validEnvSlug("1ACME"), false);
  assert.equal(validEnvSlug("ACME-WM"), false);
  assert.equal(validEnvSlug(""), false);

  assert.equal(envVarName("ACME_WM"), "FYR_WS_DIR_ACME_WM");
  assert.equal(suggestEnvSlug("acme-wm"), "ACME_WM");
  assert.equal(suggestEnvSlug("acme-wm", new Set(["ACME_WM"])), "ACME_WM_2");
  assert.equal(suggestEnvSlug("123app"), "P_123APP");

  const built = buildStackProjects([`${H1}/p_wm`, `${H1}/p_bar`], PROJECTS);
  assert.deepEqual(built, [
    { projectId: `${H1}/p_wm`, envSlug: "ACME_WM" },
    { projectId: `${H1}/p_bar`, envSlug: "ACME_BAR" },
  ]);

  assert.ok(stackNameError("   "));
  assert.equal(stackNameError("acme-wm + acme-bar"), null);
  assert.ok(stackNotesError("x".repeat(501)));
  assert.equal(stackNotesError("x".repeat(500)), null);
  assert.ok(stackProjectsError([]));
  assert.ok(stackProjectsError([{ projectId: "p1", envSlug: "bad-slug" }]));
  assert.ok(stackProjectsError([{ projectId: "p1", envSlug: "A" }, { projectId: "p2", envSlug: "A" }]));
  assert.equal(stackProjectsError(built), null);
  assert.match(stackSummary(STACK, PROJECTS), /acme-wm · acme-bar · Try allowed · Rollback allowed/);
  assert.equal(deleteStackAsk(STACK, { stackId: STACK.id, workspaceId: "goal_1", hostId: H1, at: "" }, "host-a").danger, true);
});

// ---- 3. Settings StackPage & Save as stack… overlay ----

test("StackPage resets Allow switches with warning on command edit and supports delete confirm", () => {
  const updates: Record<string, unknown>[] = [];
  let deleted = false;
  withMount(
    h(
      ConfirmProvider,
      { value: async () => true },
      h(
        SetContext.Provider,
        { value: { readOnly: false, saved: () => {} } },
        h(StackPage, {
          stack: STACK,
          projects: PROJECTS,
          hosts: HOSTS,
          actions: {
            create: async () => ({ error: null }),
            update: async (_h, args) => (updates.push(args), null),
            delete: async () => ((deleted = true), null),
          },
          onDeleted: () => {},
        }),
      ),
    ),
    (m) => {
      assert.match(m.text(), /FYR_WS_DIR_ACME_WM/);
      assert.match(m.text(), /FYR_WS_DIR_ACME_BAR/);
      // Editing TryCmd immediately shows reset warning and disables Allow try command switch until saved.
      const tryArea = m.one('textarea[aria-label="Try command"]') as unknown as { value: string };
      tryArea.value = "./scripts/new-try.sh";
      m.fire('textarea[aria-label="Try command"]', "input");
      assert.match(m.text(), /saving resets Allow try command to off/i);
      const trySw = m.one('button[role="switch"][aria-label="Allow try command"]');
      assert.equal(trySw.disabled, true);
      assert.equal(trySw.getAttribute("aria-checked"), "false");

      // Reordering project moves acme-bar up above acme-wm and reveals Save projects.
      m.fire('button[aria-label="Move acme-bar up"]', "click");
      const saveProjs = m.all("button").find((b) => b.text.includes("Save projects"));
      assert.ok(saveProjs, "Save projects button appears after reorder");
      m.fire(saveProjs!, "click");
      assert.deepEqual(
        (updates[0].projects as { projectId: string; envSlug: string }[]).map((x) => x.envSlug),
        ["ACME_BAR", "ACME_WM"],
      );
      assert.equal(deleted, false);
    },
  );
});

test("NewStackPage validates required fields and renders host-local stack creation form", () => {
  withMount(
    h(
      SetContext.Provider,
      { value: { readOnly: false, saved: () => {} } },
      h(NewStackPage, {
        hosts: HOSTS,
        projects: PROJECTS,
        pickedHost: "host-a",
        onPickHost: () => {},
        actions: { create: async () => ({ error: null, id: "stk_99" }), update: async () => null, delete: async () => null },
        onCancel: () => {},
        onCreated: () => {},
      }),
    ),
    (m) => {
      const btn = m.all("button").find((b) => b.text.includes("Create stack"));
      assert.ok(btn);
      m.fire(btn!, "click");
      assert.match(m.text(), /A stack needs a name/);
    },
  );
});

test("SaveStackOverlay pre-fills ws.Projects with auto-suggested EnvSlugs and optional TryCmd", async () => {
  const g = makeGoal({ stackId: undefined });
  const saved: unknown[] = [];
  withMount(
    h(SaveStackOverlay, {
      g,
      projects: PROJECTS,
      onClose: () => {},
      onSave: async (args) => (saved.push(args), null),
    }),
    (m) => {
      assert.match(m.text(), /A workspace works without one/);
      assert.doesNotMatch(m.text(), /FYR_WS_/, "the folder names are folded while no command is typed");
      const nameInput = m.one('input[aria-label="Stack name"]') as unknown as { value: string };
      assert.equal(nameInput.value, "acme-wm + acme-bar");
      const saveBtn = m.all("button").find((b) => b.text.includes("Save & attach stack"));
      assert.ok(saveBtn);
      m.fire(saveBtn!, "click");
    },
  );
  assert.equal(saved.length, 1);
  assert.deepEqual(saved[0], {
    name: "acme-wm + acme-bar",
    projects: [
      { projectId: `${H1}/p_wm`, envSlug: "ACME_WM" },
      { projectId: `${H1}/p_bar`, envSlug: "ACME_BAR" },
    ],
    tryCmd: "",
    allowTry: false,
  });
});

// ---- V0.stack-explains-itself ----

const foldBtn = (m: { all(q: string): unknown[] }) => (m.all("button") as { text: string; getAttribute(n: string): string | null }[]).find((b) => b.text.includes("Folder names for the commands"))!;

test("V0.stack-explains-itself: the folder names open for a command, as pressed, and always for an error", () => {
  assert.equal(stackNamesOpen(false, false, null), false);
  assert.equal(stackNamesOpen(false, true, null), true);
  assert.equal(stackNamesOpen(false, true, false), false, "the owner may fold them with a command typed");
  assert.equal(stackNamesOpen(false, false, true), true);
  assert.equal(stackNamesOpen(true, false, false), true, "an error is never hidden");
  const item = (envSlug: string) => ({ projectId: envSlug, envSlug });
  assert.deepEqual(stackNameProblems([item("A"), item("B")]), [null, null]);
  const p = stackNameProblems([item("A"), item("1X"), item("A"), item("")]);
  assert.match(p[0]!, /Two projects are named A/);
  assert.match(p[1]!, /Start with a letter/);
  assert.match(p[2]!, /Two projects are named A/);
  assert.match(p[3]!, /Give it a name/);
});

test("V0.stack-explains-itself: the help names the folder a command starts in, and the sample goes to the copy", () => {
  assert.match(tryCommandHelp(STACK.projects, PROJECTS), /runs this in the normal folder of acme-wm, the first project\. It needs your permission/);
  assert.match(rollbackCommandHelp([], PROJECTS), /runs in the normal folder of the first project/);
  assert.equal(stackSampleCommand(STACK.projects, "./scripts/try.sh"), 'cd "$FYR_WS_DIR_ACME_WM" && ./scripts/try.sh');
  assert.equal(stackSampleCommand([], "./x.sh"), 'cd "$FYR_WS_DIR_NAME" && ./x.sh');
});

test("V0.stack-explains-itself: Save as stack folds the names, opens them for a command, and keeps an error in sight", () => {
  withMount(h(SaveStackOverlay, { g: makeGoal({ stackId: undefined }), projects: PROJECTS, onClose: () => {}, onSave: async () => null }), (m) => {
    assert.equal(foldBtn(m).getAttribute("aria-expanded"), "false");
    assert.doesNotMatch(m.text(), /slug|\benv\b|environment/i);
    const cmd = m.one("textarea") as unknown as { value: string };
    cmd.value = "./try.sh";
    m.fire("textarea", "input");
    assert.equal(foldBtn(m).getAttribute("aria-expanded"), "true");
    assert.match(m.text(), /\$FYR_WS_DIR_ACME_BAR is the combined copy of acme-bar, or its normal folder when nothing changed there/);
    assert.doesNotMatch(m.text(), /slug|\benv\b|environment/i);

    const q = 'input[aria-label="Folder name for acme-bar"]';
    const field = m.one(q) as unknown as { value: string };
    field.value = "acme_wm";
    m.fire(q, "input");
    assert.match(m.text(), /Two projects are named ACME_WM/);
    cmd.value = "";
    m.fire("textarea", "input");
    m.fire(foldBtn(m) as never, "click");
    assert.equal(foldBtn(m).getAttribute("aria-expanded"), "true", "it does not close over an error");
    field.value = "ACME_BAR";
    m.fire(q, "input");
    assert.equal(foldBtn(m).getAttribute("aria-expanded"), "true", "it stays while the owner types in it");
    m.fire(foldBtn(m) as never, "click");
    assert.equal(foldBtn(m).getAttribute("aria-expanded"), "false");
  });
});

test("V0.stack-explains-itself: a stack with no command shows its names folded, and a changed name has its own Save", () => {
  const { tryCmd: _t, rollbackCmd: _r, ...plain } = STACK;
  const updates: Record<string, unknown>[] = [];
  withMount(
    h(
      SetContext.Provider,
      { value: { readOnly: false, saved: () => {} } },
      h(StackPage, {
        stack: plain,
        projects: PROJECTS,
        hosts: HOSTS,
        actions: { create: async () => ({ error: null }), update: async (_h, a) => (updates.push(a), null), delete: async () => null },
        onDeleted: () => {},
      }),
    ),
    (m) => {
      assert.equal(foldBtn(m).getAttribute("aria-expanded"), "false");
      assert.doesNotMatch(m.text(), /slug|\benv\b|environment/i);
      m.fire(foldBtn(m) as never, "click");
      const q = 'input[aria-label="Folder name for acme-bar"]';
      (m.one(q) as unknown as { value: string }).value = "BAR";
      m.fire(q, "input");
      assert.ok(!m.all("button").some((b) => b.text.includes("Save projects")));
      m.fire(m.all("button").find((b) => b.text.includes("Save names"))!, "click");
      assert.deepEqual((updates[0].projects as { envSlug: string }[]).map((x) => x.envSlug), ["ACME_WM", "BAR"]);
    },
  );
});

// ---- 4. Saved Stacks in New → Workspace ----

test("picking a saved Stack in New → Workspace populates stackId + ordered projects in 1 tap", () => {
  const ctx: FormCtx = { projects: PROJECTS, profiles: { [H1]: [] }, hosts: HOSTS, stacks: [STACK] };
  const f0 = { ...initialForm(), host: H1, goal: true };
  const f1 = pickWorkspaceStack(f0, STACK, ctx);
  assert.equal(f1.stackId, STACK.id);
  assert.deepEqual(f1.workspaceProjects, [`${H1}/p_wm`, `${H1}/p_bar`]);
  assert.equal(f1.projectId, `${H1}/p_wm`);

  const args = createArgs(f1, ctx, { text: "Build style protocol" }, f1.projectId ?? undefined, undefined, { canWorkspaces: true });
  assert.deepEqual(args.goal, { projects: [`${H1}/p_wm`, `${H1}/p_bar`], stackId: STACK.id });

  // Customizing projects manually clears stackId.
  const f2 = toggleWorkspaceProject(f1, PROJECTS[2], ctx);
  assert.equal(f2.stackId, undefined);
  assert.deepEqual(f2.workspaceProjects, [`${H1}/p_wm`, `${H1}/p_bar`, `${H1}/p_cfg`]);
});

// ---- 5. Live on <host>, stale commits, header kicker & Try error parsing ----

test("Live on <host> uses friendly host name (never 'laptop') in Row 3 and header kicker", () => {
  assert.equal(hostDisplayName(H1, HOSTS), "host-a");
  assert.equal(hostDisplayName(hid("UNKNOWN"), HOSTS), "this host");

  const live = makeGoal({ liveSlot: { stackId: STACK.id, at: "2026-12-28T10:00:00Z" } });
  const stale = makeGoal({ liveSlot: { stackId: STACK.id, at: "2026-12-28T10:00:00Z", movedBranches: 2 } });

  assert.equal(workspaceLiveLabel(live, HOSTS, false), "Live on host-a");
  assert.equal(workspaceLiveLabel(stale, HOSTS, false), "Live on host-a · 2 new commits");
  assert.equal(workspaceLiveLabel(stale, HOSTS, true), "Live · 2 new");

  assert.equal(workspaceMetaLine(live, {}, PROJECTS, HOSTS), "acme-wm · acme-bar · Live on host-a");
  assert.equal(workspaceMetaLine(stale, {}, PROJECTS, HOSTS), "acme-wm · acme-bar · Live on host-a · 2 new commits");
  assert.doesNotMatch(workspaceMetaLine(live, {}, PROJECTS, HOSTS), /laptop/i);

  assert.equal(goalKicker(live, {}, PROJECTS, HOSTS), "acme-wm · acme-bar · Live on host-a");
  assert.equal(goalKicker(stale, {}, PROJECTS, HOSTS), "acme-wm · acme-bar · Live · 2 new");
  assert.equal(tryButtonLabel(live), "Try");
  assert.equal(tryButtonLabel(stale), "Try · 2 new");
  assert.equal(tryButtonLabel({ liveSlot: stale.liveSlot, tryRun: { kind: "try", running: true, at: "" } }), "Trying…");
});

test("parseTryError decodes single-branch dirty, multi-branch dirty, and merge conflict details", () => {
  const t1 = thread(`${H1}/t1`, "seen", "seen", { hostId: H1 });
  const singleDirty = parseTryError(
    {
      ok: false,
      error: "acme-wm (fix-focus) has uncommitted files not in HEAD",
      result: { code: "dirty", multiBranch: false, dirty: [{ projectName: "acme-wm", branch: "fix-focus", threadId: "t1", changeId: "c1", dirtyFiles: 2 }] },
    },
    H1,
    { [t1.id]: t1 },
  );
  assert.equal(singleDirty.kind, "dirty");
  if (singleDirty.kind === "dirty") {
    assert.equal(singleDirty.multiBranch, false);
    assert.equal(singleDirty.dirty[0].threadId, `${H1}/t1`);
    assert.equal(singleDirty.dirty[0].dirtyFiles, 2);
  }

  const conflict = parseTryError(
    {
      ok: false,
      error: "merge conflict in acme-wm between feat/a and feat/b",
      result: { code: "conflict", project: "acme-wm", branchA: "feat/a", branchB: "feat/b", conflictedFiles: ["src/layout.rs", "src/protocol.rs"] },
    },
    H1,
    {},
  );
  assert.equal(conflict.kind, "conflict");
  if (conflict.kind === "conflict") {
    assert.deepEqual(conflict.conflictedFiles, ["src/layout.rs", "src/protocol.rs"]);
  }

  assert.match(tryRunSummary({ kind: "try", running: true, at: "2026-12-28T10:00:00Z" }, Date.parse("2026-12-28T10:01:00Z")), /^Try running…$/);
  assert.match(tryRunSummary({ kind: "try", ok: true, exit: 0, at: "2026-12-28T10:00:00Z", endedAt: "2026-12-28T10:00:30Z" }, Date.parse("2026-12-28T10:01:00Z")), /^Try succeeded/);
  assert.match(tryRunSummary({ kind: "rollback", ok: false, exit: 2, at: "2026-12-28T10:00:00Z", endedAt: "2026-12-28T10:00:30Z" }, Date.parse("2026-12-28T10:01:00Z")), /^Rollback failed \(exit 2\)/);
});

// ---- 6. Close live-workspace warning with rollback checkbox ----

test("ConfirmDialog renders optional live rollback checkbox and writes back checked state", () => {
  const check = { label: "Also roll back host-a", checked: false };
  let answer: boolean | null = null;
  withMount(
    h(ConfirmDialog, {
      a: {
        title: "Close “Protocol v1”?",
        text: "This workspace is currently live on host-a. You can undo closing the workspace.",
        check,
        confirm: "Close workspace",
        danger: true,
      },
      onDone: (ok) => (answer = ok),
    }),
    (m) => {
      assert.match(m.text(), /currently live on host-a/);
      assert.match(m.text(), /Also roll back host-a/);
      const cb = m.one('.cfm-chk input[type="checkbox"]') as unknown as { checked: boolean };
      cb.checked = true;
      m.fire('.cfm-chk input[type="checkbox"]', "change");
      assert.equal(check.checked, true);
      const confirmBtn = m.all("button").find((b) => b.text.includes("Close workspace"));
      assert.ok(confirmBtn);
      m.fire(confirmBtn!, "click");
    },
  );
  assert.equal(answer, true);
  assert.equal(check.checked, true);
});

// ---- 7. Selective per-branch Ship sheet ----

test("shipCandidates and ShipSheetOverlay classify Push & open PR, Push N new commits, Still working, and Uncommitted edits", () => {
  const tWm = thread(`${H1}/t1`, "seen", "seen", {
    hostId: H1,
    projectId: `${H1}/p_wm`,
    changes: [
      makeChange({
        id: "c_new",
        branch: "feat/wm-frame",
        conditions: [{ type: "pushed", status: "pending", reason: "2 commits not pushed", source: "observed", at: "2026-12-28T10:00:00Z" }],
      }),
      makeChange({
        id: "c_dirty",
        branch: "fix/wm-dirty",
        conditions: [
          { type: "pushed", status: "pending", reason: "1 commit not pushed", source: "observed", at: "2026-12-28T10:00:00Z" },
          { type: "clean", status: "pending", reason: "3 files changed, not committed", source: "observed", at: "2026-12-28T10:00:00Z" },
        ],
      }),
    ],
  });
  const tBarPr = thread(`${H1}/t2`, "seen", "seen", {
    hostId: H1,
    projectId: `${H1}/p_bar`,
    changes: [
      makeChange({
        id: "c_pr",
        branch: "feat/bar-frame",
        phase: "review",
        pr: { url: "https://github.com/acme/acme-bar/pull/42", repo: "acme/acme-bar", number: 42, state: "OPEN", checks: "pass", conflict: false },
        conditions: [{ type: "pushed", status: "pending", reason: "3 commits not pushed", source: "observed", at: "2026-12-28T10:00:00Z" }],
      }),
    ],
  });
  const tRun = thread(`${H1}/t3`, "working", "working", {
    hostId: H1,
    projectId: `${H1}/p_bar`,
    running: true,
    changes: [
      makeChange({
        id: "c_run",
        branch: "feat/bar-wip",
        conditions: [{ type: "pushed", status: "pending", reason: "1 commit not pushed", source: "observed", at: "2026-12-28T10:00:00Z" }],
      }),
    ],
  });
  const g = makeGoal({ threads: [tWm.id, tBarPr.id, tRun.id] });
  const ts: Record<string, Thread> = { [tWm.id]: tWm, [tBarPr.id]: tBarPr, [tRun.id]: tRun };
  const cands = shipCandidates(g, ts, PROJECTS, STACK);
  assert.equal(cands.length, 4);
  const byBranch = Object.fromEntries(cands.map((c) => [c.branch, c]));
  assert.equal(byBranch["feat/wm-frame"].actionLabel, "Push & open PR");
  assert.equal(byBranch["feat/wm-frame"].selectable, true);
  assert.equal(byBranch["feat/bar-frame"].actionLabel, "Push 3 new commits to PR #42");
  assert.equal(byBranch["feat/bar-frame"].selectable, true);
  assert.equal(byBranch["fix/wm-dirty"].disabledReason, "Uncommitted edits");
  assert.equal(byBranch["fix/wm-dirty"].selectable, false);
  assert.equal(byBranch["feat/bar-wip"].disabledReason, "Still working");
  assert.equal(byBranch["feat/bar-wip"].selectable, false);

  assert.equal(shipOrderLabel(shipOrderNames(g, PROJECTS, STACK)), "Merge in stack order (acme-wm → acme-bar)");

  const shipped: unknown[] = [];
  const askedCommits: string[] = [];
  withMount(
    h(ShipSheetOverlay, {
      g,
      candidates: cands,
      projects: PROJECTS,
      stack: STACK,
      onClose: () => {},
      onAskCommit: async (c) => (askedCommits.push(c.branch), true),
      onShip: async (branches, ordered) => (shipped.push({ branches, ordered }), null),
    }),
    (m) => {
      assert.doesNotMatch(m.text(), /Combine into 1 PR/i);
      assert.match(m.text(), /Merge in stack order \(acme-wm → acme-bar\)/);
      assert.match(m.text(), /Still working/);
      assert.match(m.text(), /Uncommitted edits/);
      const askBtn = m.all("button").find((b) => b.text.includes("Ask to commit"));
      assert.ok(askBtn, "dirty branch shows 1-tap Ask to commit");
      m.fire(askBtn!, "click");
      const shipBtn = m.all("button").find((b) => b.text.includes("Ship 2 branches"));
      assert.ok(shipBtn, "primary button counts the 2 selectable branches");
      m.fire(shipBtn!, "click");
    },
  );
  assert.deepEqual(askedCommits, ["fix/wm-dirty"]);
  assert.deepEqual(shipped, [
    {
      branches: [
        { thread: tWm.id, change: "c_new" },
        { thread: tBarPr.id, change: "c_pr" },
      ],
      ordered: true,
    },
  ]);
});

// ---- 8. CondAfter dependency badges & dependency-gated Merge all ready ----

test("CondAfter renders dedicated pending/fail badges (never raw 'after' word) and gates Merge all ready", () => {
  const pendingChg = makeChange({
    id: "c_dep_wait",
    phase: "review",
    ready: "Merge",
    pr: { url: "https://github.com/acme/acme-bar/pull/42", repo: "acme/acme-bar", number: 42, state: "OPEN", checks: "pass", conflict: false, head: "aaaa1111" },
    offers: [{ id: "m1", label: "Merge", run: "fyr", effect: "pr.merge", by: "observed", digest: "d1" }],
    conditions: [{ type: "after", status: "pending", reason: "Waiting for acme-wm #108", source: "observed", at: "2026-12-28T10:00:00Z" }],
  });
  const failedChg = makeChange({
    id: "c_dep_fail",
    phase: "review",
    conditions: [{ type: "after", status: "fail", reason: "Upstream acme-wm #108 was closed/reverted", source: "observed", at: "2026-12-28T10:00:00Z" }],
  });
  const okChg = makeChange({
    id: "c_ok",
    phase: "review",
    ready: "Merge",
    pr: { url: "https://github.com/acme/acme-wm/pull/108", repo: "acme/acme-wm", number: 108, state: "OPEN", checks: "pass", conflict: false, head: "bbbb2222" },
    offers: [{ id: "m2", label: "Merge", run: "fyr", effect: "pr.merge", by: "observed", digest: "d2" }],
    conditions: [{ type: "after", status: "ok", source: "observed", at: "2026-12-28T10:00:00Z" }],
  });

  assert.deepEqual(afterCondition(pendingChg), { status: "pending", text: "Waiting for acme-wm #108" });
  assert.deepEqual(afterCondition(failedChg), { status: "fail", text: "Upstream acme-wm #108 was closed/reverted" });
  assert.equal(afterCondition(okChg), null);

  const t1 = thread(`${H1}/t1`, "seen", "seen", { hostId: H1, changes: [pendingChg, okChg] });
  const merges = greenMerges([
    { thread: t1, change: pendingChg },
    { thread: t1, change: okChg },
  ]);
  assert.deepEqual(merges.map((m) => m.change), ["c_ok"], "greenMerges excludes CondAfter-blocked changes");
  assert.equal(workspaceReadyMerges(makeGoal({ threads: [t1.id] }), { [t1.id]: t1 }), 1, "workspaceReadyMerges excludes CondAfter-blocked changes");

  const fakeApi = {} as unknown as Api;
  withMount(h(ApiContext.Provider, { value: fakeApi }, h(ChangeCard, { c: pendingChg, onRun: () => {} })), (m) => {
    const dep = m.one(".chdep.pending");
    assert.equal(dep.text, "Waiting for acme-wm #108");
    assert.equal(m.find(".chcond"), null, "CondAfter is not duplicated in raw chcond list");
  });

  withMount(h(ApiContext.Provider, { value: fakeApi }, h(ChangeCard, { c: failedChg, onRun: () => {} })), (m) => {
    const dep = m.one(".chdep.fail");
    assert.equal(dep.text, "Upstream acme-wm #108 was closed/reverted");
  });
});

test("V0.public-repo: no personal project names or hardcoded 'laptop' in stack UI copy", () => {
  const g = makeGoal({ liveSlot: { stackId: STACK.id, at: "2026-12-28T10:00:00Z" } });
  assert.equal(workspaceLiveLabel(g, [{ id: TH, name: "host-a" }]), "Live on this host");
  assert.equal(workspaceLiveLabel(g, HOSTS), "Live on host-a");
});
