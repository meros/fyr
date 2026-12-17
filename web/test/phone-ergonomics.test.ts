// V0.phone-ergonomics: provider peek label, collapsed MAsk action bar, phone decision in-flight feedback,
// row button long-press guard, phone lens & MergeDialog bottom sheets, settled sheet follow-ups, and 44 px touch targets.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";

const srcDir = new URL("../src/", import.meta.url).pathname;
const read = (f: string) => readFileSync(join(srcDir, f), "utf8");

test("phone thread keeps tabs and scrollable body visible above collapsible docked ActionCard instead of .m-peekc stub", () => {
  const phone = read("phone.tsx");
  assert.doesNotMatch(phone, /m-peekc/);
  assert.doesNotMatch(phone, /`Claude: \$\{t\.summary\}`/);
  assert.match(phone, /<div class="m-tabs" role="tablist">/);
  assert.match(phone, /<ThreadTabBody[\s\S]*?phone/);
});

test("phone scroll helpers respect reducedMotion and phone toast keys by timestamp", () => {
  const phone = read("phone.tsx");
  const cards = read("phone-cards.tsx");
  assert.doesNotMatch(phone, /behavior:\s*"smooth"/);
  assert.doesNotMatch(cards, /behavior:\s*"smooth"/);
  assert.match(phone, /behavior:\s*reducedMotion\(\)\s*\?\s*"auto"\s*:\s*"smooth"/);
  assert.match(cards, /behavior:\s*reducedMotion\(\)\s*\?\s*"auto"\s*:\s*"smooth"/);
  assert.match(phone, /<Pop key=\{`\$\{toast\.at\}:\$\{toast\.text\}`\} kind="toast"/);
});

test("collapsed MAsk hides its action bar and phone decision buttons guard in-flight submissions", () => {
  const cards = read("phone-cards.tsx");
  assert.match(cards, /\{!collapsed && \(\s*<div class="m-abar">/);
  assert.match(cards, /loading=\{busy\} disabled=\{busy \|\| !commit\.enabled\}/);
  assert.match(cards, /busy=\{pending\}/);
});

test("phone row ignores inline button/.rneed pointerdowns for long-press/swipe and clears swipe hint timer", () => {
  const row = read("phone-row.tsx");
  assert.match(row, /closest\("button, \.rneed"\)/);
  assert.match(row, /const hintTimer = useRef/);
  assert.match(row, /clearHint\(\)/);
});

test("lens-ui, merge-ui and offers-ui use BottomSheet/AnchoredOverlay with Back layer on phone and merge-ui has no stale amber comment", () => {
  const lens = read("lens-ui.tsx");
  const merge = read("merge-ui.tsx");
  const offers = read("offers-ui.tsx");
  const overlay = read("ui/AnchoredOverlay.tsx");
  assert.match(lens, /<BottomSheet[\s\S]*?cls="lensm phone"[\s\S]*?layer>/);
  assert.match(merge, /<AnchoredOverlay[\s\S]*?sheetClass="m-merge"[\s\S]*?layer/);
  assert.doesNotMatch(merge, /amber, the colour of a decision/);
  assert.match(offers, /<AnchoredOverlay[\s\S]*?sheetClass="lensm phone"[\s\S]*?layer/);
  assert.match(overlay, /<BottomSheet[\s\S]*?layer=\{layer\}/);
});

test("phone-sheets waits for back-layer settle instead of setTimeout(fn, 0)", () => {
  const sheets = read("phone-sheets.tsx");
  assert.doesNotMatch(sheets, /setTimeout\(fn,\s*0\)/);
  assert.match(sheets, /ls\.settled\(fn\)/);
  assert.match(sheets, /<Item key=\{s\.label\}/);
});

test("touch target rules in phone.css, chrome.css, and projects.css meet the 44 px and 16 px floors", () => {
  const phoneCss = read("phone.css");
  const chromeCss = read("chrome.css");
  const projectsCss = read("projects.css");
  assert.match(phoneCss, /\.m-sclear\{[^}]*width:44px;height:44px/);
  assert.match(phoneCss, /\.m-lensb\{[^}]*height:44px/);
  assert.match(phoneCss, /\.m-lens \.pfb\{[^}]*height:44px/);
  assert.match(phoneCss, /\.m-screen \.hft,\.m-app \.m-screen \.ui-badge\.hft\{[^}]*height:44px/);
  assert.match(phoneCss, /\.m-app \.dlb\{[^}]*min-height:44px/);
  assert.match(phoneCss, /\.m-from \.from\.link\{[^}]*min-height:44px/);
  assert.match(phoneCss, /\.m-app \.fth\{[^}]*min-height:44px/);
  assert.match(phoneCss, /\.m-app \.chg-ref\{[^}]*min-height:44px/);
  assert.match(phoneCss, /\.fsheet \.fcrumb\{[^}]*min-height:44px/);
  assert.match(phoneCss, /\.m-app \.offb \.btn\{[^}]*min-height:44px/);
  assert.match(phoneCss, /\.m-app \.rw \.rneed \.btn\{min-height:44px\}/);
  assert.match(phoneCss, /\.m-app \.m-screen \.lv \.lv-h\{min-height:44px\}/);
  assert.match(phoneCss, /\.m-app \.vw-zoom \.fz-reset\{height:44px;min-height:44px/);
  assert.match(chromeCss, /@media \(pointer:coarse\)\{\.fv \.fv-cp\{min-height:44px/);
  assert.match(projectsCss, /\.set\.phone \.pbarea textarea\.mono\{font-family:var\(--mono\);font-size:var\(--fs-16\)\}/);
});

test("standalone safe-area targets .shell, icon-only touch buttons are 44 px, and ThemePicker/Tabs use roving tabIndex", () => {
  const chromeCss = read("chrome.css");
  const compCss = read("ui/components.css");
  const themePicker = read("ui/ThemePicker.tsx");
  const nav = read("ui/Navigation.tsx");
  assert.match(chromeCss, /@media \(display-mode: standalone\)\{\s*\.shell\{padding:env\(safe-area-inset-top\)/);
  assert.match(compCss, /\.ui-touch \.ui-btn\.icon-only[\s\S]*?width:\s*44px;\s*min-width:\s*44px;[\s\S]*?padding:\s*0;/);
  assert.match(themePicker, /tabIndex=\{i === activeIdx \? 0 : -1\}/);
  assert.match(themePicker, /addEventListener\("change", sync\)/);
  assert.match(nav, /tabIndex=\{i === activeIdx \? 0 : -1\}/);
  assert.match(nav, /ArrowRight/);
});
