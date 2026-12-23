// V0.goals-client: the small parts of a goal that the inbox draws, on both fronts: its bar and the inbox's switch.

import { useGoals } from "../../app/app-goals.tsx";
import { goalDoneText, type Goal, type InboxView } from "./goals.ts";
import { SegmentedControl, cx } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";

/** One segment per point, in the list's order: done, moving, the owner's, not started. The words beside it say the
 *  same, so it is decoration to a screen reader. */
export function GoalBar({ g }: { g: Goal }) {
  return (
    <span class="gbar" title={goalDoneText(g)} aria-hidden="true">
      {g.points.length ? g.points.map((p) => <i key={p.id} class={p.state} />) : <i />}
    </span>
  );
}

const VIEWS: readonly { value: InboxView; label: string }[] = [
  { value: "goals", label: "Goals" },
  { value: "threads", label: "All threads" },
];

/** Goals or All threads, over the list; nothing at all while there is no open goal. */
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
