// V0.space-scale: padding, margin and gap sit on the space ramp of design/system/tokens.json, and the height of a
// control (20 to 60 px) sits on its ladder. A value over 24 px is an alignment, not rhythm, and is not checked here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

const src = new URL("../src/", import.meta.url).pathname;
const tokens = JSON.parse(readFileSync(new URL("../../design/system/tokens.json", import.meta.url).pathname, "utf8")) as {
  spacing: { tokens: { value: string }[] };
  controls: { tokens: { value: string }[] };
};
const px = (v: string) => Number(v.replace("px", ""));
// 1 px makes up for a border; 0 is no space.
const ramp = new Set([0, 1, ...tokens.spacing.tokens.map((t) => px(t.value))]);
const ladder = new Set(tokens.controls.tokens.map((t) => px(t.value)));

function cssFiles(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? cssFiles(join(dir, e.name)) : e.name.endsWith(".css") ? [join(dir, e.name)] : [],
  );
}
const sheets = cssFiles(src).map((p) => ({ name: p.slice(src.length), text: readFileSync(p, "utf8").replace(/\/\*[\s\S]*?\*\//g, "") }));

function values(props: string): { where: string; n: number }[] {
  const re = new RegExp(`(?<![-\\w])(${props}):([^;}]*)`, "g");
  return sheets.flatMap((s) =>
    [...s.text.matchAll(re)].flatMap((m) => [...m[2].matchAll(/(-?[\d.]+)px/g)].map((x) => ({ where: `${s.name}: ${m[1]}:${m[2].trim()}`, n: Math.abs(Number(x[1])) }))),
  );
}

test("padding, margin and gap up to 24 px are steps of the space ramp", () => {
  const bad = values("padding(?:-top|-bottom|-left|-right|-inline|-block)?|margin(?:-top|-bottom|-left|-right|-inline|-block)?|gap|row-gap|column-gap")
    .filter(({ n }) => n <= 24 && !ramp.has(n))
    .map((v) => v.where);
  assert.deepEqual([...new Set(bad)], [], `use ${[...ramp].join(", ")} px (design/system/README.md, Space and shape)`);
});

test("a control's height between 20 and 60 px is a step of the control ladder", () => {
  const bad = values("height|min-height")
    .filter(({ n }) => n >= 20 && n <= 60 && !ladder.has(n))
    .map((v) => v.where);
  assert.deepEqual([...new Set(bad)], [], `use ${[...ladder].join(", ")} px`);
});
