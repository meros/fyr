// V0.beam-halo: the logo's halo never moves, and the conversation dimmed around a focused decision keeps
// its text readable (WCAG AA, 4.5:1) in all six skins and both themes. The palettes and rules are found by
// selector in whichever stylesheet holds them (test/source.ts).
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { cssFor, cssRules } from "./source.ts";
import { withMount } from "./dom.ts";
import { BrandMark } from "../src/ui/icons.tsx";

const SKINS = ["warm", "ceramic", "botanical", "aurora", "solstice", "meadow"];
const KEYS = ["surface", "raised", "ink", "ink-muted"] as const;

/** The custom properties the rules for exactly `sel` set, outside any @media, in source order. */
function block(sel: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const r of cssFor(sel)) if (!r.media) for (const m of r.body.matchAll(/(--[\w-]+)\s*:\s*([^;]+);?/g)) out[m[1].slice(2)] = m[2].trim();
  return out;
}
const light0 = block(":root");
const dark0 = { ...light0, ...block(':root[data-theme="dark"]') };
function palette(skin: string, dark: boolean): Record<string, string> {
  const own = dark ? { ...block(`[data-skin="${skin}"]`), ...block(`[data-theme="dark"] [data-skin="${skin}"]`) } : block(`[data-skin="${skin}"]`);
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

const dim = Number(light0["lamp-dim"]);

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
  const dims = cssRules().filter((r) => /var\(--lamp-dim\)/.test(r.body));
  assert.ok(dims.length > 0, "a rule applies --lamp-dim");
  for (const r of dims) assert.match(r.selector, /:has\([^{]*:focus-within\)[^{]*\.convo-in>/, "the dim is keyed on focus-within, never on a card's arrival");
  const still = cssFor(".convo-in>*").filter((r) => /prefers-reduced-motion:\s*reduce/.test(r.media ?? ""));
  assert.ok(
    still.some((r) => /transition:\s*none/.test(r.body)),
    "under reduced motion the conversation's groups do not transition",
  );
});

test("the beam halo never moves", () => {
  const rules = cssRules().filter((r) => /^\.lamp-halo\b/.test(r.selector));
  assert.ok(rules.length >= 2, "the halo has its rules");
  for (const r of rules) assert.doesNotMatch(r.body, /animation|transition/, `${r.selector} moves`);
  const lit = cssFor('.lamp-halo[data-lit="on"]');
  assert.ok(lit.length > 0, "the lit halo has a rule");
  assert.ok(
    lit.some((r) => /var\(--beam-tint\)/.test(r.body)),
    "the halo is drawn from the beam tier",
  );
});

test("the brand mark lights its halo only when Your move has something", () => {
  for (const lit of [true, false])
    withMount(h(BrandMark, { size: 32, lit }), (m) => {
      assert.equal(m.one(".lamp-halo").getAttribute("data-lit"), lit ? "on" : "off");
    });
});
