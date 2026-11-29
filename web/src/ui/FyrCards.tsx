// Composable Fyr domain components built directly on top of the themeable primitives.
import type { ComponentChildren } from "preact";
import { cx } from "./cx.ts";
import { Badge, Chip } from "./Badge.tsx";
import { Button } from "./Button.tsx";
import { Card, CardBody, CardFooter, CardHeader, CodeWell } from "./Card.tsx";

// ---- OptionTile / OptionGrid (for Ask / Decision cards) ----

export interface ChoiceOption {
  id: string;
  label: string;
  description?: string;
  recommended?: boolean;
}

export interface OptionGridProps {
  options: readonly ChoiceOption[];
  selected: readonly string[];
  multi?: boolean;
  onSelect: (id: string) => void;
  class?: string;
}

export function OptionGrid({ options, selected, multi, onSelect, class: className }: OptionGridProps) {
  const picked = new Set(selected);
  return (
    <div class={cx("ui-opt-grid", className)} role={multi ? "group" : "radiogroup"}>
      {options.map((opt, idx) => {
        const on = picked.has(opt.id);
        return (
          <button
            key={opt.id}
            type="button"
            role={multi ? "checkbox" : "radio"}
            aria-checked={on}
            class="ui-opt"
            onClick={() => onSelect(opt.id)}
          >
            <span class="ui-opt-head">
              <span class="ui-opt-num">{idx + 1}</span>
              <span>{opt.label}</span>
              {opt.recommended && <Badge tone="accent">Recommended</Badge>}
            </span>
            {opt.description && <span class="ui-opt-desc">{opt.description}</span>}
          </button>
        );
      })}
    </div>
  );
}

// ---- CommandBlock (for Run cards) ----

export interface CommandBlockProps {
  host: string;
  why?: string;
  command: string;
  status?: "idle" | "running" | "ok" | "failed";
  statusText?: string;
  onRun?: () => void;
  onCopy?: () => void;
  class?: string;
}

export function CommandBlock({ host, why, command, status = "idle", statusText, onRun, onCopy, class: className }: CommandBlockProps) {
  const tone = status === "failed" ? "err" : status === "ok" ? "ok" : status === "running" ? "info" : "beam";
  return (
    <Card tone={tone} class={className}>
      <CardHeader end={why ? <span class="ui-hint">{why}</span> : undefined}>
        Run on {host}
      </CardHeader>
      <CardBody>
        <CodeWell>
          {command}
          <span class={cx("ui-code-prog", status !== "idle" && status)} aria-hidden="true" />
        </CodeWell>
      </CardBody>
      <CardFooter>
        {onRun && (
          <Button variant={status === "ok" ? "default" : "primary"} size="sm" loading={status === "running"} onClick={onRun}>
            {status === "running" ? "Running…" : status === "ok" ? "Run again" : "Run command"}
          </Button>
        )}
        {onCopy && (
          <Button size="sm" onClick={onCopy}>
            Copy
          </Button>
        )}
        {statusText && (
          <span style={{ marginLeft: "auto" }}>
            <Badge tone={tone} mono>{statusText}</Badge>
          </span>
        )}
      </CardFooter>
    </Card>
  );
}

// ---- StageTrack (PR / Change lifecycle bar) ----

export interface StageStep {
  id: string;
  label: string;
  state: "done" | "now" | "pending" | "fail";
}

export function StageTrack({ steps, meta, class: className }: { steps: readonly StageStep[]; meta?: ComponentChildren; class?: string }) {
  return (
    <div class={cx("ui-stages", className)}>
      {steps.map((s, i) => (
        <>
          {i > 0 && <span class="ui-stage-sep" aria-hidden="true">→</span>}
          <span key={s.id} class={cx("ui-stage", s.state)}>
            <span aria-hidden="true">{s.state === "done" ? "✓" : s.state === "fail" ? "✕" : s.state === "now" ? "●" : "○"}</span>
            <span>{s.label}</span>
          </span>
        </>
      ))}
      {meta && <span style={{ marginLeft: "auto", display: "inline-flex", gap: "6px", alignItems: "center" }}>{meta}</span>}
    </div>
  );
}

// ---- MessageBubble ----

export function MessageBubble({ sender, class: className, children }: { sender: "owner" | "agent"; class?: string; children: ComponentChildren }) {
  return <div class={cx("ui-bubble", sender, className)}>{children}</div>;
}

// ---- OfferBar ----

export interface OfferItem {
  id: string;
  label: string;
  onClick: () => void;
}

export function OfferBar({ items, class: className }: { items: readonly OfferItem[]; class?: string }) {
  return (
    <div class={cx("ui-offers", className)}>
      {items.map((it) => (
        <Chip key={it.id} variant="outline" onClick={it.onClick}>
          {it.label}
        </Chip>
      ))}
    </div>
  );
}
