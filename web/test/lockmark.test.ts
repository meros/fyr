// V0.readonly-client: the front's state says whether this device is read-only, and the store keeps it for the lock mark.
import { test } from "node:test";
import assert from "node:assert/strict";
import { decodeFront, snapshotOf } from "../src/api/hostfeed.ts";
import { applySnapshot, initialStore } from "../src/state/store.ts";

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
import { askConfirm, askUnlock, answerAsk, credentialBody, lockWords, minutesLeft, decodeLock, fromB64url, localLock, pressedNow, resetLock, setCanUnlock, toB64url, unlockedUntil } from "../src/features/hosts/unlock.ts";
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
  assert.deepEqual(applySnapshot(s, snapshotOf(decodeFront(raw), []), Date.now()).lock, {});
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
  const base = { unlockedFor: null, unlock: false, setup: false, asking: false, works: true };
  assert.match(lockWords({ ...base, unlockedFor: 5 * 60_000 + 900 }), /unlocked for 5 more minutes/);
  assert.match(lockWords({ ...base, unlockedFor: 30_000 }), /1 more minute\./);
  assert.match(lockWords({ ...base, unlock: true }), /Unlock it with its passkey/);
  assert.match(lockWords({ ...base, unlock: true, asking: true }), /That needs an unlock/);
  assert.match(lockWords({ ...base, asking: true }), /needs a full device/);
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

test("a refused write asks for the unlock only after the owner's own press, and is sent once more when unlocked", async () => {
  resetLock();
  setLockedHandler((now) => askUnlock(now));
  const realFetch = globalThis.fetch;
  const calls: string[] = [];
  let unlocked = false;
  globalThis.fetch = (async (url: string) => {
    calls.push(String(url));
    if (String(url).endsWith("/auth/passkey/challenge")) return new Response(JSON.stringify({ ok: false, error: "no passkey here" }), { status: 409 });
    return unlocked ? new Response(JSON.stringify({ ok: true }), { status: 200 }) : new Response(JSON.stringify({ ok: false, locked: true }), { status: 403 });
  }) as typeof fetch;
  try {
    // Nothing pressed: the refusal stands and nothing opens.
    setCanUnlock(() => true);
    let r = await request("/api/h/x/command", { method: "POST", body: {} });
    assert.equal(r.status, 403);
    assert.equal(localLock().asking, undefined);
    // Pressed, but no unlock set up: the same.
    pressedNow();
    setCanUnlock(() => false);
    r = await request("/api/h/x/command", { method: "POST", body: {} });
    assert.equal(r.status, 403);
    // Pressed, and it can unlock: the passkey cannot start without another press here (no browser), so the mark asks;
    // the owner's Unlock answers, and the write goes again.
    setCanUnlock(() => true);
    pressedNow();
    calls.length = 0;
    const p = request("/api/h/x/command", { method: "POST", body: {} });
    for (let i = 0; i < 20 && !localLock().asking; i++) await new Promise((res) => setTimeout(res, 1));
    assert.equal(localLock().asking, true, "the lock mark asks");
    unlocked = true;
    answerAsk(true);
    r = await p;
    assert.equal(r.status, 200);
    assert.equal(calls.filter((c) => c === "/api/h/x/command").length, 2, "sent once more, not more");
    assert.equal(localLock().asking, false);
    // Closed without unlocking: the refusal is the answer.
    unlocked = false;
    pressedNow();
    const q = request("/api/h/x/command", { method: "POST", body: {} });
    for (let i = 0; i < 20 && !localLock().asking; i++) await new Promise((res) => setTimeout(res, 1));
    answerAsk(false);
    assert.equal((await q).status, 403);
  } finally {
    globalThis.fetch = realFetch;
    resetLock();
  }
});

test("V0.passkey-step-up: a call refused for want of a confirmation asks the passkey only after the owner's press, and is sent once more", async () => {
  resetLock();
  setStepUpHandler((now) => askConfirm(now));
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
  setStepUpHandler((now, passkey) => askConfirm(now, passkey));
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
    setStepUpHandler((now, passkey) => askConfirm(now, passkey));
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
