// V0.ui-responsiveness: pure clock-equality helper for memoized inbox rows (desktop and phone).

import { relTime, whenLabel } from "../../ui/format.ts";
import { wakeChip } from "../thread/offers.ts";
import { snoozeLine } from "../snooze-quiet/snooze.ts";
import { groupTasks, workingLine } from "../thread/tasks.ts";
import type { Thread } from "../../state/types/thread.ts";

/** True when a 15 s clock tick produces the exact same rendered time strings for this row, so memoized inbox rows skip
 *  re-rendering across ticks unless their visible age, snooze, wake, working duration, or active load timer changed. */
export function rowClockEqual(t: Thread, density: "needs" | "compact", prevNow: number, nextNow: number, hasTimedLoad = false): boolean {
  if (prevNow === nextNow) return true;
  if (t.goal) return relTime(t.activityAt ?? t.updatedAt, prevNow) === relTime(t.activityAt ?? t.updatedAt, nextNow);
  if (hasTimedLoad) return false;
  if (t.wakes?.length) {
    const a = wakeChip(t, prevNow);
    const b = wakeChip(t, nextNow);
    if (a?.text !== b?.text || a?.title !== b?.title) return false;
  }
  if (density === "needs") {
    const at = t.activityAt ?? t.updatedAt;
    return relTime(at, prevNow) === relTime(at, nextNow);
  }
  if (t.attention.section === "working") {
    if (workingLine(t, prevNow) !== workingLine(t, nextNow)) return false;
    const firstTask = t.runStartedAt
      ? undefined
      : groupTasks(t.tasks)
          .running.map((x) => x.startedAt)
          .filter(Boolean)
          .sort()[0];
    const start = t.runStartedAt ?? firstTask;
    return relTime(start, prevNow) === relTime(start, nextNow);
  }
  if (t.attention.state === "snoozed" && snoozeLine(t, prevNow) !== snoozeLine(t, nextNow)) return false;
  const at = t.activityAt ?? t.updatedAt;
  return whenLabel(at, prevNow) === whenLabel(at, nextNow);
}
