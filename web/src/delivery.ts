// V0.delivery-slot (decision 0052): the inbox row's PR slot is a delivery slot. A thread with open work keeps its PR or
// change chip; a settled thread whose agent said what it delivered and where shows that: the kind word, the ref (a link
// when it is a URL, a PR or a thread) and the proof Fyr found, in the chip's title (desktop) or on a tap (phone).

import type { Delivery, Thread } from "./types.ts";
import { clip } from "./format.ts";
import { headerPrs, isDone, threadPrs } from "./offers.ts";

export interface DeliveryChip {
  /** what the chip says: "merged #1166", "pushed abc1234", "handoff Adapter seam" */
  text: string;
  /** the full delivery for the owner: kind, ref, proof, and the agent's why on a line of its own */
  title: string;
  /** the proof alone, for the phone's tap ("exit 0", "landed"); empty when Fyr could not check the kind */
  proof: string;
  /** the chip's tone: work that landed reads calm, the rest quiet */
  cls: string;
  /** where the ref goes: a web page */
  href?: string;
  /** where the ref goes: another thread */
  thread?: string;
}

/** Kinds whose work is in place (a fact Fyr read or checked), shown calm like a merged PR. */
const LANDED = new Set<Delivery["kind"]>(["merged", "pushed", "ran", "wrote"]);

const THREAD_ID = /^t_[0-9a-z]+$/i;
/** an internal id (a Run card's), which says nothing to the owner */
const BARE_ID = /^[a-z]{1,4}_[0-9a-z]{6,}$/i;
const URL_RE = /^https?:\/\/\S+$/i;
const PR_RE = /^(?:PR\s*)?#(\d+)$/i;
const SHA_RE = /^[0-9a-f]{7,40}$/i;

/** The ref in a few words, and where it goes. */
function refPart(ref: string, t: Pick<Thread, "pr" | "changes">, titles: Record<string, string>): { text: string; href?: string; thread?: string } {
  const r = ref.trim();
  if (!r) return { text: "" };
  if (URL_RE.test(r)) {
    let text = r;
    try {
      const u = new URL(r);
      // a GitHub issue or pull request reads as its number, like the PR chip; any other page as its host
      const gh = /\/(?:issues|pull)\/(\d+)/.exec(u.pathname);
      text = gh ? `#${gh[1]}` : u.hostname.replace(/^www\./, "");
    } catch {
      /* not a URL after all: shown as it is */
    }
    return { text, href: r };
  }
  if (THREAD_ID.test(r)) return { text: clip(titles[r] || "a thread", 24), thread: r };
  const pr = PR_RE.exec(r);
  if (pr) {
    const n = Number(pr[1]);
    const p = threadPrs(t).find((x) => x.number === n);
    return { text: `#${n}`, href: p?.url };
  }
  if (SHA_RE.test(r)) return { text: r.slice(0, 7) };
  if (BARE_ID.test(r)) return { text: "" };
  // a merged change without a PR is named by its quoted title; a written file by its path
  const unq = /^"(.*)"$/.exec(r)?.[1] ?? r;
  const base = unq.includes("/") && !unq.includes(" ") ? unq.slice(unq.lastIndexOf("/") + 1) || unq : unq;
  return { text: clip(base, 24) };
}

/** Work the slot still shows instead of the delivery: a PR open on GitHub, or a change not yet landed. A landed or live
 *  change is what was delivered, so the delivery speaks for it. */
function openWork(t: Pick<Thread, "pr" | "changes">): boolean {
  if (headerPrs(t).some((p) => (p.state ?? "OPEN") === "OPEN")) return true;
  return t.changes.some((c) => !c.dismissed && !isDone(c) && (c.phase === "working" || c.phase === "review"));
}

/** The delivery chip of a settled thread's row, or null when the slot shows a PR or a change (open work always wins),
 *  or the thread is not settled, or its agent named no delivery. */
export function deliveryChip(t: Pick<Thread, "pr" | "changes" | "settledAt" | "settle">, titles: Record<string, string> = {}): DeliveryChip | null {
  const d = t.settle?.delivery;
  if (!t.settledAt || !d?.kind) return null;
  if (openWork(t)) return null;
  const ref = refPart(d.ref ?? "", t, titles);
  const proof = d.proof ?? "";
  const line = [d.kind, d.ref, proof && `(${proof})`].filter(Boolean).join(" ");
  const why = t.settle?.why ?? "";
  return {
    text: ref.text ? `${d.kind} ${ref.text}` : d.kind,
    title: why && why !== line ? `${line}\n${why}` : line,
    proof,
    cls: LANDED.has(d.kind) ? "merged" : "",
    href: ref.href,
    thread: ref.thread,
  };
}
