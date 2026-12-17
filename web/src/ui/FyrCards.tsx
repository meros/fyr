// Production-backed Fyr domain primitives built directly on top of the themeable UI primitives:
// - OptionGrid: shared option group container for AskCard (desktop), MAsk (phone), and Workbench.
// - StageTrack: shared PR/change lifecycle stage bar for ChangeCard (offers-ui.tsx) and Workbench.
// (Showcase-only duplicates CommandBlock, OfferBar, and MessageBubble were removed in Decision 0049 Pillar 4
// in favor of ActionCard + ActionRow.)
import { Fragment, type ComponentChildren } from "preact";
import { cx } from "./cx.ts";
import { Badge } from "./Badge.tsx";

// ---- OptionGrid (Ask / Decision cards) ----

export interface ChoiceOption {
  id: string;
  label: string;
  description?: string;
  recommended?: boolean;
}

export interface OptionGridProps {
  options?: readonly ChoiceOption[];
  selected?: readonly string[];
  multi?: boolean;
  onSelect?: (id: string) => void;
  ariaLabel?: string;
  /** Optional custom option/trailing children (used by AskCard / MAsk for hover-truncation tiles & Other…). */
  children?: ComponentChildren;
  class?: string;
}

export function OptionGrid({ options, selected = [], multi, onSelect, ariaLabel, children, class: className }: OptionGridProps) {
  const picked = new Set(selected);
  return (
    <div class={cx("ui-opt-grid", className)} role={multi ? "group" : "radiogroup"} aria-label={ariaLabel}>
      {options?.map((opt, idx) => {
        const on = picked.has(opt.id);
        return (
          <button
            key={opt.id}
            type="button"
            role={multi ? "checkbox" : "radio"}
            aria-checked={on}
            class="ui-opt"
            onClick={() => onSelect?.(opt.id)}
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
      {children}
    </div>
  );
}

// ---- StageTrack (PR / Change lifecycle bar) ----

export interface StageStep {
  id: string;
  label: string;
  state: "done" | "now" | "pending" | "fail";
  /** Optional destination URL (rendered as a link when `state === "done"`). */
  url?: string;
  /** Optional extra CSS class on this stage chip. */
  class?: string;
}

export interface StageTrackProps {
  steps: readonly StageStep[];
  meta?: ComponentChildren;
  /** Inline compact form (e.g. ChangeCard "Done here" row). */
  inline?: boolean;
  /** Show leading state glyph (✓ / ✕ / ● / ○); default true, false when CSS supplies its own mark. */
  showMark?: boolean;
  ariaLabel?: string;
  title?: string;
  class?: string;
}

export function StageTrack({ steps, meta, inline = false, showMark = true, ariaLabel, title, class: className }: StageTrackProps) {
  if (!steps.length) return null;
  const items = steps.map((s, i) => {
    const content =
      s.url && s.state === "done" ? (
        <a href={s.url} target="_blank" rel="noreferrer">
          {s.label}
        </a>
      ) : (
        s.label
      );
    return (
      <Fragment key={s.id}>
        {!inline && i > 0 && (
          <span class="ui-stage-sep" aria-hidden="true">
            →
          </span>
        )}
        <span class={cx("ui-stage", s.state, s.class)}>
          {showMark && <span aria-hidden="true">{s.state === "done" ? "✓" : s.state === "fail" ? "✕" : s.state === "now" ? "●" : "○"}</span>}
          {showMark ? <span>{content}</span> : content}
        </span>
      </Fragment>
    );
  });
  if (inline) {
    return (
      <span class={cx("chstages in", className)} title={title}>
        {items}
      </span>
    );
  }
  return (
    <div class={cx("ui-stages", className)} role={ariaLabel ? "note" : undefined} aria-label={ariaLabel} title={title}>
      {items}
      {meta && <span style={{ marginLeft: "auto", display: "inline-flex", gap: "6px", alignItems: "center" }}>{meta}</span>}
    </div>
  );
}
