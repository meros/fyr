// Theme engine for Fyr's component library and client shell.
//
// Two orthogonal axes:
//   1. Color scheme (`data-theme`: "light" | "dark", or unset for system preference)
//   2. Visual skin (`data-skin`: "warm" | "beacon" | "tactile" | "glass" | "citrus" | "signal")
//
// Every skin implements the same semantic + structural token contract in `themes.css`,
// so components stay flexible across distinct aesthetics without breaking layout density,
// contrast, or touch targets.

import { storedGet, storedSet } from "../prefs.ts";

export type ColorMode = "system" | "light" | "dark";

export const SKIN_IDS = ["warm", "beacon", "tactile", "glass", "citrus", "signal"] as const;
export type SkinId = (typeof SKIN_IDS)[number];

export const DEFAULT_SKIN: SkinId = "warm";
export const SKIN_KEY = "fyr.skin";

export interface SkinSwatches {
  rail: string;
  surface: string;
  accent: string;
  beam: string;
}

export interface SkinMeta {
  id: SkinId;
  name: string;
  tagline: string;
  /** Preview swatches in light and dark mode for ThemePicker cards. */
  swatches: {
    light: SkinSwatches;
    dark: SkinSwatches;
  };
}

export const SKINS: readonly SkinMeta[] = [
  {
    id: "warm",
    name: "Warm Paper",
    tagline: "Classic calm Fyr paper and espresso ink.",
    swatches: {
      light: { rail: "#f3eee7", surface: "#f9f6f1", accent: "#292420", beam: "#ee9512" },
      dark: { rail: "#100f0d", surface: "#161412", accent: "#f1ebe3", beam: "#f5a524" },
    },
  },
  {
    id: "beacon",
    name: "Nordic Beacon",
    tagline: "Baltic navy rail, crisp porcelain, fjord blue and amber.",
    swatches: {
      light: { rail: "#0f1c32", surface: "#f3f6fb", accent: "#2563eb", beam: "#f59e0b" },
      dark: { rail: "#080f1d", surface: "#0d1524", accent: "#3b82f6", beam: "#fbbf24" },
    },
  },
  {
    id: "tactile",
    name: "Tactile Studio",
    tagline: "Crisp borders, physical press shadows, tangerine and violet.",
    swatches: {
      light: { rail: "#f1efe8", surface: "#faf9f5", accent: "#7c3aed", beam: "#ff6b2b" },
      dark: { rail: "#0c0c0e", surface: "#121215", accent: "#a78bfa", beam: "#ff7b42" },
    },
  },
  {
    id: "glass",
    name: "Luminous Glass",
    tagline: "Frosted indigo obsidian and pearlescent daylight glow.",
    swatches: {
      light: { rail: "#e8ebf8", surface: "#f1f3fa", accent: "#4f46e5", beam: "#d97706" },
      dark: { rail: "#080b14", surface: "#0b0e17", accent: "#818cf8", beam: "#fbbf24" },
    },
  },
  {
    id: "citrus",
    name: "Citrus & Matcha",
    tagline: "Fresh alabaster-mint, bubbly shapes, matcha and yuzu washes.",
    swatches: {
      light: { rail: "#edf3eb", surface: "#f7faf6", accent: "#16a34a", beam: "#f59e0b" },
      dark: { rail: "#0b110d", surface: "#101713", accent: "#22c55e", beam: "#facc15" },
    },
  },
  {
    id: "signal",
    name: "Signal Deck",
    tagline: "High-contrast cockpit with 3px signal stripes and electric teal.",
    swatches: {
      light: { rail: "#ffffff", surface: "#f5f6f8", accent: "#2563eb", beam: "#f59e0b" },
      dark: { rail: "#111319", surface: "#090a0d", accent: "#3b82f6", beam: "#ffaa00" },
    },
  },
];

const SKIN_SET = new Set<string>(SKIN_IDS);

export function isSkinId(v: string | null | undefined): v is SkinId {
  return !!v && SKIN_SET.has(v);
}

export function skinById(id: string | null | undefined): SkinMeta {
  return SKINS.find((s) => s.id === id) ?? SKINS[0];
}

export function readSkin(): SkinId {
  const v = storedGet(SKIN_KEY);
  return isSkinId(v) ? v : DEFAULT_SKIN;
}

export function applySkin(id: SkinId, root?: HTMLElement | null): void {
  const target = root ?? (typeof document !== "undefined" ? document.documentElement : null);
  if (target) {
    if (id === DEFAULT_SKIN) target.removeAttribute("data-skin");
    else target.setAttribute("data-skin", id);
  }
  storedSet(SKIN_KEY, id === DEFAULT_SKIN ? null : id);
}

// ---- Bounded custom theme overrides ("within reason") ----

export type RadiusPreset = "sharp" | "balanced" | "soft" | "pill";

export const RADIUS_PRESETS: Record<RadiusPreset, { xs: string; s: string; m: string; l: string; btn: string }> = {
  sharp: { xs: "4px", s: "6px", m: "8px", l: "10px", btn: "6px" },
  balanced: { xs: "5px", s: "8px", m: "12px", l: "16px", btn: "9px" },
  soft: { xs: "6px", s: "10px", m: "14px", l: "18px", btn: "12px" },
  pill: { xs: "6px", s: "10px", m: "16px", l: "20px", btn: "999px" },
};

export interface CustomThemePatch {
  accent?: string;
  radius?: RadiusPreset;
  borderWidth?: "1px" | "1.5px";
  cardStripe?: "0px" | "3.5px";
}

const HEX_COLOR = /^#[0-9a-fA-F]{6}$/;

/** Convert a bounded custom theme patch into CSS custom properties safe to apply on a container or root. */
export function customTokensToStyle(patch: CustomThemePatch): Record<string, string> {
  const vars: Record<string, string> = {};
  if (patch.accent && HEX_COLOR.test(patch.accent)) {
    vars["--ui-accent"] = patch.accent;
    vars["--ui-btn-primary-bg"] = patch.accent;
    vars["--ui-btn-primary-border"] = patch.accent;
    vars["--ui-accent-wash"] = `color-mix(in srgb, ${patch.accent} 13%, transparent)`;
    vars["--ui-accent-border"] = `color-mix(in srgb, ${patch.accent} 34%, transparent)`;
    vars["--harbour"] = patch.accent;
  }
  if (patch.radius && RADIUS_PRESETS[patch.radius]) {
    const r = RADIUS_PRESETS[patch.radius];
    vars["--ui-radius-xs"] = r.xs;
    vars["--ui-radius-s"] = r.s;
    vars["--ui-radius-m"] = r.m;
    vars["--ui-radius-l"] = r.l;
    vars["--ui-btn-radius"] = r.btn;
    vars["--r-s"] = r.s;
    vars["--r-m"] = r.m;
    vars["--r-l"] = r.l;
  }
  if (patch.borderWidth === "1px" || patch.borderWidth === "1.5px") {
    vars["--ui-border-w"] = patch.borderWidth;
  }
  if (patch.cardStripe === "0px" || patch.cardStripe === "3.5px") {
    vars["--ui-card-stripe"] = patch.cardStripe;
  }
  return vars;
}
