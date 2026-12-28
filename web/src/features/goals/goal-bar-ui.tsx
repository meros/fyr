// V0.goals-client: the small parts of a goal that the inbox draws, on both fronts: its bar and the inbox's switch.

import { useGoals } from "../../app/app-goals.tsx";
import { goalDoneText, type Goal, type InboxView } from "./goals.ts";
import { SegmentedControl, cx } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";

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

const VIEWS: readonly { value: InboxView; label: string }[] = [
  { value: "goals", label: "Grouped" },
  { value: "threads", label: "All threads" },
];

/** Grouped or All threads, over the list; nothing at all while there is no open workspace. */
export function InboxViewSwitch() {
  const { phone } = useFront();
  const { view, setView } = useGoals();
  if (!view) return null;
  return (
    <div class={cx("gswitch", phone && "phone")}>
      <SegmentedControl options={VIEWS} value={view} onChange={setView} label="What the inbox lists" />
    </div>
  );
}
