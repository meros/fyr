// V0.ux-shell-routing-scope (Decision 0049, Pillar 2): unit tests for unified AppRoute, desktop route history,
// ScopeFilterBar / ChangesBoard host+project filtering, ProjectFilter inline search (>= 9), and chrome parity.
import { test } from "node:test";
import assert from "node:assert/strict";
import { HOME_ROUTE, parseRoute, routesEqual, routeUrl } from "../src/app/route.ts";
import { isDeskEntry, popRouteStep, routeEntry, routeStep } from "../src/app/desk-history.ts";
import { navFromHistory, routeOfPhoneScreen, type Screen, type SheetKind } from "../src/app/nav.ts";
import { boardFilterView, boardItems } from "../src/features/changes/board.ts";
import { activeFilters, filterProjectChips, PROJECT_FILTER_SEARCH_THRESHOLD, type FilterView } from "../src/features/inbox/filters.ts";
import type { Change } from "../src/state/types/change.ts";
import type { Project } from "../src/state/types/project.ts";
import type { Thread } from "../src/state/types/thread.ts";
import { hid, thread } from "./helpers.ts";
import { declaration, filesMatching, sourceFiles } from "./source.ts";

test("AppRoute parseRoute and routeUrl round-trip home, thread, changes, settings and legacy deep links", () => {
  assert.deepEqual(parseRoute(""), HOME_ROUTE);
  assert.deepEqual(parseRoute("?mock=rail"), HOME_ROUTE);
  assert.deepEqual(parseRoute("?open=t_1"), { kind: "thread", id: "t_1" });
  assert.deepEqual(parseRoute("?open=t_1&tab=pr"), { kind: "thread", id: "t_1", tab: "pr" });
  assert.deepEqual(parseRoute("?changes"), { kind: "changes" });
  assert.deepEqual(parseRoute("?dialog=changes"), { kind: "changes" });
  assert.deepEqual(parseRoute("?settings"), { kind: "settings", at: { page: "providers" } });
  assert.deepEqual(parseRoute("?settings=hosts/host-a/updates"), { kind: "settings", at: { page: "hosts", sub: "host-a", focus: "updates" } });
  assert.deepEqual(parseRoute("?dialog=settings&page=projects/p_web"), { kind: "settings", at: { page: "projects", sub: "p_web" } });
  assert.deepEqual(parseRoute("?project=p_web"), { kind: "settings", at: { page: "projects", sub: "p_web" } });

  assert.equal(routeUrl(HOME_ROUTE, "?mock=rail&open=t_1"), "/?mock=rail");
  assert.equal(routeUrl({ kind: "thread", id: "t_1", tab: "changes" }, "?mock=rail&settings=providers"), "/?mock=rail&open=t_1&tab=changes");
  assert.equal(routeUrl({ kind: "changes" }, "?mock=rail&open=t_1"), "/?mock=rail&changes");
  assert.equal(routeUrl({ kind: "settings", at: { page: "hosts", sub: "host-a", focus: "updates" } }, "?mock=rail"), "/?mock=rail&settings=hosts/host-a/updates");
  assert.equal(routeUrl({ kind: "settings", at: { page: "device" } }, ""), "/?settings=device");
});

test("desktop history tracks all four AppRoute variants and remains phone-compatible", () => {
  const e0 = routeEntry(HOME_ROUTE, 0);
  const e1 = routeEntry({ kind: "changes" }, 1);
  const e2 = routeEntry({ kind: "settings", at: { page: "usage" } }, 2);
  const e3 = routeEntry({ kind: "thread", id: "t_1" }, 3);

  assert.ok(isDeskEntry(e0) && isDeskEntry(e1) && isDeskEntry(e2) && isDeskEntry(e3));
  assert.equal(routeStep(e0, { kind: "changes" }, "owner"), "push");
  assert.equal(routeStep(e1, { kind: "changes" }, "owner"), "none");
  assert.equal(routeStep(e1, { kind: "settings", at: { page: "usage" } }, "owner"), "push");
  assert.equal(routeStep(e2, { kind: "settings", at: { page: "usage" } }, "owner"), "none");
  assert.equal(routeStep(e2, { kind: "settings", at: { page: "hosts" } }, "owner"), "push");

  assert.deepEqual(popRouteStep(e2, 3, { kind: "thread", id: "t_1" }, () => false), { route: { kind: "settings", at: { page: "usage" } } });
  assert.deepEqual(popRouteStep(e1, 2, { kind: "settings", at: { page: "usage" } }, () => false), { route: { kind: "changes" } });
  assert.deepEqual(popRouteStep(e0, 1, { kind: "changes" }, () => false), { route: HOME_ROUTE });

  // Narrowing a desktop window to phone reads the same history entry cleanly.
  assert.deepEqual(navFromHistory(e2, "").screen, { name: "settings", page: "usage" });
  assert.deepEqual(navFromHistory(e1, "").screen, { name: "changes" });

  // Widening phone to desktop translates phone Screen to AppRoute.
  assert.deepEqual(routeOfPhoneScreen({ name: "changes" }), { kind: "changes" });
  assert.deepEqual(routeOfPhoneScreen({ name: "settings", page: "projects", sub: "p_web" }), { kind: "settings", at: { page: "projects", sub: "p_web" } });
  assert.deepEqual(routeOfPhoneScreen({ name: "status" }), HOME_ROUTE);
  assert.ok(routesEqual({ kind: "settings", at: { page: "device" } }, { kind: "settings", at: { page: "device" } }));
});

test("ChangesBoard respects shared host and project filters via hostsOff and boardFilterView", () => {
  const hA = hid("host-a");
  const hB = hid("host-b");
  const projects: Project[] = [
    { id: "p_web", name: "acme/web", host: "host-a", hostId: hA },
    { id: "p_api", name: "acme/api", host: "host-b", hostId: hB },
  ];
  const mkChange = (id: string, title: string): Change => ({
    id,
    key: id,
    title,
    kind: "code",
    phase: "review",
    phaseBy: "observed",
    createdAt: "2026-12-17T09:00:00Z",
    updatedAt: "2026-12-17T10:00:00Z",
    conditions: [],
    offers: [],
  });
  const t1: Thread = { ...thread("t_1", "working", "working"), host: "host-a", hostId: hA, projectId: "p_web", changes: [mkChange("c_1", "Web change")] };
  const t2: Thread = { ...thread("t_2", "working", "working"), host: "host-b", hostId: hB, projectId: "p_api", changes: [mkChange("c_2", "API change")] };
  const threads = { t_1: t1, t_2: t2 };
  const hosts = [
    { name: "host-a", id: hA, online: true },
    { name: "host-b", id: hB, online: true },
  ];

  // Unfiltered: both changes show.
  assert.deepEqual(boardItems(threads, projects, {}).map((i) => i.change.id).sort(), ["c_1", "c_2"]);
  // Host filter off for host-b hides t_2's change.
  assert.deepEqual(boardItems(threads, projects, { hostsOff: [hB] }).map((i) => i.change.id), ["c_1"]);
  // Project filter for p_api selects only t_2's change.
  assert.deepEqual(boardItems(threads, projects, { projectId: "p_api" }).map((i) => i.change.id), ["c_2"]);

  // boardFilterView shares sel/toggleHost/setProject/clear and exposes host toggle pills with change counts.
  const now = Date.parse("2026-12-17T12:00:00Z");
  const sel = { hostsOff: [hB], project: null };
  const chips = activeFilters({ threads, projects, hosts, sel, open: {}, now });
  const toggled: string[] = [];
  const base: FilterView = {
    ...chips,
    sel,
    toggleHost: (k) => toggled.push(k),
    setProject: () => {},
    clear: () => {},
    empty: null,
  };
  const bfv = boardFilterView(threads, projects, hosts, base);
  assert.equal(bfv.hosts.length, 2);
  assert.equal(bfv.hosts.find((h) => h.key === hA)?.n, 1);
  assert.equal(bfv.hosts.find((h) => h.key === hB)?.on, false);
  assert.equal(bfv.projects.length, 0, "only one project remains and none is selected, so the project menu hides like Inbox");
  const bothOn = boardFilterView(threads, projects, hosts, { ...base, sel: { hostsOff: [], project: null } });
  assert.equal(bothOn.projects.length, 2, "with both hosts on, both projects appear in ProjectFilter");
  bfv.toggleHost(hB);
  assert.deepEqual(toggled, [hB]);
});

test("ProjectFilter inline search activates at 9+ projects and filters by matchProjects", () => {
  assert.equal(PROJECT_FILTER_SEARCH_THRESHOLD, 9);
  const chips = Array.from({ length: 10 }, (_, i) => ({
    project: { id: `p_${i}`, name: i === 7 ? "acme/lighthouse" : `acme/service-${i}`, host: "host-a", hostId: hid("host-a") },
    n: i + 1,
    selected: false,
  }));
  assert.equal(filterProjectChips(chips, "").length, 10);
  const hits = filterProjectChips(chips, "light");
  assert.deepEqual(hits.map((c) => c.project.id), ["p_7"]);
  assert.deepEqual(filterProjectChips(chips, "nonexistent"), []);
});

// The phone has no Filter screen or sheet of its own: the filter is the shared ScopeFilterBar (checked by the compiler).
const noFilterScreen: [Extract<Screen["name"] | SheetKind, "filter">] extends [never] ? true : false = true;

test("Pillar 2 invariants: one modal stack, no peek, Settings in the main pane, one ScopeFilterBar on every list, chrome parity", () => {
  const code = /\.tsx?$/;
  // Single modal stack: no openTraps or folderPickRef side channels anywhere.
  assert.deepEqual(filesMatching(/\bopenTraps\b/, code), []);
  assert.deepEqual(filesMatching(/\bfolderPickRef\b/, code), []);
  // Peek mode dropped.
  assert.deepEqual(filesMatching(/mode === "peek"|openThread\([^)]*"peek"|closePeek/, code), []);

  // Desktop Settings is the main pane (not a Modal); the rail's lighthouse BrandMark is a button that goes home.
  assert.match(declaration("DesktopApp").code, /class="th setpane"/);
  assert.deepEqual(filesMatching(/Modal title="Settings"/, code), []);
  assert.match(declaration("Rail").code, /<button type="button" class=\{`brand[^>]*onClick=\{p\.onHome\}/);

  // One ScopeFilterBar for the desktop Inbox, the phone's inbox and the Changes board.
  for (const list of ["Inbox", "MInbox", "ChangesBoard"]) assert.match(declaration(list).code, /<ScopeFilterBar\b/, list);

  // Desktop bulk-selection bar when rows are picked.
  assert.match(declaration("Inbox").code, /class="selbar"/);

  // Phone: one attention badge on More for Changes and Settings together; no Filter screen; no Filter-by-project or
  // tool-details row in the sheets (they live in the filter bar and Settings → This device).
  const phoneInbox = declaration("MInbox").code;
  assert.match(phoneInbox, /changesNeeds \+ settingsNeeds/);
  assert.match(phoneInbox, /class="m-mbdg"/);
  assert.ok(noFilterScreen);
  const sheets = sourceFiles().find((f) => f.path === declaration("MSheets").path)!.code;
  assert.doesNotMatch(sheets, /label="Filter by project/);
  assert.doesNotMatch(sheets, /label="Show tool details"|setToolDetails/);

  // The desktop key bar has no theme or tool-details toggle; no .phone-only slot is left in markup or CSS.
  assert.deepEqual(filesMatching(/kh theme|kh details/, code), []);
  assert.deepEqual(filesMatching(/phone-only/), []);
});
