// V0.sw-navigate-fetch: the service worker's networkFirst never passes a RequestInit to fetch(req),
// preserving Sec-Fetch-Mode: navigate and Sec-Fetch-Dest: document while still bounding slow networks.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { networkFirst, type CacheLike } from "../src/sw-fetch.ts";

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

test("sw.ts never passes a RequestInit to fetch()", () => {
  const src = readFileSync(join(import.meta.dirname, "..", "src", "sw.ts"), "utf8");
  const calls = [...src.matchAll(/\bfetch\(([^)]*)\)/g)].map((m) => m[1].trim());
  assert.ok(calls.length >= 1, "sw.ts calls fetch");
  for (const args of calls) {
    assert.ok(!args.includes(","), `sw.ts must not pass RequestInit to fetch(${args})`);
  }
});

test("sw.ts bypasses /auth routes so sign-in links never fall back to cached index.html", () => {
  const src = readFileSync(join(import.meta.dirname, "..", "src", "sw.ts"), "utf8");
  assert.match(src, /path\.startsWith\("\/auth\/"\)/);
});
