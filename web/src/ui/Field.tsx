// Themeable Field, Input, Textarea, Select, SearchInput and Switch controls.
import type { ComponentChildren, ComponentProps, Ref } from "preact";
import { cx } from "./cx.ts";
import { Kbd } from "./Badge.tsx";

export interface FieldProps {
  label?: string;
  htmlFor?: string;
  hint?: string;
  error?: string | null;
  class?: string;
  children: ComponentChildren;
}

export function Field({ label, htmlFor, hint, error, class: className, children }: FieldProps) {
  return (
    <div class={cx("ui-field", className)}>
      {label && (
        <label class="ui-label" for={htmlFor}>
          {label}
        </label>
      )}
      {children}
      {error ? <span class="ui-err-msg" role="alert">{error}</span> : hint && <span class="ui-hint">{hint}</span>}
    </div>
  );
}

export function Input({ class: className, invalid, ...rest }: ComponentProps<"input"> & { invalid?: boolean }) {
  return <input {...rest} aria-invalid={invalid || rest["aria-invalid"]} class={cx("ui-input", typeof className === "string" ? className : undefined)} />;
}

export function Textarea({ class: className, invalid, ...rest }: ComponentProps<"textarea"> & { invalid?: boolean }) {
  return <textarea {...rest} aria-invalid={invalid || rest["aria-invalid"]} class={cx("ui-textarea", typeof className === "string" ? className : undefined)} />;
}

export function Select({ class: className, invalid, ...rest }: ComponentProps<"select"> & { invalid?: boolean }) {
  return <select {...rest} aria-invalid={invalid || rest["aria-invalid"]} class={cx("ui-select", typeof className === "string" ? className : undefined)} />;
}

export interface SearchInputProps {
  as?: "div" | "label";
  value: string;
  onInput: (value: string) => void;
  onKeyDown?: (e: KeyboardEvent) => void;
  inputRef?: Ref<HTMLInputElement>;
  type?: "search" | "text";
  spellcheck?: boolean;
  enterKeyHint?: ComponentProps<"input">["enterKeyHint"];
  placeholder?: string;
  kbd?: string;
  kbdAlways?: boolean;
  icon?: ComponentChildren | null;
  end?: ComponentChildren;
  label?: string;
  class?: string;
}

export function SearchInput({
  as: Tag = "div",
  value,
  onInput,
  onKeyDown,
  inputRef,
  type = "search",
  spellcheck,
  enterKeyHint,
  placeholder = "Search…",
  kbd,
  kbdAlways,
  icon = "⌕",
  end,
  label = "Search",
  class: className,
}: SearchInputProps) {
  const common = {
    ref: inputRef,
    value,
    placeholder,
    "aria-label": label,
    spellcheck,
    enterKeyHint,
    onInput: (e: Event) => onInput((e.currentTarget as HTMLInputElement).value),
    onKeyDown,
  };
  return (
    <Tag class={cx("ui-search", className)}>
      {icon !== null && <span aria-hidden="true">{icon}</span>}
      {type === "text" ? <input {...common} type="text" /> : <input {...common} type="search" />}
      {end}
      {kbd && (kbdAlways || !value) && <Kbd>{kbd}</Kbd>}
    </Tag>
  );
}

export interface SwitchProps {
  checked: boolean;
  onChange: (checked: boolean) => void;
  label: string;
  disabled?: boolean;
  class?: string;
}

export function Switch({ checked, onChange, label, disabled, class: className }: SwitchProps) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      class={cx("ui-switch", className)}
      onClick={() => onChange(!checked)}
    />
  );
}
