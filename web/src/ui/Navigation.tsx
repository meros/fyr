// Themeable Navigation, SectionHeader, ListRow, SegmentedControl, Tabs and Meter primitives.
import type { ComponentChildren } from "preact";
import { cx, type Tone } from "./cx.ts";
import { Badge } from "./Badge.tsx";

export interface TabItem<T extends string = string> {
  id: T;
  label: string;
  count?: number;
}

export interface TabsProps<T extends string = string> {
  items: readonly TabItem<T>[];
  value: T;
  onChange: (value: T) => void;
  variant?: "bar" | "pill";
  label: string;
  class?: string;
}

export function Tabs<T extends string>({ items, value, onChange, variant = "bar", label, class: className }: TabsProps<T>) {
  return (
    <div class={cx("ui-tabs", variant, className)} role="tablist" aria-label={label}>
      {items.map((it) => (
        <button
          key={it.id}
          type="button"
          role="tab"
          aria-selected={it.id === value}
          class="ui-tab"
          onClick={() => onChange(it.id)}
        >
          <span>{it.label}</span>
          {it.count !== undefined && <Badge tone={it.id === value ? "accent" : "neutral"}>{it.count}</Badge>}
        </button>
      ))}
    </div>
  );
}

export interface SegOption<T extends string = string> {
  value: T;
  label: string;
}

export interface SegmentedControlProps<T extends string = string> {
  options: readonly SegOption<T>[];
  value: T;
  onChange: (value: T) => void;
  label: string;
  class?: string;
}

export function SegmentedControl<T extends string>({ options, value, onChange, label, class: className }: SegmentedControlProps<T>) {
  return (
    <div class={cx("ui-seg", className)} role="group" aria-label={label}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          class="ui-seg-btn"
          aria-pressed={o.value === value}
          onClick={() => onChange(o.value)}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

export interface SectionHeaderProps {
  title: string;
  count?: number;
  attention?: boolean;
  open?: boolean;
  onToggle?: () => void;
  end?: ComponentChildren;
  class?: string;
}

export function SectionHeader({ title, count, attention, open = true, onToggle, end, class: className }: SectionHeaderProps) {
  const countBadge =
    count !== undefined ? <Badge tone={attention ? "beam" : "neutral"} variant={attention ? "solid" : "soft"}>{count}</Badge> : null;
  return (
    <div class={cx("ui-sec", attention && "attention", className)}>
      {onToggle ? (
        <button type="button" class="ui-sec-btn" aria-expanded={open} onClick={onToggle}>
          <span aria-hidden="true">{open ? "▾" : "▸"}</span>
          <span>{title}</span>
          {countBadge}
        </button>
      ) : (
        <>
          <span>{title}</span>
          {countBadge}
        </>
      )}
      {end && <span class="ui-sec-end">{end}</span>}
    </div>
  );
}

export interface ListRowProps {
  lead?: ComponentChildren;
  title: ComponentChildren;
  sub?: ComponentChildren;
  end?: ComponentChildren;
  selected?: boolean;
  onClick?: () => void;
  class?: string;
}

export function ListRow({ lead, title, sub, end, selected, onClick, class: className }: ListRowProps) {
  return (
    <button type="button" class={cx("ui-row", selected && "selected", className)} aria-current={selected ? "true" : undefined} onClick={onClick}>
      {lead && <span class="ui-row-lead">{lead}</span>}
      <span class="ui-row-body">
        <span class="ui-row-title">{title}</span>
        {sub && <span class="ui-row-sub">{sub}</span>}
      </span>
      {end && <span class="ui-row-end">{end}</span>}
    </button>
  );
}

export interface MeterProps {
  value: number;
  max?: number;
  tone?: Exclude<Tone, "neutral" | "info">;
  label?: string;
  class?: string;
}

export function Meter({ value, max = 100, tone = "ok", label, class: className }: MeterProps) {
  const pct = Math.max(0, Math.min(100, max > 0 ? Math.round((value / max) * 100) : 0));
  return (
    <div class={cx("ui-meter", className)} role="meter" aria-valuenow={value} aria-valuemin={0} aria-valuemax={max} aria-label={label}>
      <div class="ui-meter-track">
        <div class={cx("ui-meter-fill", tone)} style={{ width: `${pct}%` }} />
      </div>
      <span class="ui-meter-val">{pct}%</span>
    </div>
  );
}
