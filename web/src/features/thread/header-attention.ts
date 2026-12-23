// V0.quiet-header: what the thread header shows beside the title and the state. At most one chip that needs the owner
// (a PR that is ready, failing, in conflict or waiting for a review; a change that needs them or failed; the host gone
// offline), and one quiet details line for everything that is normally true and rarely news (the model, the project,
// the host). The rest (repo, branch, provider, effort, tokens, quota, issues, every other PR, the wake-up and the settle
// line) is in the details the line opens. Pure, so the desktop, the phone and the tests read the same choice.

import type { PullRequest, Thread } from "../../state/types/thread.ts";
import { changeChip, headerPrs } from "./offers.ts";
import { offlineLine } from "../hosts/hosts.ts";
import { hasMultipleRepos, prUrgency, rowPrChip, shortRepo } from "../changes/pr.ts";

/** The one chip that needs the owner, or null when nothing does (normal is not news). */
export type Attention =
  | { kind: "offline"; text: string; title: string }
  | { kind: "pr"; pr: PullRequest; text: string; cls: string; title: string }
  | { kind: "change"; text: string; cls: string; title: string };

/** A PR needs the owner when it is open and not merely running: failing, in conflict, waiting for a review, or ready
 *  to merge (prUrgency 0 to 4). A running PR and a merged or closed one are not news; the PRs tab lists them. */
export function prNeedsOwner(pr: PullRequest): boolean {
  return prUrgency(pr) <= 4;
}

/**
 * The header's attention chip, in this order: the host offline (what the owner sends waits), then the most urgent PR
 * that needs them ("+N" counts the other PRs that need them too), then a change without a PR that needs them or failed.
 * `offline: false` leaves the host out, for the phone, which says it in its own line under the chips.
 */
export function headerAttention(t: Pick<Thread, "pr" | "changes" | "host" | "hostOffline">, opts: { offline: boolean }): Attention | null {
  if (opts.offline && t.hostOffline) return { kind: "offline", text: offlineLine(t), title: "The host is offline. This is the last copy Fyr saw; what you send waits until it is back." };
  const open = headerPrs(t);
  const prs = open.filter(prNeedsOwner);
  if (prs.length) {
    const top = [...prs].sort((a, b) => prUrgency(a) - prUrgency(b))[0];
    const c = rowPrChip(prs)!;
    // V0.multi-pr: with PRs in several repos the chip names the repo ("api #7201 ready")
    const repo = hasMultipleRepos(open) ? shortRepo(top.repo) : "";
    return { kind: "pr", pr: top, text: repo ? `${repo} ${c.text}` : c.text, cls: c.cls, title: c.title };
  }
  const ch = changeChip(t);
  if (ch?.urgent) return { kind: "change", text: ch.text, cls: ch.cls, title: ch.title };
  return null;
}

/** The quiet details line: the model, where it works (the project, else the folder) and the host when there are
 *  several, joined by " · ". Each part is left out when it is empty. */
export function detailsSummary(parts: { model: string; where: string; host?: string }): string {
  return [parts.model, parts.where, parts.host].filter((x) => !!x && x.trim()).join(" · ");
}
