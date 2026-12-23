import { firstLine } from "../../ui/format.ts";

/** V0.thread-milestones: what happened to the thread's work, as one line each in its log: a merge asked,
 *  merged or refused, the owner's choice on a question card, and the facts Fyr told the agent (merged,
 *  reached a stage, CI or a review moved). These lines are outcomes: they never fold into the agent's work. */
export type Milestone = { line: string; tone: "ok" | "fail" | "info"; full?: string };

type Data = Record<string, unknown> | undefined;

const str = (v: unknown): string => (typeof v === "string" ? v : "");

/** "PR #14480" from an effect's args (its pr URL), or "the PR". */
export function prName(args: unknown): string {
  const a = (args ?? {}) as Record<string, unknown>;
  const m = /\/pull\/(\d+)/.exec(str(a.pr));
  return m ? `PR #${m[1]}` : "the PR";
}

function titled(args: unknown): string {
  const t = str(((args ?? {}) as Record<string, unknown>).title);
  return t ? ` · ${firstLine(t, 80)}` : "";
}

/** The change an effect's args name, or "". */
export function changeOf(args: unknown): string {
  return str(((args ?? {}) as Record<string, unknown>).change);
}

/** A merge's result (effect.result with action pr.merge), whoever pressed it. `auto`: Fyr approved the ask itself. */
export function mergeResult(d: Data, auto: boolean): Milestone {
  const pr = prName(d?.args);
  const text = str(d?.text).trim();
  if (d?.declined) return { line: `You did not merge ${pr}: ${firstLine(text, 90) || "declined"}`, tone: "info", full: text };
  if (!d?.ok) return { line: `Merging ${pr} failed${text ? `: ${firstLine(text, 90)}` : ""}`, tone: "fail", full: str(d?.output) || text };
  const next = str(d?.then) ? ` · the agent checks it on ${str(d?.then)} next` : d?.settles ? " · the thread settles once it lands" : "";
  return { line: `Merged ${pr}${auto ? " (auto-merge)" : ""}${titled(d?.args)}${next}`, tone: "ok", full: str(d?.output) || text || undefined };
}

/** A merge ask the owner now sees (decision.opened for pr.merge); null for any other decision. */
export function mergeAsked(d: Data): Milestone | null {
  const dec = (d?.decision ?? {}) as Record<string, unknown>;
  const fx = (dec.effect ?? {}) as Record<string, unknown>;
  if (fx.action !== "pr.merge") return null;
  const brief = (dec.brief ?? {}) as Record<string, unknown>;
  return { line: `Asked you to merge ${prName(fx.args)}${titled(fx.args)}`, tone: "info", full: str(brief.what) || undefined };
}

/** V0.goal-rules: what a goal's rule did to this thread, so the owner sees who settled or restarted it. */
export function goalActed(type: "goal.settled" | "goal.restarted", d: Data): Milestone {
  const goal = firstLine(str(d?.title), 80) || "Untitled";
  if (type === "goal.settled") return { line: `Settled by the rule of the goal “${goal}”`, tone: "ok", full: str(d?.why) ? `The agent said: ${str(d?.why)}` : undefined };
  return { line: `Restarted once by the rule of the goal “${goal}”`, tone: "info", full: str(d?.message) ? `How the run stopped: ${str(d?.message)}` : undefined };
}

/** The owner's choices on a question card: "You chose: A · B". The answer is "question → choice" a line;
 *  a skipped question is left out. */
export function choices(answer: string): Milestone {
  const picked = answer
    .split("\n")
    .map((l) => {
      const i = l.lastIndexOf(" → ");
      return i >= 0 ? l.slice(i + 3).trim() : "";
    })
    .filter((a) => a && a !== "(skipped)");
  return { line: picked.length ? `You chose: ${picked.map((a) => firstLine(a, 60)).join(" · ")}` : `Answered: ${firstLine(answer, 90)}`, tone: "ok", full: answer };
}

/** A fact Fyr told the agent (the host's milestone event): "PR #12: merged", "Deploy to dev on PR #12: succeeded". */
export function fact(d: Data): Milestone {
  return { line: str(d?.text), tone: d?.ok === false ? "fail" : "ok" };
}
