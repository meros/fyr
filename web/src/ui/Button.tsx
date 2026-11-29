// Themeable Button, IconButton and ButtonGroup primitives.
import type { ComponentChildren, ComponentProps } from "preact";
import { cx, type Size } from "./cx.ts";
import { Kbd, Spinner } from "./Badge.tsx";

export type ButtonVariant = "default" | "primary" | "accent" | "beam" | "danger" | "ghost";

export interface ButtonProps extends Omit<ComponentProps<"button">, "size"> {
  variant?: ButtonVariant;
  size?: Size;
  kbd?: string;
  loading?: boolean;
  pressed?: boolean;
  icon?: ComponentChildren;
  children?: ComponentChildren;
}

export function Button({
  variant = "default",
  size,
  kbd,
  loading,
  pressed,
  icon,
  disabled,
  type = "button",
  class: className,
  children,
  ...rest
}: ButtonProps) {
  return (
    <button
      {...rest}
      type={type}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      aria-pressed={pressed}
      class={cx("ui-btn", variant !== "default" && variant, size, typeof className === "string" ? className : undefined)}
    >
      {loading ? <Spinner /> : icon}
      {children}
      {kbd && <Kbd>{kbd}</Kbd>}
    </button>
  );
}

export interface IconButtonProps extends Omit<ButtonProps, "children" | "kbd"> {
  label: string;
  children: ComponentChildren;
}

export function IconButton({ label, class: className, children, ...rest }: IconButtonProps) {
  return (
    <Button {...rest} aria-label={label} title={rest.title ?? label} class={cx("icon-only", typeof className === "string" ? className : undefined)}>
      {children}
    </Button>
  );
}

export function ButtonGroup({ class: className, children }: { class?: string; children: ComponentChildren }) {
  return <div class={cx("ui-btn-group", className)}>{children}</div>;
}
