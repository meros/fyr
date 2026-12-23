// Theme engine for Fyr's component library and client shell.
//
// Two orthogonal axes:
//   1. Color scheme (`data-theme`: "light" | "dark", or unset for system preference)
//   2. Visual skin (`data-skin`: "warm" | "ceramic" | "botanical" | "aurora" | "solstice" | "meadow")
//
// Every skin implements the same semantic + structural token contract in `themes.css`,
// so components stay flexible across distinct aesthetics (sculpted 3D ceramic, frosted glass,
// calm warm paper) without breaking layout density, contrast, or touch targets.

import { storedGet, storedSet } from "../state/prefs.ts";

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
      light: { rail: "#f2f4f7", surface: "#eaecef", accent: "#0369a1", beam: "#f59e0b" },
      dark: { rail: "#141720", surface: "#0e1016", accent: "#38bdf8", beam: "#fbbf24" },
    },
  },
  {
    id: "botanical",
    name: "Botanical Glass",
    tagline: "Frosted matcha and yuzu panels with specular rims and spring lift.",
    swatches: {
      light: { rail: "#eef5f0", surface: "#ffffff", accent: "#046348", beam: "#f59e0b" },
      dark: { rail: "#09120e", surface: "#12211a", accent: "#34d399", beam: "#facc15" },
    },
  },
  {
    id: "aurora",
    name: "Nordic Aurora",
    tagline: "Deep obsidian glass with aurora mint-teal, iris and beacon gold.",
    swatches: {
      light: { rail: "#eef3f9", surface: "#ffffff", accent: "#0c625b", beam: "#f59e0b" },
      dark: { rail: "#080c15", surface: "#121a2d", accent: "#2dd4bf", beam: "#fbbf24" },
    },
  },
  {
    id: "solstice",
    name: "Solstice Prism",
    tagline: "Warm sunset glass in apricot, plum and luminous rose-violet.",
    swatches: {
      light: { rail: "#f8f4f7", surface: "#ffffff", accent: "#7e22ce", beam: "#f97316" },
      dark: { rail: "#100b16", surface: "#1c1428", accent: "#c084fc", beam: "#fb923c" },
    },
  },
  {
    id: "meadow",
    name: "Velvet Meadow",
    tagline: "Deep pine-teal rail, frosted sage surfaces and warm honey gold.",
    swatches: {
      light: { rail: "#122922", surface: "#ecf1ec", accent: "#0b5d56", beam: "#f59e0b" },
      dark: { rail: "#0c1e18", surface: "#08110e", accent: "#2dd4bf", beam: "#fbbf24" },
    },
  },
];

export const SKIN_SURFACES: Record<SkinId, { light: string; dark: string }> = {
  warm: { light: "#f9f6f1", dark: "#161412" },
  ceramic: { light: "#eaecef", dark: "#0e1016" },
  botanical: { light: "#eef5f0", dark: "#09120e" },
  aurora: { light: "#eef3f9", dark: "#080c15" },
  solstice: { light: "#f8f4f7", dark: "#100b16" },
  meadow: { light: "#ecf1ec", dark: "#08110e" },
};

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

/**
 * Sync `<meta name="theme-color">`, `apple-mobile-web-app-status-bar-style` and `color-scheme`
 * to the active theme (`data-theme` or system preference) and skin (`data-skin`). Reads the
 * computed `--surface` token when available and falls back to `SKIN_SURFACES`.
 */
export function syncThemeColor(
  doc?: Pick<Document, "documentElement" | "head" | "querySelector" | "querySelectorAll" | "createElement"> | null,
  prefersDark?: boolean,
): string | null {
  const d = doc ?? (typeof document !== "undefined" ? document : null);
  if (!d) return null;
  const root = d.documentElement;
  const themeAttr = root?.getAttribute("data-theme");
  const skinAttr = root?.getAttribute("data-skin");
  const skin: SkinId = isSkinId(skinAttr) ? skinAttr : DEFAULT_SKIN;
  const dark =
    themeAttr === "dark"
      ? true
      : themeAttr === "light"
        ? false
        : typeof prefersDark === "boolean"
          ? prefersDark
          : typeof window !== "undefined" && typeof window.matchMedia === "function"
            ? window.matchMedia("(prefers-color-scheme: dark)").matches
            : false;

  let surface = "";
  if (root && typeof getComputedStyle === "function" && !doc) {
    try {
      surface = getComputedStyle(root).getPropertyValue("--surface").trim();
    } catch {
      surface = "";
    }
  }
  const color = surface || SKIN_SURFACES[skin][dark ? "dark" : "light"];

  if (root?.style) {
    root.style.colorScheme = themeAttr === "light" || themeAttr === "dark" ? themeAttr : "light dark";
  }
  const head = d.head;
  if (head) {
    const metas = Array.from(d.querySelectorAll('meta[name="theme-color"]'));
    let primary = metas[0];
    if (!primary) {
      primary = d.createElement("meta");
      primary.setAttribute("name", "theme-color");
      head.appendChild(primary);
    }
    primary.removeAttribute("media");
    primary.setAttribute("content", color);
    for (let i = 1; i < metas.length; i++) metas[i].remove();

    const statusBar = d.querySelector('meta[name="apple-mobile-web-app-status-bar-style"]');
    if (statusBar) statusBar.setAttribute("content", dark ? "black-translucent" : "default");
  }
  return color;
}

export function applySkin(id: SkinId, root?: HTMLElement | null): void {
  const target = root ?? (typeof document !== "undefined" ? document.documentElement : null);
  if (target) {
    if (id === DEFAULT_SKIN) target.removeAttribute("data-skin");
    else target.setAttribute("data-skin", id);
  }
  storedSet(SKIN_KEY, id === DEFAULT_SKIN ? null : id);
  if (!root) syncThemeColor();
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

/** Pick a WCAG-contrasting ink (#ffffff or #111318) for a #rrggbb accent, checking both the solid
 *  color and the 16%-white top stop of `--ui-btn-primary-bg` so primary buttons stay legible on any hue. */
export function contrastInkForHex(hex: string): "#ffffff" | "#111318" {
  const r = parseInt(hex.slice(1, 3), 16);
  const g = parseInt(hex.slice(3, 5), 16);
  const b = parseInt(hex.slice(5, 7), 16);
  const relLum = (c: [number, number, number]) => {
    const [lr, lg, lb] = c.map((v) => {
      const s = v / 255;
      return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * lr + 0.7152 * lg + 0.0722 * lb;
  };
  const ratio = (l1: number, l2: number) => (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
  const lBg = relLum([r, g, b]);
  const lTop = relLum([r * 0.84 + 255 * 0.16, g * 0.84 + 255 * 0.16, b * 0.84 + 255 * 0.16]);
  const lDark = relLum([17, 19, 24]);
  const lLight = 1;
  const minWhite = Math.min(ratio(lLight, lBg), ratio(lLight, lTop));
  const minDark = Math.min(ratio(lDark, lBg), ratio(lDark, lTop));
  return minDark > minWhite ? "#111318" : "#ffffff";
}

/** Convert a bounded custom theme patch into CSS custom properties safe to apply on a container or root. */
export function customTokensToStyle(patch: CustomThemePatch): Record<string, string> {
  const vars: Record<string, string> = {};
  if (patch.accent && HEX_COLOR.test(patch.accent)) {
    const ink = contrastInkForHex(patch.accent);
    vars["--ui-accent"] = patch.accent;
    vars["--ui-on-accent"] = ink;
    vars["--ui-btn-primary-bg"] = `linear-gradient(180deg, color-mix(in srgb, #ffffff 16%, ${patch.accent}), ${patch.accent})`;
    vars["--ui-btn-primary-ink"] = ink;
    vars["--ui-btn-primary-border"] = patch.accent;
    vars["--ui-accent-wash"] = `color-mix(in srgb, ${patch.accent} 13%, transparent)`;
    vars["--ui-accent-border"] = `color-mix(in srgb, ${patch.accent} 34%, transparent)`;
    vars["--ui-accent-glow"] = `color-mix(in srgb, ${patch.accent} 32%, transparent)`;
    vars["--harbour"] = patch.accent;
    vars["--on-harbour"] = ink;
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
