// V0.merge-brief-compare: the compare viewer's pixel difference, its changed areas, the swipe line and the view that
// brings an area into sight.
import { test } from "node:test";
import assert from "node:assert/strict";
import { CHANGED_RGBA, COMPARE_MODES, ONLY_ONE_RGBA, diffSummary, focusView, isCompareMode, pixelDiff, stepIndex, swipeAt, swipeFraction, type Pixels } from "../src/features/thread/image-compare.ts";

function pic(width: number, height: number, rgb = [255, 255, 255]): Pixels {
  const data = new Uint8ClampedArray(width * height * 4);
  for (let i = 0; i < width * height; i++) data.set([rgb[0], rgb[1], rgb[2], 255], i * 4);
  return { data, width, height };
}
function paint(p: Pixels, x0: number, y0: number, w: number, h: number, rgb: number[]) {
  for (let y = y0; y < y0 + h; y++) for (let x = x0; x < x0 + w; x++) p.data.set([rgb[0], rgb[1], rgb[2], 255], (y * p.width + x) * 4);
}
const at = (d: { mask: Uint8ClampedArray; width: number }, x: number, y: number) => [...d.mask.slice((y * d.width + x) * 4, (y * d.width + x) * 4 + 4)];

test("compare: the same picture has no changed pixel and no area", () => {
  const d = pixelDiff(pic(40, 30), pic(40, 30));
  assert.equal(d.changed, 0);
  assert.equal(d.total, 1200);
  assert.deepEqual(d.regions, []);
  assert.equal(diffSummary(d), "No pixel changed");
});

test("compare: a changed pixel is marked; noise under the threshold is not", () => {
  const a = pic(64, 64);
  const b = pic(64, 64);
  paint(b, 10, 20, 1, 1, [0, 0, 0]);
  paint(b, 50, 50, 1, 1, [252, 253, 251]); // compression noise
  const d = pixelDiff(a, b);
  assert.equal(d.changed, 1);
  assert.deepEqual(at(d, 10, 20), [...CHANGED_RGBA]);
  assert.deepEqual(at(d, 50, 50), [0, 0, 0, 0]);
  assert.deepEqual(d.regions, [{ x: 0, y: 16, width: 16, height: 16 }]);
});

test("compare: changes far apart are separate areas, top to bottom; near ones are one", () => {
  const a = pic(200, 200);
  const b = pic(200, 200);
  paint(b, 150, 150, 4, 4, [0, 0, 0]);
  paint(b, 10, 10, 4, 4, [0, 0, 0]);
  paint(b, 40, 12, 4, 4, [0, 0, 0]); // two cells from the first: the same area
  const d = pixelDiff(a, b);
  assert.equal(d.regions.length, 2);
  assert.deepEqual(d.regions[0], { x: 0, y: 0, width: 48, height: 16 });
  assert.deepEqual(d.regions[1], { x: 144, y: 144, width: 16, height: 16 });
  assert.equal(diffSummary(d), "0.12 % changed · 2 areas");
});

test("compare: pictures of different sizes are laid at the top left; what only one covers is marked apart", () => {
  const d = pixelDiff(pic(10, 10), pic(10, 12));
  assert.equal(d.width, 10);
  assert.equal(d.height, 12);
  assert.equal(d.changed, 20);
  assert.deepEqual(at(d, 0, 11), [...ONLY_ONE_RGBA]);
  assert.deepEqual(at(d, 0, 0), [0, 0, 0, 0]);
  assert.equal(diffSummary({ changed: 1, total: 1e6, regions: [{ x: 0, y: 0, width: 1, height: 1 }] }), "Under 0.01 % changed · 1 area");
  assert.equal(diffSummary({ changed: 300, total: 1000, regions: [] }), "30 % changed · 0 areas");
  assert.equal(diffSummary({ changed: 30, total: 1000, regions: [] }), "3 % changed · 0 areas");
  assert.equal(diffSummary({ changed: 34, total: 1000, regions: [] }), "3.4 % changed · 0 areas");
});

test("compare: the swipe line crosses the picture where it is drawn, zoomed or not", () => {
  const stage = { width: 1000, height: 600 };
  const fitted = { width: 800, height: 500 }; // left edge at 100
  assert.equal(swipeFraction(500, { scale: 1, x: 0, y: 0 }, stage, fitted), 0.5);
  assert.equal(swipeFraction(100, { scale: 1, x: 0, y: 0 }, stage, fitted), 0);
  assert.equal(swipeFraction(50, { scale: 1, x: 0, y: 0 }, stage, fitted), 0, "left of the picture: all after");
  // zoomed 2× and moved right by 200: the picture spans -100 .. 1500
  assert.equal(swipeFraction(700, { scale: 2, x: 200, y: 0 }, stage, fitted), 0.5);
  assert.equal(swipeAt(250, 1000), 0.25);
  assert.equal(swipeAt(-5, 1000), 0);
  assert.equal(swipeAt(2000, 1000), 1);
});

test("compare: a changed area is brought to the centre, zoomed to fill the stage, kept inside the edges", () => {
  const natural = { width: 1000, height: 1000 };
  const stage = { width: 500, height: 500 };
  const fitted = { width: 500, height: 500 };
  const v = focusView({ x: 450, y: 450, width: 100, height: 100 }, natural, stage, fitted);
  assert.equal(v.scale, 6);
  assert.equal(v.x, 0);
  assert.equal(v.y, 0);
  const corner = focusView({ x: 0, y: 0, width: 100, height: 100 }, natural, stage, fitted);
  assert.equal(corner.scale, 6);
  assert.equal(corner.x, 1250, "the top left edge stays at the stage's edge");
  assert.equal(corner.y, 1250);
  const big = focusView({ x: 0, y: 0, width: 1000, height: 1000 }, natural, stage, fitted);
  assert.equal(big.scale, 1, "never below fit");
});

test("compare: the modes, their keys and stepping round the areas", () => {
  assert.deepEqual(COMPARE_MODES.map((m) => m.mode), ["side", "swipe", "onion", "blink", "diff"]);
  assert.ok(isCompareMode("blink") && !isCompareMode("x") && !isCompareMode(null));
  assert.equal(stepIndex(-1, 1, 3), 0);
  assert.equal(stepIndex(-1, -1, 3), 2);
  assert.equal(stepIndex(2, 1, 3), 0);
  assert.equal(stepIndex(0, -1, 3), 2);
  assert.equal(stepIndex(0, 1, 0), -1);
});
