// Visual ThemePicker built from the skin registry; shared between Desktop Settings, Phone Settings, and Workbench.
import { useEffect, useRef, useState } from "preact/hooks";
import { SKINS, type ColorMode, type SkinId } from "./theme.ts";
import { cx } from "./cx.ts";
import { CheckIcon } from "./Glyphs.tsx";

export interface ThemePickerProps {
  value: SkinId;
  onChange: (skin: SkinId) => void;
  /** Which swatch palette to preview; resolves "system" via matchMedia when in a browser. */
  mode?: ColorMode;
  label?: string;
  class?: string;
}

/** The preview's marks on a rail: Velvet Meadow's is dark in the light theme too. */
const railInk = (hex: string) => (parseInt(hex.slice(3, 5), 16) < 128 ? "#ffffff" : "#1a1a1a");

function systemPrefersDark(): boolean {
  if (typeof window !== "undefined" && typeof window.matchMedia === "function") {
    return window.matchMedia("(prefers-color-scheme: dark)").matches;
  }
  return false;
}

export function ThemePicker({ value, onChange, mode = "system", label = "Style", class: className }: ThemePickerProps) {
  const [sysDark, setSysDark] = useState(systemPrefersDark);
  const groupRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (mode !== "system" || typeof window === "undefined" || typeof window.matchMedia !== "function") return;
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const sync = () => setSysDark(mq.matches);
    sync();
    mq.addEventListener("change", sync);
    return () => mq.removeEventListener("change", sync);
  }, [mode]);

  const dark = mode === "dark" ? true : mode === "light" ? false : sysDark;
  const activeIdx = Math.max(
    0,
    SKINS.findIndex((s) => s.id === value),
  );

  const onKeyDown = (e: KeyboardEvent) => {
    if (SKINS.length <= 1) return;
    let next: number | null = null;
    if (e.key === "ArrowRight" || e.key === "ArrowDown") next = (activeIdx + 1) % SKINS.length;
    else if (e.key === "ArrowLeft" || e.key === "ArrowUp") next = (activeIdx - 1 + SKINS.length) % SKINS.length;
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = SKINS.length - 1;
    if (next === null) return;
    e.preventDefault();
    e.stopPropagation();
    onChange(SKINS[next].id);
    groupRef.current?.querySelectorAll<HTMLButtonElement>('[role="radio"]')?.[next]?.focus();
  };

  return (
    <div ref={groupRef} class={cx("ui-tpick", className)} role="radiogroup" aria-label={label} onKeyDown={onKeyDown}>
      {SKINS.map((skin, i) => {
        const sw = dark ? skin.swatches.dark : skin.swatches.light;
        const on = skin.id === value;
        return (
          <button
            key={skin.id}
            type="button"
            role="radio"
            aria-checked={on}
            tabIndex={i === activeIdx ? 0 : -1}
            class="ui-tcard"
            onClick={() => onChange(skin.id)}
          >
            <span class="ui-tswatch" aria-hidden="true" style={{ background: sw.surface, color: dark ? "#ffffff" : "#1a1a1a" }}>
              <span class="ui-tswatch-rail" style={{ background: sw.rail, color: railInk(sw.rail) }}>
                <i style={{ background: sw.beam }} />
                <i />
                <i />
              </span>
              <span class="ui-tswatch-list">
                <i style={{ background: sw.beam, opacity: 1 }} />
                <i />
                <i />
                <i />
              </span>
              <span class="ui-tswatch-page">
                <i style={{ background: sw.accent }} />
                <i />
                <i style={{ background: sw.accent }} />
              </span>
            </span>
            <span class="ui-tcard-head">
              <span class="ui-tcard-name">{skin.name}</span>
              {on && <span class="ui-tcard-check" aria-hidden="true"><CheckIcon size={10} /></span>}
            </span>
            <span class="ui-tcard-tag">{skin.tagline}</span>
          </button>
        );
      })}
    </div>
  );
}
