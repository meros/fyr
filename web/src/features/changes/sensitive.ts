// V0.sensitive-pr: a PR whose merge needs the owner's deliberate press, such as a promotion to production. The agent
// marks it on its merge ask (args.sensitive: the reason), or the PR has the GitHub label "sensitive"; the host sends
// the reason as the change's `sensitive`. Fyr never auto-merges it, Merge all green leaves it out, its card shows the
// reason on one line with a lock (V0.board-view: red is only for a failure), and every Merge of it asks first, on the desktop and the phone alike.

import type { MergeAsk } from "./pr.ts";
import type { Change } from "../../state/types/change.ts";
import type { Decision, Thread } from "../../state/types/thread.ts";

/** Why the merge decision d of thread t is sensitive, or "": the ask's own reason, else its change's. */
export function decisionSensitive(t: Pick<Thread, "changes"> | null | undefined, d: Decision): string {
  if (d.kind !== "effect" || d.effect?.action !== "pr.merge") return "";
  const args = (d.effect.args ?? {}) as Record<string, unknown>;
  if (typeof args.sensitive === "string" && args.sensitive.trim()) return args.sensitive.trim();
  const id = typeof args.change === "string" ? args.change : "";
  return t?.changes.find((c) => c.id === id)?.sensitive ?? "";
}

/** The line on a sensitive change's card. */
export const sensitiveLine = (why: string) => `Sensitive: ${why}. Fyr never merges it by itself.`;

/** V0.sensitive-done: the line under the reason: what the agent did for the precondition before it asked. */
export const doneLine = (done: string) => `Done first: ${done}`;

/** V0.sensitive-done: the done line of the merge decision d, or "". */
export function decisionDone(d: Decision): string {
  if (d.kind !== "effect" || d.effect?.action !== "pr.merge") return "";
  const v = ((d.effect.args ?? {}) as Record<string, unknown>).done;
  return typeof v === "string" ? v.trim() : "";
}

/** V0.dialogs-review: a sensitive merge asks first, in the Merge dialog (pr.ts `MergeAsk`: red, the reason on top,
 *  the focus on Cancel); a plain merge from a card's need strip or the agent's ask goes at once. `ask` resolves true when the
 *  merge started; `plain` runs the merge that does not ask. True when it went. */
export async function mergeAfterAsk(m: MergeAsk, ask: (a: MergeAsk) => Promise<boolean>, plain: () => Promise<boolean> | boolean): Promise<boolean> {
  return m.sensitive ? ask(m) : plain();
}

/** The change's reason, for the callers that hold a change. */
export const changeSensitive = (c: Pick<Change, "sensitive"> | null | undefined) => c?.sensitive ?? "";
