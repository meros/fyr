// V0.sw-navigate-fetch: the service worker never passes a RequestInit to fetch(req), preserving Sec-Fetch-Mode: navigate
// and Sec-Fetch-Dest: document while still bounding slow networks; it leaves /auth, /api, /mcp and /forward to the
// network. The worker's own script runs here against a fake worker scope.
import { test } from "node:test";
import assert from "node:assert/strict";
import { networkFirst, type CacheLike } from "../src/pwa/sw-fetch.ts";

function basicResponse(body: string, status = 200, headers: Record<string, string> = {}): Response {
  const res = new Response(body, { status, headers });
  Object.defineProperty(res, "type", { value: "basic" });
  return res;
}

function fakeCache(initial: Record<string, Response> = {}) {
  const store = new Map<string, Response>(Object.entries(initial));
  const puts: string[] = [];
  const keyOf = (req: RequestInfo, ignoreSearch?: boolean): string => {
    const raw = typeof req === "string" ? req : req.url;
    const u = new URL(raw, "https://fyr.example");
    return ignoreSearch ? u.pathname : u.pathname + u.search;
  };
  const cache: CacheLike = {
    async match(req, opts) {
      return store.get(keyOf(req, opts?.ignoreSearch));
    },
    async put(req, res) {
      const k = keyOf(req);
      puts.push(k);
      store.set(k, res);
    },
  };
  return { cache, store, puts };
}

test("networkFirst passes the original Request with no RequestInit and returns a 401 HTML sign-in page without caching it", async () => {
  const cachedShell = basicResponse("<html>shell</html>", 200, { "Content-Type": "text/html" });
  const { cache, store, puts } = fakeCache({ "/index.html": cachedShell });
  const navReq = new Request("https://fyr.example/?open=t_1");
  const calls: unknown[][] = [];

  const signedOut = basicResponse("<h1>This device is not signed in</h1>", 401, { "Content-Type": "text/html; charset=utf-8" });
  const res = await networkFirst(
    navReq,
    cache,
    async (...args: [Request]) => {
      calls.push(args);
      return signedOut;
    },
    "/index.html",
    5000,
  );

  assert.equal(calls.length, 1);
  assert.equal(calls[0].length, 1, "fetch must receive no RequestInit");
  assert.equal(calls[0][0], navReq, "fetch must receive the original Request");
  assert.equal(res.status, 401);
  assert.match(await res.text(), /This device is not signed in/);
  assert.deepEqual(puts, [], "401 response must not overwrite the precached shell");
  assert.equal(store.get("/index.html"), cachedShell);
});

test("networkFirst refreshes cached /index.html on 200 basic for / and skips caching non-root navigation paths", async () => {
  const { cache, puts } = fakeCache({ "/index.html": basicResponse("old") });
  const resRoot = await networkFirst(new Request("https://fyr.example/"), cache, async () => basicResponse("fresh-root"), "/index.html", 5000);
  assert.equal(await resRoot.text(), "fresh-root");
  assert.deepEqual(puts, ["/index.html"]);

  puts.length = 0;
  const resSub = await networkFirst(new Request("https://fyr.example/threads/t_1"), cache, async () => basicResponse("sub"), "/index.html", 5000);
  assert.equal(await resSub.text(), "sub");
  assert.deepEqual(puts, []);
});

test("networkFirst falls back to precached hit immediately on network failure and rethrows without a hit", async () => {
  const cachedShell = basicResponse("cached-shell");
  const { cache } = fakeCache({ "/index.html": cachedShell });
  const res = await networkFirst(new Request("https://fyr.example/"), cache, async () => Promise.reject(new TypeError("offline")), "/index.html", 5000);
  assert.equal(res, cachedShell);

  const empty = fakeCache();
  await assert.rejects(
    networkFirst(new Request("https://fyr.example/app.js"), empty.cache, async () => Promise.reject(new TypeError("offline")), undefined, 5000),
    /offline/,
  );
});

test("networkFirst bounds slow networks against the timeout and handles late rejection or late 200 cleanly", async () => {
  const cachedShell = basicResponse("cached-shell");
  const { cache, puts } = fakeCache({ "/index.html": cachedShell });

  // Late rejection after timeout must return hit and not cause an unhandled rejection.
  let rejectLate!: (e: Error) => void;
  const lateFail = new Promise<Response>((_, rej) => {
    rejectLate = rej;
  });
  const res1 = await networkFirst(new Request("https://fyr.example/"), cache, () => lateFail, "/index.html", 15);
  assert.equal(res1, cachedShell);
  rejectLate(new TypeError("late network failure"));
  await new Promise((r) => setTimeout(r, 10));

  // Late 200 basic after timeout returns hit promptly and still refreshes the cache when the network finishes.
  let resolveLate!: (r: Response) => void;
  const lateOk = new Promise<Response>((res) => {
    resolveLate = res;
  });
  const res2 = await networkFirst(new Request("https://fyr.example/"), cache, () => lateOk, "/index.html", 15);
  assert.equal(res2, cachedShell);
  resolveLate(basicResponse("late-fresh"));
  await new Promise((r) => setTimeout(r, 10));
  assert.deepEqual(puts, ["/index.html"]);
  assert.equal(await (await cache.match("/index.html"))?.text(), "late-fresh");
});

/** The service worker's own handlers, by event type: its script registers them once, when it is first imported. */
const handlers: Record<string, (e: unknown) => void> = {};

/** Runs the service worker's script against a fake worker scope (once per process: an import runs once) and puts a
 *  fresh fetch and cache in place, so a test can send it requests the way the browser does and see every call it makes
 *  to fetch. */
async function loadWorker() {
  const fetches: unknown[][] = [];
  const g = globalThis as Record<string, unknown>;
  const saved = ["self", "caches", "fetch", "__BUILD_ID__", "__PRECACHE__"].map((k) => [k, Object.getOwnPropertyDescriptor(g, k)] as const);
  const set = (k: string, v: unknown) => Object.defineProperty(g, k, { value: v, configurable: true, writable: true });
  set("self", {
    location: { origin: "https://fyr.example" },
    registration: { scope: "/", showNotification: async () => {} },
    clients: { matchAll: async () => [], openWindow: async () => {}, claim: async () => {} },
    skipWaiting: async () => {},
    addEventListener: (type: string, fn: (e: unknown) => void) => (handlers[type] = fn),
  });
  set("caches", { open: async () => fakeCache().cache, keys: async () => [], delete: async () => true });
  set("fetch", (...args: unknown[]) => (fetches.push(args), Promise.resolve(basicResponse("fresh"))));
  set("__BUILD_ID__", "test");
  set("__PRECACHE__", []);
  await import("../src/pwa/sw.ts");
  // The handlers read fetch and caches when they run, so the globals stay until the test calls restore.
  const restore = () => {
    for (const [k, d] of saved) {
      if (d) Object.defineProperty(g, k, d);
      else delete g[k];
    }
  };
  /** Sends one GET through the worker's fetch handler: the response it answered with, or null when it let the request
   *  go to the network itself. */
  const send = async (path: string, mode = "navigate"): Promise<Response | null> => {
    let answer: Promise<Response> | null = null;
    const request = new Request(`https://fyr.example${path}`);
    Object.defineProperty(request, "mode", { value: mode });
    handlers.fetch({ request, respondWith: (r: Promise<Response>) => (answer = Promise.resolve(r)) });
    const got = answer as Promise<Response> | null;
    return got ? await got : null;
  };
  return { fetches, send, restore };
}

test("the service worker hands fetch the browser's Request alone, never a RequestInit", async () => {
  const w = await loadWorker();
  try {
    await w.send("/", "navigate");
    await w.send("/icons/a.svg", "no-cors");
    await w.send("/app.js", "no-cors");
    assert.equal(w.fetches.length, 3, "each request reached the network");
    for (const args of w.fetches) {
      assert.equal(args.length, 1, "fetch(req) has one argument");
      assert.ok(args[0] instanceof Request);
    }
  } finally {
    w.restore();
  }
});

test("the service worker lets /auth, /api, /mcp and /forward go to the network, so a sign-in link never gets the cached shell", async () => {
  const w = await loadWorker();
  try {
    for (const path of ["/auth/link?c=x", "/auth", "/api/state", "/mcp/x", "/forward/8080/"]) assert.equal(await w.send(path), null, path);
    assert.equal(w.fetches.length, 0, "the worker made no call of its own for them");
    assert.ok(await w.send("/"), "a navigation to the shell is the worker's");
  } finally {
    w.restore();
  }
});
