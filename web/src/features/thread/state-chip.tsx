// V0.thread-claims: the state chip of a thread's header, one component on desktop and phone. It says the row's word
// ("Merge", "1 question", "Failed", "Waiting", "Finished"), not the state's code name ("Blocked", "Asking", "Done"), and
// its icon moves only while the thread's state is working: a run that waits for the owner's answer is not shown as moving.
// V0.state-glyphs: the icon says what the thread does or waits for (thinking, a command, CI, a timer).
import { ThreadIcon, stateClass } from "../../ui/icons.tsx";
import { stateChip } from "../inbox/rows.ts";
import type { Thread } from "../../state/types/thread.ts";
import { useFront } from "../../app/front.ts";

export function StateChip({ t }: { t: Thread }) {
  const { phone } = useFront();
  const st = t.attention.state;
  const c = stateChip(t);
  // Phone: no title, there is no hover; the chips open Details, whose State row has the whole line.
  return (
    <span class={`${phone ? "m-chip" : "chip"} st ${stateClass(st)}`} title={phone ? undefined : c.why || c.word} data-state={st}>
      {/* V0.state-glyphs: the glyph moves by itself while the thread works (glyphs.css), so the wrapper no longer spins */}
      <span class="icw">
        <ThreadIcon t={t} size={14} />
      </span>
      <span class="stw">{c.word}</span>
    </span>
  );
}
