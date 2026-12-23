// The web app manifest (SPEC 0.5 V0.15). Colours come from the design tokens in src/base.css.
import { iconUrl } from "../src/ui/icon-paths.ts";

export const THEME = { light: "#f9f6f1", dark: "#161412" } as const; // --surface, light and dark

export const ICONS = [
  { src: iconUrl("any192"), sizes: "192x192", type: "image/png", purpose: "any" },
  { src: iconUrl("any512"), sizes: "512x512", type: "image/png", purpose: "any" },
  { src: iconUrl("maskable512"), sizes: "512x512", type: "image/png", purpose: "maskable" },
];

export function manifest() {
  return {
    id: "/",
    name: "Fyr",
    short_name: "Fyr",
    description: "The inbox for your coding agents.",
    start_url: "/",
    scope: "/",
    display: "standalone",
    orientation: "any",
    // Dark surface prevents a bright cream splash flash when launching in dark mode;
    // index.html's media-qualified + pre-paint theme-color metas match the active theme immediately.
    background_color: THEME.dark,
    theme_color: THEME.dark,
    icons: ICONS,
  };
}
