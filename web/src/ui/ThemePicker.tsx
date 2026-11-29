// Visual ThemePicker built from the skin registry; shared between Desktop Settings, Phone Settings, and Workbench.
import { SKINS, type ColorMode, type SkinId } from "./theme.ts";
import { cx } from "./cx.ts";

export interface ThemePickerProps {
  value: SkinId;
  onChange: (skin: SkinId) => void;
  /** Which swatch palette to preview; resolves "system" via matchMedia when in a browser. */
  mode?: ColorMode;
  label?: string;
  class?: string;
}

function isDarkPreview(mode: ColorMode | undefined): boolean {
  if (mode === "dark") return true;
  if (mode === "light") return false;
  if (typeof window !== "undefined" && typeof window.matchMedia === "function") {
    return window.matchMedia("(prefers-color-scheme: dark)").matches;
  }
  return false;
}

export function ThemePicker({ value, onChange, mode = "system", label = "Style", class: className }: ThemePickerProps) {
  const dark = isDarkPreview(mode);
  return (
    <div class={cx("ui-tpick", className)} role="radiogroup" aria-label={label}>
      {SKINS.map((skin) => {
        const sw = dark ? skin.swatches.dark : skin.swatches.light;
        const on = skin.id === value;
        return (
          <button
            key={skin.id}
            type="button"
            role="radio"
            aria-checked={on}
            class="ui-tcard"
            onClick={() => onChange(skin.id)}
          >
            <span class="ui-tswatch" aria-hidden="true">
              <span style={{ background: sw.rail }} />
              <span class="ui-tswatch-body" style={{ background: sw.surface }}>
                <span class="ui-tswatch-dot" style={{ background: sw.beam }} />
                <span class="ui-tswatch-dot" style={{ background: sw.accent }} />
              </span>
            </span>
            <span class="ui-tcard-head">
              <span class="ui-tcard-name">{skin.name}</span>
              {on && <span class="ui-tcard-check" aria-hidden="true">✓</span>}
            </span>
            <span class="ui-tcard-tag">{skin.tagline}</span>
          </button>
        );
      })}
    </div>
  );
}
