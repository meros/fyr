// V0.goals-client: the small part of a goal that the inbox draws, on both fronts: its bar.

import { goalDoneText, type Goal } from "./goals.ts";
import { cx } from "../../ui/index.ts";

/** One segment per point, in the list's order: done, moving, the owner's, not started. V0.goal-progress: a segment fills
 *  by the changes behind its point that landed, so days of work show before a point is done. The words beside it and on
 *  the page say the same, so it is decoration to a screen reader. */
export function GoalBar({ g }: { g: Goal }) {
  return (
    <span class="gbar" title={goalDoneText(g)} aria-hidden="true">
      {g.points.length ? g.points.map((p) => <i key={p.id} class={cx(p.state, p.state !== "done" && p.landed > 0 && "part")} style={p.state !== "done" && p.landed > 0 ? { "--p": `${Math.min(90, Math.round((100 * p.landed) / Math.max(p.work, 1)))}%` } : undefined} />) : <i />}
    </span>
  );
}
