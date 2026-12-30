// The mock front's hosts: ?deploy's update in progress (V0.39), ?hosts=2's hosts and their order (V0.54, V0.132),
// the lab's trust (V0.124) and ?held's held-back release.

import type { ThreadDTO } from "../state/types/thread.ts";
import { MOCK_FLEET, MOCK_HOSTS, mockLinked, mockParam } from "./mock-util.ts";

/** V0.39: ?deploy=<phase> in the mock shows an update in progress (the layout test uses it). */
// Read once at load: the phone app rewrites the URL when it starts.
const MOCK_DEPLOY = mockParam("deploy");
export function mockDeploy() {
  const ph = MOCK_DEPLOY;
  if (!ph) return null;
  const started = new Date(Date.now() - 4 * 60_000).toISOString();
  // V0.update-waits-for-work: ?deploy=work waits for a command the owner approved and for a merge train.
  if (ph === "work")
    return {
      phase: "drain",
      startedAt: started,
      at: new Date().toISOString(),
      build: "20261114-160324",
      work: [
        { kind: "command", thread: "t_mapperf", what: "Update the system packages, so the new driver is there before the next build", survives: true },
        { kind: "train", what: "#211 #212 #213" },
      ],
    };
  return { phase: ph, startedAt: started, at: new Date().toISOString(), build: "20261114-160324", blocking: ph === "drain" ? ["t_mapperf", "t_lasso"] : undefined, detail: ph === "failed" ? "tests failed, nothing was switched: exit status 2\nFAIL TestX" : undefined };
}

/** V0.54: ?hosts=2 in the mock shows a front with two hosts, the second (host-b, with t_lasso and t_triage)
 *  offline for 25 minutes (the layout test uses it). Read once at load, as ?deploy=. */
const REMOTE_NAME = MOCK_FLEET === "3" ? "Notebook-Air-belonging-to-example-person.local" : "host-b";
const MOCK_REMOTE = new Set(["t_lasso", "t_triage"]);
/** V0.124: "lab" answers with another install id than the one the front first saw, until the owner trusts it. */
export let mockLabTrusted = false;
export function trustMockLab() {
  mockLabTrusted = true;
}
// V0.132: the owner's host order (&hostOrder=lab,desk sets one), as the front sends hosts[] in it.
let mockHostOrder: string[] | null = mockParam("hostOrder")?.split(",").filter(Boolean) ?? null;
export function setMockHostOrder(names: string[]) {
  mockHostOrder = names;
}
export function mockHosts(now: number, labTrusted = mockLabTrusted) {
  const hs = mockHostsRaw(now, labTrusted);
  const o = mockHostOrder;
  if (!o) return hs;
  const rank = (n: string) => (o.includes(n) ? o.indexOf(n) : o.length);
  return [...hs].sort((a, b) => rank(a.name) - rank(b.name));
}
/** V0.settings-ia: ?held=1: desk tried a newer release, rolled it back and holds it back (its row and its updates view agree). */
export const MOCK_HELD = mockParam("held") === "1";
export const HELD_COMMIT = "d41c9a7e2b3f6a5d4c3b2a1f0e9d8c7b6a5f4e3d";
function mockHostsRaw(now: number, labTrusted: boolean) {
  const iso = (ms: number) => new Date(ms).toISOString();
  return [
    { name: "desk", online: true, since: iso(now - 3 * 3600_000), id: "F7QK-2M9X-AB34-CD56", url: "http://127.0.0.1:7777", machine: "laptop", os: "linux", link: { state: "up", via: "pipe" },
      // V0.host-updates: runs the newest release. V0.settings-ia: with ?held=1 a newer release was tried, rolled back
      // and is held back; the row here and the updates view (mock-api.ts) say the same, as a real host's two do.
      update: MOCK_HELD
        ? { running: "c705ef5365660a8f", build: "c705ef5", version: "v1.0.0", channel: "stable", wanted: HELD_COMMIT, behind: 2, last: { build: HELD_COMMIT.slice(0, 7), commit: HELD_COMMIT, result: "rolledBack", reason: "was not healthy: the database does not answer", startedAt: iso(now - 12 * 60_000), endedAt: iso(now - 10 * 60_000) }, bad: { commit: HELD_COMMIT, why: "was not healthy", at: iso(now - 10 * 60_000) } }
        : { running: "c705ef5365660a8f", build: "c705ef5", version: "v1.0.0", channel: "stable", wanted: "c705ef5365660a8f", behind: 0, last: { build: "c705ef5", commit: "c705ef5365660a8f", result: "installed", startedAt: iso(now - 3 * 3600_000 - 120_000), endedAt: iso(now - 3 * 3600_000) } } },
    { name: REMOTE_NAME, online: false, since: iso(now - 25 * 60_000), error: "unreachable", found: true, id: "M3RS-QX7P-5LKA-2WNE", url: "http://100.64.0.9:7778", machine: "server", os: "linux",
      // V0.host-updates: three commits behind; its last update rolled back and the release is held back
      update: { running: "9b1e04a77d2c", build: "9b1e04a", channel: "main", wanted: "c705ef5365660a8f", behind: 3, last: { build: "c705ef5", commit: "c705ef5365660a8f", result: "rolledBack", reason: "exited with code 1 after 2s", startedAt: iso(now - 50 * 60_000), endedAt: iso(now - 48 * 60_000) }, bad: { commit: "c705ef5365660a8f", why: "exited with code 1 after 2s", at: iso(now - 48 * 60_000) } } },
    { name: "lab", online: true, since: iso(now - 40 * 60_000), id: "B7LA-4QZE-9KDF-3HXW", url: "http://100.64.0.7:7778", machine: "desktop", os: "darwin", ...(labTrusted ? {} : { idWas: "AX2C-7RTM-8PLQ-6VYD" }),
      // V0.132: lab's own providers, so a thread started there offers them
      profiles: mockLinked("lab", [
        { id: "claude", name: "Claude", color: "#d97757", models: ["claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"], defaultModel: "claude-sonnet-5-5" },
        { id: "zai", name: "Z.ai", color: "#5b6bd6", models: ["glm-5", "glm-4.6"], defaultModel: "glm-5" },
      ]) },
    // V0.125: a host older than V0.124 (no id), on the LAN
    { name: "old-nuc", online: true, since: iso(now - 5 * 3600_000), url: "http://old-nuc.lan:7778" },
  ].slice(0, MOCK_FLEET === "3" ? 3 : undefined);
}
export function mockHostOf(t: ThreadDTO, now: number): ThreadDTO {
  if (!MOCK_HOSTS) return t;
  if (t.host && t.host !== "desk") return t; // V0.132: made on another host
  if (!MOCK_REMOTE.has(t.id)) return { ...t, host: "desk" };
  return { ...t, host: REMOTE_NAME, hostOffline: new Date(now - 25 * 60_000).toISOString() };
}
