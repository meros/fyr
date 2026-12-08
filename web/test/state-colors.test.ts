// V0.state-colors: the four state hues (beam, signal, harbour, calm) are used through their emphasis tiers, every
// custom property a stylesheet reads exists, and the nine row states keep their colours: four hues, the rest neutral.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

const src = new URL("../src/", import.meta.url).pathname;
function files(dir: string, ext: RegExp): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? files(join(dir, e.name), ext) : ext.test(e.name) ? [join(dir, e.name)] : [],
  );
}
const strip = (s: string) => s.replace(/\/\*[\s\S]*?\*\//g, "");
const css = files(src, /\.css$/).map((p) => ({ name: p.slice(src.length), text: strip(readFileSync(p, "utf8")) }));
const ts = files(src, /\.tsx?$/).map((p) => readFileSync(p, "utf8")).join("\n");

test("a state hue is mixed only where its tiers are defined (base.css, the skins)", () => {
  const bad = css
    .filter((s) => s.name !== "base.css" && s.name !== "ui/themes.css")
    .flatMap((s) => [...s.text.matchAll(/color-mix\(in srgb, ?var\(--(signal-ink|harbour|calm|beam)\)[^)]*\)/g)].map((m) => `${s.name}: ${m[0]}`));
  assert.deepEqual(bad, [], "write var(--<hue>-wash|tint|border) (design/system/README.md, Colour)");
});

test("every custom property a stylesheet reads is defined in a stylesheet or set by the client", () => {
  const defined = new Set([
    ...css.flatMap((s) => [...s.text.matchAll(/(--[\w-]+)\s*:/g)].map((m) => m[1])),
    ...[...ts.matchAll(/["'`](--[\w-]+)["'`]|(--[\w-]+)\s*:/g)].map((m) => m[1] ?? m[2]),
  ]);
  const missing = [...new Set(css.flatMap((s) => [...s.text.matchAll(/var\((--[\w-]+)/g)].map((m) => `${s.name}: ${m[1]}`)))].filter(
    (u) => !defined.has(u.split(": ")[1]),
  );
  assert.deepEqual(missing, [], "an undefined property silently falls back (or draws nothing)");
});

test("the row states: four hues, the rest neutral", () => {
  const base = css.find((s) => s.name === "base.css")!.text;
  const colour = (cls: string) => base.match(new RegExp(`\\.${cls}(?:,[^{]*)?\\{color:var\\((--[\\w-]+)\\)`))?.[1];
  assert.deepEqual(
    { ask: colour("s-ask"), fail: colour("s-fail"), block: colour("s-block"), done: colour("s-done"), set: colour("s-set"), work: colour("s-work") },
    { ask: "--beam-icon", fail: "--signal-ink", block: "--harbour", done: "--ink", set: "--calm", work: "--ink-muted" },
  );
  assert.match(base, /\.s-work,\.s-wait,\.s-seen,\.s-snz,\.s-arch\{color:var\(--ink-muted\)\}/);
});
