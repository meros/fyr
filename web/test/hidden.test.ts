// SPEC V0.207: the hosts and projects this device never shows.
import { test } from "node:test";
import assert from "node:assert/strict";
import { NOTHING_HIDDEN, applyHidden, hiddenCount, hostIsHidden, lastShownHost, decodeHidden, pushHiddenOf, setHostShown, setProjectShown, type Hidden } from "../src/state/hidden.ts";
import { parseJson } from "../src/api/decode.ts";
import type { HostInfo } from "../src/features/hosts/hosts.ts";
import { initialStore, type View } from "../src/state/store.ts";
import type { Project } from "../src/state/types/project.ts";
import type { Thread } from "../src/state/types/thread.ts";
import { hid, thread } from "./helpers.ts";

const H = (name: string, id?: string): HostInfo => ({ name, online: true, ...(id ? { id: hid(id) } : {}) });
const P = (id: string, name: string, host: string, hostId: string): Project => ({ id, rid: id.split("/")[1], name, host, hostId: hid(hostId), threads: 1, lastUsed: "" }) as Project;
const T = (id: string, projectId: string, host: string, hostId: string): Thread => thread(id, "done", "seen", { projectId, host, hostId: hid(hostId) });

const hosts = [H("desk", "D"), H("lab", "L")];
const projects = [P("D/p1", "fyr", "desk", "D"), P("D/p2", "garden", "desk", "D"), P("L/p3", "ops", "lab", "L")];
const threads = [T("D/a", "D/p1", "desk", "D"), T("D/b", "D/p2", "desk", "D"), T("L/c", "L/p3", "lab", "L")];
const store: View = { ...initialStore(), hostList: hosts, projects, threads: Object.fromEntries(threads.map((t) => [t.id, t])), stalls: [{ host: "lab", at: "", what: "x", file: "" }] as View["stalls"], trains: [], goals: [], stacks: [], liveSlots: [], groupProvidersByHost: {} };
const H0 = (h: Partial<Hidden>): Hidden => ({ ...NOTHING_HIDDEN, ...h });

test("nothing hidden is the same store", () => {
  assert.equal(applyHidden(store, NOTHING_HIDDEN), store);
});

test("a hidden project leaves the projects and takes its threads along", () => {
  const s = applyHidden(store, H0({ projects: ["D/p2"] }));
  assert.deepEqual(s.projects.map((p) => p.name), ["fyr", "ops"]);
  assert.deepEqual(Object.keys(s.threads), ["D/a", "L/c"]);
  assert.equal(s.hostList.length, 2);
});

test("a hidden host takes its threads, projects and stall along", () => {
  const s = applyHidden(store, H0({ hosts: ["L"] }));
  assert.deepEqual(s.hostList.map((h) => h.name), ["desk"]);
  assert.deepEqual(s.projects.map((p) => p.name), ["fyr", "garden"]);
  assert.deepEqual(Object.keys(s.threads), ["D/a", "D/b"]);
  assert.equal(s.stalls.length, 0);
});

test("every host hidden hides no host, so the front stays usable", () => {
  const s = applyHidden(store, H0({ hosts: ["D", "L"] }));
  assert.equal(s.hostList.length, 2);
  assert.equal(Object.keys(s.threads).length, 3);
  assert.deepEqual(pushHiddenOf(hosts, projects, H0({ hosts: ["D", "L"] })).hosts, []);
});

test("the last host shown cannot be hidden", () => {
  const h = H0({ hosts: ["L"] });
  assert.equal(lastShownHost(hosts[0], hosts, h), true);
  assert.equal(lastShownHost(hosts[1], hosts, h), false);
  assert.equal(lastShownHost(hosts[0], hosts, NOTHING_HIDDEN), false);
});

test("the switches: a host by its id, by its name without one; on again removes either", () => {
  assert.deepEqual(setHostShown(NOTHING_HIDDEN, hosts[1], false).hosts, ["L"]);
  assert.deepEqual(setHostShown(NOTHING_HIDDEN, H("old"), false).hosts, ["old"]);
  assert.deepEqual(setHostShown(H0({ hosts: ["lab"] }), hosts[1], true).hosts, []);
  assert.equal(hostIsHidden(hosts[1], H0({ hosts: ["lab"] })), true);
  const h = setProjectShown(NOTHING_HIDDEN, "D/p2", false);
  assert.equal(hiddenCount(h), 1);
  assert.deepEqual(setProjectShown(h, "D/p2", true).projects, []);
});

test("decodeHidden: what the device stored, else nothing", () => {
  assert.deepEqual(parseJson('{"hosts":["L","L",1],"projects":["D/p2"]}', decodeHidden, NOTHING_HIDDEN), { hosts: ["L"], projects: ["D/p2"] });
  for (const raw of [null, "nope", "null", "[]"]) assert.deepEqual(parseJson(raw, decodeHidden, NOTHING_HIDDEN), NOTHING_HIDDEN);
});

test("the front gets host names and each host's own project ids", () => {
  assert.deepEqual(pushHiddenOf(hosts, projects, H0({ hosts: ["L"], projects: ["D/p2"] })), { hosts: ["lab"], projects: [{ host: "desk", id: "p2" }] });
});
