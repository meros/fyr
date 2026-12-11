// V0.one-decision: the one row of choices of every decision, on the desktop and the phone: the thread's merge ask,
// approval and effect cards, shaped like the Run card's buttons (the audit's best surface). The safe default is the
// night primary; the rest are secondary; a sensitive yes is red and is no default. Enter on the card takes the
// default only while the card has the focus (decision.ts cardEnter): the card never takes the focus by itself (U26).
// The phone differs in its stylesheet only (44 px targets, touch size) and in the one line under the buttons that
// says what the secondary choices do, since it has no hover to show their titles.

import { Fragment, createContext, type ComponentChildren } from "preact";
import { useContext, useState } from "preact/hooks";
import { cardEnter, type ChoiceId, type DecisionChoice } from "./decision.ts";
import { GITHUB_CHECK, GITHUB_CHECK_DESC, GITHUB_CHECKING, GITHUB_MERGE, type GitHubMerge } from "./workflow-scope.ts";
import { useGitHubMergeRefresh } from "./workflow-scope-ui.tsx";
import { Button, Kbd, cx } from "./ui/index.ts";

/** True while an answer or cancel command for the open thread's decision is in flight (shared by desktop and phone). */
export const DecisionPendingContext = createContext<boolean>(false);

/** The buttons: the default first, then the others; a GitHub-only merge leads with its link and Check now. `open` marks
 *  Change… while its line is open. `phone`: no key hints (no keyboard), and the secondaries' words in one line under
 *  the row. */
export function DecisionActions({ choices, github, open, phone, busy: busyProp, onChoose, onRefresh }: { choices: readonly DecisionChoice[]; github?: GitHubMerge | null; open?: ChoiceId | null; phone?: boolean; busy?: boolean | ChoiceId | null; onChoose(id: ChoiceId): void; onRefresh?(change: string): void }) {
  const ctxBusy = useContext(DecisionPendingContext);
  const busy = busyProp !== undefined && busyProp !== null ? !!busyProp : ctxBusy;
  const [picked, setPicked] = useState<ChoiceId | null>(null);
  const activeChoice = typeof busyProp === "string" ? busyProp : picked;
  const { checking, onOpenGitHub, onCheckNow } = useGitHubMergeRefresh(github, onRefresh);
  const canCheck = !!github?.change && !!onRefresh;
  const notes = phone
    ? [
        ...(canCheck ? [{ label: GITHUB_CHECK, desc: GITHUB_CHECK_DESC }] : []),
        ...choices.filter((c) => !c.primary && c.desc).map((c) => ({ label: c.label, desc: c.desc })),
      ]
    : [];
  const choose = (id: ChoiceId) => {
    if (busy) return;
    if (id !== "change") setPicked(id);
    onChoose(id);
  };
  return (
    <div class="dec">
      <div class="runc-b dec-b">
        {github && (
          // V0.workflow-scope: Fyr cannot merge it; the owner's yes is GitHub's own Merge, one press away.
          // V0.github-merge-recheck: clicking arms a bounded refresh on return to Fyr (never moves focus, U26).
          <a
            class="ui-btn primary sm btn sm p dec-gh"
            href={github.url}
            target="_blank"
            rel="noreferrer"
            title={github.why}
            onClick={onOpenGitHub}
            onAuxClick={(e) => {
              if (e.button === 1) onOpenGitHub();
            }}
          >
            {GITHUB_MERGE}
          </a>
        )}
        {canCheck && (
          // V0.github-merge-recheck: non-destructive re-check so the owner can confirm a merge on GitHub immediately
          <Button size="sm" loading={checking} class="btn sm dec-op dec-check" data-action="check-github" title={GITHUB_CHECK_DESC} onClick={onCheckNow}>
            <span class="a">{checking ? GITHUB_CHECKING : GITHUB_CHECK}</span>
          </Button>
        )}
        {choices.map((c) => (
          <Button
            key={c.id}
            variant={c.danger ? "danger" : c.primary ? "primary" : "default"}
            size="sm"
            loading={busy && activeChoice === c.id}
            disabled={busy}
            class={cx("btn sm dec-op", c.primary && "p", c.danger && "bad", c.id === "change" && "decl-op", open === c.id && "on")}
            data-choice={c.id}
            data-default={c.primary ? "" : undefined}
            aria-expanded={c.id === "change" ? open === "change" : undefined}
            title={c.desc || undefined}
            onClick={() => choose(c.id)}
          >
            <span class="a">{c.label}</span>
            {!phone && c.key && <Kbd>{c.primary ? `${c.key} ↵` : c.key}</Kbd>}
          </Button>
        ))}
      </div>
      {github && <p class="dec-note">{github.why}</p>}
      {notes.length > 0 && (
        <p class="dec-note">
          {notes.map((c, i) => (
            <Fragment key={c.label}>
              {i > 0 && " "}
              <b>{c.label}:</b> {lowerFirst(c.desc)}
            </Fragment>
          ))}
        </p>
      )}
    </div>
  );
}

function lowerFirst(s: string): string {
  return s ? s[0].toLowerCase() + s.slice(1) : s;
}

/** The card's keyboard: Enter on the card itself (focused by the owner's click or Tab) takes the default. A button or
 *  a field inside takes Enter itself; nothing here moves the focus. */
export function cardKeys(choices: readonly DecisionChoice[], onChoose: (id: ChoiceId) => void) {
  return {
    tabIndex: 0,
    onKeyDown(e: KeyboardEvent) {
      const id = cardEnter({ key: e.key, repeat: e.repeat, isComposing: e.isComposing, onCard: e.target === e.currentTarget }, choices);
      if (!id) return;
      e.preventDefault();
      e.stopPropagation();
      onChoose(id);
    },
  };
}

/** The head line of a decision card, shared by both fronts' headers. */
export function DecisionHead({ text, children }: { text: string; children?: ComponentChildren }) {
  return (
    <>
      <b class="dec-h ell">{text}</b>
      {children}
    </>
  );
}

/** V0.one-decision: the small mark on the option the agent suggests, the same on both fronts. */
export function SuggestedMark() {
  return <span class="dec-sugg">suggested</span>;
}

/** V0.one-decision: a decision's default where a list shows it alone (an inbox row's Merge, the board's Merge all
 *  green): the same night primary as the card's. A merge cannot be undone, so these still ask in the Merge dialog,
 *  whose confirm looks unlike this approve (merge-ui.tsx). */
export function DecisionPrimary({ label, title, disabled, onClick, class: cls }: { label: string; title?: string; disabled?: boolean; onClick(e: MouseEvent): void; class?: string }) {
  return (
    <Button variant="primary" size="sm" class={cx("btn sm p dec-op", cls)} data-default="" title={title} disabled={disabled} onClick={onClick}>
      {label}
    </Button>
  );
}
