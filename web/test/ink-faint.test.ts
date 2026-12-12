// V0.ink-faint-text: text never uses ink-faint (SPEC U9; design/system/README.md, Colour). `ink` is for text,
// `ink-muted` for metadata, `ink-faint` for icons and dividers only. A rule that colours its element with ink-faint
// (color, or fill on SVG text) must be one of the marks below: a chevron, an arrow, a separator glyph, a grip.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

const src = new URL("../src/", import.meta.url).pathname;
function files(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? files(join(dir, e.name)) : e.name.endsWith(".css") ? [join(dir, e.name)] : [],
  );
}
const strip = (s: string) => s.replace(/\/\*[\s\S]*?\*\//g, "");

// Each selector here colours a glyph that is not read as a word. Add one only for a mark, never for a label,
// a count, a time, a hint or a disabled control: those take ink-muted.
const MARKS = new Set([
  ".chev", // settings.css: the row's ▸
  ".lv-h .chev",
  ".sg-chev",
  ".chg-chev",
  ".prv-chev",
  ".m-lensb .lchev",
  ".pfb .lchev",
  ".tdc .tdchev",
  ".m-chip.tdc .tdchev",
  ".tdc .tdhot::before", // the "· " before the hot count
  ".m-chip.tdc .tdhot::before",
  ".st-cs .ell::before", // the "· " separator
  ".pbpipe li+li::before", // the → between stages
  ".stp-h .sep", // the · in a settings path
  ".prv-br .arr", // the → between branches
  ".dl .sg", // the +/− gutter of a diff line
  ".grip", // the drag handle
  ".star", // the default's ☆
  ".sti.none .ic", // the state icon of an empty lens
  ".ibtn.bell.denied,.ibtn.bell.unsupported", // the bell icon button
  ".nstep.run>span[aria-hidden]", // the ▸ of a run step
]);

function uses(): string[] {
  const out: string[] = [];
  for (const p of files(src)) {
    const name = p.slice(src.length);
    // Innermost rules only: an @media block's own braces never hold a declaration.
    for (const m of strip(readFileSync(p, "utf8")).matchAll(/([^{}]*)\{([^{}]*)\}/g)) {
      const sel = m[1].trim().replace(/\s+/g, " ");
      if (/(?:^|[;\s])(?:color|fill)\s*:\s*var\(--(?:ui-)?ink-faint\)/.test(m[2]) && !MARKS.has(sel)) out.push(`${name}: ${sel}`);
    }
  }
  return out;
}

test("text never uses ink-faint: a rule that colours with it is an icon or a divider", () => {
  assert.deepEqual(uses(), [], "text takes var(--ink-muted) (metadata) or var(--ink); ink-faint is for marks only (SPEC U9)");
});

test("every mark on the list is still in a stylesheet with ink-faint (the list does not go stale)", () => {
  const all = files(src).map((p) => strip(readFileSync(p, "utf8"))).join("\n");
  const found = new Set(
    [...all.matchAll(/([^{}]*)\{([^{}]*)\}/g)].filter((m) => /var\(--(?:ui-)?ink-faint\)/.test(m[2])).map((m) => m[1].trim().replace(/\s+/g, " ")),
  );
  assert.deepEqual([...MARKS].filter((s) => !found.has(s)), []);
});

test("the guard catches a text rule (sanity check of the matcher)", () => {
  const sample = ".hq-h{font:var(--t-caps);color:var(--ink-faint)}";
  const m = [...sample.matchAll(/([^{}]*)\{([^{}]*)\}/g)][0];
  assert.ok(/(?:^|[;\s])(?:color|fill)\s*:\s*var\(--(?:ui-)?ink-faint\)/.test(m[2]) && !MARKS.has(m[1].trim()));
});
