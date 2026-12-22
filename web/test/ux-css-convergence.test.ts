// V0.ux-css-convergence (Decision 0049, Pillar 6): every .btn/.m-bt/.ibtn control goes through the web/src/ui/
// primitives, no stylesheet patches an app class with a :not(.ui-*) exclusion, dead legacy CSS selectors stay gone,
// and the workbench page shows live primitives only. The scans run over every source file (test/source.ts); the
// workbench is rendered (test/dom.ts).
import { test } from "node:test";
import assert from "node:assert/strict";
import { sourceFiles } from "./source.ts";
import { render } from "preact";
import { act } from "preact/test-utils";
import { installDom } from "./dom.ts";

test("no raw <button> or <a> carries .btn, .m-bt, or .ibtn without web/src/ui/ primitives", () => {
  const token = /(?:^|[\s"'`])(?:btn|m-bt|ibtn)(?=$|[\s"'`])/;
  const rawButtonRe = /<button\b[^>]*\bclass(?:Name)?=(?:"([^"]*)"|\{([^}]*)\})/g;
  const rawAnchorBtnRe = /<a\b[^>]*\bclass(?:Name)?=(?:"([^"]*)"|\{([^}]*)\})/g;
  const hits: string[] = [];

  for (const f of sourceFiles(/\.tsx$/)) {
    for (const m of f.code.matchAll(rawButtonRe)) {
      const cls = m[1] ?? m[2] ?? "";
      if (token.test(cls)) hits.push(`${f.path}: raw button ${m[0].slice(0, 80)}`);
    }
    for (const m of f.code.matchAll(rawAnchorBtnRe)) {
      const cls = m[1] ?? m[2] ?? "";
      if (token.test(cls) && !cls.includes("ui-btn")) hits.push(`${f.path}: raw anchor ${m[0].slice(0, 80)}`);
    }
  }
  assert.deepEqual(hits, [], "migrate raw .btn/.m-bt/.ibtn controls to Button / IconButton / ui-btn");
});

/** The compound selector a `:not(` at `i` is attached to: back to the last combinator, comma or brace outside
 *  parentheses. */
function compoundBefore(css: string, i: number): string {
  let depth = 0;
  let j = i - 1;
  for (; j >= 0; j--) {
    const ch = css[j];
    if (ch === ")") depth++;
    else if (ch === "(") depth--;
    else if (depth === 0 && /[\s,>+~{};]/.test(ch)) break;
  }
  return css.slice(j + 1, i);
}

test("a :not(.ui-*) exclusion only refines a kit element (.ui-*), never patches an app class", () => {
  const hits: string[] = [];
  for (const f of sourceFiles(/\.css$/)) {
    for (const m of f.code.matchAll(/:not\(\.ui-[\w-]+\)/g)) {
      const on = compoundBefore(f.code, m.index!);
      if (!/(^|[^\w-])\.ui-[\w-]/.test(on)) hits.push(`${f.path}: ${on}${m[0]}`);
    }
  }
  assert.deepEqual(hits, [], "dissolve :not(.ui-*) exclusions into the kit's own rules and @layer rules");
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
  const revived: string[] = [];
  for (const sel of dead) {
    const re = new RegExp(`(^|[^\\w-])${sel.replace(/\./g, "\\.")}(?![\\w-])`);
    for (const f of sourceFiles(/\.css$/)) {
      if (re.test(f.code)) revived.push(`${f.path}: ${sel}`);
    }
  }
  assert.deepEqual(revived, [], "dead legacy selectors should stay deleted");
});

test("the workbench page renders the production primitives, and every .btn/.m-bt/.ibtn on it is a ui-btn", async () => {
  const { document, restore } = installDom();
  try {
    const app = document.createElement("div");
    app.setAttribute("id", "app");
    document.body.appendChild(app);
    // the page renders itself on import; act runs its effects before the test reads it
    await act(async () => {
      await import("../src/ui/workbench.tsx");
    });
    const has = (sel: string) => app.querySelectorAll(sel).length > 0;
    for (const [name, sel] of [
      ["ActionCard", ".ui-ac"],
      ["ActionRow", ".ui-ac-f .ui-btn"],
      ["OptionGrid", ".ui-opt-grid"],
      ["StageTrack", ".ui-stage"],
      ["Button", "button.ui-btn"],
      ["Badge", ".ui-badge"],
      ["Card", ".ui-card"],
    ]) {
      assert.ok(has(sel), `the workbench shows a ${name} (${sel})`);
    }
    const raw = app
      .querySelectorAll(".btn, .m-bt, .ibtn")
      .filter((el) => !el.classList.contains("ui-btn"))
      .map((el) => el.outerHTML.slice(0, 80));
    assert.deepEqual(raw, [], "the workbench uses Button/IconButton primitives");
    act(() => render(null, app as unknown as Element));
  } finally {
    restore();
  }
});
