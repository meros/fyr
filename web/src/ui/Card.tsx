// Themeable Card, CodeWell and Callout surfaces.
import type { ComponentChildren, ComponentProps } from "preact";
import { cx, type SurfaceElevation, type Tone } from "./cx.ts";
import { CopyButton } from "./CopyButton.tsx";

export interface CardProps {
  as?: "section" | "article" | "div";
  id?: string;
  tone?: Tone;
  elevation?: SurfaceElevation;
  interactive?: boolean;
  stripe?: boolean;
  "aria-label"?: string;
  "aria-labelledby"?: string;
  /** V0.no-interrupt-hardening: marks surfaces that hold owner work against background reload */
  "data-fyr-busy"?: string;
  /** Decision 0049 Pillar 4: ActionCard semantic kind ("question" | "approval" | "merge" | "command") */
  "data-action-kind"?: string;
  class?: string;
  onClick?: () => void;
  /** V0.one-decision: a decision card takes the focus on the owner's click or Tab, and Enter there */
  tabIndex?: number;
  onKeyDown?: (e: KeyboardEvent) => void;
  children: ComponentChildren;
}

export function Card({
  as: Tag = "section",
  id,
  tone = "neutral",
  elevation = "raised",
  interactive,
  stripe = true,
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
  "data-fyr-busy": fyrBusy,
  "data-action-kind": actionKind,
  class: className,
  onClick,
  tabIndex,
  onKeyDown,
  children,
}: CardProps) {
  return (
    <Tag
      id={id}
      tabIndex={tabIndex}
      onKeyDown={onKeyDown}
      aria-label={ariaLabel}
      aria-labelledby={ariaLabelledBy}
      data-fyr-busy={fyrBusy}
      data-action-kind={actionKind}
      class={cx(
        "ui-card",
        tone !== "neutral" && `tone-${tone}`,
        elevation !== "raised" && elevation,
        interactive && "interactive",
        !stripe && "no-stripe",
        className,
      )}
      onClick={onClick}
    >
      {children}
    </Tag>
  );
}

export interface CardHeaderProps {
  end?: ComponentChildren;
  raw?: boolean;
  onClick?: () => void;
  class?: string;
  children: ComponentChildren;
}

export function CardHeader({ end, raw, onClick, class: className, children }: CardHeaderProps) {
  return (
    <header class={cx("ui-card-h", className)} onClick={onClick}>
      {raw ? children : <span>{children}</span>}
      {end && <span class="ui-card-h-end">{end}</span>}
    </header>
  );
}

export function CardBody({ class: className, children }: { class?: string; children: ComponentChildren }) {
  return <div class={cx("ui-card-b", className)}>{children}</div>;
}

export function CardFooter({ class: className, children }: { class?: string; children: ComponentChildren }) {
  return <footer class={cx("ui-card-f", className)}>{children}</footer>;
}

export interface CodeWellProps extends ComponentProps<"pre"> {
  /** When set, adds a CopyButton overlay inside the code well (true copies string children; a string copies that exact text). */
  copy?: string | boolean;
  /** Accessible label for the copy button when copy is enabled (default "Copy"). */
  copyLabel?: string;
}

export function CodeWell({ class: className, copy, copyLabel = "Copy", children, ...rest }: CodeWellProps) {
  const pre = (
    <pre {...rest} class={cx("ui-code", typeof className === "string" ? className : undefined)}>
      {children}
    </pre>
  );
  if (!copy) return pre;
  const text = typeof copy === "string" ? copy : typeof children === "string" ? children : "";
  if (!text) return pre;
  return (
    <div class="ui-code-wrap codeb">
      <CopyButton text={text} ariaLabel={copyLabel} size="xs" class="ui-code-copy cpy" />
      {pre}
    </div>
  );
}

export interface CalloutProps {
  tone?: Exclude<Tone, "accent">;
  title?: string;
  action?: ComponentChildren;
  inline?: boolean;
  role?: ComponentProps<"div">["role"] | "";
  class?: string;
  children: ComponentChildren;
}

export function Callout({ tone = "info", title, action, inline, role, class: className, children }: CalloutProps) {
  const resolvedRole: ComponentProps<"div">["role"] = role !== undefined ? (role || undefined) : tone === "err" ? "alert" : "note";
  return (
    <div class={cx("ui-callout", tone, inline && "inline", className)} role={resolvedRole}>
      {inline ? (
        children
      ) : (
        <div class="ui-callout-body">
          {title && <span class="ui-callout-title">{title}</span>}
          <div>{children}</div>
        </div>
      )}
      {action}
    </div>
  );
}
