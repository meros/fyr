// Desktop and phone stay in step: Undo is offered for each front's own time and no longer; a PR picked in a thread
// survives the thread's own updates; desktop deep links open Settings; both fronts draw the inbox's sections from the
// same shared view and component; a project's page opens inside Settings on both; the setup card counts every host and
// project; a screen that fails to render fails alone and recovers on the next thread; the phone's open thread leaves on
// archive and snooze through the same actions as the desktop; the decision cards hold still while an answer is on its
// way, count what waits after them and send no blank Change line, on both fronts.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h, type ComponentChild } from "preact";
import { mount, withMount } from "./dom.ts";
import { fakeApi, phoneApp, phoneProps, PHONE, threadDTO, type Calls } from "./phone-props.ts";
import { declaration, sourceFiles } from "./source.ts";
import { ApiContext } from "../src/api/api-context.ts";
import { useThreadCommands, BusyCommandsContext, type ThreadCommands } from "../src/state/commands.ts";
import { Inbox } from "../src/features/inbox/inbox.tsx";
import { DecisionCard } from "../src/features/thread/decision-card.tsx";
import { DecisionPendingContext } from "../src/features/thread/decision-ui.tsx";
import { MAllow, MAsk } from "../src/phone/phone-cards.tsx";
import { initCard, type CardState } from "../src/features/thread/question.ts";
import type { Decision } from "../src/state/types/thread.ts";
import { recordUndo, undoCommands, undoLive, UNDO_MS } from "../src/state/undo.ts";
import { sections } from "../src/features/inbox/inbox-order.ts";
import { PHONE_UNDO_MS } from "../src/app/mobile.ts";
import { resolveSelectedPr } from "../src/features/changes/pr.ts";
import { desktopDeepLink } from "../src/app/nav.ts";
import { parseRoute } from "../src/app/route.ts";
import { deskUrl, homeUrl } from "../src/app/desk-history.ts";
import { inboxSectionHint, inboxSectionView } from "../src/features/inbox/inbox-sections.ts";
import type { QueueEntry } from "../src/features/inbox/slot-queue.ts";
import { needsThread, thread } from "./helpers.ts";

/** Lets a state update of a harness land (a hook's setters render on a later turn). */
const flush = () => new Promise((r) => setImmediate(r));

test("undoLive and undoCommands respect custom undoMs (PHONE_UNDO_MS vs UNDO_MS)", () => {
  const now = 1_000_000;
  const u = recordUndo("settle", ["t1"], now);

  assert.equal(undoLive(u, now + PHONE_UNDO_MS - 1, PHONE_UNDO_MS), true);
  assert.equal(undoLive(u, now + PHONE_UNDO_MS, PHONE_UNDO_MS), false, "expired at PHONE_UNDO_MS on phone");
  assert.equal(undoLive(u, now + PHONE_UNDO_MS, UNDO_MS), true, "still live at PHONE_UNDO_MS on desktop");
  assert.equal(undoLive(u, now + UNDO_MS, UNDO_MS), false, "expired at UNDO_MS on desktop");

  assert.deepEqual(undoCommands(u, now + PHONE_UNDO_MS - 1, PHONE_UNDO_MS), [{ action: "thread.unsettle", threadId: "t1" }]);
  assert.equal(undoCommands(u, now + PHONE_UNDO_MS, PHONE_UNDO_MS), null);
  assert.deepEqual(undoCommands(u, now + PHONE_UNDO_MS), [{ action: "thread.unsettle", threadId: "t1" }], "default window stays UNDO_MS");
});

/** The thread commands of a front whose Undo lasts `undoMs`, on an Api that takes every command. The test moves the
 *  clock (`t.mock.timers` with Date only: timers run as they do). */
async function withCommands(undoMs: number, f: (c: () => ThreadCommands, sent: Calls) => Promise<void>): Promise<void> {
  const sent: Calls = [];
  const api = fakeApi(sent, { command: async (...args: unknown[]) => (sent.push({ path: "api.command", args }), { ok: true }) });
  let cmds!: ThreadCommands;
  function Harness() {
    cmds = useThreadCommands({ undoMs, hostIdOf: () => "TEST-H1" as never });
    return null;
  }
  const m = mount(h(ApiContext.Provider, { value: api }, h(Harness, null)));
  try {
    await f(() => cmds, sent);
  } finally {
    m.unmount();
  }
}

test("each front offers Undo for its own time and takes it back no later: the phone PHONE_UNDO_MS, the desktop UNDO_MS", async (t) => {
  t.mock.timers.enable({ apis: ["Date"], now: 1_000_000 });
  const clock = (ms: number) => t.mock.timers.tick(ms);
  for (const [undoMs, front] of [[PHONE_UNDO_MS, "phone"], [UNDO_MS, "desktop"]] as const) {
    await withCommands(undoMs, async (c, sent) => {
      await c().run("thread.settle", ["t1"]);
      await flush();
      assert.equal(c().canUndo(), true, `${front}: Undo right after the settle`);
      clock(undoMs - 1);
      assert.equal(c().canUndo(), true, `${front}: still within its time`);
      clock(1);
      assert.equal(c().canUndo(), false, `${front}: gone at its time`);
      const before = sent.length;
      await c().doUndo();
      assert.equal(sent.length, before, `${front}: a late Undo sends nothing`);
    });
  }
  // the phone's shorter time is the phone's alone: the desktop still undoes at the phone's limit
  await withCommands(UNDO_MS, async (c, sent) => {
    await c().run("thread.settle", ["t1"]);
    await flush();
    clock(PHONE_UNDO_MS);
    await c().doUndo();
    assert.deepEqual(sent.at(-1)?.args.slice(1, 3), ["thread.unsettle", "t1"]);
  });
  // an Undo that is not a thread command (a project's Archive) keeps the same time
  await withCommands(PHONE_UNDO_MS, async (c) => {
    let undone = 0;
    c().offerUndo("Archived acme", async () => (undone++, null));
    await flush();
    clock(PHONE_UNDO_MS);
    await c().doUndo();
    assert.equal(undone, 0);
  });
});

test("MThread selectedPr resolution preserves navigated PR across thread switches", () => {
  const pr1 = "https://github.com/acme/repo/pull/1";
  const pr2 = "https://github.com/acme/repo/pull/2";
  const pr3 = "https://github.com/acme/repo/pull/3";

  // Navigating to a different thread with a specific PR keeps that PR (not wiped to null).
  assert.deepEqual(resolveSelectedPr({ id: "t1", url: pr1 }, "t2", pr2), { id: "t2", url: pr2 });
  assert.deepEqual(resolveSelectedPr(null, "t2", pr2), { id: "t2", url: pr2 });

  // Navigating to a different thread without a specific PR clears the previous thread's PR.
  assert.equal(resolveSelectedPr({ id: "t1", url: pr1 }, "t2", undefined), null);

  // Staying on the same thread and clearing `pr` (e.g. tab switch or header PR click) keeps the thread's selection.
  assert.deepEqual(resolveSelectedPr({ id: "t1", url: pr3 }, "t1", undefined), { id: "t1", url: pr3 });
  assert.deepEqual(resolveSelectedPr({ id: "t1", url: pr1 }, "t1", pr2), { id: "t1", url: pr2 });

  // The thread screen of both fronts resolves its PR with this one function in one effect (useThreadView); no second
  // effect clears it on a thread switch (two effects raced and dropped the PR the owner navigated to). The phone gives
  // it the PR of its screen's history entry.
  const view = declaration("useThreadView").code;
  assert.match(view, /resolveSelectedPr\(prev,\s*t\.id,\s*linkedPr\)/);
  assert.match(declaration("MThread").code, /useThreadView\(t,\s*setTab,\s*p\.pr\)/);
  for (const name of ["useThreadView", "MThread", "ThreadPane"]) assert.doesNotMatch(declaration(name).code, /setSelectedPr\(null\)/, name);
});

test("desktop URL deep-links resolve ?settings=... and ?project=... into Settings PageRef", () => {
  assert.deepEqual(desktopDeepLink("?settings"), { page: "providers" });
  assert.deepEqual(desktopDeepLink("?settings="), { page: "providers" });
  assert.deepEqual(desktopDeepLink("?mock=1&settings=providers"), { page: "providers" });
  assert.deepEqual(desktopDeepLink("?settings=providers/claude"), { page: "providers", sub: "claude" });
  assert.deepEqual(desktopDeepLink("?settings=providers/host-a/work"), { page: "providers", host: "host-a", sub: "work" });
  assert.deepEqual(desktopDeepLink("?settings=hosts/host-a/updates"), { page: "hosts", sub: "host-a", focus: "updates" });
  assert.deepEqual(desktopDeepLink("?settings=projects/p_web"), { page: "projects", sub: "p_web" });
  assert.deepEqual(desktopDeepLink("?settings=projects/group/g_1"), { page: "projects", sub: "group/g_1" });
  assert.deepEqual(desktopDeepLink("?mock=1&project=p_web"), { page: "projects", sub: "p_web" });

  assert.equal(desktopDeepLink("?mock=1"), null);
  assert.equal(desktopDeepLink("?open=t_1"), null);
  assert.equal(desktopDeepLink("?changes"), null);
  assert.equal(desktopDeepLink("?dialog=settings&page=hosts"), null);

  const settingsInit = parseRoute("?mock=1&settings=providers");
  assert.deepEqual(settingsInit, { kind: "settings", at: { page: "providers" } });

  const projectInit = parseRoute("?mock=1&project=p_web");
  assert.deepEqual(projectInit, { kind: "settings", at: { page: "projects", sub: "p_web" } });

  assert.equal(deskUrl("?mock=1&settings=providers", "t_a"), "/?mock=1&open=t_a");
  assert.equal(deskUrl("?mock=1&project=p_web", "t_a"), "/?mock=1&open=t_a");
  assert.equal(homeUrl("?mock=1&settings=providers"), "/?mock=1");
  assert.equal(homeUrl("?mock=1&project=p_web"), "/?mock=1");
});

test("InboxSections shared state produces identical sections on desktop and phone", () => {
  const now = Date.parse("2026-11-14T10:00:00Z");
  const tAsk = needsThread("t_ask", "asking", "answer");
  const tSettle = needsThread("t_settle", "done", "settle");
  const tPinned = needsThread("t_pin", "asking", "answer", { pinnedAt: "2026-11-14T09:00:00Z" });
  const tWork1 = thread("t_w1", "working", "working");
  const tWork2 = thread("t_w2", "waiting", "working");
  const tWork3 = thread("t_w3", "waiting", "working");
  const tSeen = thread("t_seen", "seen", "seen");
  const tSnoozed = thread("t_snz", "snoozed", "snoozed", { view: { snoozeUntil: "2026-11-14T11:00:00Z" } });

  const queue: QueueEntry[] = [
    { host: "h1", owner: "t_w2", kind: "test", pos: 1, priority: false },
    { host: "h1", owner: "t_w3", kind: "test", pos: 2, priority: false },
  ];
  const map = Object.fromEntries([tAsk, tSettle, tPinned, tWork1, tWork2, tWork3, tSeen, tSnoozed].map((t) => [t.id, t]));
  const sec = sections(map, queue);

  const deskNeeds = inboxSectionView({ key: "needs", sec, rows: sec, open: {}, expanded: {}, guest: null, queue, ordering: false, now, phone: false });
  const phoneNeeds = inboxSectionView({ key: "needs", sec, rows: sec, open: {}, expanded: {}, guest: null, queue, ordering: false, now, phone: true });
  assert.deepEqual(deskNeeds.list.map((t) => t.id), phoneNeeds.list.map((t) => t.id));
  assert.deepEqual(deskNeeds.shown.map((t) => t.id), phoneNeeds.shown.map((t) => t.id));
  assert.ok(!deskNeeds.list.some((t) => t.id === "t_pin"), "pinned thread excluded from section list");
  assert.deepEqual(deskNeeds.heads, phoneNeeds.heads);
  assert.deepEqual(deskNeeds.settleOffers, phoneNeeds.settleOffers);
  assert.equal(deskNeeds.settleOffers.any, true);

  // Moving section: reorder splits queued rows out of shown without spurious hasMore on either front (when Moving is unfolded).
  const deskOrd = inboxSectionView({ key: "working", sec, rows: sec, open: { working: true }, expanded: {}, guest: null, queue, ordering: true, now, phone: false });
  const phoneOrd = inboxSectionView({ key: "working", sec, rows: sec, open: { working: true }, expanded: {}, guest: null, queue, ordering: true, now, phone: true });
  assert.equal(deskOrd.ord, true);
  assert.equal(phoneOrd.ord, true);
  assert.equal(deskOrd.reorder, true);
  assert.equal(phoneOrd.reorder, true);
  assert.deepEqual(deskOrd.inQueue.map((t) => t.id), ["t_w2", "t_w3"]);
  assert.deepEqual(phoneOrd.inQueue.map((t) => t.id), ["t_w2", "t_w3"]);
  assert.deepEqual(deskOrd.shown.map((t) => t.id), ["t_w1"]);
  assert.deepEqual(phoneOrd.shown.map((t) => t.id), ["t_w1"]);
  assert.equal(deskOrd.hasMore, false);
  assert.equal(phoneOrd.hasMore, false);

  // Phone multi-select suppresses reorder button.
  const phoneSel = inboxSectionView({ key: "working", sec, rows: sec, open: { working: true }, expanded: {}, guest: null, queue, ordering: false, selecting: true, now, phone: true });
  assert.equal(phoneSel.reorder, false);

  // Hints match across both fronts; Finished uses the consistent Settle all button instead of a desktop-only hint.
  assert.equal(inboxSectionHint("working", sec.working, now), "2 waiting");
  assert.equal(inboxSectionHint("seen", sec.seen, now), "");
  assert.equal(inboxSectionHint("snoozed", sec.snoozed, now), inboxSectionHint("snoozed", sec.snoozed, now));
  assert.equal(inboxSectionHint("settled", [], now), "");
  const deskFin = inboxSectionView({ key: "seen", sec, rows: sec, open: {}, expanded: {}, guest: null, queue, ordering: false, now, phone: false });
  const phoneFin = inboxSectionView({ key: "seen", sec, rows: sec, open: {}, expanded: {}, guest: null, queue, ordering: false, now, phone: true });
  assert.deepEqual(deskFin.finishedSettle, phoneFin.finishedSettle);
  assert.equal(deskFin.finishedSettle.any, true);
});


// ---- the inbox: one component on both fronts ----

/** The desktop's inbox list for these threads, as app.tsx draws it. */
function desktopInbox(threads: ReturnType<typeof thread>[], calls: Calls): ComponentChild {
  const map = Object.fromEntries(threads.map((t) => [t.id, t]));
  const sec = sections(map);
  const noop = () => undefined;
  return h(
    ApiContext.Provider,
    { value: fakeApi(calls) },
    h(Inbox, {
      sec,
      yours: sec.needs.length,
      rows: sec,
      guest: null,
      now: Date.parse("2026-11-14T09:00:00Z"),
      selected: null,
      picked: new Set<string>(),
      open: {},
      expanded: {},
      unfolded: new Set<string>(),
      onFold: noop,
      query: "",
      searchRef: { current: null },
      searchable: [],
      quietHits: 0,
      filter: { hosts: [], projects: [], sel: { hostsOff: [], project: null }, empty: null, toggleHost: noop, setProject: noop, clear: noop },
      onQuery: noop,
      onClick: noop,
      onToggle: noop,
      onExpand: noop,
      onNew: noop,
      onFocusZone: noop,
      openProject: noop,
    }),
  );
}

test("both fronts draw the inbox's sections with the same shared component, in the same order", () => {
  const dtos = [threadDTO("t_ask", "asking", "needs", { attention: { state: "asking", section: "needs", reason: "", group: "answer" } }), threadDTO("t_w", "working", "working"), threadDTO("t_seen", "seen", "seen")];
  const marks = (sel: string) => (m: { all(s: string): { getAttribute(k: string): string | null }[] }) => m.all(sel).map((e) => e.getAttribute("data-mk"));
  const { p, calls } = phoneProps({ threads: dtos });
  const phone = withMount(phoneApp(p, fakeApi(calls)), marks('[data-mk^="sec:"]'), PHONE);
  const desk = withMount(desktopInbox(Object.values(p.store.threads), []), marks('[data-mk^="sec:"]'));
  assert.ok(phone.length >= 3, `the phone draws its sections: ${phone.join(", ")}`);
  assert.deepEqual(desk, phone);
});

// ---- Settings, setup, boundaries ----

test("a project's page opens inside Settings on both fronts: the phone asks Settings for it, and no phone-only project screen exists", () => {
  const asked: unknown[] = [];
  const { p, calls } = phoneProps({ at: { screen: { name: "settings", page: "projects", sub: "p_web" }, sheet: null }, over: { settings: (at) => (asked.push(at), h("p", { class: "pg" }, "page")) } });
  withMount(phoneApp(p, fakeApi(calls)), (m) => assert.ok(m.find(".m-settings .pg")), PHONE);
  assert.deepEqual(asked, [{ page: "projects", sub: "p_web" }]);
  assert.deepEqual(
    sourceFiles(/\.tsx?$/)
      .filter((f) => /\bfunction MProject\b/.test(f.code))
      .map((f) => f.path),
    [],
  );
  // Settings (both fronts) draws a project with the shared editor, and its page fails alone and recovers on the next
  // page (app.tsx cannot be rendered here: it starts the app when it loads).
  assert.match(declaration("pageView").code, /<ProjectPageEditor\b/);
  assert.equal(declaration("Settings").code.match(/<Boundary name="This page" resetKey=\{pageKey\(/g)?.length, 2, "the phone's page and the desktop's");
});

test("the setup card on both fronts counts every host and project, also those this device hides", async () => {
  const setups: unknown[] = [];
  const hosts = [{ name: "host-a", online: true, id: "H-A" as never }];
  const { p, calls } = phoneProps({ hosts: [], over: { allHosts: hosts, allProjects: [] } });
  const api = fakeApi(calls, { setup: async (id: unknown) => (setups.push(id), { ok: false, error: "x" }) } as never);
  const m = mount(phoneApp(p, api), PHONE);
  try {
    assert.deepEqual(setups, ["H-A"], "the phone asks the host the device hides");
    m.rerender(phoneApp({ ...p, allProjects: [{ id: "p1", name: "acme" } as never] }, api));
    assert.deepEqual(setups, ["H-A", "H-A"], "a new project anywhere asks again");
  } finally {
    m.unmount();
  }
  // without the unfiltered list (a front that has no hidden hosts) the store's own
  const own = phoneProps({}, []);
  const setups2: unknown[] = [];
  withMount(phoneApp(own.p, fakeApi([], { setup: async (id: unknown) => (setups2.push(id), { ok: false, error: "x" }) } as never)), () => undefined, PHONE);
  assert.deepEqual(setups2, ["TEST-H1"]);
  // The desktop's card and the phone's slices come from the unfiltered store (desktop.tsx, app-shell.tsx, by symbol).
  assert.match(declaration("DesktopApp").code, /<SetupInboxCard hosts=\{fullStore\.hostList\} projectCount=\{fullStore\.projects\.length\}/);
  const slices = declaration("shellSlices").code;
  assert.match(slices, /allHosts: s\.fullStore\.hostList,/);
  assert.match(slices, /allProjects: s\.fullStore\.projects,/);
});

test("on the phone a screen that fails to render fails alone, and the thread screen recovers on the next thread", () => {
  const quiet = console.error;
  console.error = () => undefined;
  try {
    const calls: Calls = [];
    const api = fakeApi(calls);
    const threads = [threadDTO("t2", "seen", "seen")];
    const inbox = phoneProps({ threads }, calls).p;
    withMount(phoneApp({ ...inbox, inbox: { ...inbox.inbox, rows: undefined as never } }, api), (m) => assert.match(m.one(".crash").text, /^The inbox could not be shown\./), PHONE);
    // a record the thread screen cannot draw (a field that throws when read)
    const broken = { ...inbox.store.threads.t2, id: "t1" };
    Object.defineProperty(broken, "parent", {
      get() {
        throw new Error("broken record");
      },
    });
    const on = (id: string, thread?: typeof broken) => phoneApp(phoneProps({ threads, at: { screen: { name: "thread", id }, sheet: null }, ...(thread ? { over: { open: { thread } } } : {}) }, calls).p, api);
    const m = mount(on("t1", broken), PHONE);
    try {
      assert.match(m.one(".crash").text, /^This thread could not be shown\./);
      assert.ok(m.find(".m-app"), "the rest of the phone stays");
      m.rerender(on("t2"));
      assert.equal(m.find(".crash"), null, "another thread draws again");
      assert.ok(m.find(".m-thread"));
    } finally {
      m.unmount();
    }
  } finally {
    console.error = quiet;
  }
});

test("both fronts draw inside the same providers: the desktop's shell, banners, menu and viewers sit in AppProviders", () => {
  // app.tsx starts the app when it loads, so it is read by symbol: App draws the phone or the desktop inside one
  // <AppProviders {...providers}> (the contexts every screen reads) and one ShellProvider (the slices both fronts read).
  const app = declaration("App").code;
  assert.equal(app.match(/<AppProviders \{\.\.\.providers\}>/g)?.length, 1, "one for both fronts");
  const inside = app.slice(app.indexOf("<AppProviders {...providers}>"), app.indexOf("</AppProviders>"));
  assert.ok(inside.includes("<ShellProvider value={shellSlices(s, opened)}>"), "the slices are inside AppProviders");
  for (const part of ["<PhoneApp", "<DesktopApp s={s} banner={banner} />", "status={banner}"]) assert.ok(inside.includes(part), `${part} is inside AppProviders`);
  const desk = declaration("DesktopApp").code;
  for (const part of ['<div class="shell">', "{banner}", "{ctxMenu}", "<PreviewViewer", "<CompareViewer", "<FileViewer"]) assert.ok(desk.includes(part), `the desktop's ${part} is in its shell`);
  assert.match(declaration("AppBanner").code, /<SystemBanner\b/, "the banner both fronts draw");
});

// ---- the open thread's commands ----

test("the phone's open thread runs settle, archive and snooze-until-wait through the same leaving actions as the desktop", () => {
  // MThread's tab body hands its commands to LeavingActions (app-nav.tsx: they leave the open thread once the host took
  // them, U8); every other command goes to the shared thread commands. By symbol: the tab body's run is a closure.
  const screen = declaration("MThread").code;
  assert.match(screen, /if \(a === "thread\.settle"\) return actions\.settle\(\[t\.id\]\);/);
  assert.match(screen, /if \(a === "thread\.archive"\) return actions\.archive\(\[t\.id\]\);/);
  assert.match(screen, /if \(a === "thread\.snoozeUntilWait"\) return actions\.snooze\(\{ action: "thread\.snoozeUntilWait", ids: \[t\.id\]/);
});

test("the phone's thread menu shows Mark unseen as busy while it is on its way, as the desktop's does", () => {
  const { p, calls } = phoneProps({ threads: [threadDTO("t1", "seen", "seen")], at: { screen: { name: "thread", id: "t1" }, sheet: { kind: "thread-menu", ids: ["t1"] } } });
  const draw = (busy: string[]) => h(BusyCommandsContext.Provider, { value: new Set(busy) }, phoneApp(p, fakeApi(calls)));
  const m = mount(draw([]), PHONE);
  try {
    // V0.calm-5x: Mark unseen lives under More… in the action sheet.
    const more = m.all(".m-sheet .m-mi").find((b) => /More…/.test(b.text));
    assert.ok(more, "the thread menu folds rare actions behind More…");
    m.fire(more!, "click");
    const item = () => m.all(".m-sheet .m-mi").find((b) => /Mark unseen|Marking unseen/.test(b.text));
    assert.ok(item(), "the thread menu offers Mark unseen");
    assert.equal(item()!.disabled, false);
    m.rerender(draw(["thread.markUnseen:t1"]));
    assert.equal(item()!.disabled, true);
    assert.match(item()!.text, /Marking unseen…/);
  } finally {
    m.unmount();
  }
});

test("a handover to another host opens the new thread after the sheet has left the history", () => {
  // The cross-host form's close runs through the sheet's goScreen (after the sheet's Back), not a bare nav.go.
  assert.match(declaration("MSheets").code, /if \(next\) goScreen\(\{ screen: \{ name: "thread", id: next \}, sheet: null \}\)\(\);/);
});

// ---- decision cards on both fronts ----

const URL = "https://example.com/acme/x/pull/7";
const merge: Decision = { id: "m1", kind: "effect", effect: { action: "pr.merge", args: { pr: URL } } };
const approval = (id: string): Decision => ({ id, kind: "approval", tool: "Bash", input: { command: "git status" } });
const ask = (id: string, n = 1): Decision => ({ id, kind: "ask", questions: Array.from({ length: n }, (_, i) => ({ question: `Q${i}?`, multiSelect: i === 0, options: [{ label: `A${i}` }, { label: `B${i}` }] })) });

/** The merge card of one front, with what it sends recorded. */
function mergeCard(front: "desktop" | "phone", sent: unknown[], pending = false): ComponentChild {
  const t = thread("t1", "asking", "needs", { decisions: [merge] });
  const card =
    front === "desktop"
      ? h(DecisionCard, { d: merge, more: 0, card: null, onCard: () => undefined, onAllow: (_d, ok, change) => void sent.push([ok, change]) })
      : h(MAllow, { d: merge, t, host: "", commit: (ok, change) => void sent.push([ok, change]) });
  return h(DecisionPendingContext.Provider, { value: pending }, card);
}

test("on both fronts the Change… line sends the owner's words and never a blank line", () => {
  for (const front of ["desktop", "phone"] as const) {
    const sent: unknown[] = [];
    withMount(
      mergeCard(front, sent),
      (m) => {
        m.fire('.dec-op[data-choice="change"]', "click");
        const field = m.one(".decl-in") as unknown as { value: string };
        for (const text of ["   ", "Rebase first"]) {
          field.value = text;
          m.fire(".decl-in", "input");
          m.fire(".decl-in", "keydown", { key: "Enter" });
        }
        assert.deepEqual(sent, [[false, "Rebase first"]], front);
      },
      front === "phone" ? PHONE : {},
    );
  }
});

test("on both fronts a decision's choices are off while an answer of its thread is on its way", () => {
  for (const front of ["desktop", "phone"] as const) {
    withMount(mergeCard(front, [], true), (m) => {
      const choices = m.all(".dec-op");
      assert.ok(choices.length >= 2);
      assert.ok(choices.every((b) => b.disabled), front);
    }, front === "phone" ? PHONE : {});
  }
});

test("on both fronts the card says how many decisions and run requests wait after it", () => {
  withMount(h(DecisionCard, { d: approval("a1"), more: 2, card: null, onCard: () => undefined, onAllow: () => undefined }), (m) => assert.match(m.text(), /\+2 more/));
  const runRequest = { id: "o1", label: "Run the tests", run: "script", request: true, by: "agent", digest: "x" };
  for (const decisions of [[ask("d1"), ask("d2"), ask("d3")], [approval("a1"), approval("a2")]]) {
    const { p, calls } = phoneProps({
      threads: [threadDTO("t1", "asking", "needs", { decisions, offers: [runRequest] as never })],
      at: { screen: { name: "thread", id: "t1" }, sheet: null },
      over: { open: { card: decisions[0].kind === "ask" ? initCard(decisions[0]) : null } },
    });
    withMount(phoneApp(p, fakeApi(calls)), (m) => assert.match(m.one(".m-ask").text, new RegExp(`\\+${decisions.length} more`), "the decisions after this one and the waiting run request"), PHONE);
  }
});

test("the phone's Next question goes to the next question still open, past ones already answered", () => {
  const d = ask("d1", 3);
  // the first (a multi-select, which does not move on by itself) and the second are answered; the third is open
  let card: CardState = { ...initCard(d), picks: [["A0"], ["A1"], []] };
  withMount(
    h(MAsk, { d, card, onCard: (fn) => (card = fn(card)), submit: () => undefined, cancel: () => undefined }),
    (m) => {
      const bar = m.one(".m-abar button");
      assert.match(bar.text, /Next question/);
      m.fire(bar, "click");
      assert.equal(card.index, 2);
    },
    PHONE,
  );
});
