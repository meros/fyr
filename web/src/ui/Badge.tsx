// Themeable Badge, Chip, Kbd, StatusDot and Spinner primitives.
import type { ComponentChildren, ComponentProps } from "preact";
import { cx, type Tone } from "./cx.ts";
import { CloseIcon } from "./Glyphs.tsx";

export type BadgeVariant = "soft" | "outline" | "solid";

export function Kbd({ children, class: className }: { children: ComponentChildren; class?: string }) {
  return <kbd class={cx("ui-kbd", className)}>{children}</kbd>;
}

export function StatusDot({
  tone = "neutral",
  pulse,
  color,
  "aria-label": ariaLabel,
  class: className,
}: {
  tone?: Tone;
  pulse?: boolean;
  color?: string;
  "aria-label"?: string;
  class?: string;
}) {
  return (
    <span
      class={cx("ui-dot", tone, pulse && "pulse", className)}
      style={color ? { background: color } : undefined}
      aria-label={ariaLabel}
      aria-hidden={ariaLabel ? undefined : "true"}
    />
  );
}

export function Spinner({ class: className, label }: { class?: string; label?: string }) {
  return <span class={cx("ui-spin", className)} role={label ? "status" : undefined} aria-label={label} aria-hidden={label ? undefined : true} />;
}

export interface BadgeProps {
  tone?: Tone;
  variant?: BadgeVariant;
  mono?: boolean;
  dot?: boolean;
  dotColor?: string;
  pulse?: boolean;
  chip?: boolean;
  raw?: boolean;
  disabled?: boolean;
  "aria-pressed"?: boolean;
  "aria-expanded"?: boolean;
  "aria-label"?: string;
  style?: ComponentProps<"span">["style"];
  onClick?: (e: MouseEvent) => void;
  onRemove?: () => void;
  removeLabel?: string;
  title?: string;
  class?: string;
  children: ComponentChildren;
}

export function Badge({
  tone = "neutral",
  variant = "soft",
  mono,
  dot,
  dotColor,
  pulse,
  chip,
  raw,
  disabled,
  "aria-pressed": ariaPressed,
  "aria-expanded": ariaExpanded,
  "aria-label": ariaLabel,
  style,
  onClick,
  onRemove,
  removeLabel = "Remove",
  title,
  class: className,
  children,
}: BadgeProps) {
  const cls = cx("ui-badge", variant, tone, mono && "mono", chip && "chip", !!onClick && "click", className);
  const inner = (
    <>
      {dot && <StatusDot tone={tone} pulse={pulse} color={dotColor} />}
      {raw ? children : <span class="ui-badge-text">{children}</span>}
      {onRemove && (
        <button
          type="button"
          class="ui-badge-x"
          aria-label={removeLabel}
          onClick={(e) => {
            e.stopPropagation();
            onRemove();
          }}
        >
          <CloseIcon size={10} />
        </button>
      )}
    </>
  );
  if (onClick) {
    return (
      <button
        type="button"
        class={cls}
        title={title}
        disabled={disabled}
        aria-pressed={ariaPressed}
        aria-expanded={ariaExpanded}
        aria-label={ariaLabel}
        style={style}
        onClick={onClick}
      >
        {inner}
      </button>
    );
  }
  return (
    <span class={cls} title={title} aria-label={ariaLabel} style={style}>
      {inner}
    </span>
  );
}

export function Chip(props: Omit<BadgeProps, "chip">) {
  return <Badge {...props} chip />;
}
