// V0.desktop-chromium: the Linux app's Chromium window is known by its user agent from the first request, so the
// client registers no service worker there even before the app's bridge exists.
import { test } from "node:test";
import assert from "node:assert/strict";
import { isDesktopApp, quickKey, quickKeyDesc } from "../src/pwa/pwa.ts";

test("the app's window is known by FyrDesktop/ in its user agent", () => {
  assert.equal(isDesktopApp("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36 FyrDesktop/linux"), true);
  assert.equal(isDesktopApp("Mozilla/5.0 (Macintosh) AppleWebKit/605.1.15 (KHTML, like Gecko) FyrDesktop/mac"), true);
  assert.equal(isDesktopApp("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36"), false);
});

// V0.linux-quick-entry: Settings asks the app about quick entry's key over the bridge.
function withBridge<T>(post: ((m: unknown) => Promise<unknown>) | null, f: () => Promise<T>): Promise<T> {
  const g = globalThis as unknown as { window?: unknown };
  const had = g.window;
  g.window = post ? { webkit: { messageHandlers: { fyrPush: { postMessage: post } } } } : {};
  return f().finally(() => (g.window = had));
}

test("quick entry's key is read and changed in the app", async () => {
  const sent: unknown[] = [];
  const app = async (m: unknown) => (sent.push(m), { on: true, key: "Ctrl+Alt+Space", can: true });
  assert.deepEqual(await withBridge(app, () => quickKey("quickOn")), { on: true, key: "Ctrl+Alt+Space", can: true });
  assert.deepEqual(sent, [{ op: "quickOn" }]);
});

test("a browser and an app without quick entry show no row", async () => {
  assert.equal(await withBridge(null, () => quickKey("quick")), null);
  assert.equal(await withBridge(() => Promise.reject(new Error("unknown op quick")), () => quickKey("quick")), null);
  assert.equal(await withBridge(async () => ({ on: true }), () => quickKey("quick")), null, "an older app answers with something else");
});

test("the row says what the key does now", () => {
  assert.equal(quickKeyDesc({ on: true, can: true, key: "Ctrl+Alt+Space" }), "Ctrl+Alt+Space opens it from any window.");
  assert.equal(quickKeyDesc({ on: false, can: true }), "Start a thread from any window with one key.");
  assert.equal(quickKeyDesc({ on: true, can: true }), "On. Waiting for the desktop to give the key.");
  assert.equal(quickKeyDesc({ on: false, can: false, where: "Add this line to Sway's config", line: "x" }), "This desktop gives apps no key of their own. Add this line to Sway's config:");
});
