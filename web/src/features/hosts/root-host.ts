// V0.root-any-host (decision 0051 3, 4): what each host can do for a Run as root press by this device, read from the
// host itself (GET /root), and the steps that set this device up on one host. The Run card and Settings → Sign-in →
// Run as root share all of it, on the desktop and the phone, so the two never disagree. The words and the decisions are
// pure functions (test/root-host.test.ts); the small store below them keeps one read per host.
import { useContext, useEffect, useState } from "preact/hooks";
import { createContext } from "preact";
import type { HostId } from "../../state/hostid.ts";
import { request, replyError } from "../../api/fetch.ts";
import { frontPath, hostPath } from "../../api/urls.ts";

/** A key that may approve Run as root on a host. */
export interface HostRootKey {
  id: string;
  name: string;
  rpId: string;
  origins: string[];
  fingerprint: string;
  synced?: boolean;
  /** from the system's configuration */
  fixed?: boolean;
}

export interface HostRoot {
  /** fyr-root answers there: a passkey can approve a script */
  helper: boolean;
  /** how the helper is installed there; absent where there is none (macOS) */
  install?: "nixos" | "script";
  /** why no password prompt can show on its screen */
  prompt?: string;
  keys: HostRootKey[];
  /** the last password prompt that asked to add a key */
  ask?: { id: string; state: "asking" | "added" | "failed"; error?: string };
}

const str = (x: unknown): string => (typeof x === "string" ? x : "");

/** A host's answer; null for what is not one (an older host). */
export function decodeHostRoot(raw: unknown): HostRoot | null {
  if (!raw || typeof raw !== "object") return null;
  const r = raw as Record<string, unknown>;
  if (typeof r.helper !== "boolean" || !Array.isArray(r.keys)) return null;
  const a = r.ask && typeof r.ask === "object" ? (r.ask as Record<string, unknown>) : null;
  const state = a?.state;
  return {
    helper: r.helper,
    ...(r.install === "nixos" || r.install === "script" ? { install: r.install } : {}),
    ...(str(r.prompt) ? { prompt: str(r.prompt) } : {}),
    keys: r.keys
      .filter((k): k is Record<string, unknown> => !!k && typeof k === "object" && !!str((k as { id?: unknown }).id))
      .map((k) => ({
        id: str(k.id),
        name: str(k.name),
        rpId: str(k.rpId),
        origins: Array.isArray(k.origins) ? k.origins.filter((o): o is string => typeof o === "string") : [],
        fingerprint: str(k.fingerprint),
        ...(k.synced === true ? { synced: true } : {}),
        ...(k.fixed === true ? { fixed: true } : {}),
      })),
    ...(a && (state === "asking" || state === "added" || state === "failed")
      ? { ask: { id: str(a.id), state, ...(str(a.error) ? { error: str(a.error) } : {}) } }
      : {}),
  };
}

/** What this device can do about root on a host.
 *  ready: its passkey approves there. setup: it can be set up. helper: the host has no root helper yet. none: not from
 *  this device (no passkeys here, or a host with no helper to install). unknown: the host has not said (an older Fyr,
 *  or not read yet). */
export type RootWay = "ready" | "setup" | "helper" | "none" | "unknown";

/** The page's origin; "" outside a browser (the unit tests). */
export const pageOrigin = (): string => (typeof location === "undefined" ? "" : location.origin);

export interface Here {
  /** this device's Run as root keys at this address */
  mine: readonly string[];
  /** this browser can use a passkey here (not the desktop app's window) */
  works: boolean;
  origin: string;
}

export function rootWay(r: HostRoot | null | undefined, h: Here): RootWay {
  if (!h.works) return "none";
  if (!r) return "unknown";
  if (!r.helper) return r.install ? "helper" : "none";
  return readyKey(r, h) ? "ready" : "setup";
}

/** The key of this device that approves on the host. */
export function readyKey(r: HostRoot, h: Pick<Here, "mine" | "origin">): HostRootKey | undefined {
  return r.keys.find((k) => h.mine.includes(k.id) && k.origins.includes(h.origin));
}

/** The one thing to do next to set this device up on a host. */
export type SetupStep = "helper" | "make" | "ask" | "asking" | "terminal" | "done";

export function setupStep(r: HostRoot, h: Here): SetupStep {
  if (!r.helper) return "helper";
  if (readyKey(r, h)) return "done";
  if (!h.mine.length) return "make";
  if (r.ask?.state === "asking" && h.mine.includes(r.ask.id)) return "asking";
  return r.prompt ? "terminal" : "ask";
}

/** The terminal's way to add a key; it needs no screen, so it works over SSH. */
export const addCommand = (fingerprint: string): string => `fyr root key add ${fingerprint.replaceAll(" ", "-")}`;

/** What installs the helper on a host. */
export function helperHow(install: HostRoot["install"]): { text: string; command: string } {
  return install === "nixos"
    ? { text: "Add this to its NixOS configuration and rebuild:", command: "services.fyr.rootHelper.enable = true;" }
    : { text: "Run this there, from Fyr's source folder:", command: "scripts/install-linux.sh --root-helper" };
}

/** A host's line in Settings. */
export function hostRootWords(way: RootWay, r: HostRoot | null | undefined, offline: boolean): string {
  if (offline) return "Offline.";
  const screen = r?.prompt ? "" : " It asks for your password on its own screen.";
  switch (way) {
    case "ready":
      return "This device's passkey approves root commands here.";
    case "setup":
      return `Not set up for this device.${screen}`;
    case "helper":
      return `Needs Fyr's root helper before a passkey can approve.${screen}`;
    case "none":
      return r?.prompt ? "Root commands cannot run here from Fyr: copy them into a terminal." : `This device cannot approve with a passkey.${screen}`;
    case "unknown":
      return "It has not said yet. It may run an older Fyr.";
  }
}

/** Files a root script uses that a program running as the owner can change after the owner read the script (0051
 *  Threats: the approval covers the text, not the files). Only paths that say so by themselves; at most three. */
export function changeablePaths(command: string): string[] {
  const out = new Set<string>();
  for (const m of command.matchAll(/(?:^|[\s"'=(;|&<>])((?:\.{1,2}\/|~\/|\$HOME\/|\$\{HOME\}\/|\/home\/|\/tmp\/|\/var\/tmp\/|\/run\/user\/)[^\s"';|&()<>]+)/g)) out.add(m[1]);
  return [...out].slice(0, 3);
}

// ---- one read per host, shared by every card that shows it ----

interface Entry {
  root: HostRoot | null | undefined;
  at: number;
  busy: boolean;
}
const FRESH_MS = 15_000;
const entries = new Map<HostId, Entry>();
const subs = new Set<() => void>();
const tell = () => subs.forEach((f) => f());

/** This page's own changes of this device's keys, until the front's next state has them. */
const made = new Set<string>();
const gone = new Set<string>();
export function rootKeyMade(id: string): void {
  made.add(id);
  tell();
}
export function rootKeyGone(id: string): void {
  made.delete(id);
  gone.add(id);
  tell();
}
export const withLocal = (ids: readonly string[]): string[] => [...new Set([...ids, ...made])].filter((id) => !gone.has(id));

type Reader = (host: HostId) => Promise<HostRoot | null>;
const readHost: Reader = async (host) => {
  const r = await request(hostPath(host, "/root"));
  return r.ok ? decodeHostRoot(r.json) : null;
};
let reader: Reader = readHost;
let mockSend: ((ask: boolean) => Promise<RootSent>) | null = null;
/** For the mock and tests: where a host's root state comes from. */
export function setRootReader(f: Reader | null, send: typeof mockSend = null): void {
  reader = f ?? readHost;
  mockSend = send;
  entries.clear();
}

export async function readHostRoot(host: HostId, maxAge = FRESH_MS): Promise<void> {
  const e = entries.get(host) ?? { root: undefined, at: 0, busy: false };
  if (e.busy || Date.now() - e.at < maxAge) return;
  e.busy = true;
  entries.set(host, e);
  try {
    e.root = await reader(host);
  } catch {
    // no answer: what it said last stays
  }
  e.busy = false;
  e.at = Date.now();
  tell();
}

/** This device's Run as root keys at this address (the front's lock `rootKeys`). AppProviders gives it to both fronts. */
export const RootKeysContext = createContext<readonly string[]>([]);

/** A host's root state; undefined until it is read, null when the host cannot say. `every` reads it again while the
 *  owner waits for it to change. Without a host nothing is read. */
export function useHostRoot(host: HostId | undefined, every = 0): HostRoot | null | undefined {
  useRedraw();
  useEffect(() => {
    if (!host) return;
    void readHostRoot(host);
    if (!every) return;
    const t = setInterval(() => void readHostRoot(host, every / 2), every);
    return () => clearInterval(t);
  }, [host, every]);
  return host ? entries.get(host)?.root : undefined;
}

/** This device's keys, with what this page just made or removed. */
export function useMyRootKeys(): string[] {
  useRedraw();
  return withLocal(useContext(RootKeysContext));
}

function useRedraw(): void {
  const [, set] = useState(0);
  useEffect(() => {
    const f = () => set((n) => n + 1);
    subs.add(f);
    return () => void subs.delete(f);
  }, []);
}

// ---- the calls ----

export type RootSent = { ok: true; fingerprint: string } | { ok: false; error: string };

/** Sends this device's key to a host, where it waits to be added; `ask` also shows the password prompt on its screen. */
export async function sendRootKey(id: string, host: HostId, ask: boolean): Promise<RootSent> {
  if (mockSend) return mockSend(ask);
  try {
    const r = await request(frontPath(ask ? "/root/key/ask" : "/root/key/offer"), { method: "POST", body: { ID: id, Host: host } });
    if (!r.ok) return { ok: false, error: replyError(r) };
    return { ok: true, fingerprint: str((r.json as { fingerprint?: unknown } | null)?.fingerprint) };
  } catch {
    return { ok: false, error: "Fyr is not reachable." };
  }
}

/** Takes a key out of one host's root helper. */
export async function removeHostKey(host: HostId, id: string): Promise<{ ok: boolean; error?: string }> {
  try {
    const r = await request(hostPath(host, "/root/forget"), { method: "POST", body: { ids: [id] } });
    await readHostRoot(host, 0);
    return r.ok ? { ok: true } : { ok: false, error: replyError(r) };
  } catch {
    return { ok: false, error: "The host is not reachable." };
  }
}
