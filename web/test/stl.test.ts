// V0.stl-preview: an STL, binary or ASCII, read into the triangles the viewer draws.
import { test } from "node:test";
import assert from "node:assert/strict";
import { isStl, parseStl } from "../src/features/thread/stl.ts";

const TRI = [
  [0, 0, 0],
  [10, 0, 0],
  [0, 5, 2],
];

function binary(tris: number[][][], header = "solid but binary"): ArrayBuffer {
  const buf = new ArrayBuffer(84 + tris.length * 50);
  const dv = new DataView(buf);
  new Uint8Array(buf).set(new TextEncoder().encode(header));
  dv.setUint32(80, tris.length, true);
  tris.forEach((t, i) => t.flat().forEach((x, k) => dv.setFloat32(84 + i * 50 + 12 + k * 4, x, true)));
  return buf;
}

test("a binary STL is read even when its header starts with solid; its normal is computed", () => {
  const m = parseStl(binary([TRI]))!;
  assert.equal(m.triangles, 1);
  assert.deepEqual([...m.positions], TRI.flat());
  assert.deepEqual(m.min, [0, 0, 0]);
  assert.deepEqual(m.max, [10, 5, 2]);
  const [nx, ny, nz] = m.normals;
  assert.ok(Math.abs(Math.hypot(nx, ny, nz) - 1) < 1e-6 && nz > 0 && nx === 0, `normal ${[nx, ny, nz]}`);
});

test("an ASCII STL is read; a cut-off triangle at its end is dropped", () => {
  const facet = (t: number[][]) => `facet normal 0 0 0\n outer loop\n${t.map((v) => `  vertex ${v.join(" ")}\n`).join("")} endloop\nendfacet\n`;
  const text = `solid x\n${facet(TRI)}${facet(TRI.map(([a, b, c]) => [a + 1, b, c - 1e1]))}facet normal 0 0 0\n vertex 1 2 3\nendsolid x\n`;
  const m = parseStl(new TextEncoder().encode(text).buffer)!;
  assert.equal(m.triangles, 2);
  assert.deepEqual(m.min, [0, 0, -10]);
  assert.deepEqual(m.max, [11, 5, 2]);
});

test("a file with no triangle is no mesh", () => {
  assert.equal(parseStl(new TextEncoder().encode("solid empty\nendsolid empty\n").buffer), null);
  assert.equal(parseStl(binary([])), null);
  assert.equal(parseStl(new ArrayBuffer(0)), null);
});

test("an STL is known by its type or its name", () => {
  assert.ok(isStl("model/stl", "x"));
  assert.ok(isStl("application/vnd.ms-pki.stl", ""));
  assert.ok(isStl("application/octet-stream", "Bracket.STL"));
  assert.ok(!isStl("text/plain", "notes.txt"));
});
