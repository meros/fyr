// Theme engine for Fyr's component library and client shell.
//
// Two orthogonal axes:
//   1. Color scheme (`data-theme`: "light" | "dark", or unset for system preference)
//   2. Visual skin (`data-skin`: "warm" | "ceramic" | "botanical" | "aurora" | "solstice" | "meadow")
//
// Every skin implements the same semantic + structural token contract in `themes.css`,
// so components stay flexible across distinct aesthetics (sculpted 3D ceramic, frosted glass,
// calm warm paper) without breaking layout density, contrast, or touch targets.

import { storedGet, storedSet } from "../prefs.ts";

export type ColorMode = "system" | "light" | "dark";

export const SKIN_IDS = ["warm", "ceramic", "botanical", "aurora", "solstice", "meadow"] as const;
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
    id: "ceramic",
    name: "Ceramic Studio",
    tagline: "Sculpted soft-3D bevels, recessed wells, glazed sky & emerald.",
    swatches: {
      light: { rail: "#f2f4f7", surface: "#eaecef", accent: "#0284c7", beam: "#f59e0b" },
      dark: { rail: "#141720", surface: "#0e1016", accent: "#38bdf8", beam: "#fbbf24" },
    },
  },
  {
    id: "botanical",
    name: "Botanical Glass",
    tagline: "Frosted matcha and yuzu panels with specular rims and spring lift.",
    swatches: {
      light: { rail: "#eef5f0", surface: "#ffffff", accent: "#059669", beam: "#f59e0b" },
      dark: { rail: "#09120e", surface: "#12211a", accent: "#34d399", beam: "#facc15" },
    },
  },
  {
    id: "aurora",
    name: "Nordic Aurora",
    tagline: "Deep obsidian glass with aurora mint-teal, iris and beacon gold.",
    swatches: {
      light: { rail: "#eef3f9", surface: "#ffffff", accent: "#0d9488", beam: "#d97706" },
      dark: { rail: "#080c15", surface: "#121a2d", accent: "#2dd4bf", beam: "#fbbf24" },
    },
  },
  {
    id: "solstice",
    name: "Solstice Prism",
    tagline: "Warm sunset glass in apricot, plum and luminous rose-violet.",
    swatches: {
      light: { rail: "#f8f4f7", surface: "#ffffff", accent: "#9333ea", beam: "#f97316" },
      dark: { rail: "#100b16", surface: "#1c1428", accent: "#c084fc", beam: "#fb923c" },
    },
  },
  {
    id: "meadow",
    name: "Velvet Meadow",
    tagline: "Deep pine-teal rail, frosted sage surfaces and warm honey gold.",
    swatches: {
      light: { rail: "#122922", surface: "#ecf1ec", accent: "#0f766e", beam: "#f59e0b" },
      dark: { rail: "#0c1e18", surface: "#08110e", accent: "#2dd4bf", beam: "#fbbf24" },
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
  balanced: { xs: "6px", s: "10px", m: "14px", l: "18px", btn: "11px" },
  soft: { xs: "7px", s: "12px", m: "16px", l: "20px", btn: "13px" },
  pill: { xs: "7px", s: "12px", m: "16px", l: "20px", btn: "999px" },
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
    vars["--ui-btn-primary-bg"] = `linear-gradient(180deg, color-mix(in srgb, #ffffff 16%, ${patch.accent}), ${patch.accent})`;
    vars["--ui-btn-primary-border"] = patch.accent;
    vars["--ui-accent-wash"] = `color-mix(in srgb, ${patch.accent} 13%, transparent)`;
    vars["--ui-accent-border"] = `color-mix(in srgb, ${patch.accent} 34%, transparent)`;
    vars["--ui-accent-glow"] = `color-mix(in srgb, ${patch.accent} 32%, transparent)`;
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
