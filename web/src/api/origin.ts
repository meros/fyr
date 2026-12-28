// V0.round-measure: which screen an owner command came from, so the host's event log can tell an answer given in the
// Round from one given in the thread. A Round answer runs inside `fromRound` with the records it answers (its thread,
// and its goal for a goal's card); a command to one of them while that runs goes out with origin "round". It is a
// scope and not an argument because one answer reaches the host by several paths (the decision card's, the thread
// commands', the goal shell's), each shared with the thread's own screen.

const open = new Map<string, number>();

/** Runs `fn`, an answer the owner gave in the Round to the records `ids` (refs as the client holds them). */
export async function fromRound<T>(ids: readonly (string | null | undefined)[], fn: () => Promise<T>): Promise<T> {
  const keys = ids.filter((x): x is string => !!x);
  for (const k of keys) open.set(k, (open.get(k) ?? 0) + 1);
  try {
    return await fn();
  } finally {
    for (const k of keys) {
      const n = (open.get(k) ?? 1) - 1;
      if (n > 0) open.set(k, n);
      else open.delete(k);
    }
  }
}

/** What a page sends by itself (the thread's read mark) is never an answer. */
const NOT_ANSWERS = new Set(["thread.markSeen"]);

/** The origin of a command to `threadId` (or to the goal `args.id`): "round" while a Round answer to it runs. */
export function commandOrigin(action: string, threadId: string | undefined, args: Record<string, unknown> | undefined): "round" | undefined {
  if (!open.size || NOT_ANSWERS.has(action)) return undefined;
  const goal = action.startsWith("goal.") && typeof args?.id === "string" ? args.id : undefined;
  return (threadId && open.has(threadId)) || (goal && open.has(goal)) ? "round" : undefined;
}
