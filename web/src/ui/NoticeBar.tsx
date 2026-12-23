// Composable horizontal notice strip (SystemBanner, Thread Notice Slot) + shared useDismissedKey hook.
import type { ComponentChildren } from "preact";
import { useCallback, useState } from "preact/hooks";
import { storedGet, storedSet } from "../state/prefs.ts";
import { cx, type Tone } from "./cx.ts";
import { useFront } from "../app/front.ts";
import { CloseIcon } from "./Glyphs.tsx";

/** Shared persistent dismissal state backed by localStorage (storedGet/storedSet). */
export function useDismissedKey(storageKey: string): {
  dismissed: string | null;
  isDismissed(value: string): boolean;
  dismiss(value: string): void;
  clear(): void;
} {
  const [dismissed, setDismissed] = useState<string | null>(() => (storageKey ? storedGet(storageKey) : null));
  const dismiss = useCallback(
    (value: string) => {
      setDismissed(value);
      if (storageKey) storedSet(storageKey, value);
    },
    [storageKey],
  );
  const clear = useCallback(() => {
    setDismissed(null);
    if (storageKey) storedSet(storageKey, "");
  }, [storageKey]);
  const isDismissed = useCallback((value: string) => dismissed === value, [dismissed]);
  return { dismissed, isDismissed, dismiss, clear };
}

export type NoticeTone = Exclude<Tone, "accent">;

export interface NoticeBarProps {
  tone?: NoticeTone;
  icon?: ComponentChildren;
  /** Main single-line or compact summary text. */
  summary: ComponentChildren;
  /** Optional metadata or secondary text rendered beside/under summary. */
  meta?: ComponentChildren;
  /** Optional tooltip on the summary region. */
  summaryTitle?: string;
  /** Trailing action buttons. */
  actions?: ComponentChildren;
  /** Optional expandable detail content rendered below the main row when open. */
  expandableBody?: ComponentChildren;
  /** Allow toggling expanded state by clicking the summary even without expandableBody (e.g. wrapping long single-line notices). */
  expandable?: boolean;
  /** Controlled open state. Omit for uncontrolled state. */
  open?: boolean;
  onToggle?: (open: boolean) => void;
  /** Show an explicit "Details" / "Hide" button when expandableBody is present (default false). */
  detailsButton?: boolean;
  /** Class for the Details/Hide and Dismiss action buttons (default "ui-notice-act"). */
  actionButtonClass?: string;
  /** Explicit dismiss callback. When set, shows a × dismiss button. */
  onDismiss?: () => void;
  /** Optional storage key for self-managed persistent dismissal. */
  dismissKey?: string;
  /** Value compared against stored dismissKey (defaults to "1"). */
  dismissValue?: string;
  /** Accessible label for the dismiss button (default "Dismiss"). */
  dismissLabel?: string;
  /** Class for the dismiss button. */
  dismissClass?: string;
  /** ARIA role (default "status"). */
  role?: "status" | "note" | "alert";
  /** Set aria-live on status/alert bars (default "polite" for role="status"). */
  live?: "polite" | "assertive" | "off";
  class?: string;
  summaryClass?: string;
  textClass?: string;
  actionsClass?: string;
  bodyClass?: string;
  /** Touch-density styling; the front's (useFront) when left out. The undeclared-use and leftover strips pass false:
   *  they draw the desktop bar on both fronts. */
  phone?: boolean;
}

export function NoticeBar({
  tone = "neutral",
  icon,
  summary,
  meta,
  summaryTitle,
  actions,
  expandableBody,
  expandable,
  open: controlledOpen,
  onToggle,
  detailsButton = false,
  actionButtonClass = "ui-notice-act",
  onDismiss,
  dismissKey,
  dismissValue = "1",
  dismissLabel = "Dismiss",
  dismissClass,
  role = "status",
  live,
  class: className,
  summaryClass,
  textClass,
  actionsClass,
  bodyClass,
  phone: phoneProp,
}: NoticeBarProps) {
  const front = useFront();
  const phone = phoneProp ?? front.phone;
  const stored = useDismissedKey(dismissKey ?? "");
  const [innerOpen, setInnerOpen] = useState(false);

  if (dismissKey && stored.isDismissed(dismissValue)) return null;

  const canExpand = Boolean(expandable || expandableBody);
  const isControlled = controlledOpen !== undefined;
  const isOpen = isControlled ? controlledOpen : innerOpen;
  const toggle = () => {
    const next = !isOpen;
    if (!isControlled) setInnerOpen(next);
    onToggle?.(next);
  };

  const handleDismiss =
    onDismiss ??
    (dismissKey
      ? () => {
          stored.dismiss(dismissValue);
        }
      : undefined);

  const ariaLive = live ?? (role === "status" ? "polite" : undefined);

  const summaryContent = (
    <>
      {icon}
      <span class={cx("ui-notice-text", textClass)}>
        {summary}
        {meta && <span class="ui-notice-meta">{meta}</span>}
      </span>
    </>
  );

  return (
    <div
      class={cx("ui-notice", `tone-${tone}`, phone && "m", isOpen && "open", className)}
      role={role}
      aria-live={ariaLive}
    >
      {canExpand ? (
        <button
          type="button"
          class={cx("ui-notice-sum", summaryClass)}
          aria-expanded={isOpen}
          title={isOpen ? "Show less" : summaryTitle}
          onClick={toggle}
        >
          {summaryContent}
        </button>
      ) : (
        <span class={cx("ui-notice-sum", summaryClass)} title={summaryTitle}>
          {summaryContent}
        </span>
      )}
      {actions && (actionsClass ? <span class={actionsClass}>{actions}</span> : actions)}
      {detailsButton && expandableBody && (
        <button type="button" class={actionButtonClass} onClick={toggle}>
          {isOpen ? "Hide" : "Details"}
        </button>
      )}
      {handleDismiss && (
        <button
          type="button"
          class={cx(dismissClass ?? actionButtonClass)}
          aria-label={dismissLabel}
          title={dismissLabel}
          onClick={handleDismiss}
        >
          <CloseIcon />
        </button>
      )}
      {isOpen && expandableBody && (bodyClass ? <div class={bodyClass}>{expandableBody}</div> : expandableBody)}
    </div>
  );
}
