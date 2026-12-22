// Accessible disclosure primitive built on a native <button aria-expanded>.
// Replaces <details class="eff-det">, <div role="button"> + keyActivate, ad-hoc <button aria-expanded>,
// and FailureDetails/DetailsToggle patterns across desktop and phone.
import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";
import { cx } from "./cx.ts";
import { Chevron } from "./Glyphs.tsx";

export type DisclosureVariant = "inline" | "row" | "card";

export interface DisclosureProps {
  /** Controlled open state. Omit for uncontrolled internal state. */
  open?: boolean;
  /** Initial open state when uncontrolled (default false). */
  defaultOpen?: boolean;
  /** Called with the next open state when toggled. */
  onToggle?: (open: boolean) => void;
  /** Visual rhythm: inline (compact link-like toggle), row (full-width list row), card (bordered panel). */
  variant?: DisclosureVariant;
  /** Trigger content inside the native <button>. */
  summary: ComponentChildren;
  /** Optional trailing content inside the trigger (counts, durations, etc.). */
  end?: ComponentChildren;
  /** Show the built-in disclosure chevron (default true). */
  chevron?: boolean;
  /** Chevron position: "start" (before summary, e.g. eff-det) or "end" (after summary/end). */
  chevronAt?: "start" | "end";
  /** When false, renders the summary as a non-interactive container without aria-expanded. Default true. */
  expandable?: boolean;
  /** When true, renders only the trigger button without a wrapper or body (caller renders body separately). */
  triggerOnly?: boolean;
  /** Keep the body mounted with the HTML `hidden` attribute when closed (matching native <details> semantics). */
  keepMounted?: boolean;
  /** Optional class on the outer wrapper element. */
  class?: string;
  /** Optional class on the <button> (or static summary element when expandable=false). */
  triggerClass?: string;
  /** Optional class on the expanded body wrapper (if omitted, children render inside .ui-disc-body). */
  bodyClass?: string;
  /** Tooltip title on the trigger. */
  title?: string;
  /** Accessible label on the trigger. */
  "aria-label"?: string;
  /** Optional data-keys marker (e.g. "self" for timeline rows that handle their own keyboard focus). */
  "data-keys"?: string;
  children?: ComponentChildren;
}

export function Disclosure({
  open: controlled,
  defaultOpen = false,
  onToggle,
  variant = "row",
  summary,
  end,
  chevron = true,
  chevronAt = "end",
  expandable = true,
  triggerOnly = false,
  keepMounted = false,
  class: className,
  triggerClass,
  bodyClass,
  title,
  "aria-label": ariaLabel,
  "data-keys": dataKeys,
  children,
}: DisclosureProps) {
  const [innerOpen, setInnerOpen] = useState(defaultOpen);
  const isControlled = controlled !== undefined;
  const isOpen = isControlled ? controlled : innerOpen;

  const toggle = () => {
    if (!expandable) return;
    const next = !isOpen;
    if (!isControlled) setInnerOpen(next);
    onToggle?.(next);
  };

  const chevronEl = chevron && expandable && (
    <span class={cx("ui-disc-chev", isOpen && "open")} aria-hidden="true">
      <Chevron open={isOpen} />
    </span>
  );

  const variantCls = `ui-disc-${variant}`;
  const trigger = expandable ? (
    <button
      type="button"
      class={cx("ui-disc-btn", variantCls, isOpen && "open", triggerClass)}
      aria-expanded={isOpen}
      aria-label={ariaLabel}
      title={title}
      data-keys={dataKeys}
      onClick={toggle}
    >
      {chevronAt === "start" && chevronEl}
      {summary}
      {end}
      {chevronAt === "end" && chevronEl}
    </button>
  ) : (
    <div class={cx("ui-disc-static", variantCls, triggerClass)} title={title}>
      {summary}
      {end}
    </div>
  );

  if (triggerOnly) return trigger;

  return (
    <div class={cx("ui-disc", variantCls, isOpen && "open", className)}>
      {trigger}
      {expandable && (isOpen || keepMounted) && children != null && (
        <div class={cx("ui-disc-body", bodyClass)} hidden={!isOpen}>
          {children}
        </div>
      )}
    </div>
  );
}
