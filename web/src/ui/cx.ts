// Shared semantic types and class-name helper for the Fyr themeable component library.

export type Tone = "neutral" | "accent" | "beam" | "ok" | "err" | "info";
export type Size = "xs" | "sm" | "md";
export type SurfaceElevation = "flat" | "raised" | "float";

/** Join truthy class names with a single space. */
export function cx(...parts: (string | false | null | undefined)[]): string {
  let out = "";
  for (const p of parts) {
    if (!p) continue;
    out = out ? `${out} ${p}` : p;
  }
  return out;
}
