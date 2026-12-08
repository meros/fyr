// V0.beam-halo: the logo's halo never moves, and the conversation dimmed around a focused decision keeps
// its text readable (WCAG AA, 4.5:1) in all six skins and both themes.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const src = new URL("../src/", import.meta.url).pathname;
const strip = (s: string) => s.replace(/\/\*[\s\S]*?\*\//g, "");
const read = (f: string) => strip(readFileSync(src + f, "utf8"));
const base = read("base.css");
const cards = read("cards.css");
const themes = read("ui/themes.css");

const SKINS = ["warm", "ceramic", "botanical", "aurora", "solstice", "meadow"];
const KEYS = ["surface", "raised", "ink", "ink-muted"] as const;

/** The custom properties set in the first block whose selector is exactly `sel`. */
function block(css: string, sel: string): Record<string, string> {
  const i = css.indexOf(sel + " {") >= 0 ? css.indexOf(sel + " {") : css.indexOf(sel + "{");
  if (i < 0) return {};
  const body = css.slice(css.indexOf("{", i) + 1, css.indexOf("}", i));
  return Object.fromEntries([...body.matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)].map((m) => [m[1].slice(2), m[2].trim()]));
}
const light0 = block(base, ":root");
const dark0 = { ...light0, ...block(base, ':root[data-theme="dark"]') };
function palette(skin: string, dark: boolean): Record<string, string> {
  const own = dark ? { ...block(themes, `[data-skin="${skin}"]`), ...block(themes, `[data-theme="dark"] [data-skin="${skin}"]`) } : block(themes, `[data-skin="${skin}"]`);
  return { ...(dark ? dark0 : light0), ...own };
}

const rgb = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
const lum = (c: number[]) => {
  const [r, g, b] = c.map((v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a: number[], b: number[]) => {
  const [x, y] = [lum(a), lum(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
};
/** fg composited at alpha a over bg */
const over = (fg: number[], bg: number[], a: number) => fg.map((v, i) => a * v + (1 - a) * bg[i]);

const dim = Number(cards.match(/--lamp-dim:\s*([\d.]+)/)?.[1]);

test("lamp focus dims a little, and its dimmed text still reads at 4.5:1 in every skin and theme", () => {
  assert.ok(dim > 0 && dim < 1, `--lamp-dim is an opacity below 1 (${dim})`);
  const low: string[] = [];
  for (const skin of SKINS)
    for (const dark of [false, true]) {
      const p = palette(skin, dark);
      for (const k of KEYS) assert.match(p[k] ?? "", /^#[0-9a-f]{6}$/i, `${skin} ${dark ? "dark" : "light"}: --${k}`);
      const s = rgb(p.surface);
      // The dimmed group is composited over the conversation's surface: a message on the surface, or one in a raised card.
      for (const bgKey of ["surface", "raised"] as const) {
        const bg = over(rgb(p[bgKey]), s, dim);
        for (const fg of ["ink", "ink-muted"] as const) {
          const c = contrast(over(rgb(p[fg]), s, dim), bg);
          if (c < 4.5) low.push(`${skin} ${dark ? "dark" : "light"} ${fg} on ${bgKey}: ${c.toFixed(2)}`);
        }
      }
    }
  assert.deepEqual(low, []);
});

test("lamp focus follows the owner's focus and is still under reduced motion", () => {
  assert.match(cards, /:has\([^{]*:focus-within\)[^{]*\.convo-in>/, "the dim is keyed on focus-within, never on a card's arrival");
  assert.match(cards, /@media \(prefers-reduced-motion:\s*reduce\)\{\.convo-in>\*\{transition:none\}\}/);
});

test("the beam halo never moves", () => {
  const rules = [...base.matchAll(/(\.lamp-halo[^{,]*)\{([^}]*)\}/g)];
  assert.ok(rules.length >= 2, "the halo rules are in base.css");
  for (const [, sel, body] of rules) assert.doesNotMatch(body, /animation|transition/, `${sel} moves`);
  assert.match(base, /\.lamp-halo\[data-lit="on"\]\{/);
  assert.match(base, /\.lamp-halo\[data-lit="on"\]\{[^}]*var\(--beam-tint\)/, "the halo is drawn from the beam tier");
});
