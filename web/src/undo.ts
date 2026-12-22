// Undo of deferred actions (settle, archive, snooze): the entry the toast shows and the commands that undo it. Pure.

/** The desktop's Undo toast. Longer than the phone's PHONE_UNDO_MS (mobile.ts): a pointer has farther to travel. */
export const UNDO_MS = 6000;

type UndoKind = "settle" | "archive" | "snooze";

export interface UndoEntry {
  kind: UndoKind;
  threadIds: string[];
  at: number;
  label: string;
  /** V0.project-archive: an undo that is not a thread command (a project's Unarchive); the error, or null */
  run?: () => Promise<string | null>;
}

const INVERSE: Record<UndoKind, string> = {
  settle: "thread.unsettle",
  archive: "thread.unarchive",
  snooze: "thread.unsnooze",
};

export function undoKindOf(action: string): UndoKind | null {
  if (action === "thread.settle" || action === "thread.settleWhenDone") return "settle";
  if (action === "thread.archive") return "archive";
  if (action === "thread.snooze" || action === "thread.snoozeWhenDone" || action === "thread.snoozeUntilWait") return "snooze";
  return null;
}

/** The toast's verb for an undoable action. */
export function undoVerb(kind: UndoKind): string {
  return kind === "settle" ? "Settled" : kind === "archive" ? "Archived" : "Snoozed";
}

export function recordUndo(kind: UndoKind, threadIds: string[], now: number, label?: string): UndoEntry {
  const n = threadIds.length;
  const verb = undoVerb(kind);
  return { kind, threadIds, at: now, label: label ?? (n === 1 ? verb : `${verb} ${n} threads`) };
}

export function undoLive(u: UndoEntry | null, now: number, windowMs = UNDO_MS): boolean {
  return !!u && now - u.at < windowMs;
}

interface PlannedCommand {
  action: string;
  threadId?: string;
  args?: Record<string, unknown>;
}

/** The commands that undo the entry, or null when there is nothing to undo or the window has passed. */
export function undoCommands(u: UndoEntry | null, now: number, windowMs = UNDO_MS): PlannedCommand[] | null {
  if (!u || !undoLive(u, now, windowMs)) return null;
  return u.threadIds.map((id) => ({ action: INVERSE[u.kind], threadId: id }));
}
