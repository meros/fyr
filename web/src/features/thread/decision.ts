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
import type { BriefShot, Decision, MergeBrief, MergeFacts, PullRequest, QuestionOption } from "../../state/types/thread.ts";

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

/** What GitHub says of the PR, as Fyr read it: "CI green · approved", or "". */
export function prWords(pr: Pick<PullRequest, "checks" | "review"> | null | undefined): string {
  return [ciWord(pr?.checks), reviewWord(pr?.review)].filter(Boolean).join(" · ");
}

/** The card's one head line: the label and, for a merge, what GitHub says of it ("Merge #4170 · CI green · approved").
 *  It replaces the header and the title line that repeated it ("Merge #4170 asked by this thread" over "Merge pull
 *  request #4170"); who asked moves into Details. */
export function decisionHead(v: Pick<ApprovalView, "label" | "effect">, pr?: Pick<PullRequest, "checks" | "review"> | null): string {
  const merge = v.effect?.details.action === "pr.merge";
  return [v.label, merge ? prWords(pr) : ""].filter(Boolean).join(" · ");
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

// V0.merge-brief: the merge card splits what Fyr knows (CI, review, the diff's size, kinds of files and sensitive paths,
// all read by Fyr) from what the agent says (its brief). The card's depth follows the agent's risk: low is one line
// over Merge; pictures come as before/after pairs; a high risk shows the hunks the agent named open, a lower one folded.

export type BriefDepth = "line" | "full";

export interface ShotPair {
  /** "desktop", "phone", a screen's name, or "" for shots the agent gave no pair */
  name: string;
  before?: BriefShot;
  after?: BriefShot;
  /** shots of the pair that are neither before nor after */
  other: BriefShot[];
}

export interface BriefView {
  /** what Fyr knows beyond the head line (which says CI and review): "4 files +120 −8 · UI, tests" */
  known: string;
  /** paths a reader looks at first (workflows, migrations, secrets), from Fyr's read */
  sensitive: string[];
  /** what the agent says; null when it gave no brief */
  says: null | {
    what: string;
    risk: "" | "low" | "medium" | "high";
    riskWhy: string;
    verified: string[];
    lookAt: { file: string; lines: string; why: string; hunk: string }[];
    pairs: ShotPair[];
    links: BriefShot[];
  };
  depth: BriefDepth;
  /** the named hunks start open (a high risk) */
  hunksOpen: boolean;
}

const KIND_WORD: Record<string, string> = { ui: "UI", tests: "tests", docs: "docs", migrations: "migrations", workflows: "workflows", deps: "dependencies", code: "code" };

/** "4 files +120 −8 · UI, tests", or "" when Fyr did not read the PR. */
export function factsLine(f: MergeFacts | undefined | null): string {
  if (!f) return "";
  const size = `${f.files}${f.more ? "+" : ""} ${f.files === 1 ? "file" : "files"} +${f.additions} −${f.deletions}`;
  const kinds = (f.kinds ?? []).map((k) => KIND_WORD[k] ?? k).join(", ");
  return [size, kinds].filter(Boolean).join(" · ");
}

/** The agent's shots as pairs: a before beside its after, by pair name, in the order the agent gave them. */
export function shotPairs(shots: readonly BriefShot[]): { pairs: ShotPair[]; links: BriefShot[] } {
  const pairs: ShotPair[] = [];
  const links: BriefShot[] = [];
  for (const s of shots) {
    if (!s.attachment) {
      links.push(s);
      continue;
    }
    const name = s.pair ?? "";
    let p = pairs.find((x) => x.name === name);
    if (!p) pairs.push((p = { name, other: [] }));
    const slot = s.label === "before" ? "before" : s.label === "after" ? "after" : "";
    if (slot && !p[slot]) p[slot] = s;
    else p.other.push(s);
  }
  return { pairs, links };
}

/** The merge card's brief, or null for a decision that is not a merge ask. */
export function briefView(d: Pick<Decision, "effect">): BriefView | null {
  const e = d.effect;
  if (!e || e.action !== "pr.merge") return null;
  const known = factsLine(e.facts);
  const b: MergeBrief | undefined = e.brief;
  const sensitive = e.facts?.sensitive ?? [];
  if (!b) return { known, sensitive, says: null, depth: "line", hunksOpen: false };
  const risk = b.risk ?? "";
  const { pairs, links } = shotPairs(b.evidence ?? []);
  const lookAt = (b.lookAt ?? []).map((l) => ({ file: l.file, lines: l.lines ?? "", why: l.why ?? "", hunk: l.hunk ?? "" }));
  // Low risk with nothing to look at is one line: the owner reads it and presses Merge.
  const full = risk !== "low" || pairs.length > 0 || lookAt.length > 0 || sensitive.length > 0;
  return {
    known,
    sensitive,
    says: { what: b.what ?? "", risk, riskWhy: b.riskWhy ?? "", verified: b.verified ?? [], lookAt, pairs, links },
    depth: full ? "full" : "line",
    hunksOpen: risk === "high",
  };
}

/** "Low risk: one component" / "High risk" / "". */
export function riskLine(risk: string, why: string): string {
  if (!risk) return "";
  return `${risk[0].toUpperCase()}${risk.slice(1)} risk${why ? `: ${why}` : ""}`;
}

/** "web/src/a.tsx:40-62" */
export function lookAtRef(l: { file: string; lines: string }): string {
  return l.lines ? `${l.file}:${l.lines}` : l.file;
}
