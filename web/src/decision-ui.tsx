// V0.one-decision, Decision 0049 Pillar 4: the decision action row built on ui/ActionRow for both fronts:
// the thread's merge ask, approval and effect cards. The safe default is primary; the rest are secondary;
// a sensitive yes is danger and is no default. Enter on the card takes the default only while the card has
// the focus (decision.ts cardEnter): the card never takes the focus by itself (SPEC U26).

import { createContext, type ComponentChildren } from "preact";
import { useContext, useState } from "preact/hooks";
import { cardEnter, type ChoiceId, type DecisionChoice } from "./decision.ts";
import type { GitHubMerge } from "./workflow-scope.ts";
import { ActionRow, Button, cx, type ActionChangeLine, type ActionItem, type ActionRuleOffer } from "./ui/index.ts";

/** True while an answer or cancel command for the open thread's decision is in flight (shared by desktop and phone). */
export const DecisionPendingContext = createContext<boolean>(false);

/** V0.round: set around a card that stands in a round, not in its thread. The card is the same one; it then leads with
 *  what a merge does, names its digits, carries its own answer field (there is no composer), and its "Not now" says
 *  what it does, since Not now is the round's own word. `onChanges` opens the thread's changes. */
export const RoundPlaceContext = createContext<{ onChanges(): void } | null>(null);

/** Decision choices routed through the generalized ui/ActionRow (primary, secondary, danger, githubMerge + Check now,
 *  optional ruleOffer, optional ChangeLine, busy state, and phone touch notes). */
export function DecisionActions({
  choices,
  github,
  open,
  phone,
  busy: busyProp,
  ruleOffer,
  changeLine,
  onChoose,
  onRefresh,
}: {
  choices: readonly DecisionChoice[];
  github?: GitHubMerge | null;
  open?: ChoiceId | null;
  phone?: boolean;
  busy?: boolean | ChoiceId | null;
  ruleOffer?: ActionRuleOffer | null;
  changeLine?: ActionChangeLine | null;
  onChoose(id: ChoiceId): void;
  onRefresh?(change: string): void;
}) {
  const ctxBusy = useContext(DecisionPendingContext);
  const inRound = !!useContext(RoundPlaceContext);
  const busy = busyProp !== undefined && busyProp !== null ? !!busyProp : ctxBusy;
  const [picked, setPicked] = useState<ChoiceId | null>(null);
  const activeChoice = typeof busyProp === "string" ? busyProp : picked;
  const choose = (id: ChoiceId) => {
    if (busy) return;
    if (id !== "change") setPicked(id);
    onChoose(id);
  };
  const actions: ActionItem[] = choices.map((c) => {
    const digit = inRound ? c.key || "3" : undefined;
    return {
      id: c.id,
      kind: c.danger ? "danger" : c.primary ? "primary" : "secondary",
      label: inRound && c.label === "Not now" ? "Decline" : c.label,
      desc: c.desc,
      kbd: digit ?? (c.key ? (c.primary ? `${c.key} ↵` : c.key) : undefined),
      loading: busy && activeChoice === c.id,
      class: cx("dec-op", c.id === "change" && "decl-op", open === c.id && "on"),
      dataChoice: c.id,
      dataDefault: c.primary,
      dataKey: digit,
      expanded: c.id === "change" ? open === "change" : undefined,
      onClick: () => choose(c.id),
    };
  });
  return (
    <ActionRow
      actions={actions}
      githubMerge={github}
      onRefresh={onRefresh}
      ruleOffer={ruleOffer}
      changeLine={changeLine}
      busy={busy}
      phone={phone}
      class="dec"
      rowClass="runc-b dec-b"
    />
  );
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
