// Themeable Badge, Chip, Kbd, StatusDot and Spinner primitives.
import type { ComponentChildren } from "preact";
import { cx, type Tone } from "./cx.ts";

export type BadgeVariant = "soft" | "outline" | "solid";

export function Kbd({ children, class: className }: { children: ComponentChildren; class?: string }) {
  return <kbd class={cx("ui-kbd", className)}>{children}</kbd>;
}

export function StatusDot({ tone = "neutral", pulse, color, class: className }: { tone?: Tone; pulse?: boolean; color?: string; class?: string }) {
  return (
    <span
      class={cx("ui-dot", tone, pulse && "pulse", className)}
      style={color ? { background: color } : undefined}
      aria-hidden="true"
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
  onClick?: () => void;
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
      <span class="ui-badge-text">{children}</span>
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
          ×
        </button>
      )}
    </>
  );
  if (onClick) {
    return (
      <button type="button" class={cls} title={title} onClick={onClick}>
        {inner}
      </button>
    );
  }
  return (
    <span class={cls} title={title}>
      {inner}
    </span>
  );
}

export function Chip(props: Omit<BadgeProps, "chip">) {
  return <Badge {...props} chip />;
}
