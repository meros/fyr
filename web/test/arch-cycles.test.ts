// Architectural guard: zero runtime circular value dependencies across web/src/.
// Uses verbatimModuleSyntax (tsconfig.json) so type-only imports (`import type`, `export type`,
// or all-`type` named specifiers) are excluded while static value imports, value re-exports,
// side-effect imports and dynamic `import("./...")` calls are checked with Tarjan's SCC algorithm.

import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";

const SRC = resolve(import.meta.dirname, "..", "src");

function walk(dir: string): string[] {
  const out: string[] = [];
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name);
    if (e.isDirectory()) out.push(...walk(p));
    else if (/\.(?:ts|tsx)$/.test(e.name) && !e.name.endsWith(".d.ts")) out.push(p);
  }
  return out;
}

/** Strip line and block comments while keeping string/template literals intact so comment text never produces false edges. */
function stripComments(src: string): string {
  let out = "";
  let i = 0;
  while (i < src.length) {
    const c = src[i];
    const n = src[i + 1];
    if (c === '"' || c === "'" || c === "`") {
      const q = c;
      out += c;
      i++;
      while (i < src.length) {
        if (src[i] === "\\") {
          out += src[i] + (src[i + 1] ?? "");
          i += 2;
          continue;
        }
        out += src[i];
        if (src[i] === q) {
          i++;
          break;
        }
        i++;
      }
      continue;
    }
    if (c === "/" && n === "/") {
      while (i < src.length && src[i] !== "\n") i++;
      continue;
    }
    if (c === "/" && n === "*") {
      i += 2;
      while (i < src.length && !(src[i] === "*" && src[i + 1] === "/")) i++;
      i += 2;
      continue;
    }
    out += c;
    i++;
  }
  return out;
}

function isTypeOnlyClause(clause: string): boolean {
  const c = clause.trim();
  if (/^type(?:\s|\{)/.test(c)) return true;
  if (/^\{[\s\S]*\}$/.test(c)) {
    const parts = c
      .slice(1, -1)
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    return parts.length > 0 && parts.every((s) => /^type\s+/.test(s));
  }
  return false;
}

function parseRuntimeImports(src: string): string[] {
  const clean = stripComments(src);
  const specs: string[] = [];
  const re =
    /(?:^|[\n;])\s*(?:import|export)\s+([\s\S]*?)from\s*["']([^"']+)["']|(?:^|[\n;])\s*import\s*["']([^"']+)["']|\bimport\s*\(\s*["']([^"']+)["']\s*\)/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(clean)) !== null) {
    if (m[3]) {
      specs.push(m[3]);
      continue;
    }
    if (m[4]) {
      specs.push(m[4]);
      continue;
    }
    if (!isTypeOnlyClause(m[1])) specs.push(m[2]);
  }
  return specs;
}

function resolveLocal(from: string, spec: string, fileSet: ReadonlySet<string>): string | null {
  if (!spec.startsWith(".")) return null;
  const base = resolve(dirname(from), spec);
  for (const candidate of [base, `${base}.ts`, `${base}.tsx`, join(base, "index.ts"), join(base, "index.tsx")]) {
    if (fileSet.has(candidate)) return candidate;
  }
  return null;
}

function tarjanSCC(edges: Map<string, string[]>): string[][] {
  let index = 0;
  const stack: string[] = [];
  const onStack = new Set<string>();
  const indices = new Map<string, number>();
  const lowlink = new Map<string, number>();
  const sccs: string[][] = [];

  const strongconnect = (v: string) => {
    indices.set(v, index);
    lowlink.set(v, index);
    index++;
    stack.push(v);
    onStack.add(v);
    for (const w of edges.get(v) ?? []) {
      if (!indices.has(w)) {
        strongconnect(w);
        lowlink.set(v, Math.min(lowlink.get(v)!, lowlink.get(w)!));
      } else if (onStack.has(w)) {
        lowlink.set(v, Math.min(lowlink.get(v)!, indices.get(w)!));
      }
    }
    if (lowlink.get(v) === indices.get(v)) {
      const scc: string[] = [];
      while (true) {
        const w = stack.pop()!;
        onStack.delete(w);
        scc.push(w);
        if (w === v) break;
      }
      if (scc.length > 1) sccs.push(scc);
    }
  };

  for (const v of edges.keys()) if (!indices.has(v)) strongconnect(v);
  return sccs;
}

test("web/src has zero runtime circular value dependencies", () => {
  const files = walk(SRC);
  const fileSet = new Set(files);
  const edges = new Map<string, string[]>();

  for (const f of files) {
    const targets = new Set<string>();
    for (const spec of parseRuntimeImports(readFileSync(f, "utf8"))) {
      const target = resolveLocal(f, spec, fileSet);
      if (target && target !== f) targets.add(target);
    }
    edges.set(f, [...targets]);
  }

  const cycles = tarjanSCC(edges);
  const report = cycles.map((scc) => {
    const set = new Set(scc);
    return scc
      .sort()
      .map((f) => {
        const deps = (edges.get(f) ?? []).filter((d) => set.has(d)).map((d) => relative(SRC, d));
        return `  ${relative(SRC, f)} -> ${deps.join(", ")}`;
      })
      .join("\n");
  });

  assert.equal(cycles.length, 0, `Found ${cycles.length} runtime circular dependency SCC(s):\n${report.join("\n\n")}`);
});
