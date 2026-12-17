// Timer, listener, and unmount cleanup guarantees across PWA, connection batching, viewport vars, swipe row,
// settings fetchers/polling, and folder picker.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { registerServiceWorker, watchInstall } from "../src/pwa.ts";

const srcDir = new URL("../src/", import.meta.url).pathname;
const readSrc = (f: string) => readFileSync(join(srcDir, f), "utf8");

function fakeEmitter() {
  const map = new Map<string, Set<(e: Event) => void>>();
  return {
    addEventListener(type: string, fn: (e: Event) => void) {
      if (!map.has(type)) map.set(type, new Set());
      map.get(type)!.add(fn);
    },
    removeEventListener(type: string, fn: (e: Event) => void) {
      map.get(type)?.delete(fn);
    },
    emit(type: string, ev: unknown = {}) {
      for (const fn of [...(map.get(type) ?? [])]) fn(ev as Event);
    },
    count(type: string) {
      return map.get(type)?.size ?? 0;
    },
  };
}

function installPwaGlobals(t: { after(fn: () => void): void }) {
  const prevWin = (globalThis as { window?: unknown }).window;
  const prevNavDesc = Object.getOwnPropertyDescriptor(globalThis, "navigator");

  const win = Object.assign(fakeEmitter(), { isSecureContext: true });
  const swContainer = Object.assign(fakeEmitter(), {
    controller: {} as ServiceWorker,
    register: null as unknown as () => Promise<unknown>,
  });
  const nav = { userAgent: "Mozilla/5.0", serviceWorker: swContainer };

  (globalThis as { window?: unknown }).window = win;
  Object.defineProperty(globalThis, "navigator", { value: nav, configurable: true, writable: true });

  t.after(() => {
    if (prevWin === undefined) delete (globalThis as { window?: unknown }).window;
    else (globalThis as { window?: unknown }).window = prevWin;
    if (prevNavDesc) Object.defineProperty(globalThis, "navigator", prevNavDesc);
    else delete (globalThis as { navigator?: unknown }).navigator;
  });

  return { win, swContainer };
}

test("watchInstall cleanup removes beforeinstallprompt and appinstalled listeners", (t) => {
  const { win } = installPwaGlobals(t);
  const events: boolean[] = [];
  const stop = watchInstall((can) => events.push(can));

  assert.equal(win.count("beforeinstallprompt"), 1);
  assert.equal(win.count("appinstalled"), 1);

  let prevented = false;
  win.emit("beforeinstallprompt", { preventDefault: () => (prevented = true) });
  assert.equal(prevented, true);
  assert.deepEqual(events, [true]);

  win.emit("appinstalled");
  assert.deepEqual(events, [true, false]);

  stop();
  assert.equal(win.count("beforeinstallprompt"), 0);
  assert.equal(win.count("appinstalled"), 0);

  win.emit("beforeinstallprompt", { preventDefault: () => {} });
  assert.deepEqual(events, [true, false], "no callbacks after cleanup");
});

test("registerServiceWorker cleanup removes message, pagehide and updatefound/statechange listeners", async (t) => {
  const { win, swContainer } = installPwaGlobals(t);
  const installing = Object.assign(fakeEmitter(), { state: "installing", postMessage: () => {} });
  const reg = Object.assign(fakeEmitter(), { waiting: null, installing });
  swContainer.register = () => Promise.resolve(reg);

  const opened: string[] = [];
  const stop = registerServiceWorker((id) => opened.push(id));
  await new Promise<void>((r) => setTimeout(r, 10));

  assert.equal(swContainer.count("message"), 1);
  assert.equal(win.count("pagehide"), 1);
  assert.equal(reg.count("updatefound"), 1);

  reg.emit("updatefound");
  assert.equal(installing.count("statechange"), 1);

  swContainer.emit("message", { data: { type: "open", threadId: "t1" } });
  assert.deepEqual(opened, ["t1"]);

  stop();
  assert.equal(swContainer.count("message"), 0);
  assert.equal(win.count("pagehide"), 0);
  assert.equal(reg.count("updatefound"), 0);
  assert.equal(installing.count("statechange"), 0);

  swContainer.emit("message", { data: { type: "open", threadId: "t2" } });
  assert.deepEqual(opened, ["t1"], "no message callbacks after cleanup");
});

test("registerServiceWorker cleanup before register resolves prevents late listener leaks", async (t) => {
  const { win, swContainer } = installPwaGlobals(t);
  const reg = Object.assign(fakeEmitter(), { waiting: null, installing: null });
  let resolveReg!: (r: unknown) => void;
  swContainer.register = () => new Promise((res) => (resolveReg = res));

  const stop = registerServiceWorker(() => {});
  assert.equal(swContainer.count("message"), 1);

  // Clean up while register() is still pending
  stop();
  assert.equal(swContainer.count("message"), 0);

  // register() resolves afterwards -> must not attach pagehide or updatefound
  resolveReg(reg);
  await new Promise<void>((r) => setTimeout(r, 10));
  assert.equal(win.count("pagehide"), 0);
  assert.equal(reg.count("updatefound"), 0);
});

test("app-connection, app-util, phone-row, settings-load, and app-projects clean up timers, listeners, and promises on unmount", () => {
  const conn = readSrc("app-connection.tsx");
  assert.match(conn, /const stopSw = registerServiceWorker\(/);
  assert.match(conn, /const stopInstall = watchInstall\(/);
  assert.match(conn, /stopSw\(\)/);
  assert.match(conn, /stopInstall\(\)/);
  assert.match(conn, /let flushTimer:/);
  assert.match(conn, /let flushRaf:/);
  assert.match(conn, /clearTimeout\(flushTimer\)/);
  assert.match(conn, /cancelAnimationFrame\(flushRaf\)/);
  assert.match(conn, /cancelFlush\(\)/);

  const util = readSrc("app-util.tsx");
  assert.match(util, /const timers = new Set<ReturnType<typeof setTimeout>>\(\)/);
  assert.match(util, /timers\.delete\(id\)/);
  assert.match(util, /timers\.clear\(\)/);

  const row = readSrc("phone-row.tsx");
  assert.match(row, /const unmounted = useRef\(false\)/);
  assert.match(row, /if \(unmounted\.current\) return;/);

  const settingsLoad = readSrc("settings/settings-load.ts");
  assert.match(settingsLoad, /const mounted = useRef\(true\)/);
  assert.match(settingsLoad, /const polling = useRef\(new Set<string>\(\)\)/);
  assert.match(settingsLoad, /if \(polling\.current\.has\(h\)\) continue/);
  assert.match(settingsLoad, /polling\.current\.delete\(h\)/);
  // Every one of the 5 fetchers checks mounted.current
  const mountGuards = settingsLoad.match(/if \(!mounted\.current\) return;/g) ?? [];
  assert.ok(mountGuards.length >= 6, `expected mount guard in patch + all 5 fetchers, got ${mountGuards.length}`);

  const projects = readSrc("app-projects.tsx");
  assert.match(projects, /openTimersRef\.current/);

  const dialogs = readSrc("dialog-state.ts");
  assert.match(dialogs, /for \(const m of stackRef\.current\) settleAndCancel\(m\)/);
});
