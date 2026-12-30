// V0.layout-debug-port: how the browser tests and scripts reach the Chrome they started. Start it with
// --remote-debugging-port=0 and a fresh --user-data-dir: Chrome takes a free port itself and writes it to its profile.
// A port drawn by the test can be taken. Chrome then runs on without one, and the test waits in vain or, when another
// Chrome holds the port, drives that one.
import { readFileSync } from "node:fs";
import { join } from "node:path";

/** When the start counts as hung. Not a budget: the wait ends as soon as the port is there, or when Chrome exits. */
const HANG_MS = 120_000;

/** The browser WebSocket URL of `chrome` (a child process started on `profile`); throws when it opens none. */
export async function debugUrl(chrome, profile) {
  for (const t0 = Date.now(); Date.now() - t0 < HANG_MS; await new Promise((r) => setTimeout(r, 50))) {
    try {
      const [port, path] = readFileSync(join(profile, "DevToolsActivePort"), "utf8").split("\n");
      if (port && path) return `ws://127.0.0.1:${port}${path}`;
    } catch {}
    const exit = chrome.exitCode ?? chrome.signalCode;
    if (exit !== null) throw new Error(`Chrome (${chrome.spawnfile}) ended before it opened its debug port (exit ${exit})`);
  }
  throw new Error(`Chrome (${chrome.spawnfile}) did not open its debug port within ${HANG_MS / 1000} s`);
}
