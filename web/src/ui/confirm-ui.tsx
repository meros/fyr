// SPEC 0.5 V0.68: Fyr's own confirmation, never the browser's confirm(). One call, `await ask({...})`, from any
// component under the app; a bottom sheet on the phone, a dialog on the desktop. The words come from confirm.ts.

import { createContext } from "preact";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import { confirmFocus, type Ask } from "./confirm.ts";
import { copyToClipboard } from "./copy.ts";
import { BottomSheet, DialogScrim } from "./motion-ui.tsx";
import { Button } from "./Button.tsx";
import { cx } from "./cx.ts";
import { useFront } from "../app/front.ts";

export type AskFn = (a: Ask) => Promise<boolean>;

const ConfirmContext = createContext<AskFn>(async () => false);
export const ConfirmProvider = ConfirmContext.Provider;
/** The confirmation: resolves true when the owner pressed the primary button. */
export const useAsk = () => useContext(ConfirmContext);

/** Rendered by the single modal stack (dialog-state.ts) when a confirmation entry is active. */
export function ConfirmDialog({ a, isTop = true, onDone }: { a: Ask; isTop?: boolean; onDone(ok: boolean): void }) {
  const { phone } = useFront();
  const box = useRef<HTMLDivElement>(null);
  const ok = useRef<HTMLButtonElement>(null);
  const no = useRef<HTMLButtonElement>(null);
  const [full, setFull] = useState(false);
  const [copied, setCopied] = useState(false);
  const [pick, setPick] = useState(a.choice?.value ?? "");
  const [why, setWhy] = useState(a.reason?.value ?? "");
  const [checked, setChecked] = useState(a.check?.checked ?? false);
  const doneRef = useRef(onDone);
  doneRef.current = onDone;
  const topRef = useRef(isTop);
  topRef.current = isTop;

  /* eslint-disable react-hooks/exhaustive-deps -- the key handler is set once, when the confirmation opens; refs hold the newest callbacks and top state */
  useEffect(() => {
    // A red confirmation starts on Cancel (confirm.ts `confirmFocus`): Enter then cancels, as on any focused Cancel.
    (confirmFocus(a) === "cancel" ? no : ok).current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (!topRef.current) return;
      // The inbox keys must not act under the confirmation. Tab goes on to the panel, whose focus trap takes it and
      // stops it there (focus-trap.ts).
      if (e.key !== "Tab") e.stopPropagation();
      const k = e.key;
      if (k === "Escape") {
        e.preventDefault();
        doneRef.current(false);
      } else if (k === "Enter" && !phone && !e.isComposing) {
        if (e.repeat) return e.preventDefault(); // a key held since before the dialog opened is not an answer to it
        const el = document.activeElement as HTMLElement | null;
        if (el?.tagName === "BUTTON" && el !== ok.current && box.current?.contains(el)) return; // a focused Cancel or Copy takes Enter itself
        e.preventDefault();
        doneRef.current(true);
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */

  const c = a.command;
  const copy = async () => {
    if (c && (await copyToClipboard(c.full))) {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    }
  };
  const body = (
    <div class="cfm-b">
      {a.text && <p class="cfm-text">{a.text}</p>}
      {a.choice && (
        <div class="cfm-pick" role="radiogroup" aria-label={a.choice.label}>
          <span class="cfm-in">{a.choice.label}</span>
          {a.choice.options.map((o) => (
            <button
              key={o.value}
              role="radio"
              aria-checked={pick === o.value}
              class={`cfm-opt${pick === o.value ? " on" : ""}`}
              onClick={() => {
                a.choice!.value = o.value;
                setPick(o.value);
              }}
            >
              {o.label}
            </button>
          ))}
        </div>
      )}
      {a.reason && (
        <label class="cfm-why">
          <span class="cfm-in">{a.reason.label}</span>
          <input
            value={why}
            maxLength={a.reason.max}
            onInput={(e) => {
              const v = (e.target as HTMLInputElement).value;
              a.reason!.value = v;
              setWhy(v);
            }}
          />
        </label>
      )}
      {a.check && (
        <label class="cfm-chk">
          <input
            type="checkbox"
            checked={checked}
            onChange={(e) => {
              const v = (e.target as HTMLInputElement).checked;
              a.check!.checked = v;
              setChecked(v);
            }}
          />
          <span>{a.check.label}</span>
        </label>
      )}
      {c && (
        <div class="cfm-cmd">
          <button class="cfm-code" aria-expanded={full} title={full ? undefined : [c.full, c.folderFull && `in ${c.folderFull}`].filter(Boolean).join("\n")} onClick={() => setFull(!full)}>
            <code>{full ? c.full : c.short}</code>
            {c.folder && <span class="cfm-in">in {full ? c.folderFull : c.folder}</span>}
            {c.note && <span class="cfm-in">{c.note}</span>}
          </button>
          <button class="cfm-copy" onClick={() => void copy()}>
            {copied ? "Copied" : "Copy"}
          </button>
        </div>
      )}
    </div>
  );

  // V0.dialogs-review (28): outside the panel the two fronts differ, each by its own convention. Phone: a tap on the
  // dimmed area, a drag down and Back cancel, as on every sheet (a sheet with no way out by touch but its buttons
  // would be the only one). Desktop: a click beside the dialog does nothing, because a stray click must not answer a
  // confirmation; Esc and Cancel do.
  if (phone) {
    return (
      <BottomSheet onClose={() => onDone(false)} label={a.title} cls="cfm" scrimCls="cfm-scrim" role="alertdialog" panelRef={box} layer>
        <div class="m-shh cfm-t">{a.title}</div>
        {body}
        <div class="cfm-f">
          <Button class="m-bt" ref={no} onClick={() => onDone(false)}>
            Cancel
          </Button>
          <Button variant="primary" class={cx("m-bt p", a.danger && "danger")} ref={ok} onClick={() => onDone(true)}>
            {a.confirm}
          </Button>
        </div>
      </BottomSheet>
    );
  }
  return (
    <DialogScrim label={a.title} cls="cfm" scrimCls="cfm-scrim" role="alertdialog" panelRef={box}>
      <div class="dh">
        <b class="cfm-t">{a.title}</b>
      </div>
      {body}
      <div class="df">
        <Button class="btn" kbd="Esc" ref={no} onClick={() => onDone(false)}>
          Cancel
        </Button>
        <Button variant="primary" class={cx("btn p", a.danger && "danger")} kbd={confirmFocus(a) === "confirm" ? "⏎" : undefined} ref={ok} onClick={() => onDone(true)}>
          {a.confirm}
        </Button>
      </div>
    </DialogScrim>
  );
}
