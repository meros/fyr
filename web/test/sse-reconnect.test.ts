// SSE reconnect generation race and overlapping hosts reload sequence guard (web/src/api.ts).
import { test } from "node:test";
import assert from "node:assert/strict";
import { createApi } from "../src/api/index.ts";
import type { Snapshot } from "../src/api/hostfeed.ts";
import type { Conn } from "../src/state/store.ts";

interface Deferred<T> {
  promise: Promise<T>;
  resolve(v: T): void;
  reject(e: unknown): void;
}

function deferred<T>(): Deferred<T> {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

class FakeEventSource {
  static instances: FakeEventSource[] = [];
  readonly url: string;
  closed = false;
  onerror: (() => void) | null = null;
  private listeners = new Map<string, Set<(e: Event) => void>>();
  constructor(url: string) {
    this.url = url;
    FakeEventSource.instances.push(this);
  }
  addEventListener(type: string, fn: (e: Event) => void) {
    if (!this.listeners.has(type)) this.listeners.set(type, new Set());
    this.listeners.get(type)!.add(fn);
  }
  emit(type: string, data: unknown) {
    const ev = { data: JSON.stringify(data) } as unknown as Event;
    for (const fn of [...(this.listeners.get(type) ?? [])]) fn(ev);
  }
  close() {
    this.closed = true;
  }
}

function fakeTarget() {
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
  };
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function frontBody(hosts: { id: string; name: string; online: boolean }[], now = "2026-01-01T00:00:00Z") {
  return { now, user: "owner", buildId: "b1", hosts };
}

function hostStateBody(threadId: string, title: string, now = "2026-01-01T00:00:00Z") {
  return {
    now,
    user: "owner",
    threads: [
      {
        id: threadId,
        rev: 1,
        title,
        provider: "claude",
        model: "sonnet",
        cwd: "/repo",
        updatedAt: now,
        activityAt: now,
        attention: { state: "idle", section: "idle" },
      },
    ],
    actions: [],
    profiles: [],
    projects: [],
  };
}

const flushMicrotasks = () => new Promise<void>((r) => setTimeout(r, 15));

function installBrowserMocks(t: { after(fn: () => void): void }, fetchImpl: typeof fetch) {
  const prevES = globalThis.EventSource;
  const prevFetch = globalThis.fetch;
  const prevWindow = (globalThis as { window?: unknown }).window;
  const prevDocument = (globalThis as { document?: unknown }).document;

  const prevNavigator = Object.getOwnPropertyDescriptor(globalThis, "navigator");

  FakeEventSource.instances = [];
  // A browser flips navigator.onLine before it fires `offline` or `online`; the stream reads it to pick its reconnect wait.
  // Without it, `offline` arms a ~500 ms reconnect timer that a loaded machine reaches inside the test (V0.sse-offline-mock).
  const nav = { onLine: true };
  const target = fakeTarget();
  const win = {
    ...target,
    emit(type: string, ev: unknown = {}) {
      if (type === "offline") nav.onLine = false;
      if (type === "online") nav.onLine = true;
      target.emit(type, ev);
    },
  };
  const doc = Object.assign(fakeTarget(), { visibilityState: "visible" });

  (globalThis as { EventSource?: unknown }).EventSource = FakeEventSource;
  globalThis.fetch = fetchImpl;
  (globalThis as { window?: unknown }).window = win;
  (globalThis as { document?: unknown }).document = doc;
  Object.defineProperty(globalThis, "navigator", { value: nav, configurable: true, writable: true });

  t.after(() => {
    if (prevNavigator) Object.defineProperty(globalThis, "navigator", prevNavigator);
    else delete (globalThis as { navigator?: unknown }).navigator;
    (globalThis as { EventSource?: unknown }).EventSource = prevES;
    globalThis.fetch = prevFetch;
    if (prevWindow === undefined) delete (globalThis as { window?: unknown }).window;
    else (globalThis as { window?: unknown }).window = prevWindow;
    if (prevDocument === undefined) delete (globalThis as { document?: unknown }).document;
    else (globalThis as { document?: unknown }).document = prevDocument;
  });

  return { win, doc };
}

test("SSE race: onOffline during hello loadAll invalidates the generation so stale snapshot never sets connState live", async (t) => {
  const frontGate = deferred<Response>();
  const { win } = installBrowserMocks(t, async (input) => {
    const url = String(input);
    if (url.endsWith("/api/front/state")) return frontGate.promise;
    return jsonResponse(hostStateBody("t1", "Hello thread"));
  });

  const api = await createApi("");
  t.after(() => api.stop());

  const snaps: Snapshot[] = [];
  const conns: Conn[] = [];
  api.start({
    state: (s) => snaps.push(s),
    thread: () => {},
    event: () => {},
    conn: (c) => conns.push(c),
  });

  const es = FakeEventSource.instances[0];
  assert.ok(es, "EventSource opened");
  assert.deepEqual(conns, ["connecting"]);

  // hello kicks off loadAll(), which blocks on /api/state
  es.emit("hello", { buildId: "b1" });
  await flushMicrotasks();

  // Browser goes offline while loadAll() is in flight -> retry() closes es and increments generation
  win.emit("offline");
  assert.equal(es.closed, true);
  assert.deepEqual(conns, ["connecting", "offline"]);

  // Now the stale /api/state resolves
  frontGate.resolve(jsonResponse(frontBody([{ id: "h1", name: "host-a", online: true }])));
  await flushMicrotasks();

  assert.equal(snaps.length, 0, "stale snapshot from pre-offline hello must not be applied");
  assert.deepEqual(conns, ["connecting", "offline"], "connState must stay offline while es is closed");
});

test("SSE race: onPageHide during hello loadAll invalidates the generation so stale snapshot is dropped", async (t) => {
  const frontGate = deferred<Response>();
  const { win } = installBrowserMocks(t, async (input) => {
    const url = String(input);
    if (url.endsWith("/api/front/state")) return frontGate.promise;
    return jsonResponse(hostStateBody("t1", "Hello thread"));
  });

  const api = await createApi("");
  t.after(() => api.stop());

  const snaps: Snapshot[] = [];
  const conns: Conn[] = [];
  api.start({
    state: (s) => snaps.push(s),
    thread: () => {},
    event: () => {},
    conn: (c) => conns.push(c),
  });

  const es = FakeEventSource.instances[0];
  es.emit("hello", { buildId: "b1" });
  await flushMicrotasks();

  // pagehide closes the stream while hello's loadAll() is in flight
  win.emit("pagehide");
  assert.equal(es.closed, true);

  // Stale /api/state resolves after pagehide
  frontGate.resolve(jsonResponse(frontBody([{ id: "h1", name: "host-a", online: true }])));
  await flushMicrotasks();

  assert.equal(snaps.length, 0, "stale snapshot from pre-pagehide hello must not be applied");
  assert.deepEqual(conns, ["connecting"], "connState must not transition to live when es === null");
});

test("SSE race: overlapping hosts reloads use loadSeq so an older loadAll cannot overwrite a newer snapshot", async (t) => {
  let stateCall = 0;
  const reload1Front = deferred<Response>();
  const reload2Front = deferred<Response>();

  installBrowserMocks(t, async (input) => {
    const url = String(input);
    if (url.endsWith("/api/front/state")) {
      stateCall++;
      if (stateCall === 1) return jsonResponse(frontBody([{ id: "h1", name: "host-a", online: true }]));
      if (stateCall === 2) return reload1Front.promise;
      return reload2Front.promise;
    }
    if (url.includes("/api/h/h1/state")) {
      // Tag thread title by which reload is resolving
      if (stateCall === 1) return jsonResponse(hostStateBody("t0", "Initial"));
      return jsonResponse(hostStateBody("t1", "From reload"));
    }
    if (url.includes("/api/h/h2/state")) {
      return jsonResponse(hostStateBody("t2", "Host B newer"));
    }
    if (url.includes("/api/h/h3/state")) {
      return jsonResponse(hostStateBody("t3", "Host C newest"));
    }
    return jsonResponse({}, 404);
  });

  const api = await createApi("");
  t.after(() => api.stop());

  const snaps: Snapshot[] = [];
  const conns: Conn[] = [];
  api.start({
    state: (s) => snaps.push(s),
    thread: () => {},
    event: () => {},
    conn: (c) => conns.push(c),
  });

  const es = FakeEventSource.instances[0];
  es.emit("hello", { buildId: "b1" });
  await flushMicrotasks();
  assert.equal(conns.at(-1), "live");
  assert.equal(snaps.length, 1);

  // Two rapid hosts frames with reachability changes trigger overlapping reload(gen) calls
  es.emit("hosts", {
    hosts: [
      { id: "h1", name: "host-a", online: true },
      { id: "h2", name: "host-b", online: true },
    ],
  });
  es.emit("hosts", {
    hosts: [
      { id: "h1", name: "host-a", online: true },
      { id: "h2", name: "host-b", online: true },
      { id: "h3", name: "host-c", online: true },
    ],
  });
  await flushMicrotasks();
  assert.equal(stateCall, 3, "both hosts frames started a reload");

  // Newer reload (#2) resolves FIRST
  reload2Front.resolve(
    jsonResponse(
      frontBody([
        { id: "h1", name: "host-a", online: true },
        { id: "h2", name: "host-b", online: true },
        { id: "h3", name: "host-c", online: true },
      ]),
    ),
  );
  await flushMicrotasks();
  assert.equal(snaps.length, 2, "newer reload applied");
  assert.deepEqual(
    snaps[1].hosts.map((h) => h.id),
    ["h1", "h2", "h3"],
  );

  // Older reload (#1) resolves SECOND — must be discarded by loadSeq guard
  reload1Front.resolve(
    jsonResponse(
      frontBody([
        { id: "h1", name: "host-a", online: true },
        { id: "h2", name: "host-b", online: true },
      ]),
    ),
  );
  await flushMicrotasks();
  assert.equal(snaps.length, 2, "older overlapping reload must not overwrite newer snapshot");
});

test("SSE race: a hosts frame superseding hello's loadAll still promotes connState to live", async (t) => {
  let stateCall = 0;
  const helloFront = deferred<Response>();
  const hostsFront = deferred<Response>();

  installBrowserMocks(t, async (input) => {
    const url = String(input);
    if (url.endsWith("/api/front/state")) {
      stateCall++;
      return stateCall === 1 ? helloFront.promise : hostsFront.promise;
    }
    return jsonResponse(hostStateBody("t1", "Ready"));
  });

  const api = await createApi("");
  t.after(() => api.stop());

  const snaps: Snapshot[] = [];
  const conns: Conn[] = [];
  api.start({
    state: (s) => snaps.push(s),
    thread: () => {},
    event: () => {},
    conn: (c) => conns.push(c),
  });

  const es = FakeEventSource.instances[0];
  es.emit("hello", { buildId: "b1" });
  await flushMicrotasks();
  // hosts arrives before hello's /api/state returns
  es.emit("hosts", { hosts: [{ id: "h1", name: "host-a", online: true }] });
  await flushMicrotasks();
  assert.equal(stateCall, 2);

  // hosts reload finishes first -> must apply snapshot AND transition connState to live
  hostsFront.resolve(jsonResponse(frontBody([{ id: "h1", name: "host-a", online: true }])));
  await flushMicrotasks();
  assert.equal(snaps.length, 1);
  assert.equal(conns.at(-1), "live");

  // superseded hello loadAll finishes later -> ignored
  helloFront.resolve(jsonResponse(frontBody([{ id: "h1", name: "host-a", online: false }])));
  await flushMicrotasks();
  assert.equal(snaps.length, 1);
  assert.equal(conns.at(-1), "live");
});
