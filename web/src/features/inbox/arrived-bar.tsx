import { type AnswerMove, arrivalText } from "./arrived.ts";
import { NoticeBar } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";
import { CheckIcon, Chevron } from "../../ui/Glyphs.tsx";

/** V0.arrived-from: the bar under a thread's header after an answer moved the owner here, built on ui/NoticeBar.
 *  The same on desktop and phone; the phone's buttons are 44 px for touch (the .m class). */
export function ArrivedBar({ a, onBack, onDismiss }: { a: AnswerMove; onBack(): void; onDismiss(): void }) {
  const { phone } = useFront();
  const x = arrivalText(a);
  return (
    <NoticeBar
      tone="info"
      class="arrived"
      textClass="arr-tx"
      icon={
        <span class="arr-ic" aria-hidden="true">
          <CheckIcon />
        </span>
      }
      summary={
        <>
          <b class="ell">{x.done}</b>
          <span class="ell">{x.more}</span>
        </>
      }
      actions={
        <button type="button" class="arr-back" onClick={onBack} title={phone ? undefined : "Back to the thread you answered (Alt+←)"}>
          <Chevron back /> Back
        </button>
      }
      onDismiss={onDismiss}
      dismissLabel="Hide"
      dismissClass="arr-x"
    />
  );
}
