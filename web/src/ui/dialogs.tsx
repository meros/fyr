// New thread and the snooze choices.

import { useEffect, useRef, useState } from "preact/hooks";
import { arrowRow, customProblem, customStart, customUntil, fieldTime, SNOOZE_CUSTOM_FIELD, SNOOZE_CUSTOM_KEY, SNOOZE_CUSTOM_LABEL, type SnoozeChoice } from "../features/snooze-quiet/snooze.ts";
import { useBackLayer } from "../app/back-layer.ts";
import { isTextTarget } from "../app/app-util.tsx";
import { NewThreadFormView, type NewThreadFormViewProps } from "../features/new-thread/new-thread-view.tsx";
import { Button } from "./index.ts";
import { Overlay } from "./Overlay.tsx";
import { Item } from "../phone/sheet-item.tsx";
import { useFront } from "../app/front.ts";

/** Decision 0049 (Pillar 5.2): Desktop New thread dialog backed by the shared flat NewThreadFormView. */
export function NewThreadDialog(p: Omit<NewThreadFormViewProps, "phone">) {
  return <NewThreadFormView {...p} />;
}

/** V0.dialogs-review (15): a date and time of the owner's own, the last choice of the snooze list on both fronts.
 *  It starts on tomorrow morning and takes no time before now; why its button is off is text under the field. Esc
 *  (desktop) and Back (phone) fold the field back to its row before they close the dialog (`onFold`). The phone
 *  differs in the classes (a 52 px field and button for a finger), and its field is not focused on open: that would
 *  raise the system's picker at once. */
export function SnoozeCustom({ onPick, onFold }: { onPick(c: Pick<SnoozeChoice, "until">): void; onFold(): void }) {
  const { phone } = useFront();
  const [val, setVal] = useState(() => fieldTime(customStart(new Date())));
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!phone) field.current?.focus();
  }, [phone]);
  // The phone's Back folds the field: it is a layer over the Snooze sheet (back-layer.ts). The desktop's Esc is the
  // dialog's own key handler (SnoozeOverlay).
  useBackLayer(!!phone, onFold);
  const until = customUntil(val, new Date());
  const why = customProblem(val, new Date());
  const go = () => until && onPick({ until });
  return (
    <div class={phone ? "m-customw" : "snzw"}>
      <span class="snzl">{SNOOZE_CUSTOM_FIELD}</span>
      <div class={phone ? "m-custom" : "snzc"}>
        <input
          ref={field}
          type="datetime-local"
          value={val}
          min={fieldTime(new Date())}
          onInput={(e) => setVal((e.target as HTMLInputElement).value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") (e.preventDefault(), go());
          }}
          aria-label="Snooze until"
          aria-invalid={!until}
        />
        <Button variant="primary" class={phone ? "m-bt p" : "btn p"} disabled={!until} onClick={go}>
          Snooze
        </Button>
      </div>
      {why && (
        <p class="snzy" role="alert">
          {why}
        </p>
      )}
    </div>
  );
}

/** The snooze choices of both fronts, in one overlay (a dialog on the desktop, a sheet on the phone). The desktop's rows
 *  name their keys and the arrows walk them; the phone's are 52 px rows for a finger with the time at their end and no
 *  keys (no keyboard). */
export function SnoozeOverlay(p: { presets: SnoozeChoice[]; count: number; /** the one thread's title, under the dialog's own */ title?: string; onPick(p: Pick<SnoozeChoice, "until" | "done" | "ids">): void; onClose(): void }) {
  const { phone } = useFront();
  const [custom, setCustom] = useState(false);
  const menu = useRef<HTMLDivElement>(null);
  const rows = () => [...(menu.current?.querySelectorAll<HTMLElement>("button.mi:not(:disabled)") ?? [])];
  const fold = () => {
    setCustom(false);
    // the focus goes back to the row that opened the field (it is the last row again after this render)
    if (!phone) setTimeout(() => rows().at(-1)?.focus(), 0);
  };
  // The digits are the app's (app-keyboard.tsx); here the arrows walk the choices (the focus starts on the first,
  // V0.dialogs-review (10)), `t` opens the date and time, and Esc folds it back before it closes the dialog.
  const onKey = (e: KeyboardEvent) => {
    if (e.key === "Escape" && custom && !e.defaultPrevented) {
      e.preventDefault();
      e.stopPropagation();
      return fold();
    }
    if (isTextTarget(e.target)) return;
    if (e.key === SNOOZE_CUSTOM_KEY && !custom) {
      e.preventDefault();
      return setCustom(true);
    }
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    const list = rows();
    list[arrowRow(list.indexOf(document.activeElement as HTMLElement), list.length, e.key === "ArrowDown")]?.focus();
  };
  return (
    <Overlay title={p.count > 1 ? `Snooze ${p.count} threads` : "Snooze"} sheetLabel="Snooze" onClose={p.onClose} onKeyDown={onKey}>
      {/* the dialog's own title, and the one thread's under it (a long title is not the heading) */}
      {p.title && <div class="dsub ell">{p.title}</div>}
      {phone ? (
        <>
          {/* no icon per row: seven moons said nothing, and the desktop's rows have none (its keys are the keyboard's) */}
          {p.presets.map((s) => (
            <Item key={s.label} label={s.label} sub={s.off} disabled={!!s.off} right={s.off ? undefined : s.when} onClick={() => p.onPick(s)} />
          ))}
          {/* V0.dialogs-review (15): the same last choice and the same field as the desktop's. No Cancel row: a list sheet
              closes by its scrim, a drag down or Back, as the Project and Filter sheets do. */}
          {custom ? <SnoozeCustom onPick={p.onPick} onFold={fold} /> : <Item label={SNOOZE_CUSTOM_LABEL} onClick={() => setCustom(true)} />}
        </>
      ) : (
        <div class="menu" ref={menu}>
          {p.presets.map((s, i) => (
            <button class="mi" disabled={!!s.off} onClick={() => p.onPick(s)}>
              <kbd>{i + 1}</kbd>
              <span class="ell">{s.label}</span>
              <span class="when tnum">{s.off ?? s.when}</span>
            </button>
          ))}
          {custom ? (
            <SnoozeCustom onPick={p.onPick} onFold={fold} />
          ) : (
            <button class="mi" onClick={() => setCustom(true)}>
              <kbd>{SNOOZE_CUSTOM_KEY}</kbd>
              <span class="ell">{SNOOZE_CUSTOM_LABEL}</span>
            </button>
          )}
        </div>
      )}
    </Overlay>
  );
}
