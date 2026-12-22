// V0.type-scale: every stylesheet sets text through the type system: a role (font:var(--t-label)) or a
// ramp step (font-size:var(--fs-13)), three weights, and the top-level :root rules carry exactly the roles of
// design/system/tokens.json. A raw size fails here, so the scale cannot drift back to 150 combinations.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { cssRules } from "./source.ts";

const src = new URL("../src/", import.meta.url).pathname;
const tokensPath = new URL("../../design/system/tokens.json", import.meta.url).pathname;

function cssFiles(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? cssFiles(join(dir, e.name)) : e.name.endsWith(".css") ? [join(dir, e.name)] : [],
  );
}
// Comments are dropped, except the mark of a glyph, which stays as the text "GLYPH".
const strip = (css: string) => css.replace(/\/\* glyph \*\//g, "GLYPH").replace(/\/\*[\s\S]*?\*\//g, "");
const sheets = cssFiles(src).map((p) => ({ name: p.slice(src.length), text: strip(readFileSync(p, "utf8")) }));
// The tokens live in the stylesheets' top-level :root rules, wherever they are.
const base = cssRules()
  .filter((r) => r.selector === ":root" && !r.media)
  .map((r) => r.body + ";")
  .join("\n");

// Each declaration's value, up to the next ; or }.
function decls(prop: string): { file: string; value: string }[] {
  const re = new RegExp(`(?<![-\\w])${prop}:([^;}]*)`, "g");
  return sheets.flatMap((s) => [...s.text.matchAll(re)].map((m) => ({ file: s.name, value: m[1].trim() })));
}

// A glyph is a character drawn as an icon (×, ›, a grip): 14 px or more, line height 1.
test("font shorthands use a role, inherit, or are a glyph", () => {
  const bad = decls("font")
    .filter(({ value }) => !/^var\(--tm?-[a-z-]+\)$/.test(value) && value !== "inherit" && !/^[456]00 (1[4-9]|2\d)px\/1 /.test(value))
    .map((d) => `${d.file}: font:${d.value}`);
  assert.deepEqual(bad, [], "write font:var(--t-<role>) (design/system/README.md, Type)");
});

test("lone font sizes use a ramp step, a relative size, or are a marked glyph", () => {
  const bad = decls("font-size")
    .filter(({ value }) => !/^var\(--fs-\d+\)(\s*!important)?$/.test(value) && value !== "inherit" && !/^[\d.]+em$/.test(value) && !value.startsWith("calc(") && !/^\d+px GLYPH$/.test(value))
    .map((d) => `${d.file}: font-size:${d.value}`);
  assert.deepEqual(bad, [], "write font-size:var(--fs-N), or mark an icon character with /* glyph */");
});

test("three weights: 400, 500, 600", () => {
  const bad = decls("font-weight")
    .filter(({ value }) => !["400", "500", "600", "inherit", "normal", "100 900"].includes(value))
    .map((d) => `${d.file}: font-weight:${d.value}`);
  assert.deepEqual(bad, []);
});

test("every role and step used is defined in a :root rule", () => {
  const defined = new Set([...base.matchAll(/(--(?:tm?|fs)-[a-z0-9-]+):/g)].map((m) => m[1]));
  const used = new Set(sheets.flatMap((s) => [...s.text.matchAll(/var\((--(?:tm?|fs)-[a-z0-9-]+)\)/g)].map((m) => m[1])));
  assert.deepEqual([...used].filter((u) => !defined.has(u)), []);
});

test("the :root rules carry the roles and the ramp of design/system/tokens.json", () => {
  type Style = { name: string; fontSize: string; lineHeight: string; fontWeight: number };
  const tokens = JSON.parse(readFileSync(tokensPath, "utf8")) as {
    type: { ramp: number[]; groups: { name: string; family: string; prefix: string; styles: Style[] }[] };
  };
  const fam: Record<string, string> = { sans: "var(--ui)", mono: "var(--mono)" };
  const want = tokens.type.groups.flatMap((g) =>
    g.styles.map((s) => `--${g.prefix}-${s.name}:${s.fontWeight} ${s.fontSize}/${s.lineHeight} ${fam[g.family]};`),
  );
  const have = [...base.matchAll(/--tm?-[a-z-]+:[^;]+;/g)].map((m) => m[0]);
  assert.deepEqual(have, want);
  const ramp = [...base.matchAll(/--fs-(\d+):(\d+)px;/g)].map((m) => Number(m[2]));
  assert.deepEqual(ramp, tokens.type.ramp);
});
