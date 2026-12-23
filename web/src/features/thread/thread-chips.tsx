// V0.thread-chips, V0.quiet-header: the thread header's one attention chip, one component for the desktop header and the
// phone header so the two stay the same. Which chip it is comes from headerAttention (header-attention.ts): a PR that
// needs the owner, a change that needs them or failed, or the host gone offline; nothing when nothing needs them. Every
// other PR, the issues, the settle line and the wake-up are in the thread's Details (thread-details.tsx). Each front
// passes its look; every difference between them is a field of ChipsLook, with its reason.

import type { PullRequest, Thread } from "../../state/types/thread.ts";
import { headerAttention } from "./header-attention.ts";

/** What differs between the fronts, each for a reason. */
export interface ChipsLook {
  /** each front's chip skin: `.chip` in the desktop's CSS, `.m-chip` in phone.css */
  chip: string;
  /** the phone has no pointer: a chip that takes a press stands in a 44 px tap target of this class (as its project
   *  chip did), and the chip is drawn inside it. Empty on the desktop, where the chip itself is the button. */
  tap: string;
  /** the desktop's PR chip is a link to GitHub, so a middle or modifier click opens the PR there and a plain click opens
   *  the PR tab. The phone has neither, so its chip is a button that opens the PR tab (GitHub is a link in that tab). */
  prLink: boolean;
  /** the host offline as the chip: the desktop only. The phone says it in a line of its own under the chips
   *  (`.m-offl`), since its sentence does not fit a 390 px chip row. */
  offline: boolean;
}

export const DESKTOP_CHIPS: ChipsLook = { chip: "chip", tap: "", prLink: true, offline: true };
export const PHONE_CHIPS: ChipsLook = { chip: "m-chip", tap: "m-pjb m-prb", prLink: false, offline: false };

export interface AttentionChipProps {
  t: Thread;
  look: ChipsLook;
  /** the PR the PR tab shows, while that tab is open: its chip is drawn as the current one */
  activePr?: string;
  onOpenPr: (url: string) => void;
  /** a press on a change's chip: the Changes tab */
  onChanges: () => void;
}

/** The header's one chip that needs the owner, or nothing. Marked `.att` so the layout test can count it. */
export function AttentionChip({ t, look, activePr, onOpenPr, onChanges }: AttentionChipProps) {
  const a = headerAttention(t, { offline: look.offline });
  if (!a) return null;
  if (a.kind === "offline")
    return (
      <span class={`${look.chip} m hostc att`} title={a.title}>
        <span>{a.text}</span>
      </span>
    );
  if (a.kind === "pr") return <PrChip pr={a.pr} label={a.text} cls={a.cls} title={a.title} look={look} active={activePr === a.pr.url} onOpen={() => onOpenPr(a.pr.url)} />;
  return look.tap ? (
    <button type="button" class={look.tap} title={a.title} onClick={onChanges}>
      <span class={`${look.chip} prc att ${a.cls}`}>{a.text}</span>
    </button>
  ) : (
    <button type="button" class={`${look.chip} prc att ${a.cls}`} title={a.title} onClick={onChanges}>
      <span>{a.text}</span>
    </button>
  );
}

function PrChip({ pr, label, cls, title, look, active, onOpen }: { pr: PullRequest; label: string; cls: string; title: string; look: ChipsLook; active: boolean; onOpen: () => void }) {
  const on = active ? " on" : "";
  if (!look.prLink)
    return (
      <button type="button" class={look.tap} title={title} onClick={onOpen}>
        <span class={`${look.chip} prc att ${cls}${on}`}>{label}</span>
      </button>
    );
  return (
    <a
      class={`${look.chip} pr att ${cls}${on}`}
      href={pr.url}
      target="_blank"
      rel="noopener noreferrer"
      title={title}
      onClick={(e) => {
        if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
          e.preventDefault();
          onOpen();
        }
      }}
    >
      <span>{label}</span>
    </a>
  );
}
