// V0.ux-css-convergence (Decision 0049, Pillar 6): every .btn/.m-bt/.ibtn control goes through web/src/ui/
// primitives, :not(.ui-*) exclusion patch layers are dissolved, dead legacy CSS selectors stay gone, and
// ui/workbench.tsx showcases live primitives only.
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

const stripComments = (s: string) => s.replace(/\/\*[\s\S]*?\*\//g, "");

test("no raw <button> or <a> carries .btn, .m-bt, or .ibtn without web/src/ui/ primitives", () => {
  const token = /(?:^|[\s"'`])(?:btn|m-bt|ibtn)(?=$|[\s"'`])/;
  const rawButtonRe = /<button\b[^>]*\bclass(?:Name)?=(?:"([^"]*)"|\{([^}]*)\})/g;
  const rawAnchorBtnRe = /<a\b[^>]*\bclass(?:Name)?=(?:"([^"]*)"|\{([^}]*)\})/g;
  const hits: string[] = [];

  for (const p of files(src, /\.tsx$/)) {
    const rel = p.slice(src.length);
    if (rel.startsWith("ui/")) continue;
    const text = readFileSync(p, "utf8");
    for (const m of text.matchAll(rawButtonRe)) {
      const cls = m[1] ?? m[2] ?? "";
      if (token.test(cls)) hits.push(`${rel}: raw button ${m[0].slice(0, 80)}`);
    }
    for (const m of text.matchAll(rawAnchorBtnRe)) {
      const cls = m[1] ?? m[2] ?? "";
      if (token.test(cls) && !cls.includes("ui-btn")) hits.push(`${rel}: raw anchor ${m[0].slice(0, 80)}`);
    }
  }
  assert.deepEqual(hits, [], "migrate raw .btn/.m-bt/.ibtn controls to Button / IconButton / ui-btn");
});

test("zero :not(.ui-*) exclusion patch layers remain across non-component stylesheets", () => {
  const hits: string[] = [];
  for (const p of files(src, /\.css$/)) {
    const rel = p.slice(src.length);
    if (rel === "ui/components.css") continue;
    const text = stripComments(readFileSync(p, "utf8"));
    for (const m of text.matchAll(/:not\(\.ui-[\w-]+\)/g)) {
      hits.push(`${rel}: ${m[0]}`);
    }
  }
  assert.deepEqual(hits, [], "dissolve :not(.ui-*) exclusions into ui/components.css and @layer rules");
});

test("dead legacy CSS selectors pruned in Pillars 1-6 do not return", () => {
  const dead = [
    ".m-peekc",
    ".m-project",
    ".m-nopj",
    ".m-hostn",
    ".hjump",
    ".hj-w",
    ".stepstrip",
    ".agsum",
    ".cands",
    ".offrun",
    ".chchk",
    ".m-thumbs",
    ".dockrun-show",
    ".chend",
    ".chfoot",
    ".stp-sub",
    ".ug-big",
    ".ug-host",
    ".pv-open",
    ".rlds",
    ".lv-hl",
  ];
  const allCss = files(src, /\.css$/).map((p) => ({ rel: p.slice(src.length), text: stripComments(readFileSync(p, "utf8")) }));
  const revived: string[] = [];
  for (const sel of dead) {
    const re = new RegExp(`(^|[^\\w-])${sel.replace(/\./g, "\\.")}(?![\\w-])`);
    for (const f of allCss) {
      if (re.test(f.text)) revived.push(`${f.rel}: ${sel}`);
    }
  }
  assert.deepEqual(revived, [], "dead legacy selectors should stay deleted");
});

test("ui/workbench.tsx stays clean and renders production primitives", () => {
  const wb = readFileSync(join(src, "ui/workbench.tsx"), "utf8");
  for (const sym of ["ActionCard", "ActionRow", "OptionGrid", "StageTrack", "Button", "Badge", "Card"]) {
    assert.ok(wb.includes(sym), `workbench.tsx exercises ${sym}`);
  }
  assert.doesNotMatch(wb, /<button\b[^>]*class="[^"]*\b(?:btn|m-bt|ibtn)\b/, "workbench uses Button/IconButton primitives");
});
