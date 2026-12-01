// V0.thread-chips: the thread header's chips for its work (each open PR, the linked issues, a change without a PR, the
// settle line and the agent's wake-up), one component for the desktop header and the phone header so the two stay the
// same. Each front passes its look; every difference between them is a field of ChipsLook, with its reason.

import type { PullRequest, Thread } from "./types.ts";
import { changeChip, headerPrs, settleLine } from "./offers.ts";
import { issueChip, issuePrefix, issuesNeedRepo, threadIssues } from "./issues.ts";
import { hasMultipleRepos, prChip, shortRepo } from "./pr.ts";
import { WakeChip } from "./wake-ui.tsx";

/** What differs between the fronts, each for a reason. */
export interface ChipsLook {
  /** each front's chip skin: `.chip` in the desktop's CSS, `.m-chip` in phone.css */
  chip: string;
  /** the phone has no pointer: each chip that takes a press stands in a 44 px tap target of this class (as its project
   *  chip does), and the chip is drawn inside it. Empty on the desktop, where the chip itself is the button. */
  tap: string;
  /** the desktop's PR chip is a link to GitHub, so a middle or modifier click opens the PR there and a plain click opens
   *  the PR tab. The phone has neither, so its chip is a button that opens the PR tab (GitHub is a link in that tab). */
  prLink: boolean;
  /** the × that dismisses a merged or closed PR beside its chip: the desktop only, since beside a 44 px chip it would be
   *  a tap target under 44 px; the phone dismisses it in the PR tab */
  prDismiss: boolean;
}

export const DESKTOP_CHIPS: ChipsLook = { chip: "chip", tap: "", prLink: true, prDismiss: true };
export const PHONE_CHIPS: ChipsLook = { chip: "m-chip", tap: "m-pjb m-prb", prLink: false, prDismiss: false };

export interface ThreadChipsProps {
  t: Thread;
  look: ChipsLook;
  now: number;
  /** the PR the PR tab shows, while that tab is open: its chip is drawn as the current one */
  activePr?: string;
  onOpenPr: (url: string) => void;
  /** a press on the change chip: the Changes tab */
  onChanges: () => void;
  /** dismiss a merged or closed PR; leave it out where the thread cannot (thread.dismissPR unavailable) */
  onDismissPr?: (url: string) => void;
  onCancelWake: (rule: string) => void;
}

export function ThreadChips({ t, look, now, activePr, onOpenPr, onChanges, onDismissPr, onCancelWake }: ThreadChipsProps) {
  const prs = headerPrs(t);
  const multiRepo = hasMultipleRepos(prs);
  const issues = threadIssues(t);
  const need = issuesNeedRepo(issues, prs);
  const change = changeChip(t); // V0.59 (8)
  const settle = settleLine(t);
  return (
    <>
      {/* V0.98 (6), V0.multi-pr: every open change's PR as a chip; a press opens that PR in the PR tab */}
      {prs.map((pr) => (
        <PrChip key={pr.url} pr={pr} look={look} repoPrefix={multiRepo ? shortRepo(pr.repo) : ""} active={activePr === pr.url} onOpen={() => onOpenPr(pr.url)} onDismiss={onDismissPr && pr.state !== "OPEN" ? () => onDismissPr(pr.url) : undefined} />
      ))}
      {/* V0.thread-issues: the linked issues beside the PRs; a press opens the issue on GitHub */}
      {issues.map((i) => {
        const l = issueChip(i, issuePrefix(i, need));
        return look.tap ? (
          <a key={i.url} class={look.tap} href={i.url} target="_blank" rel="noopener noreferrer" title={l.title}>
            <span class={`${look.chip} prc issue ${l.cls}`}>{l.text}</span>
          </a>
        ) : (
          <a key={i.url} class={`${look.chip} pr issue ${l.cls}`} href={i.url} target="_blank" rel="noopener noreferrer" title={l.title}>
            <span>{l.text}</span>
          </a>
        );
      })}
      {change &&
        (look.tap ? (
          <button type="button" class={look.tap} title={change.title} onClick={onChanges}>
            <span class={`${look.chip} prc ${change.cls}`}>{change.text}</span>
          </button>
        ) : (
          <button type="button" class={`${look.chip} prc ${change.cls}`} title={change.title} onClick={onChanges}>
            <span>{change.text}</span>
          </button>
        ))}
      {settle && (
        <span class={look.chip}>
          <span>{settle}</span>
        </span>
      )}
      {/* V0.wakeups-via-watch: the agent's wake-up, in the settle chip's slot and style; a press cancels it */}
      <WakeChip t={t} now={now} cls={look.chip} button={look.tap ? "m-pjb m-wakeb" : undefined} onCancel={onCancelWake} />
    </>
  );
}

function PrChip({ pr, look, repoPrefix, active, onOpen, onDismiss }: { pr: PullRequest; look: ChipsLook; repoPrefix: string; active: boolean; onOpen: () => void; onDismiss?: () => void }) {
  const l = prChip(pr);
  const label = repoPrefix ? `${repoPrefix} ${l.text}` : l.text;
  const on = active ? " on" : "";
  if (!look.prLink)
    return (
      <button type="button" class={look.tap} title={l.title} onClick={onOpen}>
        <span class={`${look.chip} prc ${l.cls}${on}`}>{label}</span>
      </button>
    );
  const done = pr.state === "MERGED" || pr.state === "CLOSED" || pr.state === "MISSING";
  return (
    <span class="prw">
      <a
        class={`${look.chip} pr ${l.cls}${on}`}
        href={pr.url}
        target="_blank"
        rel="noopener noreferrer"
        title={l.title}
        onClick={(e) => {
          if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
            e.preventDefault();
            onOpen();
          }
        }}
      >
        <span>{label}</span>
      </a>
      {done && look.prDismiss && onDismiss && (
        <button class={`${look.chip} prx`} aria-label="Dismiss PR" title="Dismiss PR: the thread goes on" onClick={onDismiss}>
          ×
        </button>
      )}
    </span>
  );
}
