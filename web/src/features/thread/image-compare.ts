// V0.merge-brief-compare: what the compare viewer of a before/after pair computes. Pure: the pixel difference of two
// pictures, the areas that changed, the swipe line in the picture's own space and the view that brings an area into
// sight. The viewer (compare-ui.tsx) draws them; the tests run them without a browser.

import { MAX_SCALE, clampView, type Size, type View } from "../../ui/zoom.ts";

/** How the viewer shows a pair: side by side, a swipe line, one faded over the other, one then the other, or the
 *  changed pixels marked. */
export type CompareMode = "side" | "swipe" | "onion" | "blink" | "diff";

/** The modes in the order of their buttons and keys 1 to 5. Short labels: five fit a phone's width at 44 px each. */
export const COMPARE_MODES: readonly { mode: CompareMode; label: string; title: string }[] = [
  { mode: "side", label: "Side", title: "Side by side, zoomed together (1)" },
  { mode: "swipe", label: "Swipe", title: "Drag the line between before and after (2)" },
  { mode: "onion", label: "Fade", title: "After over before, see-through (3)" },
  { mode: "blink", label: "Blink", title: "Before, then after, in the same place (4, Space)" },
  { mode: "diff", label: "Diff", title: "The changed pixels marked (5)" },
];

export function isCompareMode(v: unknown): v is CompareMode {
  return typeof v === "string" && COMPARE_MODES.some((m) => m.mode === v);
}

/** An area of the picture, in its own pixels. */
export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface PixelDiff {
  /** the size compared: the larger of the two in each direction (both are laid at the top left) */
  width: number;
  height: number;
  /** RGBA, `width` × `height`: a changed pixel is marked, a pixel only one picture has is marked in its own colour,
   *  the rest is clear */
  mask: Uint8ClampedArray;
  changed: number;
  total: number;
  /** the changed areas, top to bottom, then left to right */
  regions: Rect[];
}

/** An RGBA picture as a canvas gives it. */
export interface Pixels {
  data: Uint8ClampedArray;
  width: number;
  height: number;
}

/** The mark of a changed pixel and of one only one picture covers. */
export const CHANGED_RGBA = [255, 0, 128, 255] as const;
export const ONLY_ONE_RGBA = [255, 160, 0, 255] as const;

// pixelmatch's YIQ distance: brightness counts most, as the eye sees it. 35215 is its largest value.
const MAX_YIQ = 35215;
function blend(c: number, a: number): number {
  return 255 + (c - 255) * a; // over white
}
function yiqDelta(a: Uint8ClampedArray, i: number, b: Uint8ClampedArray, j: number): number {
  const aa = a[i + 3] / 255;
  const ba = b[j + 3] / 255;
  const r1 = blend(a[i], aa), g1 = blend(a[i + 1], aa), b1 = blend(a[i + 2], aa);
  const r2 = blend(b[j], ba), g2 = blend(b[j + 1], ba), b2 = blend(b[j + 2], ba);
  const y = (r1 - r2) * 0.29889531 + (g1 - g2) * 0.58662247 + (b1 - b2) * 0.11448223;
  const iq = (r1 - r2) * 0.59597799 - (g1 - g2) * 0.2741761 - (b1 - b2) * 0.32180189;
  const q = (r1 - r2) * 0.21147017 - (g1 - g2) * 0.52261711 + (b1 - b2) * 0.31114694;
  return 0.5053 * y * y + 0.299 * iq * iq + 0.1957 * q * q;
}

/**
 * The difference of `before` and `after`, laid at the top left of the larger size. `threshold` (0 to 1) is how far a
 * colour may move before it counts: 0.1 passes the noise of compression and font smoothing, not a changed glyph.
 * `cell` is the grid the areas are found on: changed cells within one cell of each other are one area.
 */
export function pixelDiff(before: Pixels, after: Pixels, threshold = 0.1, cell = 16): PixelDiff {
  const width = Math.max(before.width, after.width);
  const height = Math.max(before.height, after.height);
  const mask = new Uint8ClampedArray(width * height * 4);
  const cols = Math.ceil(width / cell);
  const rows = Math.ceil(height / cell);
  const cells = new Uint8Array(cols * rows);
  const limit = MAX_YIQ * threshold * threshold;
  let changed = 0;
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const inA = x < before.width && y < before.height;
      const inB = x < after.width && y < after.height;
      let mark: readonly number[] | null = null;
      if (inA && inB) {
        if (yiqDelta(before.data, (y * before.width + x) * 4, after.data, (y * after.width + x) * 4) > limit) mark = CHANGED_RGBA;
      } else mark = ONLY_ONE_RGBA;
      if (!mark) continue;
      changed++;
      const o = (y * width + x) * 4;
      mask[o] = mark[0];
      mask[o + 1] = mark[1];
      mask[o + 2] = mark[2];
      mask[o + 3] = mark[3];
      cells[Math.floor(y / cell) * cols + Math.floor(x / cell)] = 1;
    }
  }
  return { width, height, mask, changed, total: width * height, regions: cellRegions(cells, cols, rows, cell, width, height) };
}

/** The changed cells as areas: cells that touch, or lie one cell apart, are one; at most `max`, the largest kept. */
export function cellRegions(cells: Uint8Array, cols: number, rows: number, cell: number, width: number, height: number, max = 99): Rect[] {
  const seen = new Uint8Array(cells.length);
  const out: Rect[] = [];
  const stack: number[] = [];
  for (let start = 0; start < cells.length; start++) {
    if (!cells[start] || seen[start]) continue;
    let x0 = cols, y0 = rows, x1 = -1, y1 = -1;
    seen[start] = 1;
    stack.push(start);
    while (stack.length) {
      const k = stack.pop() as number;
      const cx = k % cols;
      const cy = (k - cx) / cols;
      x0 = Math.min(x0, cx); x1 = Math.max(x1, cx);
      y0 = Math.min(y0, cy); y1 = Math.max(y1, cy);
      for (let dy = -2; dy <= 2; dy++) {
        for (let dx = -2; dx <= 2; dx++) {
          const nx = cx + dx;
          const ny = cy + dy;
          if (nx < 0 || ny < 0 || nx >= cols || ny >= rows) continue;
          const n = ny * cols + nx;
          if (cells[n] && !seen[n]) {
            seen[n] = 1;
            stack.push(n);
          }
        }
      }
    }
    const x = x0 * cell;
    const y = y0 * cell;
    out.push({ x, y, width: Math.min(width, (x1 + 1) * cell) - x, height: Math.min(height, (y1 + 1) * cell) - y });
  }
  const kept = out.length > max ? [...out].sort((a, b) => b.width * b.height - a.width * a.height).slice(0, max) : out;
  return kept.sort((a, b) => a.y - b.y || a.x - b.x);
}

/** "No pixel changed", "Under 0.01 % changed · 1 area", "2.4 % changed · 3 areas". */
export function diffSummary(d: Pick<PixelDiff, "changed" | "total" | "regions">): string {
  if (d.changed === 0) return "No pixel changed";
  const pct = (d.changed / Math.max(1, d.total)) * 100;
  const share = pct < 0.01 ? "Under 0.01 %" : `${pct < 1 ? pct.toFixed(2) : pct < 10 ? pct.toFixed(1).replace(/\.0$/, "") : Math.round(pct)} %`;
  const n = d.regions.length;
  return `${share} changed · ${n} ${n === 1 ? "area" : "areas"}`;
}

/** The fitted picture's left edge and width on the stage, under view `v` (it is drawn centred and scaled about its centre). */
function frameSpan(v: View, stage: Size, fitted: Size): { left: number; width: number } {
  const width = fitted.width * v.scale;
  return { left: stage.width / 2 + v.x - width / 2, width };
}

/** Where the swipe line at `lineX` (stage) crosses the picture, 0 (its left edge) to 1 (its right). */
export function swipeFraction(lineX: number, v: View, stage: Size, fitted: Size): number {
  const f = frameSpan(v, stage, fitted);
  if (f.width <= 0) return 0.5;
  return Math.min(1, Math.max(0, (lineX - f.left) / f.width));
}

/** The swipe line for a pointer at `x` on a stage `width` wide, kept 0 to 1 of it. */
export function swipeAt(x: number, width: number): number {
  return width > 0 ? Math.min(1, Math.max(0, x / width)) : 0.5;
}

/** The view that brings area `r` (picture pixels; the picture `natural`, fitted to `fitted`) to the stage's centre,
 *  zoomed so it fills about 60 % of the stage, never past the viewer's largest zoom nor below fit. */
export function focusView(r: Rect, natural: Size, stage: Size, fitted: Size): View {
  if (!(natural.width > 0 && fitted.width > 0)) return { scale: 1, x: 0, y: 0 };
  const k = fitted.width / natural.width; // stage px per picture px at fit
  const want = Math.min(stage.width / Math.max(1, r.width * k), stage.height / Math.max(1, r.height * k)) * 0.6;
  const scale = Math.min(MAX_SCALE, Math.max(1, want));
  const cx = (r.x + r.width / 2) * k - fitted.width / 2;
  const cy = (r.y + r.height / 2) * k - fitted.height / 2;
  const v = clampView({ scale, x: -cx * scale, y: -cy * scale }, stage, fitted);
  return { scale: v.scale, x: v.x + 0, y: v.y + 0 }; // no -0
}

/** The next index of `n` from `at` in direction `dir`, round the end; -1 when there is none. */
export function stepIndex(at: number, dir: 1 | -1, n: number): number {
  if (n <= 0) return -1;
  if (at < 0) return dir > 0 ? 0 : n - 1;
  return (at + dir + n) % n;
}

/** The blink's speeds, in ms per picture: the button goes round them. */
export const BLINK_SPEEDS = [250, 500, 1000] as const;
