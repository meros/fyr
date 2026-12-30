// SPEC 0.5 V0.39: where an update of Fyr is, in words, for the banner.
import { ago } from "../../ui/format.ts";
import type { Thread } from "../../state/types/thread.ts";
import type { Ask } from "../../ui/confirm.ts";

export interface DeployProgress {
  phase: string; // download (V0.126), build, smoke (V0.126), test, drain, switch or (V0.81) client, done, failed
  detail?: string;
  blocking?: string[];
  /** V0.update-waits-for-work: what Fyr runs itself and the update waits for */
  work?: HostWork[];
  build?: string;
  startedAt?: string;
  at?: string;
  /** V0.118 (3): the update changed only the web client (V0.81); its end needs no status beyond the reload */
  client?: boolean;
  /** decision 0031 2.6 (2): the install id of the host that updates, which Restart now names */
  host?: string;
}

/** V0.update-waits-for-work: a command, merge or other effect the owner approved, or a merge train. `what` is a Run card's
 *  reason or the train's PRs; `survives` says it goes on over a restart. */
interface HostWork {
  kind: string;
  thread?: string;
  what?: string;
  survives?: boolean;
}

export type DeployLine = { text: string; tone: "busy" | "ok" | "fail"; more?: string };

function minutes(fromIso: string | undefined, now: number): string {
  const t = fromIso ? Date.parse(fromIso) : NaN;
  if (Number.isNaN(t)) return "";
  return ago(now - t);
}

/** One piece of Fyr's own work in the owner's words. */
function workName(w: HostWork, threads: Record<string, Thread>): string {
  const of = w.thread && threads[w.thread]?.title ? ` in “${threads[w.thread]!.title}”` : "";
  if (w.kind === "command") return w.what ? `the command “${w.what}”` : `the command you approved${of}`;
  if (w.kind === "merge") return `the merge you approved${of}`;
  if (w.kind === "train") return `the merge train that tests ${w.what || "several PRs"}`;
  return `the action you approved${of}`;
}

function listed(names: string[]): string {
  return names.length < 2 ? (names[0] ?? "") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

export function deployLine(p: DeployProgress | null | undefined, threads: Record<string, Thread>, now: number, conn: string): DeployLine | null {
  if (!p || !p.phase) return null;
  const busy = ["download", "build", "smoke", "test", "drain", "switch"].includes(p.phase);
  if (busy && conn !== "live") return { text: "Restarting Fyr · back in a few seconds", tone: "busy" };
  const took = minutes(p.startedAt, now);
  switch (p.phase) {
    case "download":
      // V0.126: a CI release is fetched and its signature checked.
      return { text: `Updating Fyr · downloading the release${p.build ? ` ${p.build}` : ""}${took ? ` · ${took}` : ""}`, tone: "busy" };
    case "smoke":
      return { text: `Updating Fyr · checking the new version${took ? ` · ${took}` : ""}`, tone: "busy" };
    case "build":
      return { text: `Updating Fyr · building the new version${took ? ` · ${took}` : ""}`, tone: "busy" };
    case "test":
      return { text: `Updating Fyr · running the tests${took ? ` · ${took}` : ""}`, tone: "busy" };
    case "drain": {
      const names = (p.blocking ?? []).map((id) => threads[id]?.title || "a thread");
      // V0.update-waits-for-work: with no thread to wait for, what Fyr runs itself.
      if (!names.length && p.work?.length) return { text: `The update is ready and waits for ${listed(p.work.map((w) => workName(w, threads)))} to finish`, tone: "busy" };
      if (names.length === 1) return { text: `Updating Fyr · waiting for “${names[0]}” to finish its turn`, tone: "busy" };
      return { text: `Updating Fyr · waiting for ${names.length} threads to finish: ${names.join(", ")}`, tone: "busy" };
    }
    case "switch":
      return { text: "Restarting Fyr · this page reloads by itself", tone: "busy" };
    case "client":
      // V0.81: only the web client changes; nothing restarts, the page reloads.
      return { text: "Updating the web client · this page reloads by itself", tone: "busy" };
    case "done":
      return { text: `Fyr is updated${p.build ? ` · build ${p.build}` : ""}`, tone: "ok" };
    case "failed": {
      const first = (p.detail ?? "").split("\n").find((l) => l.trim()) ?? "";
      return { text: `The update failed${first ? `: ${first}` : ""}`, tone: "fail", more: p.detail };
    }
  }
  return null;
}

/** V0.83: Restart now shows only while the update waits for a running thread, or for work Fyr runs itself
 *  (V0.update-waits-for-work), and the host is live. */
export function canRestartNow(p: DeployProgress | null | undefined, conn: string): boolean {
  return !!p && p.phase === "drain" && (p.blocking?.length ?? 0) + (p.work?.length ?? 0) > 0 && conn === "live";
}

/** V0.83: the confirmation before Restart now names the threads whose turns end and the "continue" each gets. */
export function restartNowAsk(p: DeployProgress, threads: Record<string, Thread>): Ask {
  const names = (p.blocking ?? []).map((id) => threads[id]?.title || "a thread");
  const say: string[] = [];
  if (names.length === 1) say.push(`“${names[0]}” ends its turn now. It gets the message “continue” after the restart, so it picks the work up again. A tool call in flight is lost.`);
  if (names.length > 1) say.push(`These ${names.length} threads end their turns now: ${names.join(", ")}. Each gets the message “continue” after the restart, so it picks the work up again. A tool call in flight is lost.`);
  // V0.update-waits-for-work: what a restart does to each piece of Fyr's own work.
  for (const w of p.work ?? []) {
    const name = workName(w, threads);
    const it = name[0]!.toUpperCase() + name.slice(1);
    if (w.survives) say.push(`${it} goes on, and its result comes after the restart.`);
    else if (w.kind === "train") say.push(`${it} stops, and its tests start again after the restart.`);
    else say.push(`${it} may stop halfway.`);
  }
  // Nothing is lost when all of it goes on over the restart.
  const danger = names.length > 0 || (p.work ?? []).some((w) => !w.survives);
  return { title: "Restart Fyr now?", text: say.join(" "), confirm: "Restart now", danger };
}

/** SPEC 0.5 V0.118 (2): a success shows this long from when the page first sees it, then goes by itself. */
export const OK_SHOW_MS = 5000;
/** V0.118 (2): a success older than this (a page opened later, within the host's two minutes) shows nothing. */
export const OK_FRESH_MS = 60_000;

/** SPEC 0.5 V0.118 (2): whether the inline status shows. Busy and failed show (a failure until it is dismissed);
 *  a client-only update shows nothing, the reload is its sign; a success shows OK_SHOW_MS from seenAt while fresh. */
export function deployShown(p: DeployProgress | null | undefined, line: DeployLine | null, seenAt: number | null, now: number): boolean {
  if (!p || !line) return false;
  if (p.phase === "client") return false;
  if (line.tone !== "ok") return true;
  if (p.client) return false;
  const at = p.at ? Date.parse(p.at) : NaN;
  if (!Number.isNaN(at) && now - at > OK_FRESH_MS) return false;
  return seenAt === null || now - seenAt < OK_SHOW_MS;
}

/** V0.update-off-top: the owner's rule for the top of the window: a line there only when it needs the owner's press or
 *  something is broken. So the update line sits on top only for a failure and while it waits with Restart now (V0.83);
 *  a running update and its short success are a quiet mark (the rail's foot on the desktop, the inbox header on the
 *  phone). So is a wait for work Fyr runs itself: it ends by itself and needs no press (V0.update-waits-for-work). */
export function deployOnTop(p: DeployProgress | null | undefined, line: DeployLine | null, conn: string): boolean {
  return !!line && (line.tone === "fail" || ((p?.blocking?.length ?? 0) > 0 && canRestartNow(p, conn)));
}
