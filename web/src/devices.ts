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

export interface ModeRow {
  way: "browser" | "peer";
  mode: "observe" | "enforce";
  /** set back to observe by hand: it stays until the owner enforces again */
  hand: boolean;
  since: string;
  refused: number;
  success: Record<string, number> | null;
  ready: boolean;
  why?: string;
  by?: string;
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
  modes: ModeRow[];
  /** null from a host before V0.devices-empty-audit whose trail is empty */
  audit: AuditRow[] | null;
  /** requests a host served from a front of an older build (decision 0030 slice 1) */
  legacyFronts?: number;
  /** the device that asks, when it is signed in */
  you?: string;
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
  if (d.hosts?.length) out.push(`${here ? "also" : "signed in"} on ${d.hosts.join(", ")}`);
  if (d.blocked) out.push("cannot sign in again");
  return out.join(" · ");
}

/** The fold under a device with several sessions: its label, and a line for each session the host names. */
export function sessionLines(d: DeviceRow, now: number): { label: string; lines: string[] } | null {
  const n = d.count ?? 1;
  if (n < 2 || !d.sessions?.length) return null;
  const lines = d.sessions.map((s) => `${s.name} · last used ${ago(s.lastSeen, now)}`);
  if (n > lines.length) lines.push(`${n - lines.length} older`);
  return { label: `${n} sessions`, lines };
}

/** The line under a signed-out device's name. */
export function blockedLine(b: BlockedRow, now: number): string {
  return `Signed out ${ago(b.at, now)}`;
}

/** The signed-in devices and the ones that wait, apart. */
export function splitDevices(s: AuthState | null): { signedIn: DeviceRow[]; waiting: DeviceRow[] } {
  const all = s?.devices ?? [];
  return { signedIn: all.filter((d) => !d.pending), waiting: all.filter((d) => d.pending) };
}

/** The nav's line: "3 devices", "3 devices · 1 waiting"; "" until it is read. */
export function devicesSummary(s: AuthState | null): string {
  if (!s) return "";
  const { signedIn, waiting } = splitDevices(s);
  const base = signedIn.length === 1 ? "1 device" : `${signedIn.length} devices`;
  return waiting.length ? `${base} · ${waiting.length} waiting` : base;
}

/** The amber count beside Sign-in: the devices that wait for the owner. */
export function devicesNeed(s: AuthState | null): number {
  return splitDevices(s).waiting.length;
}

/** The browser way in, as one line. */
export function modeLine(m: ModeRow | undefined, now: number): string {
  if (!m) return "";
  if (m.mode === "enforce") return "Every device has to be signed in. Nothing else gets the API.";
  const days = Math.max(0, Math.floor((now - Date.parse(m.since)) / 86_400_000));
  const seen = m.refused === 0 ? "nothing would have been refused" : `${m.refused} request${m.refused === 1 ? "" : "s"} without a session would have been refused`;
  const tail = m.hand ? " Set back by hand: it stays until you turn it on." : m.ready ? " It turns itself on at the next check." : m.why ? ` Not yet: ${m.why}.` : "";
  return `Devices without a session still get in. In ${days === 1 ? "1 day" : `${days} days`}, ${seen}.${tail}`;
}

/** The notice for the owner when the install enforced a way in by itself in the last 7 days; null otherwise. */
export function autoNotice(audit: AuditRow[] | null, now: number): string | null {
  for (const a of [...(audit ?? [])].reverse()) {
    if (a.event === "mode" && a.by === "auto" && now - Date.parse(a.at) < 7 * 86_400_000) return `Fyr now asks every device to sign in. ${a.detail?.includes("fyr auth observe") ? "Run fyr auth observe on the host to go back." : ""}`.trim();
  }
  return null;
}

/** An approval code as typed: letters and digits only, 8 at most, upper case. */
export function typedCode(s: string): string {
  return s.toUpperCase().replace(/[^A-Z0-9]/g, "").slice(0, 8);
}
