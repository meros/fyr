// V0.one-decision: what a decision offers, built once for every place that shows it (the thread's card on desktop and
// phone, an inbox row, the board). Pure: the markup is decision-ui.tsx's.
//
// The rule, after the Run card (the audit's best surface): a plain head line, the body, and the choices as one row of
// buttons. The safe default is the one night primary and the only choice Enter takes, and only while the card has
// the focus (U26: a card never takes the focus by itself). The other choices are secondary. A choice that cannot be
// undone and was marked so (a sensitive merge) has no default: its yes is red, unlike an approve, and Enter does
// nothing, so a key on its way elsewhere never merges it.

import type { ApprovalView } from "./approval-view.ts";
import { CHANGE, CHANGE_DESC } from "./decline.ts";
import type { PullRequest, QuestionOption } from "./types.ts";

export type ChoiceId = "yes" | "no" | "change";

export interface DecisionChoice {
  id: ChoiceId;
  label: string;
  /** what pressing it means: the button's title, and the line under it where there is no hover (the phone) */
  desc: string;
  /** the night primary: the safe default, the one Enter takes */
  primary: boolean;
  /** red: it cannot be undone and the agent marked it so; never the default */
  danger: boolean;
  /** the digit that presses it on the desktop (1, 2), "" for none */
  key: string;
}

/** The choices of an approval or effect card, the default first. A merge Fyr cannot do (V0.workflow-scope) has no yes
 *  here: its yes is GitHub's own Merge, a link the card draws apart. */
export function decisionChoices(v: Pick<ApprovalView, "yes" | "no" | "yesDesc" | "noDesc" | "change" | "github" | "effect">): DecisionChoice[] {
  const sensitive = !!v.effect?.sensitive;
  const out: DecisionChoice[] = [];
  if (!v.github) out.push({ id: "yes", label: v.yes, desc: v.yesDesc, primary: !sensitive, danger: sensitive, key: "1" });
  out.push({ id: "no", label: v.no, desc: v.noDesc, primary: false, danger: false, key: "2" });
  if (v.change) out.push({ id: "change", label: CHANGE, desc: CHANGE_DESC, primary: false, danger: false, key: "" });
  return out;
}

/** The choice Enter takes while the card has the focus, or null: none for a sensitive merge or a GitHub-only one. */
export function defaultChoice(choices: readonly DecisionChoice[]): DecisionChoice | null {
  return choices.find((c) => c.primary) ?? null;
}

/** What Enter on the card does: the default's id, or null when Enter is not the card's (it was not on the card itself,
 *  it repeats from a key held before, it composes text, or there is no default). A button or a field inside the card
 *  takes Enter itself. */
export function cardEnter(e: { key: string; repeat?: boolean; isComposing?: boolean; onCard: boolean }, choices: readonly DecisionChoice[]): ChoiceId | null {
  if (e.key !== "Enter" || e.repeat || e.isComposing || !e.onCard) return null;
  return defaultChoice(choices)?.id ?? null;
}

/** "CI green", "CI failing", "CI running", or "" when not known. */
function ciWord(checks: string | undefined): string {
  if (checks === "pass") return "CI green";
  if (checks === "fail") return "CI failing";
  if (checks === "pending") return "CI running";
  return "";
}

/** "approved", "changes requested", "review required", or "" when not known. */
function reviewWord(review: string | undefined): string {
  const r = (review ?? "").toUpperCase();
  if (r === "APPROVED") return "approved";
  if (r === "CHANGES_REQUESTED") return "changes requested";
  if (r === "REVIEW_REQUIRED") return "review required";
  return "";
}

/** The card's one head line: the label and, for a merge, what GitHub says of it ("Merge #4170 · CI green · approved").
 *  It replaces the header and the title line that repeated it ("Merge #4170 asked by this thread" over "Merge pull
 *  request #4170"); who asked moves into Details. */
export function decisionHead(v: Pick<ApprovalView, "label" | "effect">, pr?: Pick<PullRequest, "checks" | "review"> | null): string {
  const merge = v.effect?.details.action === "pr.merge";
  const parts = [v.label];
  if (merge && pr) parts.push(ciWord(pr.checks), reviewWord(pr.review));
  return parts.filter(Boolean).join(" · ");
}

/** The line under the head: a merge names the PR by its title only (the number is in the head), and says nothing when
 *  the title is not known; every other card keeps its question. */
export function decisionLead(v: Pick<ApprovalView, "title" | "effect">, pr?: Pick<PullRequest, "title"> | null): string {
  if (v.effect?.details.action !== "pr.merge") return v.title;
  const m = /^Merge pull request(?: #\d+)?: (.+)$/.exec(v.title);
  return m ? m[1] : (pr?.title ?? "");
}

const SUGGESTED = /\s*\((?:recommended|suggested)\)\s*$/i;

/** V0.one-decision: the option the agent suggests carries a small "suggested" mark. The ask tool's option has
 *  `recommended: true` for it; Claude's own AskUserQuestion marks it in the label, "… (Recommended)", which the tile
 *  shows without the suffix. The first option is not assumed: an agent may name no suggestion. */
export function optionLook(o: QuestionOption): { label: string; suggested: boolean } {
  const tagged = SUGGESTED.test(o.label);
  return { label: tagged ? o.label.replace(SUGGESTED, "") : o.label, suggested: !!o.recommended || tagged };
}

/** The lines of a command as the owner would run them: trimmed, blank lines and a leading sudo dropped, in order of
 *  text (a Run card as root runs the same lines with sudo's prompt). */
function commandLines(cmd: string): string[] {
  return cmd
    .split("\n")
    .map((l) => l.trim().replace(/^sudo\s+/, ""))
    .filter(Boolean)
    .sort();
}

/** V0.one-decision: a Copy-only command in the agent's message that a waiting Run card already holds (the same lines,
 *  sudo aside, in any order) is folded to one line that points at the card: the command was shown three times. */
export function sameAsRunCard(prose: string, waiting: readonly { command?: string }[]): boolean {
  const a = commandLines(prose).join("\n");
  return !!a && waiting.some((o) => commandLines(o.command ?? "").join("\n") === a);
}
