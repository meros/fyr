// V0.decline-reason: the one-line field Change… opens on a merge ask, the same on the desktop card, the phone card and
// the change card's need line. It opens only from the owner's own press of Change…, so it may take the focus.
import { useEffect, useRef } from "preact/hooks";
import { CHANGE_PLACEHOLDER } from "./decline.ts";
import { Button } from "../../ui/Button.tsx";
import { Input } from "../../ui/Field.tsx";
import { cx } from "../../ui/cx.ts";

export function ChangeLine({ value, onInput, onSend, onCancel, sendButton = true, busy = false, class: cls }: { value: string; onInput(v: string): void; onSend(): void; onCancel(): void; sendButton?: boolean; busy?: boolean; class?: string }) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => ref.current?.focus(), []);
  const ok = value.trim() !== "";
  return (
    <div class={cx("decl-chg", cls)}>
      <Input
        ref={ref}
        class="decl-in"
        value={value}
        disabled={busy}
        placeholder={CHANGE_PLACEHOLDER}
        aria-label={CHANGE_PLACEHOLDER}
        enterKeyHint="send"
        onInput={(e) => onInput((e.target as HTMLInputElement).value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.isComposing) {
            e.preventDefault();
            e.stopPropagation();
            if (ok && !busy) onSend();
          } else if (e.key === "Escape") {
            e.preventDefault();
            e.stopPropagation();
            onCancel();
          }
        }}
      />
      {/* sendButton false: a card that sends from a bar of its own */}
      {sendButton && (
        <Button size="sm" variant="primary" loading={busy} class="btn p sm decl-send" disabled={!ok || busy} onClick={onSend}>
          {busy ? "Sending…" : "Send"}
        </Button>
      )}
    </div>
  );
}
