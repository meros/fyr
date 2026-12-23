// V0.delivery-row: what a thread delivered and where (V0.delivered), in a few words for its row and its details. Pure:
// the row and the details render the parts; a thread, a file or a page in `link` becomes a link by the usual rules.

import type { Delivery, Thread } from "../../state/types/thread.ts";

/** The part of the line that links, when there is one. */
export type DeliveryLink = { kind: "thread"; id: string } | { kind: "file"; path: string; name: string } | { kind: "url"; href: string; name: string };

/** The delivery as the owner reads it: the words, the link after them, and the full line for a title. */
export interface DeliveryLine {
  lead: string;
  link?: DeliveryLink;
  /** the whole line in plain words, with the proof (a hover title, an aria label) */
  title: string;
}

const SHA = /^[0-9a-f]{7,40}$/i;
const URL_RE = /^https?:\/\/\S+$/i;

/** "https://github.com/acme/web/issues/12" as "github.com/acme/web/issues/12": the scheme says nothing on a row. */
function shortUrl(href: string): string {
  return href.replace(/^https?:\/\//i, "").replace(/\/$/, "");
}

function baseName(p: string): string {
  const s = p.replace(/[:#]L?\d+(?:[:-]L?\d+)?$/, "").replace(/\/+$/, "");
  return s.slice(s.lastIndexOf("/") + 1) || s;
}

/** The delivery in a few words: "Merged PR #12", "Pushed abc1234 to origin/main", "Ran: install it (exit 0)",
 *  "Wrote notes.md", "Handed off to <thread>", "Sent: <link>", "Answered", "Cancelled". `runs` names a Run card by
 *  its label rather than its id. */
export function deliveryLine(d: Delivery, runs?: Thread["runs"]): DeliveryLine {
  const ref = d.ref?.trim() ?? "";
  const proof = d.proof?.trim() ?? "";
  const withProof = (s: string) => (proof ? `${s} (${proof})` : s);
  switch (d.kind) {
    case "merged": {
      // core names a landed change "PR #12", or its title in quotes when it has no PR.
      const what = ref.replace(/^"(.*)"$/, "$1") || "the change";
      const text = `Merged ${what}`;
      return { lead: text, title: text };
    }
    case "pushed": {
      // The host's proof reads "<sha> on <remote>/<branch>"; the ref is the commit the agent named.
      const m = /^(\S+) on (\S+)/.exec(proof);
      const sha = (m?.[1] ?? ref).trim();
      const short = SHA.test(sha) ? sha.slice(0, 7) : sha;
      const text = m ? `Pushed ${short} to ${m[2]}` : `Pushed ${short}`;
      return { lead: text, title: m ? text : withProof(text) };
    }
    case "ran": {
      const run = runs?.find((r) => r.action === ref);
      const what = run?.label || ref;
      const text = `Ran${what ? `: ${what}` : " a command"}${proof ? ` (${proof})` : ""}`;
      return { lead: text, title: text };
    }
    case "wrote": {
      const name = baseName(ref);
      return { lead: "Wrote ", link: { kind: "file", path: ref, name }, title: withProof(`Wrote ${ref}`) };
    }
    case "handoff": {
      if (/^t_[0-9a-z]+$/i.test(ref)) return { lead: "Handed off to ", link: { kind: "thread", id: ref }, title: `Handed off to thread ${ref}` };
      const text = `Handed off to ${ref || "someone"}`;
      return { lead: text, title: text };
    }
    case "sent": {
      if (URL_RE.test(ref)) return { lead: "Sent: ", link: { kind: "url", href: ref, name: shortUrl(ref) }, title: `Sent: ${ref}` };
      const text = ref ? `Sent: ${ref}` : "Sent";
      return { lead: text, title: text };
    }
    case "answered":
      return { lead: "Answered", title: "Answered" };
    case "cancelled":
      return { lead: "Cancelled", title: "Cancelled" };
  }
  const text = withProof(`${String(d.kind)}${ref ? ` ${ref}` : ""}`);
  return { lead: text, title: text };
}

/** The delivery the row shows: what the thread delivered when it settled, or what its agent delivered while Fyr waits
 *  to settle it itself (an auto delivery). A word the owner must still settle is a Your move offer with its own
 *  line, so it shows none here. */
export function rowDelivery(t: Pick<Thread, "settledAt" | "settle" | "settleAsk">): Delivery | null {
  if (t.settledAt) return t.settle?.delivery ?? null;
  const a = t.settleAsk;
  return a?.auto && a.delivery ? a.delivery : null;
}

/** What an auto delivery waits for before Fyr settles the thread (core settleDelivered), in quiet words; null when
 *  there is none or the thread is settled. An answer waits until the owner has read it; a pinned thread stays. */
export function deliveryWait(t: Partial<Pick<Thread, "settledAt" | "settleAsk" | "pinnedAt" | "running" | "activityAt" | "view">>): string | null {
  const a = t.settleAsk;
  if (t.settledAt || !a?.auto || !a.delivery) return null;
  if (t.pinnedAt) return "stays while pinned";
  if (a.delivery.kind === "answered") {
    const seen = t.view?.seenAt ? Date.parse(t.view.seenAt) : NaN;
    const act = t.activityAt ? Date.parse(t.activityAt) : NaN;
    if (!Number.isNaN(act) && !(seen >= act)) return "settles once read";
  }
  return t.running ? "settles once the run ends" : "settles once nothing waits";
}
