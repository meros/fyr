// V0.readonly-client: the front's state says whether this device is read-only, and the store keeps it for the lock mark.
import { test } from "node:test";
import assert from "node:assert/strict";
import { decodeFront, snapshotOf } from "../src/api/hostfeed.ts";
import { applySnapshot, initialStore, stateForCache } from "../src/state/store.ts";

test("the front's readOnly reaches the store, and its absence clears it", () => {
  const raw = { now: "2026-12-21T10:00:00Z", user: "owner", front: { id: "F", name: "front" }, hosts: [] };
  const on = decodeFront({ ...raw, readOnly: true });
  assert.equal(on.readOnly, true);
  const s = applySnapshot(initialStore(), snapshotOf(on, []), Date.now());
  assert.equal(s.readOnly, true);
  const off = applySnapshot(s, snapshotOf(decodeFront(raw), []), Date.now());
  assert.equal(off.readOnly, false);
  assert.equal(decodeFront({ ...raw, readOnly: "yes" }).readOnly, undefined, "only true counts");
});

// V0.passkey-unlock: the front's lock reaches the store; the mark's words follow it.
import { NOT_UNLOCKED, askConfirm, askUnlock, answerAsk, credentialBody, lockWords, minutesLeft, decodeLock, fromB64url, localLock, pressedNow, resetLock, setCanUnlock, toB64url, unlockAsked, unlockKnown, unlockedUntil } from "../src/features/hosts/unlock.ts";
import { currentPress, newestPress } from "../src/api/press.ts";
import { mergeAllGreen, type GreenMerge } from "../src/features/changes/board.ts";
import { isStepUp, request, setLockedHandler, setStepUpHandler } from "../src/api/fetch.ts";

test("the front's lock reaches the store only for a read-only device, and the cache never keeps it", () => {
  const raw = { now: "2026-12-21T10:00:00Z", user: "owner", front: { id: "F", name: "front" }, hosts: [] };
  const lock = { until: "2026-12-21T10:05:00Z", unlock: true, setupUntil: 7 };
  const f = decodeFront({ ...raw, readOnly: true, lock });
  assert.deepEqual(f.lock, { until: "2026-12-21T10:05:00Z", unlock: true });
  assert.equal(decodeFront({ ...raw, lock }).lock, undefined, "a full device has no lock");
  assert.deepEqual(decodeFront({ ...raw, lock: { ...lock, rootKeys: ["k1"] } }).lock, { rootKeys: ["k1"] }, "V0.root-run: only its Run as root keys");
  const s = applySnapshot(initialStore(), snapshotOf(f, []), Date.now());
  assert.deepEqual(s.lock, { until: "2026-12-21T10:05:00Z", unlock: true });
  assert.deepEqual(applySnapshot(s, snapshotOf(decodeFront(raw), []), Date.now()).lock, undefined);
  assert.deepEqual(decodeLock(null), {});
});

test("until when the device is unlocked: the front's word, an unlock made here, and a Lock pressed here", () => {
  const now = Date.parse("2026-12-21T10:00:00Z");
  const at = (min: number) => new Date(now + min * 60_000).toISOString();
  assert.equal(unlockedUntil({}, {}, 0, now), null);
  assert.equal(unlockedUntil({ until: at(3) }, {}, 0, now), now + 3 * 60_000);
  assert.equal(unlockedUntil({ until: at(-1) }, {}, 0, now), null, "ended");
  assert.equal(unlockedUntil({ until: at(3) }, {}, 60_000, now), now + 2 * 60_000, "the front's clock is a minute ahead");
  assert.equal(unlockedUntil({}, { until: at(5) }, 0, now), now + 5 * 60_000, "unlocked here, before the front's state says so");
  assert.equal(unlockedUntil({ until: at(3) }, { lockedAt: now - 1000 }, 0, now), null, "a Lock pressed here wins over an older until");
  assert.equal(unlockedUntil({ until: at(5) }, { lockedAt: now - 60_000 }, 0, now), now + 5 * 60_000, "an unlock made after the Lock counts");
});

test("the lock mark says what the device can do", () => {
  const base = { unlockedFor: null, unlock: false, setup: false, works: true };
  assert.match(lockWords({ ...base, unlockedFor: 5 * 60_000 + 900 }), /unlocked for 5 more minutes/);
  assert.match(lockWords({ ...base, unlockedFor: 30_000 }), /1 more minute\./);
  assert.match(lockWords({ ...base, unlock: true }), /Unlock it with its passkey/);
  assert.match(lockWords({ ...base, setup: true }), /may set up a passkey/);
  assert.match(lockWords({ ...base, setup: true, works: false }), /cannot make a passkey/);
  assert.match(lockWords(base), /allow unlock setup/);
  assert.equal(minutesLeft(5 * 60_000 + 900), "5m");
  assert.equal(minutesLeft(4 * 60_000 + 40_000), "5m");
  assert.equal(minutesLeft(10), "1m");
});

test("ids and challenges go to the browser and back as base64url", () => {
  const b = new Uint8Array([0, 1, 250, 251, 252, 253, 254, 255]);
  const s = toB64url(b);
  assert.doesNotMatch(s, /[+/=]/);
  assert.deepEqual(new Uint8Array(fromB64url(s)), b);
  const enc = (x: string) => new TextEncoder().encode(x).buffer;
  const body = credentialBody({ id: "abc", response: { clientDataJSON: enc("{}"), authenticatorData: enc("ad"), signature: enc("sig") } } as unknown as PublicKeyCredential);
  assert.deepEqual(body, { id: "abc", clientDataJSON: toB64url(enc("{}")), authenticatorData: toB64url(enc("ad")), signature: toB64url(enc("sig")) });
});

/** A read-only device's front and passkey: `passkey` is what the passkey does, `refuse` whether writes are refused. */
function lockedDevice() {
  const g = globalThis as Record<string, unknown>;
  const had = { fetch: globalThis.fetch, window: g.window, pk: g.PublicKeyCredential, nav: Object.getOwnPropertyDescriptor(globalThis, "navigator") };
  const enc = (x: string) => new TextEncoder().encode(x).buffer;
  const d = {
    passkey: "ok" as "ok" | "cancel",
    refuse: true,
    gets: 0,
    writes: [] as string[],
    restore() {
      globalThis.fetch = had.fetch;
      g.window = had.window;
      g.PublicKeyCredential = had.pk;
      if (had.nav) Object.defineProperty(globalThis, "navigator", had.nav);
      resetLock();
    },
  };
  globalThis.fetch = (async (url: string) => {
    const u = String(url);
    if (u.endsWith("/auth/passkey/challenge")) return new Response(JSON.stringify({ ok: true, publicKey: { challenge: "AAAA", rpId: "localhost", allowCredentials: [] } }), { status: 200 });
    if (u.endsWith("/auth/unlock")) return (d.refuse = false), new Response(JSON.stringify({ ok: true, until: new Date(Date.now() + 300_000).toISOString() }), { status: 200 });
    d.writes.push(`${u} ${d.refuse ? 403 : 200}`);
    return d.refuse ? new Response(JSON.stringify({ ok: false, locked: true, error: "read-only" }), { status: 403 }) : new Response(JSON.stringify({ ok: true }), { status: 200 });
  }) as typeof fetch;
  g.window = { isSecureContext: true };
  g.PublicKeyCredential = function () {};
  const get = async () => {
    d.gets++;
    if (d.passkey === "cancel") throw new DOMException("no", "NotAllowedError");
    return { id: "AQ", response: { clientDataJSON: enc("{}"), authenticatorData: enc("ad"), signature: enc("sig") } };
  };
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: { credentials: { get } } });
  resetLock();
  setLockedHandler((p) => askUnlock(p));
  setCanUnlock(true);
  return d;
}
const write = (u = "/w") => request(u, { method: "POST", body: {} });
const asked = async () => {
  for (let i = 0; i < 200 && !localLock().asking; i++) await new Promise((r) => setTimeout(r, 1));
  assert.equal(localLock().asking, true, "the card asks");
};

test("V0.unlock-every-screen: a refused write asks only after the owner's own press, goes once more when unlocked, and always ends", async () => {
  const d = lockedDevice();
  try {
    // Nothing pressed: the refusal stands and nothing opens.
    assert.equal((await write()).status, 403);
    assert.equal(d.gets, 0);
    assert.equal(localLock().asking, undefined);
    // Pressed, but no unlock set up: the same.
    setCanUnlock(false);
    pressedNow();
    assert.equal((await write()).status, 403);
    assert.equal(d.gets, 0);
    // Pressed, and the passkey is cancelled: the card asks; Not now ends it, with a reason in plain words.
    setCanUnlock(true);
    d.passkey = "cancel";
    pressedNow();
    let p = write();
    await asked();
    assert.match(localLock().askError ?? "", /passkey was not used/);
    answerAsk(false);
    let r = await p;
    assert.equal(r.status, 403);
    assert.equal((r.json as { error: string }).error, NOT_UNLOCKED);
    assert.equal(localLock().asking, false);
    // The next press asks again; the card's Unlock sends it once more, not more.
    d.writes.length = 0;
    pressedNow();
    p = write();
    await asked();
    d.passkey = "ok";
    await unlockAsked();
    r = await p;
    assert.equal(r.status, 200);
    assert.deepEqual(d.writes, ["/w 403", "/w 200"]);
    assert.equal(localLock().asking, false);
  } finally {
    d.restore();
  }
});

test("V0.unlock-every-screen: a page the front has not told of its lock yet still asks", async () => {
  const d = lockedDevice();
  try {
    setCanUnlock(undefined);
    pressedNow();
    assert.equal((await write()).status, 200);
    assert.equal(d.gets, 1);
  } finally {
    d.restore();
  }
});

test("V0.cached-lock-ask: a page drawn from its stored copy is read-only and does not know its lock, so a press asks", async () => {
  const raw = { now: "2026-12-21T10:00:00Z", user: "owner", front: { id: "F", name: "front" }, hosts: [] };
  const live = applySnapshot(initialStore(), snapshotOf(decodeFront({ ...raw, readOnly: true, lock: { unlock: true } }), []), Date.now());
  const stored = applySnapshot(initialStore(), stateForCache(live, raw.now), Date.now());
  assert.equal(stored.readOnly, true);
  assert.equal(stored.lock, undefined);
  assert.equal(unlockKnown(stored.readOnly, stored.lock, {}), undefined, "not said yet is not a no");
  assert.equal(unlockKnown(live.readOnly, live.lock, {}), true);
  assert.equal(unlockKnown(true, {}, {}), false, "the front said it has no passkey here");
  assert.equal(unlockKnown(true, {}, { unlock: true }), true, "set up on this page");
  assert.equal(unlockKnown(false, { unlock: true }, {}), undefined, "a full device");
  const d = lockedDevice();
  try {
    setCanUnlock(unlockKnown(stored.readOnly, stored.lock, {}));
    pressedNow();
    assert.equal((await write()).status, 200);
    assert.equal(d.gets, 1);
  } finally {
    d.restore();
  }
});

test("V0.unlock-every-screen: a write is its press's by when it started, not by when the refusal came", async () => {
  const d = lockedDevice();
  try {
    // The refusal took 20 s, and the owner did nothing since: the passkey asks.
    const old = { at: Date.now() - 20_000 };
    pressedNow(old.at);
    assert.equal(await askUnlock(newestPress()), true);
    assert.equal(d.gets, 1);
    // They went on to something else since: the passkey's sheet would take it from them, so only the card asks.
    d.refuse = true;
    d.gets = 0;
    pressedNow();
    const p = askUnlock(old);
    await asked();
    assert.equal(d.gets, 0);
    answerAsk(false);
    assert.equal(await p, NOT_UNLOCKED);
    // A write that starts long after the last press is nobody's.
    pressedNow(Date.now() - 20_000);
    assert.equal(currentPress(), null);
  } finally {
    d.restore();
  }
});

test("V0.unlock-every-screen: a batch is one press's, however long it takes: the unlock that ends midway asks, and one no is for all", async () => {
  const d = lockedDevice();
  const list = ["a", "b", "c"].map((change) => ({ host: "h", thread: "t", change, pr: change, args: { on: change, action: "m", digest: "", head: "" } })) as unknown as GreenMerge[];
  const send = async (m: GreenMerge) => {
    const r = await write(`/${m.change}`);
    if (m.change === "a") {
      pressedNow(Date.now() - 20_000); // the first one took long: no press is fresh any more
      d.refuse = true; // and the 5 minutes ended
    }
    return r.ok ? { ok: true } : { ok: false, error: (r.json as { error: string }).error };
  };
  try {
    d.refuse = false;
    d.passkey = "cancel";
    pressedNow();
    let p = mergeAllGreen(list, send);
    await asked();
    d.passkey = "ok";
    await unlockAsked();
    assert.deepEqual(await p, {});
    assert.deepEqual(d.writes, ["/a 200", "/b 403", "/b 200", "/c 200"]);
    d.refuse = false;
    d.gets = 0;
    d.passkey = "cancel";
    pressedNow();
    p = mergeAllGreen(list, send);
    await asked();
    answerAsk(false);
    assert.deepEqual(await p, { "t/b": NOT_UNLOCKED, "t/c": NOT_UNLOCKED });
    assert.equal(d.gets, 1, "asked once for the whole batch");
  } finally {
    d.restore();
  }
});

test("V0.passkey-step-up: a call refused for want of a confirmation asks the passkey only after the owner's press, and is sent once more", async () => {
  resetLock();
  setStepUpHandler((press) => askConfirm(press));
  assert.equal(isStepUp(403, { stepUp: true, passkey: true }), true);
  assert.equal(isStepUp(403, { stepUp: true, passkey: false }), true, "the desktop app confirms without a passkey");
  assert.equal(isStepUp(403, { locked: true }), false);
  assert.equal(isStepUp(200, { stepUp: true, passkey: true }), false);
  const realFetch = globalThis.fetch;
  const g = globalThis as Record<string, unknown>;
  const had = { window: g.window, PublicKeyCredential: g.PublicKeyCredential, navigator: Object.getOwnPropertyDescriptor(globalThis, "navigator") };
  const calls: string[] = [];
  let confirmed = false;
  let gets = 0;
  globalThis.fetch = (async (url: string) => {
    const u = String(url);
    calls.push(u);
    if (u.endsWith("/auth/passkey/challenge")) return new Response(JSON.stringify({ ok: true, publicKey: { challenge: "AAAA", rpId: "localhost", allowCredentials: [{ type: "public-key", id: "AQ" }] } }), { status: 200 });
    if (u.endsWith("/auth/confirm")) {
      confirmed = true;
      return new Response(JSON.stringify({ ok: true, until: new Date(Date.now() + 300_000).toISOString() }), { status: 200 });
    }
    return confirmed ? new Response(JSON.stringify({ ok: true }), { status: 200 }) : new Response(JSON.stringify({ ok: false, stepUp: true, passkey: true, error: "confirm it" }), { status: 403 });
  }) as typeof fetch;
  g.window = { isSecureContext: true };
  g.PublicKeyCredential = function () {};
  const enc = (x: string) => new TextEncoder().encode(x).buffer;
  Object.defineProperty(globalThis, "navigator", {
    configurable: true,
    value: { credentials: { get: async () => (gets++, { id: "AQ", response: { clientDataJSON: enc("{}"), authenticatorData: enc("ad"), signature: enc("sig") } }) } },
  });
  try {
    // Nothing pressed: the refusal stands and no passkey sheet opens.
    let r = await request("/api/front/auth/add", { method: "POST", body: {} });
    assert.equal(r.status, 403);
    assert.equal(gets, 0);
    // Pressed: the sheet asks, the front confirms, and the call goes once more.
    pressedNow();
    calls.length = 0;
    r = await request("/api/front/auth/add", { method: "POST", body: {} });
    assert.equal(r.status, 200);
    assert.equal(gets, 1);
    assert.deepEqual(calls, ["/api/front/auth/add", "/api/front/auth/passkey/challenge", "/api/front/auth/confirm", "/api/front/auth/add"]);
  } finally {
    globalThis.fetch = realFetch;
    g.window = had.window;
    g.PublicKeyCredential = had.PublicKeyCredential;
    if (had.navigator) Object.defineProperty(globalThis, "navigator", had.navigator);
    resetLock();
  }
});

test("V0.passkey-step-up: the desktop app confirms through the owner socket after the owner's press; a browser with no passkey asks nothing", async () => {
  resetLock();
  setStepUpHandler((press, passkey) => askConfirm(press, passkey));
  const realFetch = globalThis.fetch;
  const g = globalThis as Record<string, unknown>;
  const had = { window: g.window, navigator: Object.getOwnPropertyDescriptor(globalThis, "navigator") };
  const calls: string[] = [];
  const asked: string[] = [];
  let confirmed = false;
  globalThis.fetch = (async (url: string) => {
    calls.push(String(url));
    return confirmed ? new Response(JSON.stringify({ ok: true }), { status: 200 }) : new Response(JSON.stringify({ ok: false, stepUp: true, passkey: false, error: "set up a passkey" }), { status: 403 });
  }) as typeof fetch;
  const bridge = {
    postMessage: async (m: { op: string }) => {
      asked.push(m.op);
      confirmed = true;
      return { ok: true, until: new Date(Date.now() + 300_000).toISOString() };
    },
  };
  const ua = (s: string) => Object.defineProperty(globalThis, "navigator", { configurable: true, value: { userAgent: s } });
  try {
    // A browser (no app bridge, no passkey): pressed, but nothing to ask; the refusal says what to do.
    g.window = { webkit: { messageHandlers: { fyrPush: bridge } } };
    ua("Mozilla/5.0 (X11; Linux x86_64) Chrome/130");
    pressedNow();
    let r = await request("/api/front/auth/add", { method: "POST", body: {} });
    assert.equal(r.status, 403);
    assert.deepEqual(asked, []);
    // The desktop app, not pressed: nothing.
    ua("Mozilla/5.0 (X11; Linux x86_64) FyrDesktop/linux");
    resetLock();
    setStepUpHandler((press, passkey) => askConfirm(press, passkey));
    r = await request("/api/front/auth/add", { method: "POST", body: {} });
    assert.equal(r.status, 403);
    assert.deepEqual(asked, []);
    // Pressed: the app asks the socket (no passkey sheet), and the call goes once more.
    pressedNow();
    calls.length = 0;
    r = await request("/api/front/auth/add", { method: "POST", body: {} });
    assert.equal(r.status, 200);
    assert.deepEqual(asked, ["confirm"]);
    assert.deepEqual(calls, ["/api/front/auth/add", "/api/front/auth/add"]);
  } finally {
    globalThis.fetch = realFetch;
    g.window = had.window;
    if (had.navigator) Object.defineProperty(globalThis, "navigator", had.navigator);
    resetLock();
  }
});
