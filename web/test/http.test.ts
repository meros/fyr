// The one fetch of the client (src/http.ts) and the reads of api.ts that go through it: a call times out, a body that
// is not what the screen reads decodes to its empty value instead of throwing, and a failed read never escapes unhandled.
import { describe, test, afterEach } from "node:test";
import assert from "node:assert/strict";
import { declaration, filesMatching, sourceFiles } from "./source.ts";
import { request, replyError } from "../src/api/fetch.ts";
import { createApi, STREAM_STALE_MS } from "../src/api/index.ts";
import { hid } from "./helpers.ts";

describe("http", () => {
const realFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = realFetch;
});

type Seen = { url: string; init: RequestInit };
function stub(answer: (url: string, init: RequestInit) => Response | Promise<Response>): Seen[] {
  const seen: Seen[] = [];
  globalThis.fetch = (async (url: string, init: RequestInit = {}) => {
    seen.push({ url, init });
    return answer(url, init);
  }) as typeof fetch;
  return seen;
}
const body = (text: string, status = 200, headers: Record<string, string> = {}) => new Response(text, { status, headers });
const H = hid("H1");

test("request: a GET asks for JSON, a POST sends X-Fyr and its JSON body", async () => {
  const seen = stub(() => body("{}"));
  await request("/a");
  await request("/b", { method: "POST", body: { x: 1 } });
  assert.deepEqual((seen[0].init.headers as Record<string, string>).Accept, "application/json");
  const h = seen[1].init.headers as Record<string, string>;
  assert.equal(h["X-Fyr"], "1");
  assert.equal(h["Content-Type"], "application/json");
  assert.equal(seen[1].init.body, '{"x":1}');
});

test("request: a body that is not JSON is null, and the status is kept", async () => {
  stub(() => body("<html>", 502));
  const r = await request("/a");
  assert.deepEqual([r.ok, r.status, r.json], [false, 502, null]);
  assert.equal(replyError(r), "HTTP 502");
  assert.equal(replyError({ status: 400, json: { error: "no" } }), "no");
  assert.equal(replyError({ status: 400, json: null }), "HTTP 400");
});

test("request: a call that does not answer in time rejects, and the caller's own cancel does too", async () => {
  stub((_, init) => new Promise<Response>((_res, rej) => init.signal!.addEventListener("abort", () => rej(init.signal!.reason))));
  await assert.rejects(request("/slow", { timeoutMs: 20 }));
  const c = new AbortController();
  const p = request("/slow", { signal: c.signal, timeoutMs: 5000 });
  c.abort();
  await assert.rejects(p);
});

test("every call carries a signal (a timeout) by default", async () => {
  const seen = stub(() => body("{}"));
  await request("/a");
  assert.ok(seen[0].init.signal);
});

test("no file of the client makes a call of its own: every request goes through http.ts (the service worker has its own)", () => {
  assert.ok(sourceFiles(/\.tsx?$/).length > 50, "the scan finds the client's files");
  // The two allowed: the module that declares request (http.ts) and the service worker's script (it declares cacheFirst).
  const allowed = new Set([declaration("request").path, declaration("cacheFirst").path]);
  assert.deepEqual(
    filesMatching(/\bfetch\(/, /\.tsx?$/).filter((f) => !allowed.has(f)),
    [],
  );
});

// V0.dto-contract-fixtures: an object reply whose decoder knows its lists (system agents) gets them as empty lists.
test("a settings list whose body is null or not a list reads as empty; an object one as {}, with its lists empty", async () => {
  const api = await createApi("");
  for (const text of ["null", "{}", "garbage", ""]) {
    stub(() => body(text));
    assert.deepEqual(await api.providers(H), { ok: true, data: [] }, text);
    assert.deepEqual(await api.autoMerge(H), { ok: true, data: [] }, text);
    assert.deepEqual(await api.autoDeploy(H), { ok: true, data: {} }, text);
    assert.deepEqual(await api.systemAgents(H), { ok: true, data: { jobs: [], providers: [] } }, text);
  }
});

test("a read keeps its host's offline stamp and answers the host's error on a refusal", async () => {
  const api = await createApi("");
  stub(() => body("[]", 200, { "X-Fyr-Read-At": "2026-01-01T00:00:00Z" }));
  assert.deepEqual(await api.providers(H), { ok: true, data: [], readAt: "2026-01-01T00:00:00Z" });
  stub(() => body('{"error":"offline"}', 503));
  assert.deepEqual(await api.providers(H), { ok: false, error: "offline" });
  stub(() => body("null", 500));
  assert.deepEqual(await api.providers(H), { ok: false, error: "HTTP 500" });
});

// V0.api-contract: no method rejects. Every read that answers a Result answers a failed one when the network fails, the
// host refuses, or the body is not what the read needs.
test("no read rejects: a network failure, a refusal or a body the read cannot use is a failed Result", async () => {
  const api = await createApi("");
  const reads = {
    events: () => api.events(H, "t1"),
    eventsBefore: () => api.eventsBefore(H, "t1", 5),
    pushKey: () => api.pushKey(),
    changes: () => api.changes(H, "t1"),
    filePatch: () => api.filePatch(H, "t1", "a.go"),
    searchThreads: () => api.searchThreads(H, "q", ["t1"]),
    fsList: () => api.fsList(H, "~"),
    fsRecent: () => api.fsRecent(H),
    fsRepos: () => api.fsRepos(H),
    fsMkdir: () => api.fsMkdir(H, "~", "new"),
    providers: () => api.providers(H),
    providersFound: () => api.providersFound(H),
    autoMerge: () => api.autoMerge(H),
    autoDeploy: () => api.autoDeploy(H),
    updates: () => api.updates(H),
    setup: () => api.setup!(H),
    systemAgents: () => api.systemAgents(H),
    authState: () => api.authState(),
    peerState: () => api.peerState(),
    commands: () => api.commands({ host: H, threadId: "t1" }),
    handoverPlan: () => api.handoverPlan!(H, "t1"),
  };
  const cases: [string, () => void, RegExp][] = [
    ["network", () => stub(() => Promise.reject(new TypeError("network"))), /^Fyr is not reachable$/],
    ["refused", () => stub(() => body('{"error":"no such thread"}', 404)), /^no such thread$/],
  ];
  for (const [why, arm, want] of cases) {
    arm();
    for (const [name, read] of Object.entries(reads)) {
      const r = await read();
      assert.equal(r.ok, false, `${name} ${why}`);
      if (!r.ok) assert.match(r.error, want, `${name} ${why}`);
    }
  }
  // A body without what the read must have: no key, no folder made, no plan.
  stub(() => body("{}"));
  assert.deepEqual(await api.pushKey(), { ok: false, error: "The host sent no push key" });
  assert.equal((await api.fsMkdir(H, "~", "x")).ok, false);
  assert.equal((await api.handoverPlan!(H, "t1")).ok, false);
  stub(() => body('{"publicKey":"k"}'));
  assert.deepEqual(await api.pushKey(), { ok: true, data: "k" });
  stub(() => body('{"path":"/home/a/x"}'));
  assert.deepEqual(await api.fsMkdir(H, "~", "x"), { ok: true, data: "/home/a/x" });
});

test("events, the commands and the profiles read an answer without the expected list as an empty one", async () => {
  const api = await createApi("");
  stub(() => body("null"));
  assert.deepEqual(await api.events(H, "t1"), { ok: true, data: [] });
  assert.deepEqual(await api.eventsBefore(H, "t1", 5), { ok: true, data: [] });
  assert.deepEqual(await api.commands({ host: H, threadId: "t1" }), { ok: true, data: [] });
  assert.deepEqual(await api.profiles(H), []);
  assert.equal(await api.thread(H, "t1"), null);
  assert.equal(await api.fullEvent(H, "t1", 3), null);
  stub(() => body("[1,null]"));
  assert.deepEqual(await api.events(H, "t1"), { ok: true, data: [] });
});

test("a thread read goes through decodeThread: lists are lists", async () => {
  const api = await createApi("");
  stub(() => body(JSON.stringify({ id: "t1", title: "T" })));
  const t = (await api.thread(H, "t1"))!;
  assert.equal(t.id, "t1");
  assert.deepEqual((t as { changes: unknown }).changes, []);
});

test("changes and file patches decode; a literal null body is an empty reply", async () => {
  const api = await createApi("");
  stub(() => body("null"));
  const c = await api.changes(H, "t1");
  assert.ok(c.ok);
  assert.deepEqual(c.data.files, []);
  const p = await api.filePatch(H, "t1", "a.go");
  assert.ok(p.ok);
  assert.equal(p.data.patch, "");
});

test("command, mutate, push and presence never reject, and a hung host is given up on", async () => {
  const api = await createApi("");
  stub(() => {
    throw new TypeError("network");
  });
  assert.deepEqual(await api.pushTest(), { ok: false, error: "Fyr is not reachable" });
  assert.equal((await api.authAct("revoke", {})).ok, false);
  await api.presence(null, "d");
  assert.equal(await api.pushStatus("e"), null);
  stub(() => body("not json", 200));
  assert.deepEqual(await api.pushTest(), { ok: true, error: undefined, delivered: undefined });
});

test("the stream's page listeners go with stop()", async () => {
  const winAdds: string[] = [];
  const winRemoves: string[] = [];
  const docAdds: string[] = [];
  const docRemoves: string[] = [];
  const g = globalThis as { window?: unknown; document?: unknown; EventSource?: unknown };
  const saved = [g.window, g.document, g.EventSource];
  g.window = { addEventListener: (k: string) => winAdds.push(k), removeEventListener: (k: string) => winRemoves.push(k) };
  g.document = { visibilityState: "visible", addEventListener: (k: string) => docAdds.push(k), removeEventListener: (k: string) => docRemoves.push(k) };
  g.EventSource = class {
    close() {}
    addEventListener() {}
  };
  try {
    stub(() => body("{}"));
    const api = await createApi("");
    api.start({ state() {}, thread() {}, event() {}, conn() {} } as never);
    assert.deepEqual(winAdds.sort(), ["offline", "online", "pagehide", "pageshow"]);
    assert.deepEqual(docAdds.sort(), ["resume", "visibilitychange"]);
    api.stop();
    assert.deepEqual(winRemoves.sort(), ["offline", "online", "pagehide", "pageshow"]);
    assert.deepEqual(docRemoves.sort(), ["resume", "visibilitychange"]);
  } finally {
    [g.window, g.document, g.EventSource] = saved;
  }
});

test("online, visibilitychange and manual reconnect immediately open a fresh stream without offline flicker", async () => {
  const winHandlers: Record<string, () => void> = {};
  const docHandlers: Record<string, () => void> = {};
  const conns: string[] = [];
  let created = 0;
  let lastEs: { onerror?: () => void; close(): void } | null = null;
  const g = globalThis as { window?: unknown; document?: unknown; EventSource?: unknown };
  const saved = [g.window, g.document, g.EventSource];
  const fakeDoc = {
    visibilityState: "hidden",
    addEventListener: (k: string, fn: () => void) => {
      docHandlers[k] = fn;
    },
    removeEventListener: (k: string) => {
      delete docHandlers[k];
    },
  };
  g.window = {
    addEventListener: (k: string, fn: () => void) => {
      winHandlers[k] = fn;
    },
    removeEventListener: (k: string) => {
      delete winHandlers[k];
    },
  };
  g.document = fakeDoc;
  g.EventSource = class {
    onerror?: () => void;
    constructor() {
      created++;
      lastEs = this;
    }
    close() {}
    addEventListener() {}
  };
  try {
    stub(() => body("{}"));
    const api = await createApi("");
    api.start({ state() {}, thread() {}, event() {}, conn: (c: string) => conns.push(c) } as never);
    assert.equal(created, 1);

    // Drop the stream into offline backoff, then fire window "online" → immediate reconnect.
    lastEs!.onerror?.();
    assert.equal(conns[conns.length - 1], "offline");
    winHandlers.online();
    assert.equal(created, 2);
    assert.equal(conns[conns.length - 1], "connecting");

    // Drop again, then become visible → immediate reconnect.
    lastEs!.onerror?.();
    assert.equal(conns[conns.length - 1], "offline");
    fakeDoc.visibilityState = "visible";
    docHandlers.visibilitychange();
    assert.equal(created, 3);

    // Manual reconnect forces a fresh stream.
    api.reconnect?.();
    assert.equal(created, 4);

    api.stop();
  } finally {
    [g.window, g.document, g.EventSource] = saved;
  }
});

/** A page with a fake stream: its listeners, the streams opened, the conn states, and the stream's own listeners. */
function fakePage() {
  const win: Record<string, () => void> = {};
  const doc: Record<string, () => void> = {};
  const conns: string[] = [];
  const streams: { listeners: Record<string, (m: unknown) => void>; onerror?: () => void; closed: boolean }[] = [];
  const g = globalThis as { window?: unknown; document?: unknown; EventSource?: unknown };
  const saved = [g.window, g.document, g.EventSource];
  const fakeDoc = { visibilityState: "visible", addEventListener: (k: string, fn: () => void) => (doc[k] = fn), removeEventListener: (k: string) => delete doc[k] };
  g.window = { addEventListener: (k: string, fn: () => void) => (win[k] = fn), removeEventListener: (k: string) => delete win[k] };
  g.document = fakeDoc;
  g.EventSource = class {
    listeners: Record<string, (m: unknown) => void> = {};
    onerror?: () => void;
    closed = false;
    constructor() {
      streams.push(this);
    }
    close() {
      this.closed = true;
    }
    addEventListener(k: string, fn: (m: unknown) => void) {
      this.listeners[k] = fn;
    }
  };
  return { win, doc, conns, streams, fakeDoc, restore: () => ([g.window, g.document, g.EventSource] = saved) };
}

test("V0.stream-liveness: a stream silent past STREAM_STALE_MS is replaced; pings keep a quiet one; a hidden page waits until it shows", async (t) => {
  t.mock.timers.enable({ apis: ["Date", "setInterval", "setTimeout"], now: 1_000_000 });
  const pg = fakePage();
  try {
    stub(() => body("{}"));
    const api = await createApi("");
    api.start({ state() {}, thread() {}, event() {}, conn: (c: string) => pg.conns.push(c) } as never);
    assert.equal(pg.streams.length, 1);
    // pings every 15 s keep it
    for (let i = 0; i < 6; i++) {
      t.mock.timers.tick(15_000);
      pg.streams[0].listeners.ping?.({});
    }
    assert.equal(pg.streams.length, 1);
    // silence past the limit: a new stream, the old one closed
    t.mock.timers.tick(STREAM_STALE_MS + 5_000);
    assert.equal(pg.streams.length, 2);
    assert.ok(pg.streams[0].closed);
    assert.equal(pg.conns[pg.conns.length - 1], "connecting");
    // hidden: the watchdog waits; showing the page again checks at once
    pg.fakeDoc.visibilityState = "hidden";
    t.mock.timers.tick(STREAM_STALE_MS + 10_000);
    assert.equal(pg.streams.length, 2);
    pg.fakeDoc.visibilityState = "visible";
    pg.doc.visibilitychange();
    assert.equal(pg.streams.length, 3);
    api.stop();
    t.mock.timers.tick(STREAM_STALE_MS * 3);
    assert.equal(pg.streams.length, 3);
  } finally {
    pg.restore();
  }
});

test("V0.stream-liveness: the browser's offline event shows offline at once and closes the stream; online opens a new one", async (t) => {
  t.mock.timers.enable({ apis: ["Date", "setInterval", "setTimeout"], now: 1_000_000 });
  const pg = fakePage();
  try {
    stub(() => body("{}"));
    const api = await createApi("");
    api.start({ state() {}, thread() {}, event() {}, conn: (c: string) => pg.conns.push(c) } as never);
    pg.win.offline();
    assert.equal(pg.conns[pg.conns.length - 1], "offline");
    assert.ok(pg.streams[0].closed);
    pg.win.online();
    assert.equal(pg.streams.length, 2);
    api.stop();
  } finally {
    pg.restore();
  }
});

test("the reads a screen fires and forgets (thread, fullEvent, profiles) never reject, on a network error or a timeout", async () => {
  const api = await createApi("");
  stub(() => {
    throw new TypeError("network");
  });
  assert.equal(await api.thread(H, "t1"), null);
  assert.equal(await api.fullEvent(H, "t1", 1), null);
  assert.deepEqual(await api.profiles(H), []);
});
});
