// V0.decline-reason: a merge ask's decline says why. Not yet: the agent waits for the owner or a new head and does
// not ask why. Change…: one line of text the agent acts on before it asks again. Both fronts (desktop card, phone card,
// the change card's need line) take their words and the command args from here.

/** the decline of a merge ask, as the host takes it on `thread.answer` */
export type DeclineReason = "notyet" | "change";

export const NOT_YET = "Not yet";
export const CHANGE = "Change…";
export const NOT_YET_DESC = "The agent waits for you or a new head, and does not ask why.";
export const CHANGE_DESC = "Say in one line what to change; the agent does it and asks again.";
export const CHANGE_PLACEHOLDER = "What to change before the merge";

/** Whether an ask's decline offers Not yet and Change… (a merge ask). */
export const declinesWithReason = (action: string | undefined) => action === "pr.merge";

/** The `thread.answer` args of a no: a merge ask carries Not yet, or Change and its line. */
export function declineArgs(decisionId: string, action: string | undefined, change?: string): Record<string, unknown> {
  const args: Record<string, unknown> = { decisionId, allow: false };
  if (!declinesWithReason(action)) return args;
  const text = (change ?? "").trim();
  return text ? { ...args, reason: "change", text } : { ...args, reason: "notyet" };
}
