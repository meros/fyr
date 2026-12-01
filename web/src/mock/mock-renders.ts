// V0.app-state-renders: &renders=1 in mock mode counts every component render through Preact's render hook, for
// scripts/render-count.mjs. window.__fyrRenders() reads the counts since the last reset; nothing of it runs off the mock.

import { options } from "preact";

type Counts = { total: number; rows: number; byName: Record<string, number> };

export function installRenderCount(): void {
  let c: Counts = { total: 0, rows: 0, byName: {} };
  // Loaded only here: the unit tests import the mock Api under Node, which loads no .tsx.
  const rowTypes = new Set<unknown>();
  void import("../row-ui.tsx").then((m) => (rowTypes.add(m.NeedsRowBody), rowTypes.add(m.OneRowBody)));
  // `__r` is Preact's mangled name for options._render, called before each component renders.
  const o = options as unknown as { __r?: (v: { type: unknown }) => void };
  const prev = o.__r;
  o.__r = (v) => {
    prev?.(v);
    c.total++;
    if (rowTypes.has(v.type)) c.rows++;
    const name = (v.type as { displayName?: string; name?: string }).displayName || (v.type as { name?: string }).name || "?";
    c.byName[name] = (c.byName[name] ?? 0) + 1;
  };
  (globalThis as { __fyrRenders?: (reset?: boolean) => Counts }).__fyrRenders = (reset = false) => {
    const r = c;
    if (reset) c = { total: 0, rows: 0, byName: {} };
    return r;
  };
}
