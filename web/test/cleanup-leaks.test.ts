// Timer, listener and unmount cleanup across the PWA hooks, the shell's connection batching, the phone's viewport vars
// and swipe row, the modal stack's waiting asks, Settings' fetchers and polling, and a new thread's open retries. The
// hooks that render cheaply are mounted and unmounted here; the shell's own hooks are checked by symbol (test/source.ts).
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { act } from "preact/test-utils";
import { registerServiceWorker, watchInstall } from "../src/pwa/pwa.ts";
import { useViewportVars } from "../src/app/app-util.tsx";
import { ApiContext } from "../src/api/api-context.ts";
import { MRow } from "../src/phone/phone-row.tsx";
import { LONG_PRESS_MS } from "../src/ui/gesture.ts";
import { useModalStack } from "../src/app/dialog-state.ts";
import { mount } from "./dom.ts";
import { thread } from "./helpers.ts";
import { declaration } from "./source.ts";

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

/** Wraps setTimeout and clearTimeout on globalThis, so a test can see which timers (of more than 0 ms) were left
 *  pending. */
function watchTimers(t: { after(fn: () => void): void }) {
  const set = globalThis.setTimeout;
  const clear = globalThis.clearTimeout;
  const pending = new Set<unknown>();
  globalThis.setTimeout = ((fn: () => void, ms?: number) => {
    const id = set(() => {
      pending.delete(id);
      fn();
    }, ms);
    // A frame (dom.ts's requestAnimationFrame is a 0 ms timeout) is not a timer a hook keeps.
    if (ms) pending.add(id);
    return id;
  }) as typeof setTimeout;
  globalThis.clearTimeout = ((id: ReturnType<typeof setTimeout>) => {
    pending.delete(id);
    clear(id);
  }) as typeof clearTimeout;
  t.after(() => {
    globalThis.setTimeout = set;
    globalThis.clearTimeout = clear;
  });
  return pending;
}

type Target = { addEventListener(type: string, fn: unknown, o?: unknown): void; removeEventListener(type: string, fn: unknown, o?: unknown): void };

/** The listeners on an event target that were added and not removed since the call, by listener. */
function watchListeners(target: Target) {
  const live = new Map<unknown, string>();
  const add = target.addEventListener.bind(target);
  const remove = target.removeEventListener.bind(target);
  target.addEventListener = (type, fn, o) => (live.set(fn, type), add(type, fn, o));
  target.removeEventListener = (type, fn, o) => (live.delete(fn), remove(type, fn, o));
  return live;
}

test("the phone's viewport vars: turning them off removes every listener, the pending re-read and the vars on <html>", async (t) => {
  function Vars({ on }: { on: boolean }) {
    useViewportVars(on);
    return null;
  }
  const m = mount(h(Vars, { on: false }), { touch: true, width: 390 });
  try {
    const win = watchListeners(window as unknown as Target);
    const doc = watchListeners(document as unknown as Target);
    const timers = watchTimers(t);
    m.rerender(h(Vars, { on: true }));
    const root = m.document.documentElement;
    assert.ok(win.size > 0 && doc.size > 0, "it listens to the window and the document");
    assert.notEqual(root.style.getPropertyValue("--app-h"), "");
    // A resume re-reads again a little later: that timer is pending when the vars go.
    window.dispatchEvent(new Event("pageshow"));
    assert.ok(timers.size > 0, "a re-read is pending");
    m.rerender(h(Vars, { on: false }));
    assert.deepEqual([...win.values()], [], "no window listener left");
    assert.deepEqual([...doc.values()], [], "no document listener left");
    assert.equal(timers.size, 0, "no re-read left pending");
    assert.equal(root.style.getPropertyValue("--app-h"), "");
    assert.equal(root.classList.contains("kb-open"), false);
    // The resume's next-frame re-reads find the vars off and do nothing; let them run while the page is still there.
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(root.style.getPropertyValue("--app-h"), "", "a late frame does not set the vars again");
  } finally {
    m.unmount();
  }
});

test("the phone's inbox row: a long press cut short by unmount never fires, and no timer outlives the row", async (t) => {
  const timers = watchTimers(t);
  const went: unknown[] = [];
  const live = { current: { list: { selecting: false, picked: new Set() }, nav: { at: { screen: { name: "inbox" }, sheet: null }, go: (x: unknown) => went.push(x) } } as never };
  const row = thread("t_1", "working", "working");
  const api = { load: () => new Promise(() => {}) } as never;
  const m = mount(h(ApiContext.Provider, { value: api }, h(MRow, { t: row, density: "comfortable" as never, now: Date.parse("2026-11-14T09:00:00Z"), selecting: false, picked: false, live })), { touch: true, width: 390 });
  m.fire(".m-mv", "pointerdown", { pointerType: "touch", button: 0, clientX: 10, clientY: 10 });
  assert.ok(timers.size > 0, "the long press waits");
  m.unmount();
  assert.equal(timers.size, 0, "unmount clears it");
  await new Promise((r) => setTimeout(r, LONG_PRESS_MS + 50));
  assert.deepEqual(went, [], "no actions sheet opened for a row that is gone");
  // A row that flew off and unmounted before its spring ended draws nothing again (its unmounted guard).
  assert.match(declaration("MRow").code, /if \(unmounted\.current\) return;/);
});

test("the modal stack: unmounting the shell settles every waiting ask, so no caller hangs", async () => {
  let stack!: ReturnType<typeof useModalStack>;
  function Shell() {
    stack = useModalStack();
    return null;
  }
  const m = mount(h(Shell, null));
  let folder!: Promise<string | null>;
  let confirm!: Promise<boolean>;
  let merge!: Promise<boolean>;
  act(() => {
    folder = stack.pickFolder();
    confirm = stack.askConfirm({ title: "Delete?" } as never);
    merge = stack.askMerge({ title: "Merge?" } as never);
  });
  m.unmount();
  assert.deepEqual(await Promise.all([folder, confirm, merge]), [null, false, false]);
});

test("the shell's connection keeps the stop of what it starts and runs it on unmount: the service worker, the install watch and the flush timers", () => {
  const conn = declaration("useConnection").code;
  for (const [start, stop] of [
    ["registerServiceWorker", "stopSw"],
    ["watchInstall", "stopInstall"],
  ]) {
    assert.match(conn, new RegExp(`const ${stop} = ${start}\\(`), `${start}'s stop is kept`);
  }
  // The batched flush: its timer and its frame are both cancelled by cancelFlush.
  assert.match(conn, /clearTimeout\(flushTimer\)/);
  assert.match(conn, /cancelAnimationFrame\(flushRaf\)/);
  assert.match(conn, /return \(\) => \{[^}]*stopSw\(\);\s*stopInstall\(\);\s*cancelFlush\(\);/, "the effect's cleanup stops all three");
});

test("Settings' reads write nothing after unmount and a provider login poll never overlaps itself; a new thread's open retries stop on unmount", () => {
  const load = declaration("useSettingsData").code;
  assert.match(load, /const mounted = useRef\(true\)/);
  // patch and every one of the five fetchers check it after their await.
  const guards = load.match(/if \(!mounted\.current\) return;/g) ?? [];
  assert.ok(guards.length >= 6, `a mount guard in patch and all 5 fetchers, got ${guards.length}`);
  assert.match(load, /if \(polling\.current\.has\(h\)\) continue/, "a host whose read is still out is not read again");
  assert.match(load, /polling\.current\.delete\(h\)/);
  assert.match(load, /clearInterval\(t\)/, "the poll stops with its effect");
  const projects = declaration("useProjectActions").code;
  assert.match(projects, /for \(const t of openTimersRef\.current\) clearTimeout\(t\)/, "the open retries are cleared on unmount");
});
