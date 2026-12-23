// V0.error-voice: a provider, CLI or deploy failure in Fyr's voice. One line: what happened, then what happens next
// or what the owner can do. The provider's own text stays behind Details. The line is read from the failure's typed
// class (the host's classify, internal/agent/turn.go), never from the provider's wording, except the HTTP status of a
// passing provider failure, which names which trouble it is (as OverloadWhat on the host).
import type { Failure, Thread } from "../../state/types/thread.ts";

/** What happened and what is next, for a failure that is the owner's to move (the run is over). */
const OWNERS: Record<string, [string, string]> = {
  api: ["The provider returned an error", "Retry to go on"],
  auth: ["The provider refused the sign-in", "sign in on the host, then Retry"],
  mcp: ["A tool server failed to start", "check its setup, then Retry"],
  process: ["The agent stopped unexpectedly", "Retry to go on"],
  restart: ["Fyr restarted during the run", "Retry to go on"],
};

/** The provider classes Fyr waits out by itself (V0.quota-wait, V0.overload-retry). */
export function isProviderWait(cls: string | undefined): boolean {
  return cls === "quota" || cls === "overloaded";
}

/** A passing provider failure, named by its status (the host's OverloadWhat). */
export function overloadWhat(message: string): string {
  const l = message.toLowerCase();
  const code = /^api error:?\s*(?:repeated\s+)?\(?(\d{3})\b/.exec(l)?.[1] ?? "";
  if (code === "529" || l.includes("overloaded")) return "The provider is overloaded";
  if (code === "429" || l.includes("rate limit") || l.includes("rate_limit")) return "The provider is limiting requests";
  if (!code && /connection|timed out|timeout|econnreset|fetch failed|socket hang up/.test(l)) return "Fyr cannot reach the provider";
  return "The provider is having trouble";
}

/** The two parts of the line: what happened, and what is next ("" when nothing is). A provider wait that is history
 *  (a later run went on, or the owner moved) says only what stopped the run: its next step is past. */
export function failureWords(f: Failure): { what: string; next: string } {
  if (f.class === "quota") return { what: "Out of quota", next: "the run stopped" };
  if (f.class === "overloaded") return { what: overloadWhat(f.message), next: "the run stopped" };
  const own = OWNERS[f.class];
  if (own) return { what: own[0], next: own[1] };
  return { what: "The run failed", next: "Retry to go on" };
}

/** "The provider returned an error · Retry to go on". */
export function failureLine(f: Failure): string {
  const w = failureWords(f);
  return w.next ? `${w.what} · ${w.next}` : w.what;
}

/** The raw text behind Details, or "" when it says nothing the line does not. */
export function failureDetails(f: Failure): string {
  const raw = (f.message ?? "").trim();
  return raw && raw !== failureWords(f).what ? raw : "";
}

/** V0.error-voice, one fact one line: the key of the run end that the status line above the composer already says,
 *  because the thread waits on the provider now and that run is the newest. null when there is none. */
export function liveWaitRunKey(items: readonly { kind: string; key: string }[], t: Pick<Thread, "failure" | "attention" | "running"> | undefined): string | null {
  if (!t || t.running || t.attention.state !== "waiting" || !t.failure || !isProviderWait(t.failure.class)) return null;
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if (it.kind === "user") return null; // the owner wrote after it: that run is not the one waiting
    if (it.kind === "run") {
      const f = (it as { failure?: Failure | null }).failure;
      return f && f.class === t.failure.class ? it.key : null;
    }
  }
  return null;
}
