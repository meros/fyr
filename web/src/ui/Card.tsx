// Themeable Card, CodeWell and Callout surfaces.
import type { ComponentChildren } from "preact";
import { cx, type SurfaceElevation, type Tone } from "./cx.ts";

export interface CardProps {
  tone?: Tone;
  elevation?: SurfaceElevation;
  interactive?: boolean;
  stripe?: boolean;
  class?: string;
  onClick?: () => void;
  children: ComponentChildren;
}

export function Card({ tone = "neutral", elevation = "raised", interactive, stripe = true, class: className, onClick, children }: CardProps) {
  return (
    <section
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
    </section>
  );
}

export function CardHeader({ end, class: className, children }: { end?: ComponentChildren; class?: string; children: ComponentChildren }) {
  return (
    <header class={cx("ui-card-h", className)}>
      <span>{children}</span>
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

export function CodeWell({ class: className, children }: { class?: string; children: ComponentChildren }) {
  return <pre class={cx("ui-code", className)}>{children}</pre>;
}

export interface CalloutProps {
  tone?: Exclude<Tone, "accent">;
  title?: string;
  action?: ComponentChildren;
  class?: string;
  children: ComponentChildren;
}

export function Callout({ tone = "info", title, action, class: className, children }: CalloutProps) {
  return (
    <div class={cx("ui-callout", tone, className)} role={tone === "err" ? "alert" : "note"}>
      <div class="ui-callout-body">
        {title && <span class="ui-callout-title">{title}</span>}
        <div>{children}</div>
      </div>
      {action}
    </div>
  );
}
