// The one fetch of the client (api.ts uses nothing else for a request/response call): a timeout on every call, the
// JSON body read once and never thrown on, the error a reply carries in one place. The long-lived SSE stream is not a
// request and does not come through here.

import { currentPress, type Press } from "./press.ts";

/** A call that has not answered in this long is given up (a stalled network must not hold a screen's spinner for ever). */
export const REQUEST_TIMEOUT_MS = 30_000;

export interface RequestOptions {
  method?: "GET" | "POST";
  /** A JSON body (sent with Content-Type). */
  body?: unknown;
  /** A body sent as it is (a file), with the headers that name it. */
  raw?: BodyInit;
  headers?: Record<string, string>;
  /** Default REQUEST_TIMEOUT_MS. */
  timeoutMs?: number;
  /** The caller's own cancel, besides the timeout. */
  signal?: AbortSignal;
  keepalive?: boolean;
  /** V0.unlock-every-screen: the owner's press this call belongs to; read when the call starts when it is not given. */
  press?: Press | null;
}

export interface Reply {
  ok: boolean;
  status: number;
  headers: Headers;
  /** The parsed body, or null when there is none or it is not JSON. */
  json: unknown;
}

/** V0.passkey-unlock: what a write refused for a locked device does (unlock.ts sets it): true when the device was
 *  unlocked and the write may be sent again; a text when the unlock was asked for and not given (V0.unlock-every-screen):
 *  it is the refusal the owner reads; false leaves the front's own refusal. */
type LockedHandler = (press: Press | null) => Promise<boolean | string>;
let onLocked: LockedHandler = () => Promise.resolve(false);
export function setLockedHandler(f: LockedHandler): void {
  onLocked = f;
}

/** V0.passkey-step-up: what a call refused for want of a passkey's confirmation does (unlock.ts sets it): true when
 *  the device confirmed and the call may be sent again. */
let onStepUp: (press: Press | null, passkey: boolean) => Promise<boolean> = () => Promise.resolve(false);
export function setStepUpHandler(f: (press: Press | null, passkey: boolean) => Promise<boolean>): void {
  onStepUp = f;
}

/** The reply refused a call that changes who is trusted for want of a confirmation; passkey says this device has one
 *  here to confirm with (a desktop app confirms through the owner socket without one). */
export function isStepUp(status: number | null, json: unknown): boolean {
  return status === 403 && !!json && typeof json === "object" && (json as { stepUp?: unknown }).stepUp === true;
}

function hasPasskey(json: unknown): boolean {
  return !!json && typeof json === "object" && (json as { passkey?: unknown }).passkey === true;
}

/** The reply is a read-only device's refused write (decision 0042 6): `locked` in a 403. */
export function isLocked(status: number | null, json: unknown): boolean {
  return status === 403 && !!json && typeof json === "object" && (json as { locked?: unknown }).locked === true;
}

/** One HTTP call. Resolves with the reply whatever its status; rejects only when the network failed, the call timed
 *  out or the caller cancelled it. Every POST carries X-Fyr (the host's CSRF header). A POST a read-only device was
 *  refused asks for the unlock, and is sent once more when the device was unlocked; one refused for want of a passkey's
 *  confirmation asks for it, and is sent once more when it was given (V0.passkey-step-up). */
export async function request(url: string, o: RequestOptions = {}): Promise<Reply> {
  const press = o.press !== undefined ? o.press : currentPress();
  const r = await requestOnce(url, o);
  if (o.method === "POST" && isLocked(r.status, r.json)) {
    const a = await onLocked(press);
    if (a === true) return requestOnce(url, o);
    if (a) return { ...r, json: { ...(r.json as object), error: a } };
  }
  if (o.method === "POST" && isStepUp(r.status, r.json) && (await onStepUp(press, hasPasskey(r.json)))) return requestOnce(url, o);
  return r;
}

async function requestOnce(url: string, o: RequestOptions): Promise<Reply> {
  const method = o.method ?? "GET";
  const headers: Record<string, string> = { ...(method === "GET" ? { Accept: "application/json" } : { "X-Fyr": "1" }), ...o.headers };
  let body: BodyInit | undefined = o.raw;
  if (o.body !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(o.body);
  }
  const timeout = AbortSignal.timeout(o.timeoutMs ?? REQUEST_TIMEOUT_MS);
  const signal = o.signal ? AbortSignal.any([o.signal, timeout]) : timeout;
  const r = await fetch(url, { method, headers, body, signal, ...(o.keepalive ? { keepalive: true } : {}) });
  return { ok: r.ok, status: r.status, headers: r.headers, json: await r.json().catch(() => null) };
}

/** A GET whose reply is text (a file's content, V0.message-links-files): the text, or null when the host refused.
 *  Rejects like request. */
export async function requestText(url: string, signal?: AbortSignal): Promise<string | null> {
  const timeout = AbortSignal.timeout(REQUEST_TIMEOUT_MS);
  const r = await fetch(url, { signal: signal ? AbortSignal.any([signal, timeout]) : timeout });
  return r.ok ? await r.text() : null;
}

/** A GET whose reply is bytes (a 3D model, V0.stl-preview): the bytes, or null when the host refused. A model can be
 *  tens of MB, so it has longer than a call's timeout. Rejects like request. */
export async function requestBytes(url: string, signal?: AbortSignal, timeoutMs = 4 * REQUEST_TIMEOUT_MS): Promise<ArrayBuffer | null> {
  const timeout = AbortSignal.timeout(timeoutMs);
  const r = await fetch(url, { signal: signal ? AbortSignal.any([signal, timeout]) : timeout });
  return r.ok ? await r.arrayBuffer() : null;
}

/** The message a failed reply carries: the host's `error`, else the status. */
export function replyError(r: Pick<Reply, "status" | "json">): string {
  const e = r.json && typeof r.json === "object" ? (r.json as { error?: unknown }).error : undefined;
  return typeof e === "string" && e ? e : `HTTP ${r.status}`;
}

/** What `upload` answers. `status` is the HTTP status; null when the host could not be reached or the upload stalled
 *  (`stalled`), 0 when the caller cancelled it. */
export interface UploadAnswer {
  status: number | null;
  json: unknown;
  stalled?: boolean;
}

/** One file sent with its progress (XMLHttpRequest: fetch reports no upload progress). It never rejects. A send that
 *  moves no byte and gets no answer for `stallMs` is given up, as `request` gives up a stalled call; the time is counted
 *  from the last progress, so a large file on a slow link is not cut. The caller's `signal` cancels it, and its listener
 *  is removed when the upload ends however it ends. Every upload carries X-Fyr. */
export async function upload(url: string, file: Blob, headers: Record<string, string>, onProgress: (loaded: number, total: number) => void, signal?: AbortSignal, stallMs = REQUEST_TIMEOUT_MS): Promise<UploadAnswer> {
  const press = currentPress();
  const a = await uploadOnce(url, file, headers, onProgress, signal, stallMs);
  if (!isLocked(a.status, a.json) || signal?.aborted) return a;
  const u = await onLocked(press);
  if (u === true) return uploadOnce(url, file, headers, onProgress, signal, stallMs);
  return u ? { ...a, json: { ...(a.json as object), error: u } } : a;
}

function uploadOnce(url: string, file: Blob, headers: Record<string, string>, onProgress: (loaded: number, total: number) => void, signal: AbortSignal | undefined, stallMs: number): Promise<UploadAnswer> {
  return new Promise<UploadAnswer>((resolve) => {
    const x = new XMLHttpRequest();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let stalled = false;
    const onAbort = () => x.abort();
    const end = (a: UploadAnswer) => {
      clearTimeout(timer);
      signal?.removeEventListener("abort", onAbort);
      resolve(a);
    };
    const arm = () => {
      clearTimeout(timer);
      timer = setTimeout(() => ((stalled = true), x.abort()), stallMs);
    };
    if (signal?.aborted) return resolve({ status: 0, json: null });
    x.open("POST", url);
    x.setRequestHeader("X-Fyr", "1");
    for (const [k, v] of Object.entries(headers)) x.setRequestHeader(k, v);
    x.upload.onprogress = (e) => {
      arm();
      onProgress(e.loaded, e.lengthComputable ? e.total : file.size);
    };
    x.onload = () => {
      let json: unknown = null;
      try {
        json = JSON.parse(x.responseText);
      } catch {
        /* not JSON */
      }
      end({ status: x.status, json });
    };
    x.onerror = () => end({ status: null, json: null });
    x.onabort = () => end(stalled ? { status: null, json: null, stalled: true } : { status: 0, json: null });
    signal?.addEventListener("abort", onAbort);
    arm();
    x.send(file);
  });
}
