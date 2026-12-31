// V0.one-action-list (#452): what a thread offers, written once. The desktop's right-click menu, the thread header's ⋯
// menu and the phone's action sheets all render from threadActions(); one dispatch (runAction) runs a pick on either
// front. Whether an entry can be used is the host's word: a disabled entry carries the reason the host returned in
// `thread.unavailable` (the one action vocabulary of the Solid core). Pure: the thread in, the entries out.
import { settleLabel } from "../../ui/gesture.ts";
import type { Thread } from "../../state/types/thread.ts";
import { threadPrs } from "./offers.ts";
import type { Goal } from "../goals/goals.ts";

export type Front = "desktop" | "phone";

/** Where the actions are asked for: a row in the list (the context menu, the phone's peek sheet), or the open thread
 *  (the header's ⋯ menu, the phone's thread sheet). */
export type Where = "row" | "thread";

export type ActionId =
  | "open"
  | "retry"
  | "pin"
  | "unpin"
  | "settle"
  | "unsettle"
  | "settleWhenDone"
  | "hold"
  | "resume"
  | "snooze"
  | "unsnooze"
  | "markSeen"
  | "markUnseen"
  | "archive"
  | "unarchive"
  | "project"
  | "liveView"
  | "handover"
  | "regenTitle"
  | "interrupt"
  | "dismissPR"
  | "details"
  | "select"
  | "copyLink"
  | "makeGoal"
  | "openGoal"
  | "leaveGoal";

/** A sheet the action opens: a dialog on the desktop, a sheet on the phone. */
type SheetId = "snooze" | "project" | "handover" | "details" | "goal";

export type ThreadAction = {
  id: ActionId;
  label: string;
  /** what the entry does, for its tooltip (desktop) or second line (phone) */
  hint?: string;
  /** the desktop's key for it; the phone has no keyboard and does not show it */
  key?: string;
  /** the host's reason it cannot be used now */
  disabled?: string;
  /** entries of one group sit together; a menu draws a line between groups. `end` is last on every surface: what
   *  takes the thread away (Archive) stands apart from Mark seen and the rest, at the bottom. */
  group: "open" | "state" | "thread" | "link" | "end";
  /** Offered on one front only, and why (CLAUDE.md: a difference between the fronts says its reason). */
  only?: { front: Front; why: string };
  /** V0.calm-5x: rare/secondary actions fold behind a "More…" toggle inside menus and sheets so everyday actions stay short. */
  secondary?: true;
} & (
  | { kind: "command"; command: string; args?: Record<string, unknown> }
  | { kind: "sheet"; sheet: SheetId; command?: string }
  | { kind: "navigate" }
  | { kind: "copy" }
  | { kind: "select" }
  /** V0.goals-client: the goal the thread is in, through the front's `own` handler */
  | { kind: "goal" }
);

/** V0.189: the one seen/unseen entry of a thread, on both fronts: Mark seen while it is unread (or in Needs you, as
 *  before), else Mark unseen. The host sends an unread thread in section "seen", so the state decides. */
export function seenToggle(t: Thread): { id: "markSeen" | "markUnseen"; action: "thread.markSeen" | "thread.markUnseen"; label: string; key?: string } {
  return t.attention.state === "done" || t.attention.section === "needs"
    ? { id: "markSeen", action: "thread.markSeen", label: "Mark seen" }
    : { id: "markUnseen", action: "thread.markUnseen", label: "Mark unseen", key: "u" };
}

/** V0.203: what "settle when done" waits for, in the words both fronts show. */
export const SETTLE_DONE_HINT = "Once no run is live, nothing waits for you and no PR or branch is still open";
export const SETTLE_DONE_TOAST = "Settles when done";

/** V0.203: the one "settle when done" entry of a thread, on both fronts: it arms the wait, or cancels it when armed. */
export function settleDoneEntry(t: Pick<Thread, "settleWhenDone">): { id: "settleWhenDone"; action: "thread.settleWhenDone" | "thread.unsettle"; label: string } {
  return t.settleWhenDone
    ? { id: "settleWhenDone", action: "thread.unsettle", label: "Cancel settle when done" }
    : { id: "settleWhenDone", action: "thread.settleWhenDone", label: "Settle when done" };
}

/** V0.203: the toast after a settle of one thread, on both fronts; undefined keeps the usual undo label. */
export function settleToast(t: Pick<Thread, "running"> | undefined): string | undefined {
  return t?.running ? "Settled; run stopped" : undefined;
}

/** The options of a `thread.settle` run of one thread, on both fronts: its toast label (undefined keeps the usual undo one). */
export function settleRun(t: Pick<Thread, "running"> | undefined): { label: () => string } | undefined {
  const label = settleToast(t);
  return label ? { label: () => label } : undefined;
}

/** The link Copy link copies. */
function threadLink(origin: string, id: string): string {
  return `${origin}/?open=${id}`;
}

/** Every action the thread offers here, in menu order, each with the host's reason when it cannot be used. The
 *  entries offered on one front only say so in `only`; actionsFor() gives one front's list. */
export function threadActions(t: Thread, where: Where, goal?: Goal): ThreadAction[] {
  const why = (command: string) => t.unavailable?.[command];
  const cmd = (id: ActionId, command: string, label: string, group: ThreadAction["group"], o: { key?: string; hint?: string; args?: Record<string, unknown>; secondary?: true } = {}): ThreadAction => {
    const d = why(command);
    return { id, kind: "command", command, label, group, ...(o.args ? { args: o.args } : {}), ...(o.key ? { key: o.key } : {}), ...(o.hint ? { hint: o.hint } : {}), ...(o.secondary ? { secondary: true } : {}), ...(d ? { disabled: d } : {}) };
  };
  const settled = !!t.settledAt || t.attention.state === "settled";
  const archived = !!t.archivedAt || t.attention.state === "archived";
  const snoozed = t.attention.state === "snoozed";
  const mark = seenToggle(t);
  const done = settleDoneEntry(t);
  const out: ThreadAction[] = [];
  // The open thread is already open.
  if (where === "row") out.push({ id: "open", kind: "navigate", label: "Open", key: "↵", group: "open" });
  if (t.attention.state === "failed") out.push(cmd("retry", "thread.retry", "Retry", "state", { key: "r" }));
  out.push(t.pinnedAt ? cmd("unpin", "thread.unpin", "Unpin", "state") : cmd("pin", "thread.pin", "Pin", "state", { hint: "Keep it on top of the list" })); // V0.104
  if (settled) out.push(cmd("unsettle", "thread.unsettle", "Unsettle", "state"));
  else {
    out.push(cmd("settle", "thread.settle", settleLabel(t), "state", { key: "e", hint: t.running ? "Settle now and stop the run" : "Settle now" }));
    out.push(cmd("settleWhenDone", done.action, done.label, "state", t.settleWhenDone ? {} : { hint: SETTLE_DONE_HINT, secondary: true }));
  }
  // V0.hold-and-stopped: both fronts. The owner's hold ends only by the owner.
  if (t.hold) out.push(cmd("resume", "thread.resume", "Resume", "state", { hint: "End the hold; the agent goes on" }));
  else if (!settled && !archived) out.push(cmd("hold", "thread.hold", "Put on hold", "state", { hint: "The agent stops and starts nothing until you resume it", secondary: true }));
  if (snoozed) out.push(cmd("unsnooze", "thread.unsnooze", "Unsnooze", "state"));
  else {
    const d = why("thread.snooze");
    out.push({ id: "snooze", kind: "sheet", sheet: "snooze", command: "thread.snooze", label: "Snooze…", key: "s", group: "state", ...(d ? { disabled: d } : {}) });
  }
  out.push(cmd(mark.id, mark.action, mark.label, "state", { ...(mark.key ? { key: mark.key } : {}), secondary: true }));
  out.push({ id: "project", kind: "sheet", sheet: "project", command: "thread.setProject", label: "Project…", key: "p", group: "thread", ...(why("thread.setProject") ? { disabled: why("thread.setProject") } : {}) });
  out.push(cmd("liveView", "thread.setView", t.liveView ? "Turn off live view" : "Turn on live view", "thread", { args: { on: !t.liveView }, hint: "The agent keeps its state pinned on top", secondary: true }));
  // V0.goals-client, V0.workspace-ux: the owner makes, joins and leaves a workspace; a thread that only started others is never in one by itself.
  if (goal) out.push({ id: "openGoal", kind: "goal", label: "Open its workspace", hint: goal.title, group: "thread" });
  if (goal && !goal.finishedAt) {
    if (goal.lead !== t.id) out.push({ id: "leaveGoal", kind: "goal", label: "Take out of workspace", group: "thread", secondary: true });
  } else out.push({ id: "makeGoal", kind: "sheet", sheet: "goal", label: "Make it a workspace…", hint: "One row for it and the threads you pick", group: "thread", secondary: true });
  {
    // V0.runs-on-sheet: one entry for the model, effort, provider and host. It opens while a run is live too: the model
    // and effort can change then, and the sheet says why the provider has to wait.
    const d = why("thread.setModel");
    out.push({ id: "handover", kind: "sheet", sheet: "handover", command: "thread.setModel", label: "Change model or provider…", hint: "Another model, effort, provider or host for this thread", group: "thread", ...(d ? { disabled: d } : {}) });
  }
  out.push(cmd("regenTitle", "thread.regenerateTitle", "Regenerate title", "thread", { hint: "Name the thread from its conversation so far", secondary: true })); // V0.108
  if (t.running || !!t.starting) out.push(cmd("interrupt", "thread.interrupt", "Stop run", "thread", { key: "Esc", secondary: true }));
  const allPrs = threadPrs(t);
  const donePr = allPrs.find((p) => p.state === "MERGED" || p.state === "CLOSED" || p.state === "MISSING");
  if (donePr) {
    const label = allPrs.length > 1 ? `Dismiss PR #${donePr.number}` : "Dismiss PR";
    out.push(cmd("dismissPR", "thread.dismissPR", label, "thread", { args: { pr: donePr.url }, secondary: true }));
  }
  if (where === "thread")
    out.push({ id: "details", kind: "sheet", sheet: "details", label: "Details", group: "thread", only: { front: "phone", why: "the desktop's header line opens the details in place, one click from the pointer (V0.quiet-header); the phone's ⋯ sheet lists them too, a thumb's reach from the sheet the owner is in" } });
  if (where === "row")
    out.push({ id: "select", kind: "select", label: "Select", group: "thread", only: { front: "phone", why: "the desktop picks rows with x or a ⌘/⇧-click; the phone has no keyboard or modifier keys, so its sheet starts a selection" } });
  out.push({ id: "copyLink", kind: "copy", label: "Copy link", group: "link", secondary: true });
  out.push(archived ? cmd("unarchive", "thread.unarchive", "Unarchive", "end", { secondary: true }) : cmd("archive", "thread.archive", "Archive", "end", { key: "#", secondary: true }));
  return out;
}

/** The actions one front shows here. */
export function actionsFor(front: Front, t: Thread, where: Where, goal?: Goal): ThreadAction[] {
  return threadActions(t, where, goal).filter((a) => !a.only || a.only.front === front);
}

/** V0.calm-5x: the desktop thread header shows at most one primary button beside ⋯ (Retry when failed, else Settle
 *  when not settled); Pin and Snooze move into ⋯ while keeping their keyboard shortcuts (s, e, r). */
export function deskHeaderButtons(t: Pick<Thread, "attention" | "settledAt">): readonly ActionId[] {
  if (t.attention.state === "failed") return ["retry"];
  const settled = !!t.settledAt || t.attention.state === "settled";
  return settled ? [] : ["settle"];
}

/** The set of action ids that can appear as the desktop thread header's primary button. */
export const DESK_HEADER_BUTTONS: readonly ActionId[] = ["retry", "settle"];

/** The desktop header's ⋯ menu: the open thread's actions that are not currently shown as the header's primary button. */
export function deskThreadMenu(t: Thread, goal?: Goal): ThreadAction[] {
  const header = deskHeaderButtons(t);
  return actionsFor("desktop", t, "thread", goal).filter((a) => !header.includes(a.id));
}

/** The key a menu shows beside an entry: only one the menu itself acts on while it is open (menu.ts `entryForKey`). Enter
 *  and Esc are the menu's own keys there (Enter takes the focused entry, Esc closes the menu), so "↵" and "Esc" are
 *  not shown: a hint for a key that does something else would lie. */
export function menuKey(a: Pick<ThreadAction, "key" | "disabled">): string | undefined {
  return a.key && a.key.length === 1 && a.key !== "↵" && !a.disabled ? a.key : undefined;
}

/** The list as its groups, in order: what a surface draws a line between (a menu's separator, the phone sheet's rule). */
export function actionGroups<T extends Pick<ThreadAction, "group">>(items: readonly T[]): T[][] {
  const out: T[][] = [];
  items.forEach((a, i) => {
    if (i && items[i - 1].group === a.group) out[out.length - 1].push(a);
    else out.push([a]);
  });
  return out;
}

/** How a front carries out a pick. `own` takes the actions whose front does more than send the command (a settle
 *  leaves the thread, a mark unseen keeps the open thread unread, a settle names a stopped run in its toast). */
export interface ActionHandlers {
  command(command: string, id: string, args?: Record<string, unknown>): void;
  sheet(sheet: SheetId, id: string): void;
  navigate(id: string): void;
  copy(text: string): void;
  select?(id: string): void;
  own?: Partial<Record<ActionId, (id: string) => void>>;
}

/** The one dispatch of a thread action, on both fronts. A disabled entry does nothing. */
export function runAction(a: ThreadAction, id: string, h: ActionHandlers, origin = ""): void {
  if (a.disabled) return;
  const own = h.own?.[a.id];
  if (own) return own(id);
  switch (a.kind) {
    case "command":
      return h.command(a.command, id, a.args);
    case "sheet":
      return h.sheet(a.sheet, id);
    case "navigate":
      return h.navigate(id);
    case "copy":
      return h.copy(threadLink(origin, id));
    case "select":
      return h.select?.(id);
    case "goal":
      return; // `own` carries it out
  }
}
