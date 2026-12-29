// V0.passkey-unlock (decision 0042 4, 6): a read-only device unlocks writes for 5 minutes with a passkey. The front
// checks the passkey; this file is the browser's half: the two ceremonies (set up, unlock), the lock the front says the
// device has, and the one place a refused write asks for the unlock. Desktop and phone share all of it: the lock mark
// (lock-mark-ui.tsx) and the card a refused write asks with are the only surfaces.
//
// Never interrupt the owner (U26): a refused write asks for the unlock only when the owner's own press started it
// (api/press.ts); a write nobody pressed fails as before, and nothing opens. V0.unlock-every-screen: what asks is one
// card over whatever screen is up (lock-mark-ui.tsx LockAsk, drawn by the app and not by a screen), so an ask never
// waits for something that is not there.
import {
  request,
  replyError,
  setLockedHandler,
  setStepUpHandler,
} from "../../api/fetch.ts";
import { rootKeyGone, rootKeyMade } from "./root-host.ts";
import { frontPath } from "../../api/urls.ts";
import { PRESS_FRESH_MS, forgetPress, newestPress, notePress, type Press } from "../../api/press.ts";

/** What the front says of this device's lock (GET /api/front/state `lock`). Times are the front's clock, ISO. */
export interface LockState {
  /** When its unlock ends; absent when it is locked. */
  until?: string;
  /** It has a passkey for the address it reached Fyr by. */
  unlock?: boolean;
  /** When its window to set up a passkey ends; absent when it has none. */
  setupUntil?: string;
  /** V0.root-run: this device's Run as root keys at this address (any device, read-only or full). */
  rootKeys?: string[];
}

export function decodeLock(raw: unknown): LockState {
  const r = (raw && typeof raw === "object" ? raw : {}) as Record<
    string,
    unknown
  >;
  return {
    ...(typeof r.until === "string" ? { until: r.until } : {}),
    ...(r.unlock === true ? { unlock: true } : {}),
    ...(typeof r.setupUntil === "string" ? { setupUntil: r.setupUntil } : {}),
    ...(Array.isArray(r.rootKeys)
      ? {
          rootKeys: r.rootKeys.filter(
            (x): x is string => typeof x === "string" && !!x,
          ),
        }
      : {}),
  };
}

// ---- the lock mark's words (lock-mark-ui.tsx) ----

export const LOCK_TEXT =
  "This device is read-only: it reads everything and changes only its own view (read marks, snoozes, pins). Switch it back from a full device in Settings → Sign-in, or with fyr device readonly on the host.";

/** What the overlay says, by the lock's state. Pure, for the tests. */
export function lockWords(o: {
  unlockedFor: number | null;
  unlock: boolean;
  setup: boolean;
  works: boolean;
}): string {
  if (o.unlockedFor !== null) {
    const min = Math.max(1, Math.round(o.unlockedFor / 60_000)); // round: a fresh unlock reads 5, whatever the clocks differ
    return `Writes are unlocked for ${min} more minute${min === 1 ? "" : "s"}. This device still never changes who is trusted.`;
  }
  if (o.unlock)
    return "This device is read-only. Unlock it with its passkey to write for 5 minutes.";
  if (o.setup)
    return o.works
      ? "This device may set up a passkey to unlock writes for 5 minutes at a time. A full device allowed it; the allow ends in 10 minutes."
      : "This device may set up an unlock, but this browser cannot make a passkey at this address.";
  return (
    LOCK_TEXT +
    " To unlock it from this device, allow unlock setup on its row in Settings → Sign-in on a full device."
  );
}

/** V0.unlock-every-screen: what the card says while a refused write waits for the unlock. */
export const ASK_TEXT =
  "This device is read-only. Unlock it with its passkey, and what you pressed goes through.";
/** What a write is refused with when its unlock was asked for and not given. */
export const NOT_UNLOCKED =
  "This device is read-only and was not unlocked. Press again to unlock it.";

/** The minutes label beside the open lock: "4m". */
export function minutesLeft(ms: number): string {
  return `${Math.max(1, Math.round(ms / 60_000))}m`;
}

// ---- base64url, as the front sends and reads ids and challenges ----

export function fromB64url(s: string): ArrayBuffer {
  const b = atob(
    s.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((s.length + 3) % 4),
  );
  const out = new Uint8Array(b.length);
  for (let i = 0; i < b.length; i++) out[i] = b.charCodeAt(i);
  return out.buffer;
}

export function toB64url(buf: ArrayBuffer | ArrayBufferView): string {
  const u =
    buf instanceof ArrayBuffer
      ? new Uint8Array(buf)
      : new Uint8Array(buf.buffer, buf.byteOffset, buf.byteLength);
  let s = "";
  for (const c of u) s += String.fromCharCode(c);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

type Json = Record<string, unknown>;
const ids = (l: unknown): { type: "public-key"; id: ArrayBuffer }[] =>
  Array.isArray(l)
    ? l
        .filter(
          (c): c is { id: string } => !!c && typeof (c as Json).id === "string",
        )
        .map((c) => ({ type: "public-key", id: fromB64url(c.id) }))
    : [];

/** The front's creation options as the browser takes them. */
export function creationOptions(pk: Json): PublicKeyCredentialCreationOptions {
  const user = (pk.user ?? {}) as Json;
  return {
    ...(pk as unknown as PublicKeyCredentialCreationOptions),
    challenge: fromB64url(String(pk.challenge)),
    user: {
      id: fromB64url(String(user.id)),
      name: String(user.name ?? ""),
      displayName: String(user.displayName ?? ""),
    },
    excludeCredentials: ids(pk.excludeCredentials),
  };
}

/** The front's request options as the browser takes them. */
export function requestOptions(pk: Json): PublicKeyCredentialRequestOptions {
  return {
    ...(pk as unknown as PublicKeyCredentialRequestOptions),
    challenge: fromB64url(String(pk.challenge)),
    allowCredentials: ids(pk.allowCredentials),
  };
}

/** A passkey's answer as the front reads it. */
export function credentialBody(c: PublicKeyCredential): Json {
  const r = c.response as AuthenticatorAttestationResponse &
    AuthenticatorAssertionResponse;
  return {
    id: c.id,
    clientDataJSON: toB64url(r.clientDataJSON),
    ...(r.attestationObject
      ? { attestationObject: toB64url(r.attestationObject) }
      : {}),
    ...(r.authenticatorData
      ? { authenticatorData: toB64url(r.authenticatorData) }
      : {}),
    ...(r.signature ? { signature: toB64url(r.signature) } : {}),
  };
}

/** The browser can make and use a passkey here: WebAuthn needs a secure page (https, or localhost). */
export function passkeysWork(): boolean {
  return (
    typeof window !== "undefined" &&
    window.isSecureContext &&
    typeof PublicKeyCredential !== "undefined" &&
    !!navigator.credentials
  );
}

/** Why a ceremony did not end well, in the owner's words. */
function words(e: unknown): string {
  const name = e instanceof DOMException ? e.name : "";
  if (name === "NotAllowedError" || name === "TimeoutError")
    return "The passkey was not used (cancelled, or the time ran out).";
  if (name === "InvalidStateError")
    return "This device already has a passkey for Fyr here.";
  if (name === "SecurityError")
    return "This address cannot use passkeys: open Fyr by its https name.";
  if (name === "NotSupportedError")
    return "This browser cannot make a passkey here.";
  return e instanceof Error ? e.message : String(e);
}

export type Outcome =
  | { ok: true; until?: string }
  | { ok: false; error: string; cancelled?: boolean };

async function challenge(
  purpose: "enrol" | "unlock" | "confirm",
): Promise<Json | string> {
  try {
    const r = await request(frontPath("/auth/passkey/challenge"), {
      method: "POST",
      body: { purpose },
    });
    const pk = (r.json as Json | null)?.publicKey;
    return r.ok && pk && typeof pk === "object" ? (pk as Json) : replyError(r);
  } catch {
    return "Fyr is not reachable.";
  }
}

async function finish(path: string, body: Json): Promise<Outcome> {
  try {
    const r = await request(frontPath(path), { method: "POST", body });
    const j = (r.json ?? {}) as Json;
    return r.ok && j.ok !== false
      ? { ok: true, ...(typeof j.until === "string" ? { until: j.until } : {}) }
      : { ok: false, error: replyError(r) };
  } catch {
    return { ok: false, error: "Fyr is not reachable." };
  }
}

/** Sets up this device's passkey (inside the window a full device opened for it). */
export async function enrol(): Promise<Outcome> {
  if (!passkeysWork())
    return {
      ok: false,
      error:
        "This browser cannot use passkeys here: open Fyr by its https name.",
    };
  const pk = await challenge("enrol");
  if (typeof pk === "string") return { ok: false, error: pk };
  let c: Credential | null;
  try {
    c = await navigator.credentials.create({ publicKey: creationOptions(pk) });
  } catch (e) {
    return {
      ok: false,
      error: words(e),
      cancelled: e instanceof DOMException && e.name === "NotAllowedError",
    };
  }
  if (!c) return { ok: false, error: "No passkey was made.", cancelled: true };
  const out = await finish(
    "/auth/passkey/enrol",
    credentialBody(c as PublicKeyCredential),
  );
  if (out.ok) setState({ unlock: true, setupUntil: undefined });
  return out;
}

/** Unlocks writes for 5 minutes with this device's passkey. */
export async function unlock(): Promise<Outcome> {
  if (!passkeysWork())
    return {
      ok: false,
      error:
        "This browser cannot use passkeys here: open Fyr by its https name.",
    };
  const pk = await challenge("unlock");
  if (typeof pk === "string") return { ok: false, error: pk };
  let c: Credential | null;
  try {
    c = await navigator.credentials.get({
      publicKey: requestOptions(pk),
      signal: AbortSignal.timeout(PASSKEY_MS),
    });
  } catch (e) {
    return {
      ok: false,
      error: words(e),
      cancelled: e instanceof DOMException && e.name === "NotAllowedError",
    };
  }
  if (!c)
    return { ok: false, error: "The passkey was not used.", cancelled: true };
  const out = await finish(
    "/auth/unlock",
    credentialBody(c as PublicKeyCredential),
  );
  if (out.ok) {
    setState({ until: out.until, lockedAt: undefined });
    answerAsk(true); // whichever button unlocked it, what waited goes
  }
  return out;
}

/** V0.passkey-step-up: confirms with a full device's passkey, so this session may change who is trusted (add or approve
 *  a device, pair a host) for the next 5 minutes. */
export async function confirm(): Promise<Outcome> {
  if (!passkeysWork())
    return {
      ok: false,
      error:
        "This browser cannot use passkeys here: open Fyr by its https name, or run the command on the machine that runs Fyr.",
    };
  const pk = await challenge("confirm");
  if (typeof pk === "string") return { ok: false, error: pk };
  let c: Credential | null;
  try {
    c = await navigator.credentials.get({ publicKey: requestOptions(pk) });
  } catch (e) {
    return {
      ok: false,
      error: words(e),
      cancelled: e instanceof DOMException && e.name === "NotAllowedError",
    };
  }
  if (!c)
    return { ok: false, error: "The passkey was not used.", cancelled: true };
  return finish("/auth/confirm", credentialBody(c as PublicKeyCredential));
}

/** Locks writes again now (the owner's tap on the open lock). */
export async function lock(): Promise<void> {
  setState({ until: undefined, lockedAt: Date.now() });
  try {
    await request(frontPath("/auth/lock"), { method: "POST", body: {} });
  } catch {
    /* the 5 minutes end by themselves */
  }
}

// ---- the local view of the lock, between the front's states ----

/** What this page learned itself since the front last said: an unlock it made (until), a Lock it pressed (lockedAt),
 *  a passkey it set up, and an ask for the unlock that waits for the owner's press. */
export interface LocalLock {
  until?: string;
  lockedAt?: number;
  unlock?: boolean;
  setupUntil?: string;
  /** A write was refused and waits for the unlock: the card (LockAsk) asks. */
  asking?: boolean;
  /** Why the passkey did not unlock it just now. */
  askError?: string;
}

let local: LocalLock = {};
const subs = new Set<() => void>();

function setState(p: Partial<LocalLock>): void {
  local = { ...local, ...p };
  for (const f of subs) f();
}

export function localLock(): LocalLock {
  return local;
}

export function subscribeLock(f: () => void): () => void {
  subs.add(f);
  return () => subs.delete(f);
}

/** The lock as the page should show it: the front's state with what the page did since. `skew` is the front's clock
 *  minus this one (the store's clockOffset). Answers when the unlock ends on this device's clock, or null. */
export function unlockedUntil(
  front: LockState,
  l: LocalLock,
  skew: number,
  now = Date.now(),
): number | null {
  const f = front.until ? Date.parse(front.until) - skew : NaN;
  const m = l.until ? Date.parse(l.until) - skew : NaN;
  let u = 0;
  // A Lock pressed here wins over the front's state until the front says so too: an until from before the press is at
  // most 5 minutes after it.
  if (Number.isFinite(f) && !(l.lockedAt && f - UNLOCK_MS <= l.lockedAt)) u = f;
  if (Number.isFinite(m)) u = Math.max(u, m);
  return u > now ? u : null;
}

/** How long one unlock lasts (the front decides; this only reads its answers). */
const UNLOCK_MS = 5 * 60_000;

// ---- a refused write asks for the unlock ----

/** Whether the device has a passkey to unlock with, as the app's LockAsk reads it from the front's state; undefined
 *  while the front has not said (a page just opened): the refusal itself says it is locked, so the passkey is tried. */
let canUnlock: boolean | undefined;
/** What the page knows of that. V0.cached-lock-ask: a page drawn from its stored copy knows it is read-only (`on`) before
 *  the front has said what its lock is; that is undefined, not false, or a press then would be refused with no ask. */
export function unlockKnown(on: boolean, front: LockState | undefined, l: LocalLock): boolean | undefined {
  if (!on) return undefined;
  if (l.unlock) return true;
  return front ? !!front.unlock : undefined;
}
export function setCanUnlock(v: boolean | undefined): void {
  canUnlock = v;
}

/** The browser gives the passkey up after this long at most: the front takes a challenge for 60 s. */
const PASSKEY_MS = 75_000;
/** An ask nobody answers ends after this long, and the write with it. */
const ASK_MS = 120_000;

let waiting: ((ok: boolean) => void) | null = null;
let inflight: Promise<true | string> | null = null;

/** A write was refused because the device is locked. When the owner's press started it and the device can unlock, the
 *  passkey is tried at once (the browser's sheet is the first thing they see); when that gives nothing, or the owner has
 *  gone on to something else since (a late refusal must not take what they do now), the card asks and waits. Answers
 *  true when the device is unlocked, so the write goes again; NOT_UNLOCKED or the reason when it was asked for and not
 *  given; false when nothing was asked. It always answers: the card's Not now, leaving the screen, and ASK_MS end it. */
export async function askUnlock(
  press: Press | null,
  now = Date.now(),
): Promise<boolean | string> {
  if (!press || canUnlock === false) return false;
  if (press.declined) return NOT_UNLOCKED;
  inflight ??= ask(press, now).finally(() => {
    inflight = null;
  });
  const r = await inflight;
  if (r !== true) press.declined = true;
  return r;
}

async function ask(press: Press, now: number): Promise<true | string> {
  if (!passkeysWork())
    return "This device is read-only, and this address cannot use its passkey: open Fyr by its https name.";
  let error: string | undefined;
  if (newestPress() === press || now - press.at <= PRESS_FRESH_MS) {
    const r = await unlock();
    if (r.ok) return true;
    if (canUnlock === undefined && !r.cancelled) return r.error; // it has no passkey here
    error = r.error;
  }
  return new Promise((res) => {
    const t = setTimeout(() => answerAsk(false), ASK_MS);
    waiting = (ok) => {
      clearTimeout(t);
      res(ok || NOT_UNLOCKED);
    };
    setState({ asking: true, askError: error });
  });
}

/** The card's Unlock: the passkey again; why it gave nothing shows on the card. */
export async function unlockAsked(): Promise<void> {
  setState({ askError: undefined });
  const r = await unlock();
  if (!r.ok && local.asking) setState({ askError: r.error });
}

setLockedHandler((press) => askUnlock(press));

// ---- the desktop apps confirm through the machine's owner socket ----

type ConfirmBridge = {
  postMessage(m: {
    op: "confirm";
  }): Promise<{ ok?: boolean; until?: string } | null>;
};

/** V0.passkey-step-up: the desktop app's bridge (Fyr.app on the Mac, fyr-desktop on Linux; their user agents end in
 *  FyrDesktop/…), or null in a browser. The apps confirm through the machine's owner socket, where a phone uses its
 *  passkey: their web views have no passkey to use, and whoever can open the socket is the owner (the owner's choice). */
function appBridge(): ConfirmBridge | null {
  if (
    typeof window === "undefined" ||
    typeof navigator === "undefined" ||
    !/\bFyrDesktop\//.test(navigator.userAgent ?? "")
  )
    return null;
  const w = window as Window & {
    webkit?: { messageHandlers?: { fyrPush?: ConfirmBridge } };
  };
  return w.webkit?.messageHandlers?.fyrPush ?? null;
}

/** This page is a desktop app's window, which confirms without a passkey. */
export function inDesktopApp(): boolean {
  return !!appBridge();
}

/** The desktop app asks the owner socket to confirm this window's session. */
export async function appConfirm(): Promise<Outcome> {
  const b = appBridge();
  if (!b)
    return {
      ok: false,
      error: "Only the desktop app confirms without a passkey.",
    };
  try {
    const r = await b.postMessage({ op: "confirm" });
    return r?.ok
      ? { ok: true, ...(r.until ? { until: r.until } : {}) }
      : { ok: false, error: "The app could not reach the machine's Fyr." };
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : String(e) };
  }
}

let confirming: Promise<boolean> | null = null;

/** V0.passkey-step-up: a call that changes who is trusted was refused for want of a confirmation. When the owner's own
 *  press sent it: in a desktop app the machine's owner socket confirms (nothing opens); in a browser with a passkey
 *  here, the browser's passkey sheet asks at once (it is the answer to that press, U26). True sends the call once more.
 *  Otherwise, or when the owner cancels, the refusal stays as it is and says what to do. */
export function askConfirm(press: Press | null, passkey = true): Promise<boolean> {
  if (!press) return Promise.resolve(false);
  const app = !!appBridge();
  if (!app && !passkey) return Promise.resolve(false);
  confirming ??= (app ? appConfirm() : confirm())
    .then((r) => r.ok)
    .finally(() => {
      confirming = null;
    });
  return confirming;
}

setStepUpHandler((press, passkey) => askConfirm(press, passkey));

/** The answer to an ask: unlocked, or not (Not now, the screen was left, the time ran out). */
export function answerAsk(ok: boolean): void {
  const w = waiting;
  if (!w) return;
  waiting = null;
  setState({ asking: false, askError: undefined });
  w(ok);
}

/** For tests: forget what this page learned. */
export function resetLock(): void {
  local = {};
  waiting = null;
  inflight = null;
  confirming = null;
  forgetPress();
  canUnlock = false;
}

/** For tests: the owner pressed now. */
export function pressedNow(at = Date.now()): void {
  notePress(at);
}

/** V0.root-key (decision 0051 3): makes this device's Run as root passkey. The front keeps its public half; it
 *  approves nothing until the owner adds it at the machine with their password (fyr root key add). */
export async function makeRootKey(): Promise<
  Outcome & { fingerprint?: string }
> {
  if (!passkeysWork())
    return {
      ok: false,
      error:
        "This browser cannot use passkeys here: open Fyr by its https name.",
    };
  let pk: Json;
  try {
    const r = await request(frontPath("/root/key/challenge"), {
      method: "POST",
      body: {},
    });
    const p = (r.json as Json | null)?.publicKey;
    if (!r.ok || !p || typeof p !== "object")
      return { ok: false, error: replyError(r) };
    pk = p as Json;
  } catch {
    return { ok: false, error: "Fyr is not reachable." };
  }
  let c: Credential | null;
  try {
    c = await navigator.credentials.create({ publicKey: creationOptions(pk) });
  } catch (e) {
    return {
      ok: false,
      error: words(e),
      cancelled: e instanceof DOMException && e.name === "NotAllowedError",
    };
  }
  if (!c) return { ok: false, error: "No passkey was made.", cancelled: true };
  try {
    const r = await request(frontPath("/root/key"), {
      method: "POST",
      body: credentialBody(c as PublicKeyCredential),
    });
    const key = (r.json as Json | null)?.key as Json | undefined;
    if (!r.ok || !key) return { ok: false, error: replyError(r) };
    rootKeyMade(String(key.id));
    return { ok: true, fingerprint: String(key.fingerprint ?? "") };
  } catch {
    return { ok: false, error: "Fyr is not reachable." };
  }
}

/** Forgets one of this device's Run as root keys, and takes it out of every host's root helper. `later` names the hosts
 *  that are away: the front takes it out there once they are back (V0.root-any-host). */
export async function forgetRootKey(
  id: string,
): Promise<Outcome & { later?: string[] }> {
  try {
    const r = await request(frontPath("/root/key/forget"), {
      method: "POST",
      body: { ID: id },
    });
    if (!r.ok) return { ok: false, error: replyError(r) };
    rootKeyGone(id);
    const later = (r.json as { later?: unknown } | null)?.later;
    return {
      ok: true,
      later: Array.isArray(later)
        ? later.filter((x): x is string => typeof x === "string")
        : [],
    };
  } catch {
    return { ok: false, error: "Fyr is not reachable." };
  }
}

// ---- V0.root-run: a Run as root card approved with this device's passkey (decision 0051 4) ----

/** A key of the host's root helper, as its begin answer lists it. */
export interface HelperKey {
  id: string;
  rpId: string;
  origins?: string[];
}

/** The keys this device may answer with: the helper's keys that are this device's own (`mine`, the front's lock
 *  `rootKeys`), for the address and origin the page has. Pure, for the tests. */
export function rootAllow(
  keys: readonly HelperKey[],
  mine: readonly string[],
  rpId: string,
  origin: string,
): string[] {
  const own = new Set(mine);
  return keys
    .filter(
      (k) =>
        own.has(k.id) &&
        k.rpId === rpId &&
        (k.origins ?? []).includes(origin),
    )
    .map((k) => k.id);
}

/** What action.run carries besides the press: the helper's token and the passkey's assertion over its challenge. */
export interface RootProof {
  rootToken: string;
  assertion: {
    id: string;
    clientDataJSON: string;
    authenticatorData: string;
    signature: string;
  };
}

/** Asks the thread's host for its root helper's challenge over this press's script, and signs it with this device's
 *  passkey. Only from the owner's press on the card: the passkey sheet is the browser's, and it opens nowhere else.
 *  `beginPath` is the host's /threads/<id>/root/begin; `press` the card's pressArgs. */
export async function approveRoot(
  beginPath: string,
  press: { on: string; action: string; digest?: string },
  mine: readonly string[],
): Promise<
  { ok: true; proof: RootProof } | { ok: false; error: string; cancelled?: boolean }
> {
  if (!passkeysWork())
    return {
      ok: false,
      error:
        "This browser cannot use passkeys here: open Fyr by its https name.",
    };
  let token = "";
  let challengeB64 = "";
  let keys: HelperKey[] = [];
  try {
    const r = await request(beginPath, { method: "POST", body: press });
    const root = (r.json as Json | null)?.root as Json | undefined;
    if (!r.ok || !root) return { ok: false, error: replyError(r) };
    token = String(root.token ?? "");
    challengeB64 = String(root.challenge ?? "");
    keys = Array.isArray(root.keys) ? (root.keys as HelperKey[]) : [];
  } catch {
    return { ok: false, error: "Fyr is not reachable." };
  }
  const rpId = location.hostname;
  const allow = rootAllow(keys, mine, rpId, location.origin);
  if (!token || !challengeB64 || !allow.length)
    return {
      ok: false,
      error:
        "This device's passkey is not set up on that host. Press Set up passkey.",
    };
  let c: Credential | null;
  try {
    c = await navigator.credentials.get({
      publicKey: {
        challenge: fromB64url(challengeB64),
        rpId,
        allowCredentials: allow.map((id) => ({
          type: "public-key",
          id: fromB64url(id),
        })),
        userVerification: "required",
        timeout: 120_000,
      },
    });
  } catch (e) {
    return {
      ok: false,
      error: words(e),
      cancelled: e instanceof DOMException && e.name === "NotAllowedError",
    };
  }
  if (!c)
    return { ok: false, error: "The passkey was not used.", cancelled: true };
  const b = credentialBody(c as PublicKeyCredential);
  return {
    ok: true,
    proof: {
      rootToken: token,
      assertion: {
        id: String(b.id),
        clientDataJSON: String(b.clientDataJSON ?? ""),
        authenticatorData: String(b.authenticatorData ?? ""),
        signature: String(b.signature ?? ""),
      },
    },
  };
}
