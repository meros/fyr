// Single copy control built on ui/Button, with copied confirmation state, timer cleanup,
// and optional inline error fallback when the browser refuses clipboard access.
import { useEffect, useState } from "preact/hooks";
import { copyToClipboard } from "../copy.ts";
import { Button, type ButtonProps } from "./Button.tsx";
import { cx } from "./cx.ts";

export interface CopyButtonProps extends Omit<ButtonProps, "children" | "onClick"> {
  /** Text to copy to the clipboard. */
  text: string;
  /** Idle button text (default "Copy"). */
  label?: string;
  /** Confirmation text shown briefly after copying (default "Copied"). */
  copiedLabel?: string;
  /** Accessible aria-label (defaults to title or label). */
  ariaLabel?: string;
  /** Optional inline message shown when clipboard write fails. */
  fallbackError?: string;
  /** Extra class applied to the fallback error element. */
  errorClass?: string;
  /** How long (ms) to keep the copied/error state (default 1500). */
  resetMs?: number;
  /** Stop click event propagation (default true, safe inside clickable rows/cards). */
  stopPropagation?: boolean;
}

export function CopyButton({
  text,
  label = "Copy",
  copiedLabel = "Copied",
  ariaLabel,
  fallbackError,
  errorClass,
  resetMs = 1500,
  stopPropagation = true,
  size = "sm",
  variant = "default",
  class: className,
  title,
  ...rest
}: CopyButtonProps) {
  const [status, setStatus] = useState<"idle" | "ok" | "fail">("idle");

  useEffect(() => {
    if (status === "idle") return;
    const id = setTimeout(() => setStatus("idle"), resetMs);
    return () => clearTimeout(id);
  }, [status, resetMs]);

  const onClick = async (e: MouseEvent) => {
    if (stopPropagation) e.stopPropagation();
    const ok = await copyToClipboard(text);
    setStatus(ok ? "ok" : "fail");
  };

  const a11yLabel = ariaLabel ?? (typeof rest["aria-label"] === "string" ? rest["aria-label"] : undefined) ?? label;
  const btn = (
    <Button
      {...rest}
      variant={variant}
      size={size}
      aria-label={a11yLabel}
      title={title ?? a11yLabel}
      class={cx("ui-copy", status === "ok" && "copied", typeof className === "string" ? className : undefined)}
      onClick={(e) => void onClick(e)}
    >
      {status === "ok" ? copiedLabel : label}
    </Button>
  );

  if (status === "fail" && fallbackError) {
    return (
      <>
        {btn}
        <span class={cx("ui-copy-err", errorClass)} role="status">
          {fallbackError}
        </span>
      </>
    );
  }
  return btn;
}
