// SPEC V0.157, decision 0030 3.4: Settings → Sign-in. The signed-in devices of this install, the ones waiting for
// approval, and the mode of the browser way in. Pure: the words and the counts; the page is devices-ui.tsx.
import { relTime } from "./format.ts";

interface SessionRow {
  id: string;
  /** the browser */
  name: string;
  created: string;
  lastSeen: string;
}

/** V0.one-client-per-device: a phone or computer, with its sessions under it; or a device that waits for approval. */
export interface DeviceRow {
  id: string;
  name: string;
  /** its browser, when the name is the machine's */
  agent?: string;
  /** how many sessions it has on this host (missing from a host before V0.one-client-per-device); sessions names the newest ten */
  count?: number;
  sessions?: SessionRow[];
  /** the other hosts it is signed in on */
  hosts?: string[];
  /** it has a session, but gets no new one until it is allowed again */
  blocked?: boolean;
  /** V0.readonly-client: it reads and changes only its own view, on every host */
  readOnly?: boolean;
  /** V0.passkey-unlock: the addresses it has a passkey for, and when its window to set one up ends */
  unlock?: string[];
  unlockSetupUntil?: string;
  how: "local" | "tailnet" | "link" | "code" | string;
  created: string;
  lastSeen: string;
  node?: string;
  /** the device that added or approved it */
  by?: string;
  pending?: boolean;
  /** the approval code of a waiting device */
  code?: string;
  codeUntil?: string;
}

/** A device that was signed out, and may not sign in by itself until it is allowed again. */
interface BlockedRow {
  id: string;
  name: string;
  at: string;
}

interface AuditRow {
  at: string;
  event: string;
  by: string;
  detail?: string;
}

export interface AuthState {
  devices: DeviceRow[];
  /** missing from a host before V0.one-client-per-device */
  blocked?: BlockedRow[];
  /** null from a host before V0.devices-empty-audit whose trail is empty */
  audit: AuditRow[] | null;
  /** the device that asks, when it is signed in */
  you?: string;
  /** V0.root-key: this device's Run as root keys, and whether this machine has the root helper */
  root?: RootState;
}

/** V0.root-key (decision 0051 3): the root helper of the machine that serves this page, and this device's keys. */
export interface RootState {
  helper: boolean;
  keys: RootKeyRow[];
}

export interface RootKeyRow {
  id: string;
  name: string;
  rpId: string;
  origin: string;
  synced?: boolean;
  fingerprint: string;
  /** the helper on this machine has it */
  added?: boolean;
  created: string;
}

/** The keys this device made at the address this page was opened by: a passkey belongs to an address. */
export function rootKeysHere(
  root: RootState | undefined,
  host: string,
): RootKeyRow[] {
  return (root?.keys ?? []).filter((k) => k.rpId === host.toLowerCase());
}

/** What a key's row says. */
export function rootKeyWords(k: RootKeyRow): string {
  const synced = k.synced
    ? " Synced by this phone's account, which then also guards root."
    : "";
  if (k.added)
    return (
      "Added on this machine: this device can approve Run as root here." +
      synced
    );
  return (
    "Waits to be added: on the machine, run fyr root key add and check that it shows this fingerprint." +
    synced
  );
}

const HOW: Record<string, string> = {
  local: "Link from the host",
  tailnet: "Tailscale",
  link: "One-time link",
  code: "Approval code",
};

/** How a device got in. */
export function howWords(how: string): string {
  return HOW[how] ?? how;
}

/** "ABCD1234" → "ABCD-1234", as it is shown and typed. */
export function codeShow(code: string | undefined): string {
  return code ? `${code.slice(0, 4)}-${code.slice(4)}` : "";
}

function ago(at: string, now: number): string {
  return now - Date.parse(at) < 60_000 ? "now" : `${relTime(at, now)} ago`;
}

/** The line under a device's name: its browser, how it got in, when it was last used here, and where else it is. */
export function deviceLine(d: DeviceRow, now: number): string {
  const out = d.agent ? [d.agent, howWords(d.how)] : [howWords(d.how)];
  const here = (d.count ?? 1) > 0;
  if (here) out.push(`last used ${ago(d.lastSeen, now)}`);
  if (d.hosts?.length)
    out.push(`${here ? "also" : "signed in"} on ${d.hosts.join(", ")}`);
  if (d.blocked) out.push("cannot sign in again");
  if (d.readOnly) out.push(unlockWords(d, now));
  else if (!d.blocked && passkeyWords(d, now)) out.push(passkeyWords(d, now));
  return out.join(" · ");
}

/** V0.passkey-unlock (decision 0042 6): what a read-only device's row says of its unlock. */
export function unlockWords(
  d: Pick<DeviceRow, "unlock" | "unlockSetupUntil">,
  now: number,
): string {
  if (d.unlock?.length) return "read-only, unlock set up";
  if (d.unlockSetupUntil && Date.parse(d.unlockSetupUntil) > now)
    return "read-only, may set up an unlock now";
  return "read-only, no unlock yet";
}

/** V0.passkey-step-up: what a full device's row says of its passkey, which adding or approving a device and pairing a
 *  host need; nothing when it has none and may not set one up (most computers, until the owner sets one up). */
export function passkeyWords(
  d: Pick<DeviceRow, "unlock" | "unlockSetupUntil">,
  now: number,
): string {
  if (d.unlock?.length) return "passkey set up";
  if (d.unlockSetupUntil && Date.parse(d.unlockSetupUntil) > now)
    return "may set up a passkey now";
  return "";
}

/** The fold under a device with several sessions: its label, and a line for each session the host names. */
export function sessionLines(
  d: DeviceRow,
  now: number,
): { label: string; lines: string[] } | null {
  const n = d.count ?? 1;
  if (n < 2 || !d.sessions?.length) return null;
  const lines = d.sessions.map(
    (s) => `${s.name} · last used ${ago(s.lastSeen, now)}`,
  );
  if (n > lines.length) lines.push(`${n - lines.length} older`);
  return { label: `${n} sessions`, lines };
}

/** The line under a signed-out device's name. */
export function blockedLine(b: BlockedRow, now: number): string {
  return `Signed out ${ago(b.at, now)}`;
}

/** The signed-in devices and the ones that wait, apart. */
export function splitDevices(s: AuthState | null): {
  signedIn: DeviceRow[];
  waiting: DeviceRow[];
} {
  const all = s?.devices ?? [];
  return {
    signedIn: all.filter((d) => !d.pending),
    waiting: all.filter((d) => d.pending),
  };
}

/** The nav's line: "3 devices", "3 devices · 1 waiting"; "" until it is read. */
export function devicesSummary(s: AuthState | null): string {
  if (!s) return "";
  const { signedIn, waiting } = splitDevices(s);
  const base =
    signedIn.length === 1 ? "1 device" : `${signedIn.length} devices`;
  return waiting.length ? `${base} · ${waiting.length} waiting` : base;
}

/** The amber count beside Sign-in: the devices that wait for the owner. */
export function devicesNeed(s: AuthState | null): number {
  return splitDevices(s).waiting.length;
}

/** An approval code as typed: letters and digits only, 8 at most, upper case. */
export function typedCode(s: string): string {
  return s
    .toUpperCase()
    .replace(/[^A-Z0-9]/g, "")
    .slice(0, 8);
}
