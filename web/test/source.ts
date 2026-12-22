// The one way a test reads web/src as text, for the few rules a render cannot show (no fetch outside http.ts, no
// timer left running). It finds code by symbol, not by file name, so moving a function to another file keeps the
// test working. Comments are stripped so a doc comment that names a pattern does not count as a use of it.
import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";

const SRC = new URL("../src/", import.meta.url).pathname;

export type SourceFile = { path: string; code: string };

/** Comments out, strings kept (a regex literal with // in it is rare in src; a test that meets one says so). */
export function stripComments(s: string): string {
  return s.replace(/\/\*[\s\S]*?\*\//g, "").replace(/(^|[^:"'`\\])\/\/.*$/gm, "$1");
}

let cache: SourceFile[] | undefined;

/** Every .ts, .tsx and .css file under web/src, path relative to it, comments stripped. Fixtures under src/mock are
 *  included; a rule that does not hold for them filters by path. */
export function sourceFiles(ext: RegExp = /\.(tsx?|css)$/): SourceFile[] {
  if (!cache) {
    cache = [];
    const walk = (dir: string) => {
      for (const e of readdirSync(dir, { withFileTypes: true })) {
        const p = join(dir, e.name);
        if (e.isDirectory()) walk(p);
        else if (/\.(tsx?|css)$/.test(e.name)) cache!.push({ path: relative(SRC, p), code: stripComments(readFileSync(p, "utf8")) });
      }
    };
    walk(SRC);
  }
  return cache.filter((f) => ext.test(f.path));
}

/** The files whose code matches `re`. */
export function filesMatching(re: RegExp, ext?: RegExp): string[] {
  return sourceFiles(ext)
    .filter((f) => re.test(f.code))
    .map((f) => f.path);
}

const DECL = (name: string) => new RegExp(`(?:^|\\n)[ \\t]*(?:export\\s+)?(?:default\\s+)?(?:async\\s+)?(?:function\\*?|const|let|class)\\s+${name}\\b`);

/** The file that declares `name` (a function, const or class) and the text of that declaration: from its keyword to
 *  the end of its body (braces balanced) or, for a one-line const, the end of the statement. Throws when no file or
 *  more than one declares it. */
export function declaration(name: string): { path: string; code: string } {
  const hits = sourceFiles(/\.tsx?$/).filter((f) => DECL(name).test(f.code));
  if (hits.length !== 1) throw new Error(`source.ts: ${hits.length} files declare ${name}: ${hits.map((h) => h.path).join(", ")}`);
  const f = hits[0];
  const m = DECL(name).exec(f.code)!;
  const start = m.index + (m[0].startsWith("\n") ? 1 : 0);
  return { path: f.path, code: f.code.slice(start, endOf(f.code, start)) };
}

/** The end of the statement that starts at `i`: the brace that closes its first block at depth 0, or the first `;`
 *  or blank line before any block opens. */
function endOf(s: string, i: number): number {
  let depth = 0;
  let opened = false;
  let quote = "";
  for (let j = i; j < s.length; j++) {
    const ch = s[j];
    if (quote) {
      if (ch === "\\") j++;
      else if (ch === quote) quote = "";
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") quote = ch;
    else if (ch === "{" || ch === "(" || ch === "[") {
      depth++;
      if (ch === "{") opened = true;
    } else if (ch === "}" || ch === ")" || ch === "]") {
      depth--;
      if (depth === 0 && ch === "}" && opened && !/^\s*[.,?:|&)]/.test(s.slice(j + 1, j + 8))) return j + 1;
    } else if (depth === 0 && (ch === ";" || (ch === "\n" && s[j + 1] === "\n"))) return j + 1;
  }
  return s.length;
}

export type CssRule = { path: string; selector: string; body: string; media?: string };

/** Every CSS rule under web/src: its selector list, its body and the @media it sits in (one level). */
export function cssRules(): CssRule[] {
  const out: CssRule[] = [];
  for (const f of sourceFiles(/\.css$/)) {
    const walk = (s: string, media?: string) => {
      let i = 0;
      while (i < s.length) {
        const open = s.indexOf("{", i);
        if (open < 0) break;
        // a statement before the rule (@import, @charset, a @layer list) ends at its `;` and is not part of the head
        const head = s.slice(i, open).replace(/^[\s\S]*;/, "").trim();
        let depth = 1;
        let j = open + 1;
        for (; j < s.length && depth; j++) {
          if (s[j] === "{") depth++;
          else if (s[j] === "}") depth--;
        }
        const body = s.slice(open + 1, j - 1);
        if (head.startsWith("@media") || head.startsWith("@supports") || head.startsWith("@container") || head.startsWith("@layer")) walk(body, head);
        else if (!head.startsWith("@")) out.push({ path: f.path, selector: head.replace(/\s+/g, " "), body: body.trim(), media });
        i = j;
      }
    };
    walk(f.code);
  }
  return out;
}

/** The rules whose selector list has `selector` as one of its parts (white space folded), wherever they live. */
export function cssFor(selector: string): CssRule[] {
  const want = selector.replace(/\s+/g, " ").trim();
  return cssRules().filter((r) => selectorParts(r.selector).includes(want));
}

/** A selector list's parts, split at the commas outside parentheses. */
export function selectorParts(list: string): string[] {
  const out: string[] = [];
  let depth = 0;
  let cur = "";
  for (const ch of list) {
    if (ch === "(") depth++;
    else if (ch === ")") depth--;
    else if (ch === "," && depth === 0) {
      out.push(cur.trim());
      cur = "";
      continue;
    }
    cur += ch;
  }
  out.push(cur.trim());
  return out;
}
