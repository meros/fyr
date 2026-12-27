// V0.119, V0.125, V0.settings-ia, Decision 0049 (Pillar 5): the Settings nav: six pages in two groups, one line of
// state each, unified attention counts (Hosts absorbs Setup), 4-tab Host & Project mappings, and backward-compatible URL redirects.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  HOST_TABS,
  NAV_GROUPS,
  PAGES,
  PROJECT_TABS,
  SETTINGS_HOLDS,
  deviceSummary,
  escapeTarget,
  hostNeeds,
  hostTabForFocus,
  hostsSummary,
  needLine,
  needWords,
  pageUrl,
  parsePage,
  projectTabForFocus,
  projectsSummary,
  providersNeed,
  providersSummary,
  settingsCounts,
  type HostNeeds,
} from "../src/settings/settings-nav.ts";
import { moreSummary } from "../src/features/new-thread/new-thread.ts";
import { declaration, filesMatching, sourceFiles } from "./source.ts";

const ready = { status: "ready" as const };
const login = { status: "needs-login" as const };
const key = { status: "needs-key" as const };

test("Decision 0049 (Pillar 5.1): six Settings pages in two scopes: Only on this device (This device), On your hosts (Sign-in, Hosts, Providers, Projects, Usage)", () => {
  assert.deepEqual(
    NAV_GROUPS.map((g) => [g.caption, g.pages.map((p) => p.title)]),
    [
      ["Only on this device", ["This device"]],
      ["On your hosts", ["Sign-in", "Hosts", "Providers", "Projects", "Usage"]],
    ],
  );
  assert.deepEqual(
    PAGES.map((p) => p.id),
    ["device", "devices", "hosts", "providers", "projects", "usage"],
    "the id of Sign-in stays devices, so its links keep working",
  );
  assert.equal(SETTINGS_HOLDS, "This device, sign-in, hosts, providers, projects, usage");
});

test("Providers: the count, and what needs the owner", () => {
  assert.equal(providersSummary(null, 0), "", "empty until the list is read");
  assert.equal(providersSummary([], 0), "No providers");
  assert.equal(providersSummary([ready], 0), "1 provider");
  assert.equal(providersSummary([ready, ready, ready], 0), "3 providers");
  assert.equal(providersSummary(null, 0, true), "Could not read", "V0.settings-ia: a failed read is said, not left blank");
  assert.equal(providersSummary([ready, login, ready], 0), "3 providers · 1 needs a login", "V0.settings-ia: the number has its noun");
  assert.equal(providersSummary([ready, key], 0), "2 providers · 1 needs a key");
  assert.equal(providersSummary([ready, login, key], 0), "3 providers · 2 need you");
  assert.equal(providersSummary([ready, ready], 1), "2 providers · 1 needs you", "one of Fyr's own calls that cannot run");
  assert.equal(providersSummary([login, ready], 1), "2 providers · 2 need you");
  assert.equal(providersNeed([ready, login], 0), "1 needs a login");
  assert.equal(providersNeed([ready], 0), "");
});

test("Projects: the count, and waiting playbook items", () => {
  assert.equal(projectsSummary(10), "10 projects");
  assert.equal(projectsSummary(1), "1 project");
  assert.equal(projectsSummary(0), "No projects");
  assert.equal(projectsSummary(10, 1), "10 projects · 1 needs you");
  assert.equal(projectsSummary(3, 4), "3 projects · 4 need you");
});

test("V0.125: Hosts: the count, what is offline, what needs the owner", () => {
  const on = { name: "a", online: true };
  const off = { name: "b", online: false };
  const changed = { name: "c", online: true, id: "B7LA-0000-0000-0000", idWas: "AX2C-0000-0000-0000" };
  assert.equal(hostsSummary([], 0), "One host");
  assert.equal(hostsSummary(undefined, 0), "One host");
  assert.equal(hostsSummary([on], 0), "One host");
  assert.equal(hostsSummary([on, on, on], 0), "3 hosts");
  assert.equal(hostsSummary([on, off, on], 0), "3 hosts · 1 offline");
  assert.equal(hostsSummary([on, off, off], 0), "3 hosts · 2 offline");
  assert.equal(hostsSummary([on, on, changed], 1), "3 hosts · 1 needs you");
  assert.equal(hostsSummary([on, off, changed], 1), "3 hosts · 1 needs you", "needs you wins over offline");
  assert.equal(hostsSummary([changed, off, changed], 2), "3 hosts · 2 need you");
  assert.equal(hostsSummary([on, off, on], 2), "3 hosts · 2 need you", "V0.settings-ia: the line says the Hosts badge");
});

const host = (key: string, p: Partial<HostNeeds> = {}): HostNeeds => ({ key, online: true, providers: [], blocked: 0, idChanged: false, update: false, setup: 0, ...p });

test("Decision 0049 (Pillar 5.1): Hosts absorbs Setup's attention badge; nav badges sum to total", () => {
  const c = settingsCounts(
    [
      host("desk", { providers: [ready, login], blocked: 1 }),
      host("host-b", { providers: [key], update: true, setup: 2 }),
      host("lab", { providers: null, idChanged: true, update: true }),
    ],
    1,
  );
  assert.deepEqual(c.tabs.providers, { desk: 2, "host-b": 1, lab: 0 });
  assert.deepEqual(c.tabs.setup, { desk: 0, "host-b": 2, lab: 0 });
  assert.deepEqual(c.tabs.hosts, { desk: 0, "host-b": 3, lab: 2 }, "Hosts tab badge includes changed id, update trouble, and required setup checks");
  assert.deepEqual(c.pages, { providers: 3, hosts: 5, devices: 1, projects: 0 });
  assert.equal(c.total, 9);
  assert.equal(needLine(c), "Sign-in 1 · Hosts 5 · Providers 3", "the pages by their nav titles, in the nav's order");
  const withPb = settingsCounts([host("desk", { providers: [login] })], 0, false, 3);
  assert.deepEqual(withPb.pages, { providers: 1, hosts: 0, devices: 0, projects: 3 });
  assert.equal(withPb.total, 4);
  assert.equal(needLine(withPb), "Providers 1 · Projects 3");
  const offPb = settingsCounts([host("desk", { providers: [login] })], 1, true, 3);
  assert.equal(offPb.pages.projects, 0);
  assert.equal(offPb.total, 0);
});

test("V0.settings-ia: nothing waits: no count, no line; one host keys its part \"\"", () => {
  const c = settingsCounts([host("")], 0);
  assert.equal(c.total, 0);
  assert.equal(needLine(c), "");
  assert.deepEqual(c.tabs.hosts, { "": 0 });
  assert.equal(needWords(0), "");
  assert.equal(needWords(1), "1 needs you");
  assert.equal(needWords(4), "4 need you");
  assert.equal(settingsCounts([], -1).total, 0);
});

test("This device: notifications and theme", () => {
  assert.equal(deviceSummary("off", "system"), "Notifications off · theme auto");
  assert.equal(deviceSummary("on", "light"), "Notifications on · theme light");
  assert.equal(deviceSummary("denied", "dark"), "Notifications blocked · theme dark");
  assert.equal(deviceSummary("unsupported", "system"), "No notifications here · theme auto");
});

test("a page id to and from its URL form", () => {
  assert.deepEqual(parsePage("providers/abc"), { page: "providers", sub: "abc" });
  assert.deepEqual(parsePage("providers/new"), { page: "providers", sub: "new" });
  assert.deepEqual(parsePage("device"), { page: "device" });
  assert.deepEqual(parsePage("projects/p_fyr"), { page: "projects", sub: "p_fyr" });
  assert.deepEqual(parsePage("projects/p_fyr/agents"), { page: "projects", sub: "p_fyr", focus: "agents" });
  assert.deepEqual(parsePage("hosts"), { page: "hosts" });
  assert.deepEqual(parsePage("hosts/add"), { page: "hosts", sub: "add" });
  assert.deepEqual(parsePage("hosts/lab"), { page: "hosts", sub: "lab" });
  assert.deepEqual(parsePage("nonsense/x"), { page: "providers" }, "an unknown page falls back to providers");
  assert.deepEqual(parsePage(""), { page: "providers" });
  assert.deepEqual(parsePage(null), { page: "providers" });
  assert.deepEqual(parsePage("projects/new"), { page: "projects", sub: "new" });
  assert.deepEqual(parsePage("hosts/lab/leftovers"), { page: "hosts", sub: "lab", focus: "leftovers" });
  assert.deepEqual(parsePage("hosts/my%20host/diagnostics"), { page: "hosts", sub: "my host", focus: "diagnostics" });
  assert.equal(pageUrl({ page: "hosts", sub: "my host", focus: "updates" }), "hosts/my%20host/updates");
  assert.equal(pageUrl({ page: "hosts", focus: "updates" }), "hosts", "a focus without its host is not a link");
  assert.deepEqual(parsePage("device/x"), { page: "device" }, "a page without sub-pages drops the sub");
  for (const s of ["providers", "providers/abc", "providers/lab/abc", "projects/p_x", "projects/p_x/playbook", "projects/new", "device", "hosts", "hosts/add", "hosts/lab", "hosts/lab/leftovers"]) {
    assert.equal(pageUrl(parsePage(s)), s);
  }
});

test("Decision 0049 (Pillar 5.1): legacy Setup and Automation URLs transparently redirect to tabbed Host destinations", () => {
  assert.deepEqual(parsePage("setup"), { page: "hosts", focus: "overview" });
  assert.deepEqual(parsePage("setup/lab"), { page: "hosts", sub: "lab", focus: "overview" });
  assert.deepEqual(parsePage("hosts/lab/setup"), { page: "hosts", sub: "lab", focus: "overview" });
  assert.deepEqual(parsePage("automation"), { page: "hosts", focus: "updates" });
  assert.deepEqual(parsePage("automation/lab"), { page: "hosts", sub: "lab", focus: "updates" });
  assert.deepEqual(parsePage("automation/lab/leftovers"), { page: "hosts", sub: "lab", focus: "leftovers" });
  assert.deepEqual(parsePage("automation/leftovers"), { page: "hosts", focus: "leftovers" });
  assert.deepEqual(parsePage("automation/updates"), { page: "hosts", focus: "updates" });
  assert.equal(pageUrl(parsePage("setup/lab")), "hosts/lab/overview");
  assert.equal(pageUrl(parsePage("automation/lab")), "hosts/lab/updates");
  assert.equal(pageUrl(parsePage("automation/lab/leftovers")), "hosts/lab/leftovers");
});

test("Esc goes one level up, then closes", () => {
  assert.deepEqual(escapeTarget({ page: "projects", sub: "p_fyr" }), { page: "projects" });
  assert.deepEqual(escapeTarget({ page: "projects", sub: "p_fyr", focus: "playbook" }), { page: "projects" });
  assert.deepEqual(escapeTarget({ page: "providers", sub: "new" }), { page: "providers" });
  assert.deepEqual(escapeTarget({ page: "hosts", sub: "lab" }), { page: "hosts" });
  assert.deepEqual(escapeTarget({ page: "hosts", sub: "add" }), { page: "hosts" });
  assert.deepEqual(escapeTarget({ page: "projects", sub: "new" }), { page: "projects" });
  assert.deepEqual(escapeTarget({ page: "hosts", sub: "lab", focus: "leftovers" }), { page: "hosts" });
  assert.equal(escapeTarget({ page: "hosts" }), null);
  assert.equal(escapeTarget({ page: "device" }), null);
});

test("V0.settings-ia: only what the owner can act on now counts: nothing a host holds while it is offline, but its changed id", () => {
  const c = settingsCounts([host("desk", { providers: [login], update: true, setup: 1, blocked: 1 }), host("host-b", { online: false, providers: [login, key], blocked: 2, update: true, setup: 3, idChanged: true })], 0);
  assert.deepEqual(c.tabs.providers, { desk: 2, "host-b": 0 });
  assert.deepEqual(c.tabs.hosts, { desk: 2, "host-b": 1 }, "desk update+setup=2; host-b changed id=1 (offline update & setup ignored)");
  assert.deepEqual(c.tabs.setup, { desk: 1, "host-b": 0 });
  assert.equal(c.total, 5);
  const off = settingsCounts([host("desk", { providers: [login], update: true, setup: 1, blocked: 1, idChanged: true })], 2, true);
  assert.deepEqual([off.total, off.tabs.providers, off.tabs.hosts, off.tabs.setup, off.pages.devices], [0, { desk: 0 }, { desk: 0 }, { desk: 0 }, 0]);
});

test("V0.settings-ia: a host's needs from what was read of it; the row and the settings read are one reading", () => {
  const bad = { commit: "9b3e1d2c4a5f", why: "was not healthy" };
  const none = { providers: null, blocked: 0, setup: null };
  assert.deepEqual(hostNeeds({ name: "desk", online: true }, { update: { behind: 1, bad } }, { ...none, providers: [login], blocked: 1 }), { key: "desk", online: true, providers: [login], blocked: 1, idChanged: false, update: true, setup: 0 });
  assert.equal(hostNeeds({ name: "", online: true }, undefined, { ...none, view: { bad } }).update, true);
  assert.equal(hostNeeds({ name: "desk", online: true }, { update: { behind: 0 } }, { ...none, view: { bad } }).update, false);
  assert.equal(hostNeeds({ name: "lab", online: true }, { idWas: "AX2C-0000-0000-0000" as never }, none).idChanged, true);
  assert.equal(hostNeeds({ name: "old", online: true, noId: true }, {}, none).online, false);
  const half = { os: "", host: "", done: 4, total: 6, ready: false, steps: [{ id: "gh", title: "GitHub", status: "missing" as const, reason: "" }, { id: "p", title: "Phone", status: "missing" as const, optional: true, reason: "" }] };
  assert.equal(hostNeeds({ name: "desk", online: true }, {}, { ...none, setup: half }).setup, 1);
});

test("V0.settings-ia: one host that needs the owner says so in the nav's line", () => {
  assert.equal(hostsSummary([{ online: true }], 1), "One host · 1 needs you");
  assert.equal(hostsSummary([{ online: true }], 0), "One host");
});

test("Decision 0049 (Pillar 5.1): 4-tab Host and Project view mappings", () => {
  assert.deepEqual(HOST_TABS.map((t) => t.title), ["Overview & Setup", "Updates & Automation", "Load & Diagnostics", "About"]);
  assert.equal(hostTabForFocus(undefined), "overview");
  assert.equal(hostTabForFocus("setup"), "overview");
  assert.equal(hostTabForFocus("updates"), "updates");
  assert.equal(hostTabForFocus("automation"), "updates");
  assert.equal(hostTabForFocus("leftovers"), "load");
  assert.equal(hostTabForFocus("diagnostics"), "load");
  assert.equal(hostTabForFocus("look"), "about");
  assert.equal(hostTabForFocus("about"), "about");

  assert.deepEqual(PROJECT_TABS.map((t) => t.title), ["General", "Agents & Policy", "Playbook", "Schedule & Lifecycle"]);
  assert.equal(projectTabForFocus(undefined), "general");
  assert.equal(projectTabForFocus("agents"), "agents");
  assert.equal(projectTabForFocus("providers"), "agents");
  assert.equal(projectTabForFocus("playbook"), "playbook");
  assert.equal(projectTabForFocus("quiet"), "lifecycle");
  assert.equal(projectTabForFocus("lifecycle"), "lifecycle");
});

test("Decision 0049 (Pillar 5.2): moreSummary reflects tucked Folder override when a project is chosen", () => {
  assert.equal(moreSummary({ title: "", liveView: false }, ["all quotas"], true), "More: folder, title, live view, all quotas");
  assert.equal(moreSummary({ title: "", liveView: false, picked: "/custom" }, ["all quotas"], true), "More: custom folder");
  assert.equal(moreSummary({ title: "Fix", liveView: true, picked: "/custom" }, ["all quotas"], true), "More: custom folder, a title, Live view on");
  assert.equal(moreSummary({ title: "", liveView: false }, ["all quotas"], false), "More: title, live view, all quotas");
});

test("Decision 0049 (Pillar 5) invariants: no MProject, shared AddDeviceQR, shared NewThreadFormView, 4-tab Host & Project views", () => {
  // The phone has no project screen of its own: a project is a Settings page on both fronts.
  assert.deepEqual(filesMatching(/\bfunction MProject\b/), []);

  // One AddDeviceQR for the Sign-in page and the setup checks.
  assert.match(declaration("DevicesPage").code, /<AddDeviceQR\b/);
  assert.match(declaration("StepCard").code, /<AddDeviceQR\b/);

  // One NewThreadFormView for the desktop dialog and the phone screen, with the AnchoredOverlay project picker, a
  // reload held while it is open, and the folder tucked under More once a project is chosen.
  assert.match(declaration("NewThreadDialog").code, /<NewThreadFormView\b/);
  assert.match(declaration("MNew").code, /<NewThreadFormView\b/);
  const form = sourceFiles().find((f) => f.path === declaration("NewThreadFormView").path)!.code;
  assert.match(form, /<AnchoredOverlay\b/);
  assert.match(form, /data-fyr-busy=""/);
  assert.match(declaration("NewThreadFormView").code, /folderInMore/);

  // The 4-tab Host and Project pages use ui/Tabs (their titles: HOST_TABS and PROJECT_TABS above).
  assert.match(declaration("HostPage").code, /<Tabs\b/);
  assert.match(declaration("ProjectEditorBody").code, /<Tabs\b/);

  // The Providers page keeps no provider-policy editor: it points to Projects.
  const providers = sourceFiles().find((f) => f.path === declaration("ProvidersPage").path)!.code;
  assert.doesNotMatch(providers, /Offer to group/);
  assert.match(providers, /Manage provider policies in Projects/);
});
