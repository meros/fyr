// Phone layout invariants (SPEC 0.5 V0.17), checked in headless Chrome over CDP against web/dist in
// mock mode. Run `npm run build` first; `npm run test:layout` (and `make test`) run this file.
//
// For every phone screen and the sizes 360x640, 390x844 and 430x932, with emulated safe-area insets
// (top 47, bottom 34):
//   1. at rest: the header is below the top inset; the bottom bar, the composer, the sticky commit
//      button and any sheet's buttons are inside the viewport and above the bottom inset;
//   2. keyboard: the visual viewport shrinks to 60 % (iOS keeps the layout viewport and scrolls it,
//      so the fake visualViewport also gets an offsetTop); the focused field and the composer or
//      commit button are inside the visible area;
//   3. resume: the page is hidden, the size changes without any resize event (as after the app
//      returns from the background), then it is visible again; the invariants of 1 hold.
//
// Insets: Emulation.setSafeAreaInsetsOverride (Chrome 136 or later). Keyboard and resume: a scripted
// window.visualViewport (an EventTarget whose height and offsetTop the test sets), installed before
// the app runs, because CDP cannot shrink only the visual viewport.
//
// Speed: the three sizes run at the same time, one tab each (each in its own browser context, so their
// localStorage is apart); the desktop and timing checks run after them, alone. No step sleeps a fixed time to
// let the page catch up: each waits for the state it needs (waitFor polls a page expression, settle waits for a
// DOM without changes and without running animations). The few fixed waits left measure time on purpose.

import { spawn } from "node:child_process";
import { createServer } from "node:http";
import { existsSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, extname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { RADIUS_PRESETS } from "../src/ui/theme.ts";
import { debugUrl } from "./chrome-debug.mjs";

const dist = join(dirname(fileURLToPath(import.meta.url)), "..", "dist");
if (!existsSync(join(dist, "index.html"))) {
  console.error("layout test: web/dist is not built; run npm run build first");
  process.exit(1);
}

const TYPES = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2", ".png": "image/png", ".json": "application/json", ".webmanifest": "application/manifest+json" };
// V0.47: the mock folder preview, served as the host serves one: its files under /api/previews/pv_site/, with the
// host's CSP (TestPreviewCSP keeps preview-csp.txt equal to it) and Access-Control-Allow-Origin.
const fixtures = join(dirname(fileURLToPath(import.meta.url)), "fixtures");
const site = join(fixtures, "preview-site");
const [cspTemplate, cdns] = readFileSync(join(fixtures, "preview-csp.txt"), "utf8").trim().split("\n");
const zoomScript = readFileSync(join(dirname(fileURLToPath(import.meta.url)), "..", "viewbridge", "zoom.html"), "utf8").trim();
/** viewbridge.Prepend's order: after <head>, else after the doctype, else first. */
const withZoom = (page) => {
  const head = /<head(\s[^>]*)?>/i.exec(page) ?? /^\s*<!doctype[^>]*>/i.exec(page);
  return head ? page.slice(0, head.index + head[0].length) + zoomScript + page.slice(head.index + head[0].length) : zoomScript + page;
};
const distCache = new Map();
const readCached = (file) => {
  let buf = distCache.get(file);
  if (!buf) distCache.set(file, (buf = readFileSync(file)));
  return buf;
};
const server = createServer((req, res) => {
  const path = decodeURIComponent(new URL(req.url, "http://x").pathname);
  if (path.startsWith("/api/previews/pv_site/")) {
    const file = join(site, path.slice("/api/previews/pv_site/".length));
    if (!file.startsWith(site + "/") || !existsSync(file) || statSync(file).isDirectory()) {
      res.writeHead(404).end();
      return;
    }
    const csp = cspTemplate.replaceAll("{base}", `http://${req.headers.host}/api/previews/pv_site/`).replaceAll("{cdn}", cdns);
    res.writeHead(200, { "Content-Type": TYPES[extname(file)] ?? "application/octet-stream", "Content-Security-Policy": csp, "Access-Control-Allow-Origin": "*", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store" });
    // V0.viewer-zoom: as the host does, a page gets the viewer's zoom script first in its head (viewbridge.Prepend).
    if (extname(file) === ".html") res.end(withZoom(String(readCached(file))));
    else res.end(readCached(file));
    return;
  }
  // V0.116: project image icons, as the host serves them: a fixture per project id (FYR_PROJECT_ICONS first, so
  // screenshots can use icons that are not committed); none is a 404 and the client draws the glyph.
  const icon = path.match(/^\/api\/h\/[A-Za-z0-9-]+\/projects\/([A-Za-z0-9_-]+)\/icon$/); // decision 0031: under the host's prefix
  if (icon) {
    const f = [process.env.FYR_PROJECT_ICONS, join(fixtures, "project-icons")].filter(Boolean).map((d) => join(d, `${icon[1]}.png`)).find((x) => existsSync(x));
    if (!f) return void res.writeHead(404).end();
    res.writeHead(200, { "Content-Type": "image/png", "X-Content-Type-Options": "nosniff", "Cache-Control": "public, max-age=3600" });
    return void res.end(readCached(f));
  }
  // Service worker registration is unit-tested elsewhere; skipping /sw.js here avoids SW install/precaching
  // and per-navigation SW fetch interception across every isolated browser context.
  if (path === "/sw.js") return void res.writeHead(404).end();
  let file = join(dist, path === "/" ? "index.html" : path);
  if (!file.startsWith(dist) || !existsSync(file) || statSync(file).isDirectory()) file = join(dist, "index.html");
  // Static dist assets never change during a test run; immutable HTTP caching keeps Chrome's JS bytecode, CSS and fonts warm.
  const cc = file.endsWith(".html") ? "no-cache" : "public, max-age=3600, immutable";
  res.writeHead(200, { "Content-Type": TYPES[extname(file)] ?? "application/octet-stream", "Cache-Control": cc });
  res.end(readCached(file));
});
await new Promise((r) => server.listen(0, "127.0.0.1", r));
const origin = `http://127.0.0.1:${server.address().port}`;
// V0.automation-folds: unfold the named settings groups (each folds to its header; some start folded).
const unfold = (...labels) => `(() => { for (const l of ${JSON.stringify(labels)}) document.querySelector('section[aria-label="' + l + '"] .sg-fb[aria-expanded="false"]')?.click(); return true; })()`;

// macOS has no google-chrome on PATH; use the app bundle's binary.
const macChrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const chromeBin = process.env.FYR_CHROME || (process.platform === "darwin" && existsSync(macChrome) ? macChrome : "google-chrome");
const profile = mkdtempSync(join(tmpdir(), "fyr-layout-"));
// The files a screen attaches (s.files), written once: tabs that run at the same time read them.
writeFileSync(join(profile, "shot.png"), Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64"));
writeFileSync(join(profile, "build-output-with-a-very-long-name-that-does-not-fit.log"), "log line\n".repeat(200));
const chrome = spawn(chromeBin, [
  "--headless=new", "--disable-gpu", "--enable-unsafe-swiftshader", "--no-sandbox", "--hide-scrollbars",
  "--disable-background-timer-throttling", "--disable-renderer-backgrounding", "--disable-ipc-flooding-protection",
  "--disable-extensions", "--disable-component-update", "--disable-sync", "--metrics-recording-only", "--no-first-run", "--disable-default-apps",
  "--remote-debugging-port=0", `--user-data-dir=${profile}`, "about:blank",
], { stdio: "ignore", detached: true });
const cleanup = () => {
  try {
    process.kill(-chrome.pid, "SIGKILL"); // the whole group: the wrapper script leaves Chrome's children otherwise
  } catch {}
  server.close();
  rmSync(profile, { recursive: true, force: true });
};
// A hang guard, not a speed check: it fires when no job has ended for 240 s. The run's own length follows the load
// (about 35 s on a quiet 8-core machine, 140 s and more at a load average of 80, 400 s on 25 Nov beside a build and
// the Go tests, close to the fixed 420 s it had before), so a limit on the whole run failed a healthy run under
// load; each job that ends re-arms it.
let watchdog;
const armWatchdog = () => {
  clearTimeout(watchdog);
  watchdog = setTimeout(() => {
    console.error("layout test: timed out (no job ended for 240 s)");
    cleanup();
    process.exit(2);
  }, 240_000);
};
armWatchdog();

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
let browserUrl;
try {
  browserUrl = await debugUrl(chrome, profile);
} catch (e) {
  console.error(`layout test: ${e.message}`);
  cleanup();
  process.exit(1);
}
// One browser connection; each tab is a flat session on it (Target.attachToTarget with flatten), so the
// sandboxed frames a tab auto-attaches come over the same socket.
const ws = new WebSocket(browserUrl);
await new Promise((r) => ws.addEventListener("open", r));
let seq = 0;
const pending = new Map();
const tabsBySession = new Map();
const pageErrors = [];
ws.addEventListener("message", (m) => {
  const j = JSON.parse(m.data);
  if (j.id && pending.has(j.id)) {
    pending.get(j.id)(j);
    pending.delete(j.id);
  }
  const tab = j.method && tabsBySession.get(j.sessionId);
  if (tab) tab.event(j);
});
const sendRaw = (method, params = {}, sessionId) =>
  new Promise((r) => {
    const i = ++seq;
    pending.set(i, r);
    ws.send(JSON.stringify({ id: i, method, params, ...(sessionId ? { sessionId } : {}) }));
  });

const INSETS = { top: 47, bottom: 34, left: 0, right: 0 };

// A tab in its own browser context (its own localStorage, so tabs that run at the same time do not see each
// other's projectFilter or drafts) and its own window (so it is a visible page that draws frames).
async function newTab() {
  const ctx = await sendRaw("Target.createBrowserContext", { disposeOnDetach: true });
  const target = await sendRaw("Target.createTarget", { url: "about:blank", browserContextId: ctx.result.browserContextId, newWindow: true });
  const att = await sendRaw("Target.attachToTarget", { targetId: target.result.targetId, flatten: true });
  const sessionId = att.result.sessionId;
  const waiters = [];
  const tab = {
    targetId: target.result.targetId,
    browserContextId: ctx.result.browserContextId,
    sessionId,
    attached: [], // child targets (the sandboxed live view runs out of process)
    onOrigin: false,
    firstNav: true,
    pendingClear: false,
    throttled: false,
    // V0.native-feel: these checks measure where things rest, so the page runs with reduced motion: nothing is on its
    // way anywhere. A section that sets other media features keeps it; the motion section asks for motion by name.
    send: (method, params = {}, sid = sessionId) => {
      if (method === "Emulation.setCPUThrottlingRate") tab.throttled = (params.rate ?? 1) !== 1;
      if (method === "Emulation.setTouchEmulationEnabled") {
        const key = `${!!params.enabled}:${params.maxTouchPoints ?? 0}`;
        if (sid === sessionId && tab.touchKey === key) return Promise.resolve({ result: {} });
        if (sid === sessionId) tab.touchKey = key;
      }
      if (method === "Emulation.setDeviceMetricsOverride") {
        const key = `${params.width}x${params.height}:${params.deviceScaleFactor ?? 1}:${!!params.mobile}`;
        if (sid === sessionId && tab.vpKey === key) return Promise.resolve({ result: {} });
        if (sid === sessionId) tab.vpKey = key;
      }
      return sendRaw(method, method === "Emulation.setEmulatedMedia" && !(params.features ?? []).some((f) => f.name === "prefers-reduced-motion") ? { ...params, features: [...(params.features ?? []), { name: "prefers-reduced-motion", value: "reduce" }] } : params, sid);
    },
    // The next event of this name on this tab.
    next(method, timeout) {
      return new Promise((ok, fail) => {
        const w = { method, ok, timer: setTimeout(() => (waiters.splice(waiters.indexOf(w), 1), fail(new Error(`no ${method} within ${timeout} ms`))), timeout) };
        waiters.push(w);
      });
    },
    event(j) {
      if (j.method === "Target.attachedToTarget") tab.attached.push(j.params);
      if (j.method === "Runtime.exceptionThrown") pageErrors.push(j.params.exceptionDetails?.exception?.description ?? j.params.exceptionDetails?.text);
      for (const w of waiters.filter((x) => x.method === j.method)) {
        clearTimeout(w.timer);
        waiters.splice(waiters.indexOf(w), 1);
        w.ok(j.params);
      }
    },
  };
  tabsBySession.set(sessionId, tab);
  await tab.send("Page.enable");
  await tab.send("Emulation.setEmulatedMedia", { features: [] });
  await tab.send("Runtime.enable");
  // The tab behaves as the focused window although several windows are open.
  await tab.send("Emulation.setFocusEmulationEnabled", { enabled: true });
  // A scriptable visualViewport, before any page script runs.
  // Under prefers-reduced-motion: reduce (all non-motion checks), collapse residual color/opacity transitions and
  // WAAPI fades to 0 ms so settle() does not wait 200-240 ms per navigation; sections that ask for motion
  // (prefers-reduced-motion: no-preference) keep real durations and an untouched document timeline.
  await tab.send("Page.addScriptToEvaluateOnNewDocument", {
    source: `(() => {
    window.__fyrFastMock = true;
    window.__fyrHoldToast = true; // V0.passing-states: no check races a toast's (and its Undo's) wall-clock lifetime
    const rmStyle = () => {
      if (!document.head || document.getElementById("__fyr_rm")) return;
      const s = document.createElement("style");
      s.id = "__fyr_rm";
      s.textContent = "@media (prefers-reduced-motion: reduce) { *, *::before, *::after { transition-duration: 0s !important; transition-delay: 0s !important; animation-duration: 0s !important; animation-delay: 0s !important; } }";
      document.head.appendChild(s);
    };
    if (document.head) rmStyle();
    else document.addEventListener("DOMContentLoaded", rmStyle, { once: true });
    const origAnimate = Element.prototype.animate;
    if (origAnimate) {
      Element.prototype.animate = function(keyframes, options) {
        if (matchMedia("(prefers-reduced-motion: reduce)").matches) {
          options = typeof options === "number" ? 0 : options && typeof options === "object" ? { ...options, duration: 0, delay: 0 } : 0;
        }
        return origAnimate.call(this, keyframes, options);
      };
    }
    const vv = new EventTarget();
    window.__vv = { h: null, top: 0 };
    for (const [k, get] of Object.entries({
      height: () => window.__vv.h ?? window.innerHeight,
      width: () => window.innerWidth,
      offsetTop: () => window.__vv.top,
      offsetLeft: () => 0, pageTop: () => window.__vv.top, pageLeft: () => 0, scale: () => 1,
    })) Object.defineProperty(vv, k, { get });
    Object.defineProperty(window, "visualViewport", { value: vv, configurable: true });
    let hidden = false;
    Object.defineProperty(document, "visibilityState", { get: () => (hidden ? "hidden" : "visible"), configurable: true });
    Object.defineProperty(document, "hidden", { get: () => hidden, configurable: true });
    window.__setHidden = (h) => { hidden = h; document.dispatchEvent(new Event("visibilitychange")); };
  })();`,
  });
  // env(safe-area-inset-*) is always defined in a browser (0 without a notch), so CSS variables cannot
  // stand in for it; this Chrome must support the override.
  const trySafeArea = await tab.send("Emulation.setSafeAreaInsetsOverride", { insets: INSETS });
  if (trySafeArea.error) {
    console.error(`layout test: this Chrome cannot emulate safe-area insets (${trySafeArea.error.message}); use Chrome 136 or later`);
    cleanup();
    process.exit(1);
  }
  return tab;
}

const ALL_SIZES = [
  [360, 640],
  [390, 844],
  [430, 932],
];
// FYR_LAYOUT_SIZES=390x844 (a comma list): the phone screens at these sizes only. make test runs one size to stay quick;
// make test-ci, the gate, sets nothing and runs all three (V0.make-test-speed).
const SIZES = process.env.FYR_LAYOUT_SIZES ? ALL_SIZES.filter(([w, h]) => process.env.FYR_LAYOUT_SIZES.split(",").includes(`${w}x${h}`)) : ALL_SIZES;
if (!SIZES.length) {
  console.error(`layout test: FYR_LAYOUT_SIZES=${process.env.FYR_LAYOUT_SIZES} names none of ${ALL_SIZES.map(([w, h]) => `${w}x${h}`).join(", ")}`);
  process.exit(1);
}

// The PR tab has its detail from GitHub (the mock answers after 120 ms), not only the thread's own PR line.
// Wait for both the loading skeleton (.skel-list, V0.interaction-keyboard-polish) and any .prv-empty fallback to clear.
const PR_LOADED = "!!document.querySelector('.prv .prv-st') && !document.querySelector('.prv .prv-empty, .prv .skel-list')";
// V0.pr-merge-ready-flake: Merge… stays disabled until prDetail brings the PR's head SHA (V0.97).
const PR_MERGE_READY = `${PR_LOADED} && !!document.querySelector('.prv-merge:not(:disabled)')`;
const SCREENS = [
  { name: "inbox", url: "?mock=rail" },
  { name: "status (V0.status-home)", url: "?mock=rail&status" },
  { name: "status all clear (V0.home-next-decision)", url: "?mock=rail&calm=1&status" },
  { name: "status unreachable (V0.home-next-decision)", url: "?mock=rail&conn=offline&status" },
  { name: "round: a question (V0.round)", url: "?mock=1&round", ready: "!!document.querySelector('.rd-in .m-op')" },
  { name: "round: merges on one card (V0.round-merges)", url: "?mock=1&calm=1&merges=4&round", ready: "document.querySelectorAll('.rd-m').length === 4" },
  { name: "round: nothing waits (V0.round)", url: "?mock=rail&calm=1&round", ready: "!!document.querySelector('.rd-end .st-clear')" },
  { name: "inbox with workspaces (V0.workspace-ux)", url: "?mock=1&goals=1", ready: "!!document.querySelector('.gbar')" },
  { name: "a workspace (V0.workspace-ux)", url: "?mock=1&goals=1&ws=goal_search", field: ".m-cmp .in", ready: "!!document.querySelector('.gl')" },
  { name: "a large workspace (V0.goal-progress)", url: "?mock=rail&goals=big&ws=goal_big", field: ".m-cmp .in", ready: "!!document.querySelector('.gfold')" },
  { name: "round: close a workspace (V0.workspace-ux)", url: "?mock=1&calm=1&goals=1&round", ready: "!!document.querySelector('.rd .gbar')" },
  { name: "update banner (V0.39)", url: "?mock=rail&deploy=drain" },
  { name: "merge train (V0.train-home)", url: "?mock=rail&train=broke&changes" },
  { name: "update mark (V0.update-off-top)", url: "?mock=rail&deploy=build" },
  { name: "merge train running", url: "?mock=rail&train=testing&open=t_mapperf", field: ".m-cmp .in" },
  { name: "thread", url: "?mock=rail&open=t_mapperf", field: ".m-cmp .in" },
  { name: "project screen", url: "?mock=rail&project=p_web" },
  { name: "inbox filtered by project", url: "?mock=rail", storage: { "fyr.projectFilter": "p_web" } },
  { name: "opened tool group", url: "?mock=rail&open=t_mapperf", field: ".m-cmp .in", openTools: true },
  { name: "thread with previews", url: "?mock=1&open=t_w3", field: ".m-cmp .in", previews: true },
  { name: "composer with chips", url: "?mock=rail&open=t_mapperf", field: ".m-cmp .in", files: ".m-cmp input[data-picker=files]" },
  { name: "question Q1", url: "?mock=rail&open=t_lasso", openOther: true },
  { name: "approval", url: "?mock=1&open=t_approval" },
  { name: "approval mcp (V0.readable-approvals)", url: "?mock=1&open=t_approval&approval=offer" },
  { name: "effect card (V0.27)", url: "?mock=1&open=t_update" },
  { name: "effect", url: "?mock=1&open=t_effect" },
  { name: "merge card of a PR merged on GitHub (V0.merged-card-goes)", url: "?mock=1&open=t_effect&elsewhere=seen", ready: "!!document.querySelector('.gonecard')" },
  { name: "new thread", url: "?mock=rail&new", field: ".m-ta" },
  { name: "snooze sheet", url: "?mock=rail&open=t_mapperf", sheet: "snooze" },
  { name: "action sheet", url: "?mock=rail", sheet: "actions" },
  // SPEC 0.5 V0.55: a thread without a project; its details have no Make project button.
  { name: "details without a project", url: "?mock=1&open=t_s4", sheet: "details" },
  // SPEC 0.5 V0.30: the project picker from the header chip, the one-step New project, and a new thread whose
  // project has no folder here (the folder field shows and is required).
  { name: "project picker", url: "?mock=1&open=t_s4", sheet: "project", field: ".m-sheet .pq" },
  { name: "new project step", url: "?mock=1&open=t_s4", sheet: "newproject", field: ".m-sheet .pform input" },
  // SPEC 0.5 V0.42: a project without a folder starts in a fresh scratch folder; "Change…" opens the folder picker
  // sheet. SPEC 0.5 V0.55: the project screen shows its one folder with Change….
  { name: "new thread, project without a folder", url: "?mock=rail&new", storage: { "fyr.lastProject": "p_home", "fyr.projectFilter": "" }, field: ".m-ta" },
  { name: "folder picker sheet", url: "?mock=rail&new", storage: { "fyr.lastProject": "p_web", "fyr.projectFilter": "" }, sheet: "folder", field: ".fsheet .pq" },
  { name: "project screen with its folder", url: "?mock=rail&project=p_web" }, // Decision 0049: General tab opens unfolded with Identity, Folder, Group, Show on this device
  // SPEC 0.5 V0.37: a thread with a pinned live view; the composer stays inside the safe areas.
  { name: "thread with a live view", url: "?mock=1&open=t_view", field: ".m-cmp .in" },
  // SPEC 0.5 V0.25: the Changes tab with one file's diff open.
  { name: "changes with a diff", url: "?mock=rail&open=t_mapperf&tab=changes", openDiff: true },
  // SPEC 0.5 V0.66: a failing PR's CI annotations: a count on the file rows, notes in the opened file's diff; a live change.
  { name: "changes with CI annotations", url: "?mock=1&open=t_done&tab=changes", openDiff: "web/src/map/render.ts", wholeBranch: true },
  // SPEC 0.5 V0.65: New since you looked and Whole branch, the agent's notes, Viewed checkboxes; every target 44 px.
  { name: "changes since you looked", url: "?mock=1&open=t_done&tab=changes", openDiff: true },
  // SPEC 0.5 V0.43: the PR tab with a failing check and 2 unresolved review threads, and the Merge dialog.
  { name: "PR tab with a failing check", url: "?mock=1&open=t_block&tab=pr", prTab: true, ready: PR_LOADED },
  { name: "PR merge dialog", url: "?mock=1&open=t_s2&tab=pr", sheet: "merge", ready: PR_MERGE_READY },
  // V0.pr-switcher-height: a thread with a stack of PRs whose detail scrolls the tab. The switcher must keep its height:
  // it was a row of the scrolling column with `overflow-x: auto`, so its minimum size was 0 and it was squeezed to 0.
  { name: "PR switcher with several PRs", url: "?mock=1&open=t_stack&tab=pr", prTab: true, ready: PR_LOADED },
  // SPEC 0.5 V0.46: quiet hours. ?quiet=p_home puts Garden in quiet hours: its thread leaves the inbox, comes back
  // with the project filter (whose line says until when), and the project screen's Quiet hours row fits the phone.
  { name: "inbox with a quiet project", url: "?mock=rail&quiet=p_home", storage: { "fyr.projectFilter": "" } },
  // SPEC 0.5 V0.114: the chip alone no longer opens it: the gate (until HH:MM, the 30 s hold) shows, not the thread;
  // after the hold (the unlock in browser storage) the chip shows it; a link (?open=) to its thread shows the gate.
  { name: "quiet project through the filter", url: "?mock=rail&quiet=p_home", storage: { "fyr.projectFilter": "p_home" } },
  { name: "quiet project lifted through the filter", url: "?mock=rail&quiet=p_home&lift=1", storage: { "fyr.projectFilter": "p_home" } },
  { name: "link to a quiet thread", url: "?mock=rail&quiet=p_home&open=t_dish", storage: { "fyr.projectFilter": "" } },
  { name: "project screen with quiet hours", url: "?mock=rail&settings=projects/p_home/lifecycle&quiet=p_home", storage: { "fyr.projectFilter": "" } },
  { name: "project screen with its quiet lifted", url: "?mock=rail&settings=projects/p_home/lifecycle&quiet=p_home&lift=1", storage: { "fyr.projectFilter": "" } },
  // SPEC 0.5 V0.45: the handover sheet from the thread's ⋯; its buttons stay above the bottom inset.
  { name: "handover sheet", url: "?mock=rail&open=t_triage", sheet: "handover" },
  // SPEC V0.119 (amends V0.50): Settings is the nav and four pages, with a provider, Add provider and a project as
  // sub-pages. On every one: no control under 44 px, nothing past the right edge, the last control above the bottom
  // inset; with the keyboard up a focused field and its button stay in view.
  { name: "settings nav (V0.119)", url: "?mock=rail&settings", ready: "document.querySelectorAll('.m-settings .stn-s').length === 6 && [...document.querySelectorAll('.m-settings .stn-s')].every((e) => e.textContent)" },
  // Decision 0049 (Pillar 5.1): Fyr's own calls is one unified group with a collapsible Per job disclosure.
  { name: "settings providers", url: "?mock=rail&settings=providers", storage: { "fyr.settingsFold": '{":found":true}' }, expandPerJob: true, ready: "document.querySelectorAll('.m-settings .prow').length === 3 && document.querySelectorAll('section.sacalls select').length >= 2" },
  { name: "settings provider login (V0.119)", url: "?mock=rail&settings=providers/work", ready: "!!document.querySelector('.m-settings .login a.loginlink')" },
  { name: "settings provider (V0.119)", url: "?mock=rail&settings=providers/claude", ready: "document.querySelectorAll('.m-settings .model').length === 3", field: ".m-settings .fieldrow .inl input" },
  { name: "settings provider MCP (V0.provider-mcp)", url: "?mock=rail&settings=providers/claude", ready: "document.querySelectorAll('.m-settings .mcps').length === 6" },
  { name: "settings provider without a key (V0.119)", url: "?mock=rail&providers=nokey&settings=providers/claudeDeepseek", ready: "!!document.querySelector('.m-settings .keyrow input')", field: ".m-settings .keyrow .inl input" },
  { name: "settings add provider (V0.119)", url: "?mock=rail&settings=providers/new", ready: "!!document.querySelector('.m-settings select[aria-label=Kind]')" },
  // Decision 0049 (Pillar 5.1): legacy ?settings=automation redirects to the host's Updates & Automation tab (with Auto-update switch, Update now, and Freeze).
  { name: "settings host updates (V0.ux-settings-ia-and-new-thread)", url: "?mock=rail&settings=automation", ready: "!!document.querySelector('section[aria-label=\"Updates\"] [aria-label=\"Auto-update Fyr\"]') && !!document.querySelector('section[aria-label=\"Freeze all work\"]')" },
  // Decision 0049 (Pillar 5.1): Load & Diagnostics tab and About tab (Mark emoji field for keyboard pass).
  { name: "settings host load (V0.ux-settings-ia-and-new-thread)", url: "?mock=rail&settings=hosts/desk/load", storage: { "fyr.settingsFold": '{":jobs":true}' }, ready: "document.querySelectorAll('section[aria-label=\"Measured jobs\"] .sr').length === 4 && document.querySelectorAll('section[aria-label=\"Measured jobs\"] .sg-c button').length === 3" },
  { name: "settings host about (V0.ux-settings-ia-and-new-thread)", url: "?mock=rail&settings=hosts/desk/about", ready: "!!document.querySelector('.m-settings .pemoji .inl input')", field: ".m-settings .pemoji .inl input" },
  { name: "settings projects (V0.119)", url: "?mock=rail&settings=projects", ready: "document.querySelectorAll('.m-settings .pli').length > 3" },
  { name: "settings device (V0.119)", url: "?mock=rail&settings=device", ready: "!!document.querySelector('.m-settings [role=switch][aria-label=Notifications]')" },
  // Decision 0049 (Pillar 5.1): legacy ?settings=setup redirects to the host's Overview & Setup tab.
  { name: "settings setup (V0.setup-wizard)", url: "?mock=rail&settings=setup", ready: "document.querySelectorAll('.m-settings .setup-step').length === 6" },
  // V0.125: the Hosts page, hosts/add pairing sub-page, and a host's page with a changed id, at every phone size.
  { name: "settings signed-in devices (V0.157)", url: "?mock=rail&settings=devices", ready: "document.querySelectorAll('.m-settings .dev').length === 4 && !!document.querySelector('.m-settings input[aria-label=\"Code of the device to allow\"]')" },
  { name: "settings hosts (V0.125)", url: "?mock=rail&hosts=2&settings=hosts", ready: "document.querySelectorAll('.m-settings .sr.host').length === 4" },
  // V0.app-session-at-start: what still uses the old link between hosts, above the list.
  // V0.usage-page, V0.usage-quota: two hosts' live quotas, calibrated token budgets, KPI strip, week's day bars and breakdowns
  { name: "settings usage (V0.usage-page)", url: "?mock=rail&hosts=2&settings=usage", ready: "document.querySelectorAll('.m-settings .ug-qw').length >= 4 && document.querySelectorAll('.m-settings .ug-kpi').length >= 4 && document.querySelectorAll('.m-settings .ug-day').length === 7 && document.querySelectorAll('.m-settings .ug-r').length >= 4" },
  { name: "settings paired installs (V0.159)", url: "?mock=rail&hosts=2&settings=hosts/add", storage: { "fyr.settingsFold": '{"hosts:pairing":true,"hosts:found":true}' }, ready: "document.querySelectorAll('.m-settings .peers .peerrow').length >= 3 && !!document.querySelector('.m-settings .peers input[aria-label=\"Invite from another host\"]')" },
  { name: "settings found installs (#259)", url: "?mock=rail&hosts=2&settings=hosts/add", storage: { "fyr.settingsFold": '{"hosts:pairing":true,"hosts:found":true}' }, ready: "document.querySelectorAll('.m-settings .peers .peercand.lan').length === 3 && !!document.querySelector('.m-settings .peers .peercand.lan.bad .cwarn')" },
  { name: "settings host changed (V0.125)", url: "?mock=rail&hosts=2&settings=hosts/lab", ready: "!!document.querySelector('.m-settings .note.bad')" },
  { name: "board of changes", url: "?mock=1&changes" },
  // V0.116: a project with an image icon the setup agent set: Set by agent, the image buttons 44 px.
  { name: "project screen with an image icon (V0.116)", url: "?mock=rail&project=p_fyr", field: ".pedit .pname .inl input" },
  // V0.101: the inbox row of a thread in Needs you carries the beam and its button; the Changes tab shows the ask
  // inline with its answer and Not now, Ready with Merge bound to the head, and Refresh now.
  { name: "inbox with a ready change (V0.101)", url: "?mock=1" },
  { name: "thread Changes tab with the causes inline (V0.101)", url: "?mock=1&open=t_done&tab=changes" },
  // V0.73 (2): six change cards (five ended) above a git checkout with no diff; the diff section flows after the cards.
  { name: "ended changes over an empty diff", url: "?mock=1&open=t_ended&tab=changes", ready: "!!document.querySelector('.chtab .chg-empty')" },
  // SPEC 0.5 V0.68: Fyr's own confirmation sheets: a script in a scratch folder, and Delete project (red).
  { name: "confirm sheet for a script", url: "?mock=1&open=t_done", sheet: "confirm" },
  { name: "confirm sheet for Delete project", url: "?mock=rail&settings=projects/p_web/lifecycle", sheet: "confirm-delete" },
  { name: "archived project screen (V0.project-archive)", url: "?mock=rail&archived=p_dot&project=p_dot", ready: "!!document.querySelector('.pedit .parth')" },
  { name: "settings projects with an archived one (V0.project-archive)", url: "?mock=rail&archived=p_dot&settings=projects", ready: "!!document.querySelector('.m-settings section[aria-label=\"Archived projects\"] .pli')" },
  // V0.54: a front with two hosts, one offline: rows name the host; the offline thread says so under its chips.
  { name: "inbox with two hosts", url: "?mock=rail&hosts=2" },
  { name: "thread on an offline host", url: "?mock=rail&hosts=2&open=t_triage", field: ".m-cmp .in" },
];

// V0.73 (2): the Changes tab's cards and the diff section below them. A card's box is cut to the list when the list
// scrolls by itself (the desktop); every card and the diff section must not overlap, and the diff starts below the list.
const FLOW = `(() => {
  const tab = document.querySelector('.chtab'), chl = tab?.querySelector('.chl'), chg = tab?.querySelector('.chg');
  if (!tab || !chl || !chg) return null;
  const box = (e) => { const r = e.getBoundingClientRect(); return { top: r.top, bottom: r.bottom, left: r.left, right: r.right }; };
  const clip = getComputedStyle(chl).overflowY !== 'visible';
  const l = box(chl), d = box(chg);
  const cards = [...chl.querySelectorAll('.chc')].map(box).map((c) => clip ? { ...c, top: Math.max(c.top, l.top), bottom: Math.min(c.bottom, l.bottom) } : c).filter((c) => c.bottom > c.top);
  const hit = (a, b) => a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5 && a.left < b.right - 0.5 && b.left < a.right - 0.5;
  const overlaps = [];
  cards.forEach((c, i) => { if (hit(c, d)) overlaps.push('card ' + (i + 1) + ' and the diff'); cards.slice(i + 1).forEach((o, j) => hit(c, o) && overlaps.push('cards ' + (i + 1) + ' and ' + (i + j + 2))); });
  const last = cards[cards.length - 1];
  return { cards: chl.querySelectorAll('.chc').length, lastBottom: last ? last.bottom : null, listBottom: clip ? l.bottom : (last ? last.bottom : l.bottom), diffTop: d.top, overlaps,
    rails: [...chl.querySelectorAll('.chc.end .chrail')].length, ended: chl.querySelectorAll('.chc.end').length, doneRows: chl.querySelectorAll('.chdone .chdrow').length,
    empty: chg.querySelector('.chg-empty')?.textContent ?? '', prChip: [...document.querySelectorAll('.chip.pr, .m-chip.prc')].map((e) => e.textContent).join('|') };
})()`;

// What must be visible, and where, on the current screen.
const MEASURE = `(() => {
  const vv = window.visualViewport;
  const top = vv.offsetTop, bottom = vv.offsetTop + vv.height;
  const rect = (sel) => { const el = document.querySelector(sel); if (!el) return null; const r = el.getBoundingClientRect(); return r.height ? { top: r.top, bottom: r.bottom } : null; };
  const lastSheetItem = (() => { const items = document.querySelectorAll('.m-sheet .m-mi, .m-sheet .m-bt, .m-sheet .pformb .btn, .m-sheet .fbar .btn, .m-sheet .df .btn'); const el = items[items.length - 1]; if (!el) return null; el.scrollIntoView({ block: 'nearest' }); const r = el.getBoundingClientRect(); return { top: r.top, bottom: r.bottom }; })();
  const active = document.activeElement && document.activeElement !== document.body ? document.activeElement.getBoundingClientRect() : null;
  return {
    top, bottom,
    header: rect('.m-ih, .m-nh, .m-tth'),
    bar: rect('.m-bn .m-bnew'),
    composer: rect('.m-cmp'),
    commit: rect('.m-abar .m-bt'),
    choices: rect('.m-ask .dec-b'),
    sheet: rect('.m-sheet'),
    // V0.board-view, V0.ux-action-card-and-merge: change card actions are behind ⋯, no raw repo id, Sensitive uses unified Callout tone="err".
    chmenu: [...document.querySelectorAll('.chc .mmenu-b')].map((b) => { const r = b.getBoundingClientRect(); return { h: r.height, w: r.width, right: r.right }; }),
    board: (() => { const b = document.querySelector('.board'); if (!b) return null; const g = b.querySelector('.bdgreen'); const cols = [...b.querySelectorAll('.bdcols > .bdcol')].map((c) => c.getAttribute('aria-label'));
      return { foot: b.querySelectorAll('.chfoot').length, repo: /repo:github\.com/.test(b.textContent), cols, greenPrimary: !!g && g.classList.contains('p'), sensCallout: [...b.querySelectorAll('.chc .chsens')].every((e) => e.classList.contains('ui-callout') && e.classList.contains('err')) }; })(),
    // V0.84: Not now, inside its card (left, right and bottom within the card's box).
    chpark: [...document.querySelectorAll('.chpark')].map((b) => { const r = b.getBoundingClientRect(), c = b.closest('.chc')?.getBoundingClientRect(); return { h: r.height, w: r.width, inside: !!c && r.left >= c.left - 0.5 && r.right <= c.right + 0.5 && r.top >= c.top - 0.5 && r.bottom <= c.bottom + 0.5, right: r.right }; }),
    cfm: (() => { const s = document.querySelector('.m-sheet.cfm'); if (!s) return null; const r = s.getBoundingClientRect(); const bs = [...s.querySelectorAll('.cfm-f .m-bt, .cfm-copy')].map((b) => b.getBoundingClientRect()); const p = s.querySelector('.cfm-f .m-bt.p'); return { danger: !!p?.classList.contains('danger'), onCancel: document.activeElement === s.querySelector('.cfm-f .m-bt:not(.p)'), top: r.top, bottom: r.bottom, left: r.left, right: r.right, vw: innerWidth, minBtn: Math.min(...bs.map((b) => b.height)), btnBottom: Math.max(...bs.map((b) => b.bottom)), title: s.querySelector('.cfm-t')?.textContent ?? '', code: s.querySelector('.cfm-code code')?.textContent ?? '', folder: s.querySelector('.cfm-in')?.textContent ?? '', primary: p?.textContent ?? '', danger: !!p?.classList.contains('danger'), focused: document.activeElement === p, codeOverflow: s.querySelector('.cfm-code') ? s.querySelector('.cfm-code').scrollWidth - s.querySelector('.cfm-code').clientWidth : 0 }; })(),
    sheetItem: lastSheetItem,
    chips: rect('.m-cmpw .att-strip'),
    camera: rect('.m-cmp .cam'),
    chipCount: document.querySelectorAll('.att-chip.done').length,
    previewCards: document.querySelectorAll('.pv').length,
    previewOverflow: Math.max(0, ...[...document.querySelectorAll('.pv, .pv-frame, .pv-img img, .fs')].map(e => e.getBoundingClientRect().right)) - window.innerWidth,
    pageOverflow: document.documentElement.scrollWidth - window.innerWidth,
    innerWidth: window.innerWidth,
    projectEditor: !!document.querySelector('.pedit'),
    filterLine: !!document.querySelector('.m-screen .pfb.on'),
    otherProjectRows: [...document.querySelectorAll('.m-list .rpi')].filter(e => e.getAttribute('title') !== 'acme/web').length, // V0.135: the row's project is its icon
    saveButton: [...document.querySelectorAll('.pedit button')].some((b) => b.textContent.trim() === 'Save' && b.getBoundingClientRect().height > 0),
    projectTabs: [...document.querySelectorAll('.pedit .set-tabs [role=tab]')].map((e) => e.textContent.replace(/\\d+$/, '').trim()),
    projectGroups: [...document.querySelectorAll('.pedit .set-tabpanel > .sg > .sg-h .sg-t, .pedit > .sg > .sg-h .sg-t')].map((e) => e.textContent),
    // V0.119: the button beside a focused text field (Save, Add, Save key) stays in view with the keyboard up.
    fieldButton: (() => { const b = document.activeElement?.closest?.('.inl')?.querySelector('.btn'); if (!b) return null; const r = b.getBoundingClientRect(); return { top: r.top, bottom: r.bottom }; })(),
    toolOutput: (() => { const o = document.querySelector('.tlout'); if (!o) return null; const r = o.getBoundingClientRect(); return { right: r.right, lines: o.textContent.split(String.fromCharCode(10)).length }; })(),
    changeRows: document.querySelectorAll('.chg-file').length,
    flow: ${FLOW},
    since: (() => {
      const el = document.querySelector('.chg'); if (!el) return null;
      const targets = [...el.querySelectorAll('.chg-mode, .chg-vw, .chg-file')].filter(e => e.getBoundingClientRect().height > 0);
      const small = targets.map(e => ({ t: (e.textContent || e.className).trim().slice(0, 30), h: e.getBoundingClientRect().height, w: e.getBoundingClientRect().width })).filter(x => x.h < 43.5 || x.w < 43.5);
      const right = Math.max(0, ...[...el.querySelectorAll('.chg-modes, .chg-notes, .chg-vw, .chg-mode')].map(e => e.getBoundingClientRect().right));
      return { modes: [...el.querySelectorAll('.chg-mode')].map(e => e.textContent), pressed: el.querySelector('.chg-mode.on')?.textContent ?? '', count: el.querySelector('.chg-vcount')?.textContent ?? '', notes: el.querySelectorAll('.chg-notes li').length, boxes: el.querySelectorAll('.chg-vw input').length, small, right };
    })(),
    diffLines: document.querySelectorAll('.chg-diff .dl').length,
    ciCounts: [...document.querySelectorAll('.chg-ci')].map(e => e.textContent).join(","),
    ciNotes: [...document.querySelectorAll('.chg-diff .dl.nt')].filter(e => /[✖▲] lint/.test(e.textContent)).length,
    changeRight: Math.max(0, ...[...document.querySelectorAll('.chg, .chg-file, .chg-diff')].map(e => e.getBoundingClientRect().right)),
    focused: active ? { top: active.top, bottom: active.bottom } : null,
    pickerRows: [...document.querySelectorAll('.m-sheet .pli .pln')].slice(0, 2).map(e => e.textContent),
    stepName: document.querySelector('.m-sheet .pform input')?.value ?? null,
    stepSources: document.querySelectorAll('.m-sheet .pform .src').length,
    newProject: document.querySelector('.m-new .m-ppick .pln')?.textContent ?? null,
    folderLine: document.querySelector('.m-new .m-fline .ell')?.textContent ?? null,
    stepFolder: document.querySelector('.m-sheet .pform .pfolder .ell')?.textContent ?? '',
    folderSections: [...document.querySelectorAll('.fsheet .fsec h4')].map(e => e.textContent),
    browseRows: document.querySelectorAll('.fsheet .fsec.browse .fpr').length,
    projFolder: document.querySelector('.pedit .pfolder .ell')?.textContent ?? '',
    projFolderLine: document.querySelector('.pedit .pfolder .srcl')?.textContent ?? '',
    projFolderBtn: document.querySelector('.pedit .pfchg')?.textContent ?? '',
    stars: document.querySelectorAll('.pedit .star').length,
    noOldWords: !/\b(sources?|main folder|clones)\b/i.test(document.querySelector('.pedit, .m-new, .m-sheet')?.innerText ?? ''),
    makeProject: !!document.querySelector('.m-mkp, .chip.mkp'),
    startDisabled: !!document.querySelector('.m-new .m-abar .m-bt')?.disabled,
    pr: (() => {
      const v = document.querySelector('.prv'); if (!v) return null;
      const targets = [...v.querySelectorAll('button, .prv-det, .prv-thh a, a.btn')].filter(e => e.getBoundingClientRect().height > 0);
      const small = targets.map(e => ({ t: e.textContent.trim().slice(0, 30), h: e.getBoundingClientRect().height })).filter(x => x.h < 43.5);
      const status = v.querySelector('.prv-st')?.textContent ?? '';
      // V0.pr-switcher-height: the switcher is a sideways scroller on the phone, so its pills may pass its edge.
      const right = Math.max(0, ...[...v.querySelectorAll('*')].filter(e => !e.closest('.prv-sw')).map(e => e.getBoundingClientRect().right));
      return { status, failed: v.querySelectorAll('.prv-ck.fail').length, ask: v.querySelectorAll('.prv-ask').length, threads: v.querySelectorAll('.prv-th').length,
        askAll: v.querySelector('.prv-askall')?.textContent ?? '', merge: !!v.querySelector('.prv-merge'), mergeDisabled: !!v.querySelector('.prv-merge')?.disabled, small, right,
        // V0.pr-switcher-height: the strip above the PR, and the selected pill's text; a strip squeezed to 0 hides both.
        sw: (() => { const s = v.querySelector('.prv-sw'); if (!s) return null; const b = s.getBoundingClientRect();
          return { h: Math.round(b.height), shown: [...s.querySelectorAll('.prv-swb')].filter(e => e.getBoundingClientRect().height > 0).length,
            on: s.querySelector('.prv-swb.on')?.textContent ?? '', top: b.top, bottom: b.bottom }; })() };
    })(),
    settings: (() => {
      // V0.119, Decision 0049: every Settings page and sub-page (including Phone projects/<id> routed inside Settings).
      const el = document.querySelector('.m-settings .set'); if (!el) return null;
      const vis = (e) => { const r = e.getBoundingClientRect(); return r.height > 0 && r.width > 0; };
      const targets = [...el.querySelectorAll('button, select, input:not([type=file]), a.btn')].filter(vis);
      // A switch's target is its row (a label, 56 px): the whole row toggles it.
      const box = (e) => (e.matches('[role=switch]') ? e.closest('label, .sr') : null) || e;
      const name = (e) => (e.textContent || e.getAttribute('aria-label') || e.getAttribute('placeholder') || e.tagName).trim().slice(0, 30);
      const small = targets.map((e) => ({ t: name(e), h: box(e).getBoundingClientRect().height })).filter((x) => x.h < 43.5);
      // V0.host-tabs: a sideways scroller (the host tab strip) keeps what it holds reachable, so what is inside one
      // may pass its edge; the scroller itself must still fit.
      const inScroller = (e) => { for (let a = e.parentElement; a && a !== el; a = a.parentElement) if (getComputedStyle(a).overflowX === 'auto' || getComputedStyle(a).overflowX === 'scroll') return true; return false; };
      const right = Math.max(0, ...[...el.querySelectorAll('*')].filter((e) => vis(e) && !inScroller(e)).map((e) => e.getBoundingClientRect().right));
      const lg = el.querySelector('.login');
      const login = lg ? { link: lg.querySelector('a.loginlink')?.getAttribute('href') ?? '', code: !!lg.querySelector('input'), cancel: [...lg.querySelectorAll('button')].some(b => b.textContent.trim() === 'Cancel') } : null;
      const adb = el.querySelector('section[aria-label="Auto-update"] [role=switch], section[aria-label="Updates"] [role=switch]');
      const upb = el.querySelector('section[aria-label="Updates"] .sr .btn');
      const autoDeploy = adb ? { role: adb.getAttribute('role'), checked: adb.getAttribute('aria-checked'), label: adb.getAttribute('aria-label'), rowH: adb.closest('.sr').getBoundingClientRect().height } : null;
      const sas = el.querySelector('section.sacalls');
      const systemAgents = sas ? { selects: [...el.querySelectorAll('section.sacalls select')].map((x) => x.getAttribute('aria-label')), lines: [...el.querySelectorAll('.sajob .sr-d')].map(e => e.textContent), same: [...el.querySelectorAll('select[aria-label="Thread titles"] option')].map((o) => o.textContent)[0] ?? '' } : null;
      const nav = [...el.querySelectorAll('.stn-i')].map((b) => ({ t: b.querySelector('.stn-t').textContent, s: b.querySelector('.stn-s').textContent, h: b.getBoundingClientRect().height }));
      const device = { push: !!el.querySelector('[role=switch][aria-label="Notifications"]'), theme: el.querySelectorAll('[role=radiogroup][aria-label="Theme"] [role=radio]').length };
      const last = targets[targets.length - 1];
      // Scrolled to the end, as far as the screen scrolls: its padding keeps the last control above the home indicator.
      const sc = el.closest('.m-nbody'); if (sc) sc.scrollTop = sc.scrollHeight;
      const lr = last ? box(last).getBoundingClientRect() : null;
      const updateNow = upb ? { text: upb.textContent.trim(), h: upb.getBoundingClientRect().height } : null;
      return { nav, device, systemAgents, autoDeploy, updateNow, rows: el.querySelectorAll('.prow').length, found: el.querySelectorAll('.sr.found').length,
        imports: [...el.querySelectorAll('.sr.found button')].filter(b => b.textContent.trim() === 'Import').length,
        needs: [...el.querySelectorAll('.pst')].map(e => e.textContent), small, login, right,
        last: lr ? { t: name(last), top: lr.top, bottom: lr.bottom } : null };
    })(),
    // Content that paints outside its box: an element whose overflow is visible while its height is capped
    // (a max-height, or a flex item shrunk below its content). The rows then draw over the sections below.
    // Up to 8 px is allowed: .dlb enlarges its touch target with -6 px margins on purpose.
    spills: [...document.querySelectorAll('.m-app *')].filter((e) => {
      if (e.clientHeight === 0 || e.scrollHeight - e.clientHeight <= 8) return false;
      const cs = getComputedStyle(e);
      return cs.overflowY === 'visible' && cs.display !== 'inline' && cs.display !== 'contents';
    }).map((e) => e.tagName.toLowerCase() + '.' + [...e.classList].join('.') + ' ' + e.clientHeight + '<' + e.scrollHeight),
    dlg: rect('.m-scrim:not([data-ghost]) .m-sheet.m-merge, .dlg'),
    dlgButton: (() => { const b = document.querySelector('.m-scrim:not([data-ghost]) .m-sheet.m-merge .m-bt.p, .dlg .df .btn.p'); if (!b) return null; const r = b.getBoundingClientRect(); return { top: r.top, bottom: r.bottom, h: r.height, text: b.textContent }; })(),
    dlgRows: [...document.querySelectorAll('.dlg .prv-m, .m-sheet.m-merge .prv-m')].map(e => e.getBoundingClientRect().height),
    liveView: rect('.m-thread .lv'),
    liveFrame: rect('.m-thread .lv-f'),
    innerHeight: window.innerHeight,
    dishwasher: (document.querySelector('.m-app')?.innerText ?? '').includes('Pick a dishwasher'),
    quietNote: document.querySelector('.m-screen .pfb.on .pfq')?.textContent ?? null,
    quietGate: (() => { const g = document.querySelector('.m-app .qgate'); if (!g) return null; const f = g.querySelector('.qgf'); const b = f?.querySelector('button')?.getBoundingClientRect();
      return { head: g.querySelector('.qgh')?.textContent ?? '', foot: f?.textContent ?? '', h: b?.height ?? 0, right: g.getBoundingClientRect().right }; })(),
    quietRow: (() => {
      const el = document.querySelector('.pedit .qfld'); if (!el) return null;
      el.scrollIntoView({ block: 'center' });
      // Each row and the add bar, scrolled into view one by one: two rows and the presets are taller than a small phone.
      const parts = [...el.querySelectorAll('.qwin, .qadd')].map((p) => { p.scrollIntoView({ block: 'center' }); const b = p.getBoundingClientRect(); return { top: b.top, bottom: b.bottom }; });
      el.scrollIntoView({ block: 'center' });
      const r = el.getBoundingClientRect();
      const box = (b) => b.getBoundingClientRect();
      const days = [...el.querySelectorAll('.qdays button')].map(box);
      const times = [...el.querySelectorAll('.qwin .qtime select')].map(box);
      const others = [...el.querySelectorAll('.qrm, .qtog, .qadd button')].map(box); // .qtog: the All day switch's label, the switch's target
      // V0.quiet-now, V0.quiet-lift: the first row's choices (a tap or a 30 s hold) and its time pick, touch-sized too
      const nows = [...el.querySelectorAll('.qnow button, .qnow select, .qnow .qli.qhold')].map(box);
      const all = [...days, ...times, ...others, ...nows];
      return { parts, right: Math.max(r.right, ...all.map(d => d.right)), rows: el.querySelectorAll('.qwin').length,
        add: [...el.querySelectorAll('.qadd button')].map(b => b.textContent.replace(/\\s+/g, ' ').trim()),
        line: el.querySelector('.sg-f')?.textContent ?? '', note: el.querySelector('.sg-h .end')?.textContent ?? '', days: days.length, times: times.length,
        quietNow: [...el.querySelectorAll('.qnow button')].map(b => b.textContent.trim()), head: el.querySelector('.qnow .sr-t')?.textContent ?? '',
        lift: [...el.querySelectorAll('.qnow .qli.qhold .qht')].map(b => b.textContent.trim()), small: all.filter(d => d.height < 43.5).length };
    })(),
  };
})()`;

const failures = [];
let checks = 0;
const check = (ok, what) => {
  checks++;
  if (!ok) failures.push(what);
};
// The timing budgets (V0.38, V0.32) measure wall time, so a machine busy with other work is slower; they scale with a
// calibration run (see "Calibration of the timing budgets"), up to a ceiling, and a heavier load still fails them (#50). The deploy
// gate (`make test`) runs with FYR_LAYOUT_TIMING=0 and skips only these budgets; CI and `make test-timing` keep them.
const TIMING_ONLY = process.env.FYR_LAYOUT_TIMING === "only";
const TIMING = process.env.FYR_LAYOUT_TIMING !== "0";
let timingSkipped = 0;
const timed = (ok, what) => {
  if (TIMING) check(ok, what);
  else timingSkipped++;
};

const window_innerWidth = (m) => m.innerWidth;
// The class of #84: text outside its parent. Every element that holds text must stay inside the content box of its
// nearest bordered ancestor (a card, a chip, a button, a field) and inside the window, unless an ancestor on the way
// clips or scrolls it (overflow other than visible), which is how a row, a chip line or a scroller keeps it in.
const OUTSIDE = `(() => {
  const out = [], W = innerWidth;
  const csCache = new Map(), rectCache = new Map();
  const csOf = (e) => { let c = csCache.get(e); if (!c) csCache.set(e, (c = getComputedStyle(e))); return c; };
  const rectOf = (e) => { let r = rectCache.get(e); if (!r) rectCache.set(e, (r = e.getBoundingClientRect())); return r; };
  const clips = (cs) => cs.overflowX !== 'visible' || cs.overflowY !== 'visible';
  for (const e of document.querySelectorAll('body *')) {
    if (!e.offsetParent && csOf(e).position !== 'fixed') continue;
    let hasText = false;
    for (let n = e.firstChild; n; n = n.nextSibling) if (n.nodeType === 3 && n.textContent.trim()) { hasText = true; break; }
    if (!hasText) continue;
    const r = rectOf(e);
    if (!r.width || !r.height) continue;
    let a = e.parentElement, box = null;
    for (; a && a !== document.body; a = a.parentElement) {
      const cs = csOf(a);
      if (clips(cs)) break;
      if (parseFloat(cs.borderRightWidth) > 0 && parseFloat(cs.borderLeftWidth) > 0) { box = a; break; }
    }
    const name = (x) => x.tagName.toLowerCase() + (x.className && typeof x.className === 'string' ? '.' + x.className.trim().split(/\\s+/).join('.') : '');
    const t = e.textContent.trim().slice(0, 40);
    if (box) {
      const b = rectOf(box), cs = csOf(box);
      if (r.right > b.right - parseFloat(cs.borderRightWidth) + 1 || r.left < b.left + parseFloat(cs.borderLeftWidth) - 1) out.push(name(e) + ' outside ' + name(box) + ': ' + t);
    } else if ((!a || a === document.body) && (r.right > W + 1 || r.left < -1)) out.push(name(e) + ' outside the window: ' + t);
  }
  return out.slice(0, 6);
})()`;
// What a long value does beside its own box (&long=): it pushes a control out of reach, squeezes one to nothing, or is
// cut with no sign that there is more. A scroller keeps what it holds reachable, so the walk stops there.
const LONG_FIT = `(() => {
  const out = [], W = innerWidth;
  const csCache = new Map(), rectCache = new Map();
  const csOf = (e) => { let c = csCache.get(e); if (!c) csCache.set(e, (c = getComputedStyle(e))); return c; };
  const rectOf = (e) => { let r = rectCache.get(e); if (!r) rectCache.set(e, (r = e.getBoundingClientRect())); return r; };
  const name = (x) => x.tagName.toLowerCase() + (x.className && typeof x.className === 'string' ? '.' + x.className.trim().split(/\\s+/).join('.') : '');
  const seen = (e, r) => r.width > 0 && r.height > 0 && csOf(e).visibility !== 'hidden' && csOf(e).opacity !== '0';
  for (const e of document.querySelectorAll('button, a[href], input, select, textarea, [role=button], [role=switch], [role=tab], [role=menuitem]')) {
    const r = rectOf(e);
    if (!seen(e, r) || (e.tagName === 'INPUT' && e.type === 'file')) continue;
    const t = (e.textContent || e.getAttribute('aria-label') || '').trim().slice(0, 30);
    if (r.width < 16 && e.scrollWidth > r.width + 1) out.push(name(e) + ' squeezed to ' + Math.round(r.width) + ' px: ' + t);
    let scrolled = false;
    for (let a = e.parentElement; a && a !== document.documentElement; a = a.parentElement) {
      const cs = csOf(a);
      if (cs.overflowX === 'auto' || cs.overflowX === 'scroll') { scrolled = true; break; }
      if (cs.overflowX === 'visible') continue;
      const b = rectOf(a);
      if (r.right > b.right + 1 || r.left < b.left - 1) { out.push(name(e) + ' cut off by ' + name(a) + ': ' + t); scrolled = true; break; }
    }
    if (!scrolled && (r.right > W + 1 || r.left < -1)) out.push(name(e) + ' outside the window: ' + t);
  }
  // Text past the first ancestor that clips or scrolls it. An ellipsis says there is more; code scrolls on purpose.
  for (const e of document.querySelectorAll('body *')) {
    let hasText = false;
    for (let n = e.firstChild; n; n = n.nextSibling) if (n.nodeType === 3 && n.textContent.trim()) { hasText = true; break; }
    if (!hasText) continue;
    if (e.matches('input, select, textarea, svg, svg *, pre, pre *, code, code *, .chg-diff *')) continue;
    const r = rectOf(e), own = csOf(e);
    if (r.width <= 1 || r.height <= 1 || own.visibility === 'hidden') continue;
    const t = e.textContent.trim().slice(0, 30);
    if (own.overflowX !== 'visible' && own.textOverflow !== 'ellipsis' && e.scrollWidth > e.clientWidth + 1 && e.clientWidth) out.push(name(e) + ' cut with no ellipsis: ' + t);
    for (let a = e.parentElement; a && a !== document.documentElement; a = a.parentElement) {
      const cs = csOf(a);
      if (cs.overflowX === 'visible') continue;
      const b = rectOf(a);
      // The project chips, the header's chips (V0.phone-chips-scroll), the PR switcher (V0.multi-pr), the host tab strip
      // (V0.host-tabs: many hosts scroll sideways on one line) and a message's table are sideways scrollers by design.
      if (cs.textOverflow !== 'ellipsis' && !a.matches('.m-chips, .m-chipsd, .prv-sw, .htabs, .hjump, .set-tabs, table') && (r.right > b.right + 1 || r.left < b.left - 1)) out.push(name(e) + ' runs past ' + name(a) + ': ' + t);
      break;
    }
  }
  const de = document.documentElement;
  if (de.scrollWidth > W + 1) out.push('the page scrolls sideways by ' + (de.scrollWidth - W) + ' px');
  return [...new Set(out)].slice(0, 8);
})()`;
// SPEC 0.5 V0.50, decision 0015 (#28): the UI says provider, never profile. Reads Fyr's own chrome (labels, options,
// buttons, menu items, dialog text, aria-labels and placeholders); the conversation's text is the agent's, not Fyr's.
const PROFILE_WORDS = `(() => { const out = []; const see = (s) => { if (s && /\\bprofiles?\\b/i.test(s)) out.push(s.trim().slice(0, 80)); };
  const own = (e) => !e.closest('.convo, .msg, .you, .md, pre, code');
  for (const e of document.querySelectorAll('label, .fld > span, option, button, [role=menuitem], .ho-from, .ho-b, .dh, h1, h2, h3')) if (own(e)) see(e.textContent);
  for (const e of document.querySelectorAll('[aria-label], [placeholder]')) if (own(e)) { see(e.getAttribute('aria-label')); see(e.getAttribute('placeholder')); }
  return out; })()`;
const ctxWantsChips = (ctx) => ctx.startsWith("composer with chips");

// V0.73 (2): six cards, five ended without a rail, the diff section below the last card and nothing overlapping;
// the header has no chip for the ended main PR.
function checkFlow(f, ctx) {
  // V0.98 (3): the five ended changes are done: they fold under Done here; the open one stays a card.
  check(!!f && f.cards === 1 && f.ended === 0 && f.doneRows === 5, `${ctx}: expected 1 change card and 5 rows under Done here (${JSON.stringify(f)})`);
  if (!f) return;
  check(f.empty === "No changes against origin/main.", `${ctx}: the diff section says "${f.empty}"`);
  check(f.diffTop >= f.listBottom - 0.5 && (f.lastBottom === null || f.diffTop >= f.lastBottom - 0.5), `${ctx}: the diff section starts at ${f.diffTop.toFixed(1)}, above the last card's bottom ${f.lastBottom?.toFixed(1)} (list ${f.listBottom.toFixed(1)})`);
  check(f.overlaps.length === 0, `${ctx}: overlapping boxes: ${f.overlaps.join(", ")}`);
  check(f.rails === 0, `${ctx}: ${f.rails} ended cards still draw a phase rail`);
  check(!/#88/.test(f.prChip), `${ctx}: the header shows the ended main PR's chip "${f.prChip}"`);
}

function assertLayout(m, ctx, { keyboard = false } = {}) {
  const insetTop = keyboard ? 0 : INSETS.top;
  const insetBottom = keyboard ? 0 : INSETS.bottom;
  const visTop = m.top;
  const visBottom = m.bottom;
  if (m.header && !m.sheet) check(m.header.top >= visTop + insetTop - 0.5, `${ctx}: header top ${m.header.top.toFixed(1)} is above the top inset (${visTop + insetTop})`);
  for (const [name, r] of [
    ["bottom bar", m.bar],
    ["composer", m.composer],
    ["commit button", m.commit],
    ["decision buttons", m.choices],
    ["last sheet item", m.sheetItem],
    ["attachment chips", m.chips],
    ["camera button", m.camera],
  ]) {
    if (!r) continue;
    check(r.top >= visTop - 0.5, `${ctx}: ${name} starts above the visible area (${r.top.toFixed(1)} < ${visTop})`);
    check(r.bottom <= visBottom - insetBottom + 0.5, `${ctx}: ${name} bottom ${r.bottom.toFixed(1)} is below ${visBottom - insetBottom} (viewport ${visBottom}, inset ${insetBottom})`);
  }
  if (ctx.startsWith("thread with previews")) {
    check(m.previewCards >= 4, `${ctx}: expected the 4 preview cards (found ${m.previewCards})`);
    check(m.previewOverflow <= 0.5, `${ctx}: a preview card runs ${m.previewOverflow.toFixed(1)} px past the right edge`);
  }
  if (ctx.startsWith("project screen")) check(m.projectEditor, `${ctx}: no project editor`);
  // V0.119: every Settings page and sub-page, and the project screen.
  if (m.settings) {
    const st = m.settings;
    check(st.small.length === 0, `${ctx}: targets under 44 px ${JSON.stringify(st.small)}`);
    check(st.right <= m.innerWidth + 0.5, `${ctx}: Settings runs ${(st.right - m.innerWidth).toFixed(1)} px past the right edge`);
    if (st.last && !keyboard) check(st.last.top >= m.top + insetTop - 0.5 && st.last.bottom <= m.bottom - insetBottom + 0.5, `${ctx}: the last control "${st.last.t}" (${st.last.top.toFixed(1)}–${st.last.bottom.toFixed(1)}) is outside the safe areas`);
  }
  if (ctx.startsWith("settings nav")) {
    const n = m.settings?.nav ?? [];
    check(n.map((x) => x.t).join("|") === "This device|Sign-in|Hosts|Providers|Projects|Usage" && n.every((x) => x.h >= 55.5 && x.s), `${ctx}: the nav is wrong ${JSON.stringify(n)}`);
  }
  if (ctx.startsWith("settings providers")) {
    const st = m.settings;
    check(!!st && st.rows === 3 && st.found >= 1 && st.imports === st.found && st.needs.includes("Needs a login") && !st.login, `${ctx}: the Providers page is wrong ${JSON.stringify(st)}`);
    // SPEC V0.115: the phone has System agents too; the labels are unchanged and a job reads "Same as default".
    check(!!st?.systemAgents && st.systemAgents.selects.join("|") === "Provider|Model|Thread titles|Project setup" && st.systemAgents.lines.length === 2 && st.systemAgents.same === "Same as default", `${ctx}: System agents are wrong ${JSON.stringify(st?.systemAgents)}`);
  }
  // SPEC 0.5 V0.53, V0.119: a running login shows on the provider's page: the sign-in link, the code field and Cancel, all 44 px.
  if (ctx.startsWith("settings provider login")) check(!!m.settings?.login && /^https:\/\/claude\.com\//.test(m.settings.login.link) && m.settings.login.code && m.settings.login.cancel, `${ctx}: the login panel is wrong ${JSON.stringify(m.settings?.login)}`);
  // SPEC V0.111, V0.119, V0.126, Decision 0049 (Pillar 5.1): Auto-update switch and Update now / Try again live together on the host's Updates & Automation tab.
  if (ctx.startsWith("settings host updates")) {
    const a = m.settings?.autoDeploy;
    check(!!a && a.role === "switch" && a.checked === "true" && a.label === "Auto-update Fyr" && a.rowH >= 43.5, `${ctx}: no Auto-update switch ${JSON.stringify(a)}`);
    const u = m.settings?.updateNow;
    check(!!u && /^(Update now|Try again)$/.test(u.text) && u.h >= 43.5, `${ctx}: no 44 px Update now button ${JSON.stringify(u)}`);
  }
  if (ctx.startsWith("settings device")) check(!!m.settings && m.settings.device.push && m.settings.device.theme === 3, `${ctx}: This device is wrong ${JSON.stringify(m.settings?.device)}`);
  if (ctx.startsWith("project screen")) {
    const okTab = m.projectGroups.join("|") === "Identity|Folder|Group|Show on this device" || m.projectGroups.join("|") === "Quiet hours|Archive|Delete";
    check(!m.saveButton && m.projectTabs.join("|") === "General|Agents & Policy|Playbook|Schedule & Lifecycle" && okTab, `${ctx}: the project page has a Save button (${m.saveButton}), tabs ${JSON.stringify(m.projectTabs)} or groups ${JSON.stringify(m.projectGroups)}`);
  }
  if (ctx.startsWith("project picker")) check(m.pickerRows[0] === "New project from this thread" && m.pickerRows[1] === "No project", `${ctx}: the picker's first rows are ${JSON.stringify(m.pickerRows)}`);
  if (ctx.startsWith("new project step")) check(m.stepName === "lasso-app" && m.stepSources === 1 && m.stepFolder === "~/src/lasso-app", `${ctx}: the step is not prefilled from the thread (name ${m.stepName}, ${m.stepSources} folders, folder "${m.stepFolder}")`);
  if (ctx.startsWith("new thread, project without")) check(m.newProject === "Garden" && m.folderLine === "A fresh scratch folder", `${ctx}: expected Garden in a fresh scratch folder (${m.newProject}, ${m.folderLine})`);
  if (ctx.startsWith("folder picker sheet")) check(m.folderSections.join("|") === "Recent|Repos found|Browse" && m.browseRows >= 4, `${ctx}: sections ${JSON.stringify(m.folderSections)}, ${m.browseRows} browse rows`);
  if (ctx.startsWith("project screen with its folder")) check(m.projFolder === "~/src/acme/web" && m.projFolderLine === "Threads started in this folder or below land here." && m.projFolderBtn === "Change…" && m.stars === 0 && m.noOldWords, `${ctx}: folder "${m.projFolder}", line "${m.projFolderLine}", button "${m.projFolderBtn}", ${m.stars} stars, old words gone ${m.noOldWords}`);
  if (ctx.startsWith("details without a project")) check(!m.makeProject, `${ctx}: a Make project button still shows`);
  if (ctx.startsWith("inbox with a quiet project")) check(!m.dishwasher && !m.quietNote, `${ctx}: the quiet project's thread shows in the inbox (${m.dishwasher}, note ${m.quietNote})`);
  if (ctx.startsWith("quiet project through the filter")) {
    check(!m.dishwasher && /^Quiet until \d\d:\d\d$/.test(m.quietNote ?? ""), `${ctx}: the chip shows the quiet project's thread without the hold (${m.dishwasher}) or no note ("${m.quietNote}")`);
    check(!!m.quietGate && /^Garden is quiet until \d\d:\d\d\.$/.test(m.quietGate.head) && /Lift the quiet on its project page\./.test(m.quietGate.foot) && m.quietGate.h >= 44 && m.quietGate.right <= m.innerWidth + 0.5, `${ctx}: the gate is missing or wrong ${JSON.stringify(m.quietGate)}`);
  }
  if (ctx.startsWith("quiet project lifted through the filter")) check(m.dishwasher && !m.quietGate, `${ctx}: lifted, the chip does not show the quiet project's thread (${m.dishwasher}, gate ${JSON.stringify(m.quietGate)})`);
  if (ctx.startsWith("link to a quiet thread")) check(!m.dishwasher && !!m.quietGate && /project page/.test(m.quietGate.foot), `${ctx}: the link opens the quiet thread without a lift (${m.dishwasher}, gate ${JSON.stringify(m.quietGate)})`);
  if (ctx.startsWith("project screen with its quiet lifted")) {
    // V0.quiet-lift: lifted, the first row says until when and offers Quiet again
    const q = m.quietRow;
    check(!!q && q.head === "Quiet lifted" && q.quietNow.includes("Quiet again") && q.lift.length === 0 && q.small === 0, `${ctx}: the Quiet lifted row is wrong ${JSON.stringify(q && { head: q.head, buttons: q.quietNow, lift: q.lift, small: q.small })}`);
  }
  if (ctx.startsWith("project screen with quiet hours")) {
    const q = m.quietRow;
    // Decision 0014 addendum: two windows (the mock's daily one and a weekend one), each with its 24-hour times and
    // seven days, "+ Add quiet hours" and both presets, and one line for all of them.
    check(!!q && q.rows === 2 && q.days === 14 && q.times === 8 && q.add.join("|") === "Add quiet hours|+ Weeknights 17:00–06:00|+ All weekend Sat–Sun" /* V0.settings-ia: a preset is marked as a thing to add */
      && /^Threads hide and send no notifications daily \d\d:\d\d–\d\d:\d\d and weekends \d\d:\d\d–\d\d:\d\d\.$/.test(q.line) && /^Quiet (now, until|until) \d\d:\d\d/.test(q.note), `${ctx}: the Quiet hours rows are wrong ${JSON.stringify(q)}`);
    if (q) {
      for (const [i, p] of q.parts.entries())
        check(p.top >= m.top + insetTop - 0.5 && p.bottom <= m.bottom - insetBottom + 0.5, `${ctx}: quiet hours part ${i + 1} (${p.top.toFixed(1)}–${p.bottom.toFixed(1)}) is outside the safe areas`);
      check(q.parts.length === 3, `${ctx}: expected two rows and the add bar, found ${q.parts.length} parts`);
      check(q.right <= m.innerWidth + 0.5, `${ctx}: the Quiet hours row runs ${(q.right - m.innerWidth).toFixed(1)} px past the right edge`);
      check(q.small === 0, `${ctx}: ${q.small} quiet-hours targets are under 44 px`);
      // V0.quiet-lift: the project is quiet, so the first row lifts it: a list of times, each held 30 s
      check(q.head === "Lift the quiet" && q.lift[0] === "30 minutes" && q.lift[1] === "1 hour" && q.lift.length >= 2, `${ctx}: the Lift the quiet row is wrong ${JSON.stringify({ head: q.head, lift: q.lift })}`);
    }
  }
  if (ctx.startsWith("inbox filtered")) {
    check(m.filterLine, `${ctx}: the picked project chip is missing`);
    check(m.otherProjectRows === 0, `${ctx}: ${m.otherProjectRows} rows of other projects show under the filter`);
  }
  if (ctx.startsWith("opened tool group")) {
    check(!!m.toolOutput, `${ctx}: the opened row shows no output`);
    if (m.toolOutput) {
      check(m.toolOutput.lines === 200, `${ctx}: long output shows ${m.toolOutput.lines} lines, expected the 200-line cut`);
      check(m.toolOutput.right <= window_innerWidth(m) + 0.5, `${ctx}: the output block runs past the right edge`);
    }
  }
  if (ctx.startsWith("thread with a live view")) {
    check(!!m.liveView && !!m.liveFrame, `${ctx}: no pinned live view`);
    if (m.liveView && m.header) check(m.liveView.top >= m.header.bottom - 0.5, `${ctx}: the live view starts under the header (${m.liveView.top.toFixed(1)} < ${m.header.bottom.toFixed(1)})`);
    if (m.liveFrame) {
      const fh = m.liveFrame.bottom - m.liveFrame.top;
      // V0.37: in its View tab the view fills the pane down to the composer (nothing else shares the tab).
      check(fh >= 40, `${ctx}: the live view is only ${fh.toFixed(0)} px tall`);
      if (m.composer) check(m.composer.top - m.liveFrame.bottom <= 24, `${ctx}: the live view leaves ${(m.composer.top - m.liveFrame.bottom).toFixed(0)} px empty above the composer`);
      if (m.composer) check(m.liveFrame.bottom <= m.composer.top + 0.5, `${ctx}: the live view overlaps the composer`);
    }
  }
  if (ctx.startsWith("changes")) {
    check(m.changeRows >= (ctx.includes("since") ? 2 : 4), `${ctx}: expected the changed files (found ${m.changeRows})`);
    if (ctx.includes("since")) {
      const v = m.since;
      check(!!v && v.modes.length === 2 && v.pressed === "New since you looked · 2" && v.count === "0 of 2 viewed" && v.notes === 3 && v.boxes === 2, `${ctx}: the since view is wrong ${JSON.stringify(v)}`);
      if (v) {
        check(v.small.length === 0, `${ctx}: targets under 44 px ${JSON.stringify(v.small)}`);
        check(v.right <= window_innerWidth(m) + 0.5, `${ctx}: the since controls run ${(v.right - window_innerWidth(m)).toFixed(1)} px past the right edge`);
      }
    }
    check(m.diffLines >= 5, `${ctx}: the opened file shows no diff lines (${m.diffLines})`);
    if (ctx.startsWith("changes with CI")) {
      check(m.ciCounts === "2,1", `${ctx}: expected annotation counts 2 and 1 on the file rows (found "${m.ciCounts}")`);
      check(m.ciNotes === 2, `${ctx}: expected 2 lint notes in render.ts's diff (found ${m.ciNotes})`);
    }
    if (ctx.startsWith("changes since")) {
      // SPEC 0.5 V0.84: the failing c_scale card offers Not now, a 44 px target inside its card and the screen.
      check(m.chpark.length >= 1, `${ctx}: no Not now on the failing change`);
      check(m.chpark.every((b) => b.h >= 43.5 && b.w >= 43.5 && b.inside && b.right <= window_innerWidth(m) + 0.5), `${ctx}: Not now is under 44 px or outside its card ${JSON.stringify(m.chpark)}`);
    }
    check(m.changeRight <= window_innerWidth(m) + 0.5, `${ctx}: the changes list or diff runs ${(m.changeRight - window_innerWidth(m)).toFixed(1)} px past the right edge`);
  }
  if (ctx.startsWith("ended changes")) checkFlow(m.flow, ctx);
  if (ctx.startsWith("board of changes")) {
    // V0.72, V0.board-view: End this change is in each card's ⋯ menu; the ⋯ is a 44 px target inside the screen.
    check(m.chmenu.length >= 1, `${ctx}: no ⋯ on the board's cards`);
    check(m.chmenu.every((b) => b.h >= 43.5 && b.w >= 43.5 && b.right <= window_innerWidth(m) + 0.5), `${ctx}: a card's ⋯ is under 44 px or past the edge ${JSON.stringify(m.chmenu)}`);
    // V0.board-view, V0.ux-action-card-and-merge, V0.ux-inbox-vocabulary-queue: no footer on cards, no raw repo id, Your move leads, Merge all green is secondary, Sensitive uses unified Callout tone="err".
    const b = m.board;
    check(!!b && b.foot === 0 && !b.repo && b.cols[0] === "Your move" && !b.greenPrimary && b.sensCallout, `${ctx}: the calm board ${JSON.stringify(b)}`);
  }
  if (ctx.startsWith("PR tab")) {
    check(!!m.pr, `${ctx}: no PR tab`);
    if (m.pr) {
      check(m.pr.status === "Blocked: 2 failing checks" || m.pr.status === "Blocked: 1 failing check", `${ctx}: status line "${m.pr.status}"`);
      check(m.pr.failed === 1 && m.pr.ask === 1, `${ctx}: expected 1 failed check with its Ask button (${m.pr.failed}, ${m.pr.ask})`);
      check(m.pr.threads === 2 && /address 2 review comments/.test(m.pr.askAll), `${ctx}: expected 2 open review threads and the ask button (${m.pr.threads}, "${m.pr.askAll}")`);
      check(m.pr.merge && m.pr.mergeDisabled, `${ctx}: Merge must show and be disabled on a blocked PR`);
      check(m.pr.small.length === 0, `${ctx}: targets under 44 px: ${JSON.stringify(m.pr.small)}`);
      check(m.pr.right <= window_innerWidth(m) + 0.5, `${ctx}: the PR tab runs ${(m.pr.right - window_innerWidth(m)).toFixed(1)} px past the right edge`);
    }
  }
  if (ctx.startsWith("PR switcher with several PRs")) {
    // V0.pr-switcher-height: the switcher and each of its pills keep their height, the selected one reads its PR, and
    // every pill is a 44 px target inside the screen.
    check(!!m.pr, `${ctx}: no PR tab`);
    if (m.pr) {
      check(!!m.pr.sw && m.pr.sw.shown === 4 && m.pr.sw.h >= 43.5, `${ctx}: the PR switcher is missing or squeezed to ${m.pr.sw?.h} px (${JSON.stringify(m.pr.sw)})`);
      check(/^stack#7203 review$/.test(m.pr.sw?.on ?? ""), `${ctx}: the selected pill reads "${m.pr.sw?.on}"`);
      check(m.pr.sw && m.pr.sw.bottom <= m.bottom + 0.5, `${ctx}: the PR switcher sits below the visible screen (${JSON.stringify(m.pr.sw)})`);
      check(m.pr.small.length === 0, `${ctx}: targets under 44 px: ${JSON.stringify(m.pr.small.slice(0, 4))}`);
      check(m.pr.right <= window_innerWidth(m) + 0.5, `${ctx}: the PR tab runs ${(m.pr.right - window_innerWidth(m)).toFixed(1)} px past the right edge`);
    }
  }
  if (ctx.startsWith("PR merge dialog")) {
    check(!!m.dlg && !!m.dlgButton, `${ctx}: the merge dialog did not open`);
    if (m.dlgButton) {
      check(m.dlgButton.text === "Squash and merge #57", `${ctx}: the confirm button reads "${m.dlgButton.text}"`);
      check(m.dlgButton.h >= 43.5 && m.dlgRows.length === 3 && m.dlgRows.every((h) => h >= 43.5), `${ctx}: dialog targets under 44 px (${m.dlgButton.h}, ${m.dlgRows})`);
      check(m.dlgButton.bottom <= m.bottom - (keyboard ? 0 : INSETS.bottom) + 0.5, `${ctx}: the confirm button bottom ${m.dlgButton.bottom.toFixed(1)} is below the bottom inset`);
    }
    if (m.dlg) check(m.dlg.top >= m.top + INSETS.top - 0.5, `${ctx}: the dialog starts above the top inset (${m.dlg.top.toFixed(1)})`);
  }
  check(m.spills.length === 0, `${ctx}: content paints outside its box ${JSON.stringify(m.spills.slice(0, 5))}`);
  check(m.pageOverflow <= 0, `${ctx}: the page scrolls sideways by ${m.pageOverflow} px`);
  if (ctxWantsChips(ctx)) check(m.chipCount >= 2 && !!m.chips && !!m.camera, `${ctx}: expected 2 uploaded chips and the Camera button (chips ${m.chipCount})`);
  if (m.sheet) check(m.sheet.bottom <= visBottom + 0.5, `${ctx}: sheet runs below the viewport`);
  if (ctx.startsWith("confirm sheet")) {
    // SPEC 0.5 V0.68: the sheet fits, its buttons are 44 px and above the bottom inset, focus is on the primary.
    const c = m.cfm;
    check(!!c, `${ctx}: no confirmation sheet`);
    if (c) {
      check(c.top >= visTop + insetTop - 0.5 && c.left >= -0.5 && c.right <= c.vw + 0.5, `${ctx}: the sheet does not fit (${JSON.stringify(c)})`);
      check(c.minBtn >= 43.5, `${ctx}: a button is ${c.minBtn.toFixed(1)} px tall`);
      check(c.btnBottom <= visBottom - insetBottom + 0.5, `${ctx}: the buttons end at ${c.btnBottom.toFixed(1)}, below ${visBottom - insetBottom}`);
      // V0.dialogs-review: a red confirmation (Delete project) starts on Cancel, so an Enter on its way elsewhere
      // does not destroy; any other starts on its primary button.
      if (c.danger) check(c.onCancel, `${ctx}: focus of a red confirmation is not on Cancel`);
      else check(c.focused, `${ctx}: focus is not on the primary button`);
      check(c.codeOverflow <= 0.5, `${ctx}: the command runs ${c.codeOverflow} px past its box`);
      if (ctx.startsWith("confirm sheet for a script")) check(c.title === "Set the Acme token" && c.primary === "Run" && !c.danger && c.code === "bash …/20261115-130828-find-the-acme-claude-long-term-token/set-acme-token.sh" && c.folder === "in ~/…/scratch/20261115-130828-find-the-acme-claude-long-term-token", `${ctx}: words ${JSON.stringify(c)}`);
      else check(c.title === "Delete acme/web?" && c.primary === "Delete project" && c.danger, `${ctx}: words ${JSON.stringify(c)}`);
    }
  }
  if (keyboard) {
    check(!!m.focused, `${ctx}: no field is focused`);
    if (m.focused) check(m.focused.top >= visTop - 0.5 && m.focused.bottom <= visBottom + 0.5, `${ctx}: the focused field (${m.focused.top.toFixed(1)}–${m.focused.bottom.toFixed(1)}) is outside the visible area ${visTop}–${visBottom}`);
    if (m.fieldButton) check(m.fieldButton.top >= visTop - 0.5 && m.fieldButton.bottom <= visBottom + 0.5, `${ctx}: the field's button (${m.fieldButton.top.toFixed(1)}–${m.fieldButton.bottom.toFixed(1)}) is outside the visible area ${visTop}–${visBottom}`);
  }
}

// The page is settled when its DOM has not changed for QUIET_MS, at least two frames have drawn since the last
// change, and no view transition or finite animation runs. The mock answers within 30 ms, so 80 ms without a
// change is past any chain of its answers; a longer mock delay (an upload, the PR detail) is waited for by what
// it shows.
// It fails when the DOM keeps changing for SETTLE_MS of the page's own frames: each frame counts for at most 50 ms,
// so a tab that waits for a CPU (8 tabs share CI's few cores) is not failed for a first render that took that long
// to draw; a page that changes on every frame still is. SETTLE_CEIL_MS of wall time bounds a page that gets no frames.
const QUIET_MS = 16;
const SETTLE_MS = 5000;
const SETTLE_CEIL_MS = 60_000;
// poll's budget (V0.layout-poll-budget): one round counts for at most this much, and a wait ends after the ceiling
// of wall time whatever its budget left. The ceiling is also how long a navigation may wait for its load event: that
// wait is a hang guard, not a budget (20 s was missed on a host that swapped).
const POLL_ROUND_MS = 75;
const POLL_CEIL_MS = 60_000;
const SETTLE = `new Promise((ok) => {
  let last = performance.now(), frames = 0, prev = last, spent = 0;
  // The last changes, named, so a page that does not settle says what kept changing.
  const seen = [];
  const name = (n) => !n ? '?' : n.nodeType === 1 ? n.tagName.toLowerCase() + (n.className && typeof n.className === 'string' ? '.' + n.className.trim().split(/\\s+/).join('.') : '') : name(n.parentNode);
  const mo = new MutationObserver((ms) => {
    last = performance.now(); frames = 0;
    for (const m of ms) seen.push(Math.round(last) + ' ' + m.type + (m.attributeName ? '[' + m.attributeName + ']' : '') + ' ' + name(m.target));
    seen.splice(0, seen.length - 8);
  });
  mo.observe(document.documentElement, { subtree: true, childList: true, attributes: true, characterData: true });
  const running = () => document.getAnimations().filter((a) => a.playState === 'running' && a.animationName !== 'ahc' && a.effect?.getComputedTiming().endTime !== Infinity);
  const moving = () => {
    try { if (document.documentElement.matches(':active-view-transition')) return true; } catch {}
    // V0.196: the auto-close clock runs for 10 s and moves nothing else.
    return running().length > 0;
  };
  const t0 = performance.now();
  const tick = () => {
    frames++;
    const now = performance.now();
    spent += Math.min(now - prev, 50);
    prev = now;
    const quiet = now - last >= ${QUIET_MS} && frames >= 1 && !moving();
    if (quiet || spent > ${SETTLE_MS} || now - t0 > ${SETTLE_CEIL_MS}) {
      mo.disconnect();
      ok(quiet || { ms: Math.round(now - t0), frames: Math.round(spent), moving: running().slice(0, 4).map((a) => (a.animationName || a.transitionProperty) + ' ' + name(a.effect?.target)), seen });
    } else requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
})`;

// The helpers of one tab.
function harness(t) {
  const { send } = t;
  const evaluate = async (expression) => {
    const r = await send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
    if (r.result?.exceptionDetails) throw new Error(r.result.exceptionDetails.exception?.description ?? r.result.exceptionDetails.text);
    return r.result?.result?.value;
  };
  // Polls fn every 25 ms until it returns something truthy and returns that. At the timeout it throws (what
  // names the state it waited for), or with soft returns the last value so the check after it reports what it
  // found.
  // V0.layout-poll-budget: the timeout is counted in polls, not in wall time, as settle counts the page's frames.
  // Each round counts for at most POLL_ROUND_MS, so a round that took seconds because the machine was swapping or
  // busy (the page's evaluate, or this process itself) does not eat the budget of a state that is on its way. On
  // an idle machine a round is about 30 ms and the timeout is what it says. POLL_CEIL_MS of wall time is the guard
  // against a wait that would otherwise run until the watchdog.
  const poll = async (fn, { timeout = 10_000, what = "a state", soft = false } = {}) => {
    const t0 = Date.now();
    let spent = 0;
    for (;;) {
      const r0 = Date.now();
      const v = await fn();
      if (v) return v;
      const wall = Date.now() - t0;
      if (spent > timeout || wall > Math.max(POLL_CEIL_MS, timeout)) {
        if (soft) {
          if (process.env.FYR_LAYOUT_PROFILE) console.log(`  SOFT_TIMEOUT ${wall}ms: ${what}`);
          return v;
        }
        throw new Error(`timed out after ${timeout} ms of polls (${Math.round(wall / 1000)} s of wall time) waiting for ${what}`);
      }
      await sleep(10);
      spent += Math.min(Date.now() - r0, POLL_ROUND_MS);
    }
  };
  // The same for a page expression, in the tab or in one of its frames (sessionId).
  const waitIn = (sessionId, expr, opts = {}) =>
    poll(async () => {
      const r = await send("Runtime.evaluate", { expression: `(() => { try { return (${expr}); } catch { return false; } })()`, returnByValue: true, awaitPromise: true }, sessionId);
      return r.result?.result?.value; // undefined while the page is between documents
    }, { what: expr, ...opts });
  const waitFor = (expr, opts) => waitIn(undefined, expr, opts);
  const frames = () => evaluate("new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(() => r(true), 0))))");
  const settle = async () => {
    const r = await evaluate(SETTLE);
    if (r !== true) throw new Error(`the page did not settle: its DOM kept changing for ${SETTLE_MS / 1000} s of frames (${JSON.stringify(r)})`);
  };
  // Navigates and waits for the load event, then for ready (the app has drawn its screen) and a settled DOM.
  const navigate = async (url, ready = "!!document.querySelector('.m-app, .shell')", storage) => {
    const clear = t.pendingClear;
    t.pendingClear = false;
    let bootScriptId = null;
    if (clear || storage) {
      const clearCode = clear ? "try { localStorage.clear(); sessionStorage.clear(); } catch {}" : "";
      const storeCode = storage ? `try { const s = ${JSON.stringify(storage)}; for (const k in s) s[k] === null ? localStorage.removeItem(k) : localStorage.setItem(k, s[k]); } catch {}` : "";
      const add = await send("Page.addScriptToEvaluateOnNewDocument", { source: `(() => { ${clearCode} ${storeCode} })();` });
      bootScriptId = add.result?.identifier ?? null;
    }
    const tNav0 = Date.now();
    try {
      const loaded = t.next("Page.loadEventFired", POLL_CEIL_MS);
      loaded.catch(() => {}); // awaited below: a timeout during the navigate call fails the section, not the process
      if (t.firstNav && t.onOrigin) {
        t.firstNav = false;
        await send("Runtime.evaluate", { expression: `location.replace(${JSON.stringify(url)})` });
      } else {
        t.firstNav = false;
        const r = await send("Page.navigate", { url });
        if (r.error || r.result?.errorText) throw new Error(`navigate ${url}: ${r.error?.message ?? r.result.errorText}`);
      }
      await loaded;
      t.onOrigin = url.startsWith(origin);
    } finally {
      if (bootScriptId) await send("Page.removeScriptToEvaluateOnNewDocument", { identifier: bootScriptId });
    }
    prof.nav += Date.now() - tNav0;
    const tSet0 = Date.now();
    const ws = await evaluate(`new Promise((ok) => {
      const checkReady = () => { try { return (!/[?&]mock=/.test(location.search) || !!window.__fyrMockReady) && !!(${ready}); } catch { return false; } };
      let readyAt = checkReady() ? performance.now() : 0;
      let last = performance.now(), frames = 0, prev = last, waitSpent = 0, settleSpent = 0;
      const seen = [];
      const name = (n) => !n ? '?' : n.nodeType === 1 ? n.tagName.toLowerCase() + (n.className && typeof n.className === 'string' ? '.' + n.className.trim().split(/\\s+/).join('.') : '') : name(n.parentNode);
      const mo = new MutationObserver((ms) => {
        last = performance.now(); frames = 0;
        if (!readyAt && checkReady()) readyAt = last;
        for (const m of ms) seen.push(Math.round(last) + ' ' + m.type + (m.attributeName ? '[' + m.attributeName + ']' : '') + ' ' + name(m.target));
        seen.splice(0, seen.length - 8);
      });
      mo.observe(document.documentElement, { subtree: true, childList: true, attributes: true, characterData: true });
      const running = () => document.getAnimations().filter((a) => a.playState === 'running' && a.animationName !== 'ahc' && a.effect?.getComputedTiming().endTime !== Infinity);
      const moving = () => {
        try { if (document.documentElement.matches(':active-view-transition')) return true; } catch {}
        return running().length > 0;
      };
      const t0 = performance.now();
      const tick = () => {
        const now = performance.now();
        const dt = Math.min(now - prev, 50);
        prev = now;
        if (!readyAt) {
          if (checkReady()) { readyAt = now; last = now; frames = 0; }
          else {
            waitSpent += dt;
            if (waitSpent > 10000 || now - t0 > ${POLL_CEIL_MS}) { mo.disconnect(); return ok({ err: 'ready', wall: Math.round(now - t0) }); }
            return void requestAnimationFrame(tick);
          }
        }
        frames++;
        settleSpent += dt;
        const quiet = now - last >= ${QUIET_MS} && frames >= 1 && !moving();
        if (quiet) { mo.disconnect(); return ok({ ok: true, wait: Math.round(readyAt - t0), settle: Math.round(now - readyAt) }); }
        if (settleSpent > ${SETTLE_MS} || now - readyAt > ${SETTLE_CEIL_MS}) {
          mo.disconnect();
          return ok({ err: 'settle', info: { ms: Math.round(now - readyAt), frames: Math.round(settleSpent), moving: running().slice(0, 4).map((a) => (a.animationName || a.transitionProperty) + ' ' + name(a.effect?.target)), seen } });
        }
        requestAnimationFrame(tick);
      };
      requestAnimationFrame(tick);
    })`);
    if (ws?.err === "ready") throw new Error(`timed out waiting for the page ${url} to show ${ready} (${Math.round(ws.wall / 1000)} s of wall time)`);
    if (ws?.err === "settle") throw new Error(`the page did not settle: its DOM kept changing for ${SETTLE_MS / 1000} s of frames (${JSON.stringify(ws.info)})`);
    prof.wait += ws?.wait ?? 0;
    prof.settle += ws?.settle ?? Date.now() - tSet0;
  };
  // A tap, the touch held 40 ms like a finger; until is the state the tap leads to.
  // A long press holds the touch until that state shows: the app opens it after LONG_PRESS_MS (400 ms) of the
  // page's own clock, so a hold timed here would be too short in a page that is slow to take the touch. It
  // ends with touchCancel: headless Chrome has no long-press gesture and turns a lifted touch into a click at
  // the same point, which would land on the sheet that just opened (a phone sends no click after a long press).
  const tapCenter = async (sel, until, { long = false } = {}) => {
    const c = await evaluate(`(() => {
      const el = document.querySelector(${JSON.stringify(sel)});
      if (!el) return null;
      window.__touched = 'nothing: the page got no touch';
      window.addEventListener('pointerdown', (e) => { window.__touched = (el.contains(e.target) ? 'it' : 'something else') + ': ' + e.target.tagName.toLowerCase() + '.' + (e.target.getAttribute('class') ?? '') + ' "' + (e.target.textContent ?? '').slice(0, 40) + '"'; }, { capture: true, once: true });
      const r = el.getBoundingClientRect();
      return [r.left + r.width / 2, r.top + r.height / 2];
    })()`);
    if (!c) throw new Error(`no element ${sel}`);
    // V0.press-under-load: a state that never comes says what the touch landed on, and the finger is lifted all the same.
    const reached = (what) => waitFor(until, { what }).catch(async (e) => {
      throw new Error(`${e.message}; the touch landed on ${await evaluate("window.__touched ?? 'a page that is gone'")}`);
    });
    await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: c[0], y: c[1] }] });
    try {
      if (long) await reached(`${until} during a long press on ${sel}`);
      else await sleep(40);
    } finally {
      await send("Input.dispatchTouchEvent", { type: long ? "touchCancel" : "touchEnd", touchPoints: [] });
    }
    await reached(`${until} after a tap on ${sel}`);
    await settle();
  };
  const key = async (k, code = k, modifiers = 0) => {
    const vk = { Enter: 13, Escape: 27, ArrowDown: 40, ArrowUp: 38, Tab: 9 }[k] ?? 0;
    await send("Input.dispatchKeyEvent", k === "Enter" ? { type: "keyDown", key: k, code, text: "\r", windowsVirtualKeyCode: vk, modifiers } : { type: "rawKeyDown", key: k, code, windowsVirtualKeyCode: vk, modifiers });
    await send("Input.dispatchKeyEvent", { type: "keyUp", key: k, code, modifiers });
    await settle();
  };
  // The phone layout has applied the visual viewport (useViewportVars in app.tsx): --app-h and --app-top match it.
  const viewportApplied = `(() => { const s = getComputedStyle(document.documentElement); return s.getPropertyValue('--app-h').trim() === Math.round(visualViewport.height) + 'px' && s.getPropertyValue('--app-top').trim() === Math.max(0, Math.round(visualViewport.offsetTop)) + 'px'; })()`;

  async function openScreen(s, w, h) {
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: true });
    await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
    const ready = s.ready ?? "!!document.querySelector('.m-app')";
    await navigate(`${origin}/${s.url}`, ready, s.storage);
    let needSettle = false;
    if (s.files) {
      await send("DOM.enable");
      const doc = await send("DOM.getDocument", {});
      const q = await send("DOM.querySelector", { nodeId: doc.result.root.nodeId, selector: s.files });
      await send("DOM.setFileInputFiles", { nodeId: q.result.nodeId, files: [join(profile, "shot.png"), join(profile, "build-output-with-a-very-long-name-that-does-not-fit.log")] });
      await waitFor(`document.querySelectorAll('.att-chip.done').length >= 2`, { soft: true });
      await settle();
    }
    if (s.openTools) {
      // V0.41: the run's steps are folded into one line first
      await evaluate(`document.querySelector('.tl.fold')?.click()`);
      await settle();
      await evaluate(`document.querySelector('.tl.grp')?.click()`);
      await settle();
      await evaluate(`(() => { const rows = document.querySelectorAll('.tl.row'); rows[rows.length - 1]?.click(); })()`);
      await waitFor(`!!document.querySelector('.tlout')`, { soft: true });
      await evaluate(`document.querySelector('.tlout')?.scrollIntoView({ block: 'nearest' })`);
      needSettle = true;
    }
    if (s.wholeBranch) {
      // V0.65 opens on New since you looked when there is a look; this screen checks the whole branch (V0.66).
      await evaluate(`[...document.querySelectorAll('.chg-mode')].find((b) => b.textContent.startsWith('Whole'))?.click()`);
      await waitFor(`document.querySelector('.chg-mode.on')?.textContent.startsWith('Whole')`, { what: "Whole branch pressed" });
      await settle();
    }
    if (s.openDiff) {
      // The file with the longest path: its row must ellipsize, its long lines scroll inside the diff.
      if (typeof s.openDiff === "string") await evaluate(`document.querySelector('.chg-file[title$="${s.openDiff}"], .chg-file[title$="${s.openDiff.split("/").pop()}"]')?.click()`);
      else await evaluate(`[...document.querySelectorAll('.chg-file')].sort((a, b) => b.title.length - a.title.length)[0]?.click()`);
      await waitFor(`document.querySelectorAll('.chg-diff .dl').length >= 5`, { soft: true });
      await settle();
    }
    if (s.expandPerJob) {
      await evaluate(`document.querySelector('.m-settings .sajobs-wrap button[aria-expanded]')?.click()`);
      await waitFor(`document.querySelectorAll('section.sacalls select').length >= 4`, { soft: true });
      needSettle = true;
    }
    const sheetItem = (word) => `[...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.textContent.startsWith('${word}'))`;
    if (s.sheet === "snooze" || s.sheet === "handover") {
      const word = s.sheet === "snooze" ? "Snooze" : "Change model or provider"; // V0.runs-on-sheet
      await tapCenter(".m-tr1 .b44:last-child", `!!${sheetItem(word)}`);
      await evaluate(`${sheetItem(word)}?.click()`);
      await waitFor(`!${sheetItem(word)} && !!document.querySelector('.m-sheet')`, { what: `the ${s.sheet} sheet` });
      needSettle = true;
    } else if (s.sheet === "details") {
      await tapCenter(".m-chipsd", "!!document.querySelector('.m-sheet')");
    } else if (s.sheet === "project" || s.sheet === "newproject") {
      // V0.quiet-header: the project is in Details; its Change opens the picker
      await tapCenter(".m-chipsd", "!!document.querySelector('.m-sheet .m-plink')");
      await tapCenter(".m-sheet .m-plink", "!!document.querySelector('.m-sheet .pli.new')");
      if (s.sheet === "newproject") await tapCenter(".m-sheet .pli.new", "!!document.querySelector('.m-sheet .pform input')");
    } else if (s.sheet === "folder") {
      // Decision 0049 (Pillar 5.2): when a project is chosen, Folder override is tucked inside More.
      await evaluate(`(() => { const d = document.querySelector('.m-new .ntmore'); if (d && !d.open) d.querySelector('summary')?.click(); })()`);
      await waitFor(`!!document.querySelector('.m-new .m-fchg') && document.querySelector('.m-new .m-fchg').getBoundingClientRect().height > 0`, { soft: true });
      await evaluate(`document.querySelector('.m-new .m-fchg')?.scrollIntoView({ block: 'center' })`);
      await settle();
      await tapCenter(".m-new .m-fchg", "!!document.querySelector('.fsheet .fsec.browse .fpr')");
    } else if (s.sheet === "merge") {
      await evaluate(`document.querySelector('.prv-merge')?.scrollIntoView({ block: 'center' })`); // a long title pushes it down
      await tapCenter(".prv-merge", "!!document.querySelector('.m-sheet.m-merge .m-bt.p')");
    } else if (s.sheet === "confirm") {
      // V0.next-step-chips: the thread's actions are chips under the newest message
      await evaluate(`(() => { const b = [...document.querySelectorAll('.nstep')].find((b) => b.textContent.includes('Set the Acme token')); b?.scrollIntoView({ block: 'center' }); b?.click(); })()`);
      await waitFor(`!!document.querySelector('.m-sheet.cfm')`, { what: "the confirmation sheet" });
      needSettle = true;
    } else if (s.sheet === "confirm-delete") {
      await evaluate(`document.querySelector('.pdel .btn')?.scrollIntoView({ block: 'center' })`);
      await tapCenter(".pdel .btn", "!!document.querySelector('.m-sheet.cfm')");
    } else if (s.sheet === "actions") {
      await tapCenter("#m-sec-needs .m-swp .m-mv", "!!document.querySelector('.m-sheet')", { long: true });
    }
    if (needSettle) await settle();
  }

  const shot = async (name) => process.env.FYR_SHOTS && writeFileSync(join(process.env.FYR_SHOTS, name), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
  const calibrate = (rate) => calibrateWith(evaluate, rate);
  return { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached: t.attached, shot, calibrate };
}

// One phone screen across every requested size: opens once at the first size, then resizes in place for the rest.
const REST_ALL = `({ m: ${MEASURE}, outside: ${OUTSIDE}, words: ${PROFILE_WORDS} })`;
async function phonePassSizes(t, s, sizes = SIZES) {
  const { send, evaluate, waitFor, frames, settle, openScreen, viewportApplied } = harness(t);
  let opened = false;
  for (const [w, h] of sizes) {
    const ctx = `${s.name} ${w}x${h}`;
    try {
      if (!opened) {
        await openScreen(s, w, h);
        opened = true;
      } else {
        await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: true });
        await waitFor(`innerWidth === ${w} && innerHeight === ${h}`, { what: `the window to be ${w}x${h}` });
        await frames();
        await waitFor(viewportApplied, { soft: true });
      }
      // 1. At rest.
      const rest = await evaluate(REST_ALL);
      assertLayout(rest.m, `${ctx} at rest`);
      check(rest.outside.length === 0, `${ctx}: text outside its parent (${JSON.stringify(rest.outside)})`);
      check(rest.words.length === 0, `${ctx}: the UI says profile (${JSON.stringify(rest.words)})`);
      if (process.env.FYR_SHOTS && s.name.startsWith("ended changes") && w === 390) {
        await evaluate(`(() => { const t = document.querySelector('.chtab'); t.scrollTop = t.scrollHeight; })()`); // the last cards and the diff
        await settle();
        writeFileSync(join(process.env.FYR_SHOTS, "changes-phone.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
      }
      if (process.env.FYR_SHOTS && s.name.endsWith("(V0.101)") && w === 390) writeFileSync(join(process.env.FYR_SHOTS, s.name.startsWith("inbox") ? "inbox-phone.png" : "changes-tab-phone.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
      if (process.env.FYR_SHOTS && s.name.startsWith("board of changes") && w === 390) writeFileSync(join(process.env.FYR_SHOTS, "board-phone.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
      if (process.env.FYR_SHOTS && s.name.startsWith("settings providers") && w === 390) { // V0.111
        await evaluate(`document.querySelector('section.sacalls')?.scrollIntoView({ block: 'center' })`); // V0.115
        await settle();
        writeFileSync(join(process.env.FYR_SHOTS, "systemagents-phone.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
      }
      if (process.env.FYR_SHOTS && s.sheet === "confirm" && w === 390) writeFileSync(join(process.env.FYR_SHOTS, "confirm-phone.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
      if (s.sheet === "handover") {
        const ho = await evaluate(`({ rung: document.querySelector('.m-sheet .ho-rung')?.textContent ?? '', btn: [...document.querySelectorAll('.m-sheet .df .btn')].map(b => b.textContent.trim()) })`);
        check(!!ho.rung && ho.btn.includes("Change"), `${ctx}: the sheet of what runs the thread has no line about the conversation or no button ${JSON.stringify(ho)}`);
      }

      // 2. Keyboard: focus the field, shrink the visual viewport (iOS also scrolls the layout viewport).
      if (!s.sheet || s.field) {
        if (s.openOther && !(await evaluate(`!!document.querySelector('.m-otherf')`))) {
          await evaluate(`[...document.querySelectorAll('.m-op')].find(b => b.textContent.startsWith('Other'))?.click()`);
          await waitFor(`!!document.querySelector('.m-otherf')`, { what: "the Other field" });
          await frames();
        }
        const field = s.openOther ? ".m-otherf" : s.field;
        if (field) {
          await evaluate(`document.querySelector(${JSON.stringify(field)})?.focus()`);
          const kh = Math.round(h * 0.6);
          await evaluate(`window.__vv.h = ${kh}; window.__vv.top = ${Math.round(h * 0.15)}; visualViewport.dispatchEvent(new Event('resize')); visualViewport.dispatchEvent(new Event('scroll'))`);
          await waitFor(`${viewportApplied} && document.documentElement.classList.contains('kb-open')`, { soft: true });
          await frames(); // the app scrolls the focused field into view on the next frame
          assertLayout(await evaluate(MEASURE), `${ctx} keyboard`, { keyboard: true });
          await evaluate(`document.activeElement?.blur(); window.__vv.h = null; window.__vv.top = 0; visualViewport.dispatchEvent(new Event('resize'))`);
          await waitFor(`${viewportApplied} && !document.documentElement.classList.contains('kb-open')`, { soft: true });
          await frames();
        }
      }

      // 3. Resume: hidden, the window size changes (the visualViewport fires nothing, as when iOS
      // brings the app back), visible again. Then the same with the size restored.
      for (const rh of [Math.round(h * 0.85), h]) {
        await evaluate(`window.__setHidden(true)`);
        await send("Emulation.setDeviceMetricsOverride", { width: w, height: rh, deviceScaleFactor: 1, mobile: true });
        await waitFor(`innerHeight === ${rh}`, { what: `the window to be ${rh} px tall` });
        await evaluate(`window.__setHidden(false); window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }))`);
        await frames(); // the app re-reads the size on the next frames after a resume
        await waitFor(viewportApplied, { soft: true });
        assertLayout(await evaluate(MEASURE), `${ctx} after resume at ${w}x${rh}`);
      }
    } catch (e) {
      failures.push(`${ctx}: ${e.message}`);
    }
  }
}

console.log(`insets: Emulation.setSafeAreaInsetsOverride (top ${INSETS.top}, bottom ${INSETS.bottom}); keyboard and resume: scripted visualViewport`);

// The jobs: one per phone screen and size, and one per section below. FYR_LAYOUT_TABS workers (default 8) take
// them in turn, each in its own tab and browser context; a job starts with the origin's storage cleared. The test waits
// on the page far more than it computes (the machine is about 30 % busy with 3 tabs), so tabs side by side are the
// speed-up. The timed sections (V0.38, V0.32) run after the pool has drained, alone, so the CPU they measure is
// shared with no other tab; their budgets also scale with a calibration taken in the same tab around each attempt.
const jobs = [];
const timedJobs = [];
// A section: one block of desktop or phone checks. A desktop section starts at 1280 × 800 without touch; one that
// needs another size sets it.
function section(name, opts, fn) {
  if (typeof opts === "function") [fn, opts] = [opts, {}];
  (opts.timed ? timedJobs : jobs).push({ name, run: async (t) => {
    await t.send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await t.send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await fn(harness(t));
  } });
}
async function closeTab(t) {
  tabsBySession.delete(t.sessionId);
  await sendRaw("Target.closeTarget", { targetId: t.targetId });
  await sendRaw("Target.disposeBrowserContext", { browserContextId: t.browserContextId });
}
const TABS = Math.max(1, Number(process.env.FYR_LAYOUT_TABS) || 8);
const jobTimes = [];
const prof = { nav: 0, wait: 0, settle: 0, reset: 0 };
// A worker keeps its tab. Between jobs we clear localStorage/sessionStorage in-place (mock mode never writes
// IndexedDB, CacheStorage or cookies), reset emulated media, and mark firstNav so navigate() calls
// Page.resetNavigationHistory on the job's first load (V0.layout-fresh-history) without an about:blank round-trip.
async function resetTab(t) {
  // V0.press-under-load: a section that failed with a finger down leaves it down in the tab, and Chrome then drops the
  // next section's first touch. With no finger down this is refused, which is fine.
  const ops = [t.send("Input.dispatchTouchEvent", { type: "touchCancel", touchPoints: [] })];
  if (t.throttled) ops.push(t.send("Emulation.setCPUThrottlingRate", { rate: 1 }));
  if (t.onOrigin) {
    ops.push(
      t.send("Page.resetNavigationHistory"),
      t.send("Emulation.setEmulatedMedia", { features: [] }),
      t.send("Runtime.evaluate", { expression: `(() => { if (window.__vv) { window.__vv.h = null; window.__vv.top = 0; } if (window.__setHidden) window.__setHidden(false); })()` }),
    );
  }
  await Promise.all(ops);
  t.pendingClear = true;
  t.firstNav = true;
  t.attached.length = 0;
}
async function runJobs(list, width) {
  // FYR_LAYOUT_ONLY=<regex>: only the sections whose name matches (to work on one; a full run sets nothing)
  if (process.env.FYR_LAYOUT_ONLY) list = list.filter((j) => new RegExp(process.env.FYR_LAYOUT_ONLY).test(j.name));
  let next = 0;
  await Promise.all(Array.from({ length: Math.min(width, list.length) }, async () => {
    const t = await newTab();
    try {
      while (next < list.length) {
        const job = list[next++];
        const t0 = Date.now();
        try {
          const r0 = Date.now();
          await resetTab(t);
          prof.reset += Date.now() - r0;
          await job.run(t);
        } catch (e) {
          failures.push(`${job.name}: ${e.message}`);
        }
        jobTimes.push([Date.now() - t0, job.name]);
        armWatchdog();
      }
    } finally {
      await closeTab(t);
    }
  }));
}

// Calibration of the timing budgets (#50). A budget in wall time also measures the machine: a laptop busy with other
// sessions or a shared CI runner makes the same code slower. So a timed section runs a fixed workload in the same page
// under its own CPU throttle, right before and right after its measurement: short tasks that each build, lay out and
// drop a block of message-like DOM, then run a fixed loop of script. The mean time of one task against
// CALIBRATION_REFERENCE (the same workload on an idle machine) is the machine's speed factor, and each budget of the
// section is multiplied by it, at least 1 (the budgets as written) and at most CALIBRATION_CEILING. The ceiling keeps
// the V0.38 budget under 2.5 s of long tasks: a 100 ms blocking loop in message rendering gives about 4.5 s of them
// during the burst even on an idle machine, so it fails at any load. Load comes and goes within seconds, so a section
// that misses its scaled budget runs again, up to TIMED_ATTEMPTS times, with a fresh calibration; a real regression
// misses every attempt. The factor and the scaled budgets are printed. FYR_LAYOUT_FACTOR=<n> sets the factor by hand
// (1: the budgets as written).
// The reference is the lowest per-task time seen on an 8-core laptop at a load average of 50 to 80 (16 Nov), no idle
// window being available: the true idle time is at most this, so the factor errs low (strict), never lenient. To
// re-measure, run `make test-timing` on an idle machine and take the means printed by the calibration lines.
const CALIBRATION_REFERENCE = { 1: 12, 4: 26 }; // ms, one workload task at CPU throttle 1 and 4
const CALIBRATION_CEILING = 10;
const TIMED_ATTEMPTS = 3;
const calibrateWith = (evaluate, rate) =>
  evaluate(`new Promise((done) => {
    const box = document.createElement('div');
    box.style.cssText = 'position:absolute;left:-20000px;top:0;width:600px;height:4000px;overflow:hidden;contain:strict';
    document.body.appendChild(box);
    const text = 'Calibration text of a message with a few words, some of them long enough to wrap the line. '.repeat(3);
    const once = () => {
      const t0 = performance.now();
      let h = '';
      for (let i = 0; i < 150; i++) h += '<div class="md"><p><b>Message ' + i + '</b> ' + text + '</p><ul><li>one</li><li>two</li></ul></div>';
      box.innerHTML = h;
      let y = 0;
      for (const p of box.querySelectorAll('p')) y += p.getBoundingClientRect().height > 0 ? 1 : 0;
      box.textContent = '';
      let x = 0;
      for (let i = 0; i < 300000; i++) x = (x * 31 + i) % 1000003;
      return performance.now() - t0 + (x < 0 || y < 0 ? 1 : 0);
    };
    // 7 to 20 tasks, at most about 2 s: enough samples on a busy machine without making a quiet run slow.
    const runs = [];
    const start = performance.now();
    const step = () => {
      runs.push(Math.round(once() * 10) / 10);
      if (runs.length < 7 || (runs.length < 20 && performance.now() - start < 2000)) setTimeout(step, 10);
      else { box.remove(); done(runs); }
    };
    setTimeout(step, 10);
  })`);
// The budget factor from the calibration runs around one attempt of a section.
const speedFactor = (rate, label, runs) => {
  const mean = runs.reduce((a, b) => a + b, 0) / runs.length;
  const forced = Number(process.env.FYR_LAYOUT_FACTOR);
  const measured = mean / CALIBRATION_REFERENCE[rate];
  const factor = forced > 0 ? forced : Math.min(CALIBRATION_CEILING, Math.max(1, measured));
  console.log(`calibration ${label}: ${runs.length} workload tasks at CPU throttle ${rate}x, mean ${mean.toFixed(1)} ms (reference ${CALIBRATION_REFERENCE[rate]} ms; ${runs.join(" ")}), speed factor ${measured.toFixed(2)}, budget factor ${factor.toFixed(2)}${forced > 0 ? " (FYR_LAYOUT_FACTOR)" : ""}`);
  return factor;
};

// U8: settle the open thread from its ⋯ menu at 390 × 844; the inbox shows with the Undo toast.
section('U8', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await openScreen({ url: "?mock=rail&open=t_triage" }, 390, 844);
  await tapCenter(".m-tr1 .b44:last-child", "!!document.querySelector('.m-sheet .m-mi')");
  await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.textContent.startsWith('Settle'))?.click()`);
  await waitFor(`!!document.querySelector('.m-lens') && /Undo/.test(document.querySelector('.m-toast')?.textContent ?? '')`, { soft: true });
  const r = await evaluate(`({ inbox: !!document.querySelector('.m-lens'), toast: document.querySelector('.m-toast')?.textContent ?? '', url: location.search })`);
  check(r.inbox, `U8 settle from the thread: the inbox does not show (${r.url})`);
  check(/Settled/.test(r.toast) && /Undo/.test(r.toast), `U8 settle from the thread: no Undo toast on the inbox ("${r.toast}")`);
  // Undo reopens the thread.
  await evaluate(`document.querySelector('.m-toast .tb')?.click()`);
  await waitFor(`!!document.querySelector('.m-tth') && /open=t_triage/.test(location.search)`, { soft: true });
  const u = await evaluate(`({ thread: !!document.querySelector('.m-tth'), url: location.search })`);
  check(u.thread && /open=t_triage/.test(u.url), `U8 Undo does not reopen the thread (${u.url})`);
} catch (e) {
  failures.push(`U8 settle from the thread: ${e.message}`);
}
});

// V0.toast-spot: with a thread open the Undo toast hangs under the thread's header, so it covers neither the next-step
// chips (the next thread's Settle) nor the docked card nor the composer at the conversation's bottom. Desktop: `e`
// settles the open thread and the next one opens; phone: settle from the ⋯ sheet, then open another thread.
section("V0.toast-spot", async ({ send, evaluate, waitFor, settle, navigate, tapCenter, key, openScreen }) => {
  const SPOT = (sel) => `(() => {
    const t = document.querySelector('${sel}:not([data-ghost])')?.getBoundingClientRect();
    const c = document.querySelector('.convo')?.getBoundingClientRect();
    const hit = (b) => !!t && !!b && b.width > 0 && t.left < b.right && b.left < t.right && t.top < b.bottom && b.top < t.bottom;
    const covered = ['.nsteps', '.dockrun', '.cmpw', '.dcard'].filter((q) => [...document.querySelectorAll(q)].some((e) => hit(e.getBoundingClientRect())));
    return { text: document.querySelector('${sel}')?.textContent ?? '', top: Math.round((t?.top ?? 0) - (c?.top ?? 0)), centre: Math.round(t ? t.left + t.width / 2 - (c.left + c.width / 2) : 9999), covered, url: location.search };
  })()`;
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&open=t_e2e`, "!!document.querySelector('.th .convo')");
    await evaluate(`document.activeElement?.blur()`);
    await key("e", "KeyE");
    await waitFor(`/Undo/.test(document.querySelector('.toast')?.textContent ?? '') && !/open=t_e2e/.test(location.search) && !!document.querySelector('.th .convo')`, { soft: true });
    await settle();
    const d = await evaluate(SPOT(".toast"));
    check(/Settled/.test(d.text), `V0.toast-spot desktop: no Undo toast after e (${JSON.stringify(d)})`);
    check(d.top >= 0 && d.top <= 16 && Math.abs(d.centre) <= 2, `V0.toast-spot desktop: the toast does not hang under the header, centred on the conversation (${JSON.stringify(d)})`);
    check(d.covered.length === 0, `V0.toast-spot desktop: the toast covers ${d.covered.join(", ")}`);
  } catch (e) {
    failures.push(`V0.toast-spot desktop: ${e.message}`);
  }
  try {
    await openScreen({ url: "?mock=rail&open=t_e2e" }, 390, 844);
    await tapCenter(".m-tr1 .b44:last-child", "!!document.querySelector('.m-sheet .m-mi')");
    await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.textContent.startsWith('Settle'))?.click()`);
    await waitFor(`!!document.querySelector('.m-lens') && /Undo/.test(document.querySelector('.m-toast')?.textContent ?? '')`, { soft: true });
    // In the inbox it keeps its place above the bottom bar.
    const inbox = await evaluate(`(() => { const t = document.querySelector('.m-toast').getBoundingClientRect(), b = document.querySelector('.m-bn').getBoundingClientRect(); return { above: t.bottom <= b.top, spot: document.querySelector('.m-toast').dataset.spot ?? '' }; })()`);
    check(inbox.above && !inbox.spot, `V0.toast-spot phone: in the inbox the toast is not above the bottom bar (${JSON.stringify(inbox)})`);
    await evaluate(`document.querySelector('[data-id=t_cards] .m-row, [data-id=t_cards]')?.click()`);
    await waitFor(`/open=t_cards/.test(location.search) && !!document.querySelector('.m-thread .convo') && !!document.querySelector('.m-toast')`, { soft: true });
    await settle();
    const ph = await evaluate(SPOT(".m-toast"));
    check(/Settled/.test(ph.text), `V0.toast-spot phone: the toast went with the screen change (${JSON.stringify(ph)})`);
    check(ph.top >= 0 && ph.top <= 16, `V0.toast-spot phone: the toast does not hang under the thread's header (${JSON.stringify(ph)})`);
    check(ph.covered.length === 0, `V0.toast-spot phone: the toast covers ${ph.covered.join(", ")}`);
  } catch (e) {
    failures.push(`V0.toast-spot phone: ${e.message}`);
  }
});

// V0.train-home: a merge train is not a top line. It stands in the Changes board above the columns, its PRs in merge
// order, each opening its thread; while it runs the rail's Changes button (the phone's More) carries a mark.
section("V0.train-home", async ({ send, evaluate, waitFor, navigate, openScreen, tapCenter }) => {
  const BLOCK = `(() => { const b = document.querySelector('.bdtrain'); if (!b) return null; const r = b.getBoundingClientRect();
    return { prs: [...b.querySelectorAll('.bdtrow .bdn')].map((e) => e.textContent), states: [...b.querySelectorAll('.bdtms')].map((e) => e.textContent),
      st: b.querySelector('.bdtst')?.textContent ?? '', first: (() => { const c = document.querySelector('.board > .bdcols, .board > .bdempty'); return !c || !!(b.compareDocumentPosition(c) & Node.DOCUMENT_POSITION_FOLLOWING); })(), in: r.left >= 0 && r.right <= innerWidth + 0.5,
      rows: [...b.querySelectorAll('.bdtrow')].map((e) => Math.round(e.getBoundingClientRect().height)) }; })()`;
  const NO_TOP = `![...document.querySelectorAll('.dbn')].some((e) => /Merge train/.test(e.textContent))`;
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&train=testing`, "!!document.querySelector('.rail .rchg')");
    check(await evaluate(NO_TOP), "V0.train-home desktop: the train is a top line");
    const rail = await evaluate(`({ mark: !!document.querySelector('.rail .rchg .rtrain'), title: document.querySelector('.rail .rchg').title })`);
    check(rail.mark && /Merge train web #412 #415 #418 #420: gate running/.test(rail.title), `V0.train-home desktop: no train mark on Changes (${JSON.stringify(rail)})`);
    await evaluate(`document.querySelector('.rail .rchg').click()`);
    await waitFor(`!!document.querySelector('.board .bdtrain')`, { soft: true });
    const b = await evaluate(BLOCK);
    check(b && b.first && b.in && b.prs.join(" ") === "#412 #415 #418 #420" && /gate running/.test(b.st), `V0.train-home desktop: the board's train block (${JSON.stringify(b)})`);
    await navigate(`${origin}/?mock=rail&train=broke`, "!!document.querySelector('.rail .rchg')");
    check(!(await evaluate(`!!document.querySelector('.rail .rchg .rtrain')`)), "V0.train-home desktop: an ended train keeps its mark on the rail");
    check(await evaluate(NO_TOP), "V0.train-home desktop: a broken train is a top line");
  } catch (e) {
    failures.push(`V0.train-home desktop: ${e.message}`);
  }
  try {
    await openScreen({ url: "?mock=rail&train=testing" }, 390, 844);
    check(await evaluate(NO_TOP), "V0.train-home phone: the train is a top line");
    check(await evaluate(`!!document.querySelector('.mmore .rtrain') && /Merge train/.test(document.querySelector('.mmore').getAttribute('aria-label'))`), "V0.train-home phone: no train mark on More");
    await openScreen({ url: "?mock=rail&train=broke&changes" }, 390, 844);
    await waitFor(`!!document.querySelector('.board .bdtrain')`, { soft: true });
    const b = await evaluate(BLOCK);
    check(b && b.in && b.states.join("|") === "passed|passed|breaks it|conflict: rebase after it lands" && b.rows.every((h) => h >= 44), `V0.train-home phone: the board's train block (${JSON.stringify(b)})`);
  } catch (e) {
    failures.push(`V0.train-home phone: ${e.message}`);
  }
});

// V0.beam-halo: the logo's lamp is lit iff Your move > 0, in every skin and both themes, on the rail and the phone's
// inbox header, and it never moves. With focus in a decision card the rest of the conversation steps back to .9, and
// its text still reads at 4.5:1 as rendered.
const HALO = `(() => {
  const b = document.querySelector('.rail .brand .lamp-halo, .m-ih .m-brand .lamp-halo');
  if (!b) return null;
  const cs = getComputedStyle(b);
  return { lit: b.dataset.lit, shown: cs.backgroundImage.includes('radial-gradient'), anim: cs.animationName, trans: cs.transitionDuration, moving: document.getAnimations().some((a) => a.effect?.target === b) };
})()`;
const LAMP = `(() => {
  // [r, g, b, alpha] from rgb(), rgba() or color(srgb …) (what color-mix computes to)
  const parse = (c) => { const m = c.match(/[\\d.]+/g).map(Number); const rgb = c.startsWith('color(') ? m.slice(0, 3).map((v) => v * 255) : m.slice(0, 3); return [...rgb, m[3] ?? 1]; };
  const lum = (c) => { const [r, g, b] = c.map((v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
  const cr = (a, b) => { const [x, y] = [lum(a), lum(b)]; return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };
  // The colour behind e, alpha composited over what is behind it; null over a gradient or image (not measured here).
  const bgOf = (e) => {
    if (!e) return [255, 255, 255];
    const cs = getComputedStyle(e);
    if (cs.backgroundImage !== 'none') return null;
    const [r, g, b, a] = parse(cs.backgroundColor);
    if (a >= 1) return [r, g, b];
    const under = bgOf(e.parentElement);
    return under && [r, g, b].map((v, i) => a * v + (1 - a) * under[i]);
  };
  const items = [...document.querySelectorAll('.convo-in>*')].filter((e) => e.offsetHeight > 0 && !e.querySelector(':focus'));
  const ops = items.map((e) => +getComputedStyle(e).opacity);
  let low = 1e9, where = '';
  for (const it of items) {
    const a = +getComputedStyle(it).opacity, surf = bgOf(it.parentElement);
    for (const el of it.querySelectorAll('p, span, div')) {
      if (![...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim())) continue;
      const cs = getComputedStyle(el);
      if (parseFloat(cs.fontSize) < 9 || cs.visibility !== 'visible' || el.closest('[aria-hidden="true"]')) continue;
      const fg = parse(cs.color).slice(0, 3), bg = bgOf(el);
      if (!bg || !surf || cs.color.endsWith(' 0)')) continue;
      const mix = (c) => c.map((v, i) => a * v + (1 - a) * surf[i]);
      const c = cr(mix(fg), mix(bg));
      if (c < low) { low = c; where = (el.className || el.tagName) + ': ' + el.textContent.trim().slice(0, 30); }
    }
  }
  return { n: items.length, ops: [...new Set(ops)], low: Math.round(low * 100) / 100, where };
})()`;
section("V0.beam-halo", async ({ send, evaluate, navigate, waitFor, frames, settle, openScreen }) => {
  const skins = ["warm", "ceramic", "botanical", "aurora", "solstice", "meadow"];
  const setSkinTheme = (skin, theme) => `(() => {
    const de = document.documentElement;
    de.setAttribute("data-theme", ${JSON.stringify(theme)});
    if (${JSON.stringify(skin)} === "warm") de.removeAttribute("data-skin");
    else de.setAttribute("data-skin", ${JSON.stringify(skin)});
  })()`;
  // Check localStorage bootstrap once per front, then sweep every skin × theme in place without reloading 96 times.
  for (const [mock, lit] of [["rail", "on"], ["2", "off"]]) {
    try {
      await send("Emulation.setTouchEmulationEnabled", { enabled: false });
      await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/?mock=${mock}`, "!!document.querySelector('.rail .brand .lamp-halo')", { "fyr.skin": "botanical", "fyr.theme": "dark" });
      for (const skin of skins)
        for (const theme of ["light", "dark"]) {
          const ctx = `V0.beam-halo ${skin} ${theme} ?mock=${mock}`;
          await evaluate(setSkinTheme(skin, theme));
          await frames();
          const d = await evaluate(HALO);
          check(d && d.lit === lit && d.shown === (lit === "on") && d.anim === "none" && parseFloat(d.trans) === 0 && !d.moving, `${ctx} desktop: the halo is ${lit === "on" ? "lit, still," : "dark"} (${JSON.stringify(d)})`);
        }
      await openScreen({ url: `?mock=${mock}`, storage: { "fyr.skin": "botanical", "fyr.theme": "dark" }, ready: "!!document.querySelector('.m-ih .m-brand .lamp-halo')" }, 390, 844);
      for (const skin of skins)
        for (const theme of ["light", "dark"]) {
          const ctx = `V0.beam-halo ${skin} ${theme} ?mock=${mock}`;
          await evaluate(setSkinTheme(skin, theme));
          await frames();
          const p = await evaluate(HALO);
          check(p && p.lit === lit && p.shown === (lit === "on") && p.anim === "none" && parseFloat(p.trans) === 0 && !p.moving, `${ctx} phone: the halo is ${lit === "on" ? "lit, still," : "dark"} (${JSON.stringify(p)})`);
        }
    } catch (e) {
      failures.push(`V0.beam-halo ?mock=${mock}: ${e.message}`);
    }
  }
  // Lamp focus, desktop: focus in the dock's question dims the rest to .9, the text still reads, and leaving restores it.
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&open=t_lasso`, "!!document.querySelector('.th .ask button') && document.querySelectorAll('.th .convo-in>*').length > 2");
    for (const [skin, theme] of [["warm", "light"], ["ceramic", "light"], ["solstice", "dark"]]) {
      const ctx = `V0.beam-halo lamp ${skin} ${theme}`;
      await evaluate(setSkinTheme(skin, theme));
      await frames();
      const rest = await evaluate(LAMP);
      check(rest.ops.length === 1 && rest.ops[0] === 1, `${ctx}: the conversation is dimmed before any focus (${JSON.stringify(rest)})`);
      await evaluate(`document.querySelector('.th .ask button').focus()`);
      await frames();
      const on = await evaluate(LAMP);
      check(on.n > 2 && on.ops.length === 1 && on.ops[0] === 0.9, `${ctx}: focus in the question does not dim the rest to .9 (${JSON.stringify(on)})`);
      check(on.low >= 4.5, `${ctx}: dimmed text below 4.5:1 (${JSON.stringify(on)})`);
      const tr = await evaluate(`getComputedStyle(document.querySelector('.th .convo-in>*')).transitionDuration`);
      check(/^0s(, 0s)*$/.test(tr), `${ctx}: lamp focus moves under reduced motion (${tr})`);
      await evaluate(`document.activeElement.blur()`);
      await frames();
      const off = await evaluate(LAMP);
      check(off.ops.length === 1 && off.ops[0] === 1, `${ctx}: the conversation stays dimmed after focus left (${JSON.stringify(off)})`);
    }
  } catch (e) {
    failures.push(`V0.beam-halo lamp desktop: ${e.message}`);
  }
  // Lamp focus, phone: the collapsed question shows the conversation; focus in it dims the rest.
  try {
    await openScreen({ url: "?mock=rail&open=t_lasso", ready: "!!document.querySelector('.m-ask .m-ah')" }, 390, 844);
    await evaluate(`document.querySelector('.m-ask .m-ah').click()`);
    await waitFor(`document.querySelectorAll('.m-thread .convo-in>*').length > 2`, { what: "the conversation under the collapsed question" });
    await evaluate(`document.querySelector('.m-ask button').focus()`);
    await frames();
    const on = await evaluate(LAMP);
    check(on.ops.length === 1 && on.ops[0] === 0.9 && on.low >= 4.5, `V0.beam-halo lamp phone: focus in the question does not dim the rest to .9 with readable text (${JSON.stringify(on)})`);
  } catch (e) {
    failures.push(`V0.beam-halo lamp phone: ${e.message}`);
  }
});

// V0.29: a draft survives a reload (a deploy reloads the page); clearing it removes it.
// V0.native-feel: a sheet follows the finger, goes back from a short drag, closes from a long one, and plays its way out.
section("V0.native-feel sheet drag", async ({ send, evaluate, openScreen, tapCenter, waitFor }) => {
  await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "no-preference" }] });
  await openScreen({ url: "?mock=rail&open=t_triage" }, 390, 844);
  await tapCenter(".m-tr1 .b44:last-child", "!!document.querySelector('.m-sheet')");
  await waitFor(`document.querySelector('.m-sheet').getAnimations().length === 0`, { what: "the sheet to land" });
  const y = () => evaluate(`new DOMMatrixReadOnly(getComputedStyle(document.querySelector('.m-sheet:not([data-ghost] *)')).transform).m42`);
  const box = await evaluate(`(() => { const r = document.querySelector('.m-grab').getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + 2, h: document.querySelector('.m-sheet').offsetHeight }; })()`);
  const drag = async (dy, steps = 6) => {
    await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: box.x, y: box.y }] });
    for (let i = 1; i <= steps; i++) await send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: box.x, y: box.y + (dy * i) / steps }] });
  };
  const lift = () => send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
  await drag(120);
  const held = await y();
  check(held > 90 && held <= 120, `V0.native-feel: the sheet does not follow the finger (${held})`);
  const dim = await evaluate(`+getComputedStyle(document.querySelector('.sheet-back')).opacity`);
  check(dim < 1 && dim > 0, `V0.native-feel: the scrim does not fade with the drag (${dim})`);
  await new Promise((r) => setTimeout(r, 160)); // the finger stops: no flick
  await lift();
  await waitFor(`document.querySelector('.m-sheet').getAnimations().length === 0`, { what: "the sheet to return" });
  check(Math.abs(await y()) < 0.5, "V0.native-feel: a short drag does not return the sheet");
  // The leaving copy lives for one short animation: on a loaded machine it can be gone again between two questions to
  // the page. So the page itself notes that it came, and the check reads the note.
  await evaluate(`(() => { window.__ghostSeen = false; new MutationObserver((ms, o) => { if (document.querySelector('.m-scrim[data-ghost]')) { window.__ghostSeen = true; o.disconnect(); } }).observe(document.body, { childList: true, subtree: true }); })()`);
  await drag(box.h * 0.7);
  await new Promise((r) => setTimeout(r, 160));
  await lift();
  await waitFor(`!document.querySelector('.m-scrim:not([data-ghost])')`, { what: "a long drag to close the sheet" });
  check(await evaluate(`window.__ghostSeen`), "V0.native-feel: the sheet vanished without leaving");
  await waitFor(`!document.querySelector('.m-scrim')`, { what: "the leaving sheet to go" });
  await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
});

// V0.composer-corner: a button in the composer keeps its margin to the field's edge along its corners too, in every skin,
// theme and Corners preset (the skin's own corners when null). Walks the outline of each button's corners and
// measures how far each point is inside the field's rounded inner edge.
const CORNER_GAPS = (box, buttons) => `(() => {
  const de = document.documentElement, out = [];
  const inset = (x, y, b, r) => { // the distance from a point to the edge of a rounded box, positive inside
    const qx = Math.abs(x - (b.l + b.r) / 2) - (b.r - b.l) / 2 + r, qy = Math.abs(y - (b.t + b.b) / 2) - (b.b - b.t) / 2 + r;
    return r - Math.hypot(Math.max(qx, 0), Math.max(qy, 0)) - Math.min(Math.max(qx, qy), 0);
  };
  const radius = (e, b) => Math.min(parseFloat(getComputedStyle(e).borderTopLeftRadius), (b.right - b.left) / 2, (b.bottom - b.top) / 2);
  for (const skin of ["warm", "ceramic", "botanical", "aurora", "solstice", "meadow"]) for (const theme of ["light", "dark"]) for (const [preset, r] of ${JSON.stringify([["own", null], ...Object.entries(RADIUS_PRESETS)])}) {
    de.setAttribute("data-theme", theme);
    if (skin === "warm") de.removeAttribute("data-skin"); else de.setAttribute("data-skin", skin);
    for (const k of ["xs", "s", "m", "l"]) r ? de.style.setProperty("--ui-radius-" + k, r[k]) : de.style.removeProperty("--ui-radius-" + k);
    r ? de.style.setProperty("--ui-btn-radius", r.btn) : de.style.removeProperty("--ui-btn-radius");
    const f = document.querySelector(${JSON.stringify(box)}), o = f.getBoundingClientRect(), bw = parseFloat(getComputedStyle(f).borderTopWidth);
    const inner = { l: o.left + bw, t: o.top + bw, r: o.right - bw, b: o.bottom - bw }, ir = Math.max(0, radius(f, o) - bw);
    for (const e of f.querySelectorAll(${JSON.stringify(buttons)})) {
      const b = e.getBoundingClientRect(), br = radius(e, b);
      const side = Math.min(b.left - inner.l, inner.r - b.right, b.top - inner.t, inner.b - b.bottom); // the margin at its straight sides
      let min = 1e9, corner = 0;
      for (const [sx, sy] of [[-1, -1], [1, -1], [-1, 1], [1, 1]]) {
        const cx = sx < 0 ? b.left + br : b.right - br, cy = sy < 0 ? b.top + br : b.bottom - br;
        const at = (a) => inset(cx + sx * br * Math.cos(a), cy + sy * br * Math.sin(a), inner, ir);
        for (let i = 0; i <= 12; i++) min = Math.min(min, at((i / 12) * Math.PI / 2));
        // a corner of the button that lies in a corner of the field: both its sides have the margin
        const mx = sx < 0 ? b.left - inner.l : inner.r - b.right, my = sy < 0 ? b.top - inner.t : inner.b - b.bottom;
        if (Math.abs(mx - side) < 0.6 && Math.abs(my - side) < 0.6) for (let i = 0; i <= 12; i++) corner = Math.max(corner, at((i / 12) * Math.PI / 2));
      }
      out.push({ at: [skin, theme, preset].join(" "), button: e.getAttribute("aria-label") || e.textContent.trim(), side, top: b.top - inner.t, min, corner, br, field: radius(f, o) });
    }
  }
  return out;
})()`;
for (const [front, url, box, field, buttons] of [
  ["phone", "?mock=rail&open=t_triage", ".m-cmp", ".m-cmp .in", "button"],
  ["phone, a run goes on", "?mock=1&open=t_w2", ".m-cmp", ".m-cmp .in", "button"],
  ["desktop", "?mock=rail&open=t_triage", ".cmp", "#composer", "button"],
]) section(`V0.composer-corner ${front}`, async ({ evaluate, waitFor, settle, navigate, openScreen }) => {
  const phone = front !== "desktop", running = front.includes("run");
  if (phone) await openScreen({ url }, 390, 844);
  else await navigate(`${origin}/${url}`, "!!document.querySelector('#composer')");
  for (const [lines, text] of running ? [["empty", ""]] : [["one line", "Ship it"], ["four lines", "One\nTwo\nThree\nFour"]]) {
    await evaluate(`(() => { const el = document.querySelector('${field}'); el.value = ${JSON.stringify(text)}; el.dispatchEvent(new Event('input', { bubbles: true })); })()`);
    if (running) await waitFor(`document.querySelector('.m-send')?.getAttribute('aria-label') === 'Stop the run'`, { what: "Stop in Send's place" });
    else await waitFor(`!document.querySelector('${phone ? ".m-send" : ".cmp .btn.p"}').disabled`, { what: "Send enabled" });
    await settle();
    const got = await evaluate(CORNER_GAPS(box, buttons));
    const ctx = `V0.composer-corner ${front}, ${lines}`;
    check(got.length >= 60 * (phone ? 2 : 1), `${ctx}: only ${got.length} buttons measured`);
    // The phone's margin is the same all the way round (V0.composer-corner); the desktop's 8 px only never shrinks below half.
    const bad = got.filter((g) => (phone ? g.side < 3.5 || (lines !== "four lines" && g.top > g.side + 0.5) || g.min < g.side - 0.5 || g.corner > g.side + 0.5 : g.min < 4));
    check(bad.length === 0, `${ctx}: ${bad.length} of ${got.length} buttons do not keep their margin in the field's corner (${JSON.stringify(bad.slice(0, 3))})`);
  }
});

section('V0.29', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  const typeIn = (v) => evaluate(`(() => { const el = document.querySelector('.m-cmp .in'); el.value = ${JSON.stringify(v)}; el.dispatchEvent(new Event('input', { bubbles: true })); })()`);
  await openScreen({ url: "?mock=rail&open=t_triage" }, 390, 844);
  await typeIn("half a sentence");
  await waitFor(`localStorage.getItem('fyr.draft.t_triage') === 'half a sentence'`, { soft: true });
  await openScreen({ url: "?mock=rail&open=t_triage" }, 390, 844);
  const v = await evaluate(`document.querySelector('.m-cmp .in')?.value ?? ''`);
  check(v === "half a sentence", `V0.29 draft: lost after a reload ("${v}")`);
  await typeIn("");
  await waitFor(`localStorage.getItem('fyr.draft.t_triage') === null`, { soft: true });
} catch (e) {
  failures.push(`V0.29 draft: ${e.message}`);
}
});

// V0.128 (supersedes V0.49, V0.57): a message typed on the View tab is an ordinary send; the thread then shows the
// Conversation tab, scrolled to the end where the new message is. Phone and desktop.
for (const [name, w, h, mobile, field, button, tabs] of [
  ["phone", 390, 844, true, ".m-cmp .in", ".m-send[aria-label=Send]", ".m-tabs button"],
  ["desktop", 1280, 800, false, ".th #composer", ".th .btn.p[title^=Send]", ".th .tabs [role=tab]"],
]) section(`V0.128 ${name}`, async ({ evaluate, waitFor, settle, navigate, openScreen }) => {
  try {
    if (mobile) await openScreen({ url: "?mock=1&open=t_view" }, w, h);
    else await navigate(`${origin}/?mock=1&open=t_view`, "!!document.querySelector('.th #composer')");
    const onTab = `[...document.querySelectorAll('${tabs}')].find((x) => x.classList.contains('on'))?.textContent.trim()`;
    check((await evaluate(onTab)) === "View", `V0.128 ${name}: the thread did not open on View`);
    await evaluate(`(() => { const el = document.querySelector('${field}'); el.focus(); el.value = 'Can you also check iPad?'; el.dispatchEvent(new Event('input', { bubbles: true })); })()`);
    await waitFor(`!document.querySelector('${button}')?.disabled`, { what: "Send enabled" });
    await evaluate(`document.querySelector('${button}').click()`);
    await waitFor(`${onTab} === 'Conversation' && [...document.querySelectorAll('.convo .you')].some((y) => y.textContent.includes('Can you also check iPad?'))`, { soft: true });
    await settle();
    const r = await evaluate(`(() => {
      const c = document.querySelector('.convo'), you = [...document.querySelectorAll('.convo .you')].filter((y) => y.textContent.includes('Can you also check iPad?'));
      const m = you[0]?.getBoundingClientRect(), b = c?.getBoundingClientRect();
      return { tab: ${onTab}, mine: you.length, vtag: you.some((y) => y.classList.contains('vmsg')),
        atEnd: c ? c.scrollHeight - c.scrollTop - c.clientHeight < 24 : false, visible: !!m && !!b && m.top >= b.top - 0.5 && m.bottom <= b.bottom + 0.5,
        field: document.querySelector('${field}')?.value ?? null };
    })()`);
    check(r.tab === "Conversation", `V0.128 ${name}: after a send on the View tab the ${r.tab} tab is shown, not Conversation`);
    check(r.mine === 1 && !r.vtag, `V0.128 ${name}: the message is not one ordinary message in the conversation ${JSON.stringify(r)}`);
    check(r.atEnd && r.visible, `V0.128 ${name}: the conversation is not scrolled to the new message ${JSON.stringify(r)}`);
    check(r.field === "", `V0.128 ${name}: the field kept the text ${JSON.stringify(r)}`);
  } catch (e) {
    failures.push(`V0.128 ${name}: ${e.message}`);
  }
});

// V0.scroll-to-bottom: scrolled up in a conversation, a round arrow sits inside its bottom right corner and takes
// you back to the end; at the end it is gone. Desktop and phone.
for (const [name, w, h, mobile, tabs] of [
  ["phone", 390, 844, true, ".m-tabs button"],
  ["desktop", 1280, 800, false, ".th .tabs [role=tab]"],
]) section(`V0.scroll-to-bottom ${name}`, async ({ evaluate, waitFor, settle, navigate, openScreen, shot }) => {
  try {
    if (mobile) await openScreen({ url: "?mock=1&open=t_view" }, w, h);
    else await navigate(`${origin}/?mock=1&open=t_view`, "!!document.querySelector('.th #composer')");
    await evaluate(`[...document.querySelectorAll('${tabs}')].find((x) => x.textContent.trim() === 'Conversation')?.click()`);
    await waitFor("!!document.querySelector('.convo .convo-in')", { what: "the conversation" });
    // Make it taller than its box whatever the mock holds, then scroll to the top.
    await evaluate(`(() => { const c = document.querySelector('.convo'), pad = document.createElement('div'); pad.style.height = '3000px'; c.querySelector('.convo-in').prepend(pad); c.scrollTop = 0; c.dispatchEvent(new Event('scroll')); })()`);
    await waitFor("!!document.querySelector('.convo .cv-endb')", { what: "the arrow" });
    await settle();
    const r = await evaluate(`(() => {
      const c = document.querySelector('.convo').getBoundingClientRect(), b = document.querySelector('.cv-endb').getBoundingClientRect();
      return { inside: b.left >= c.left && b.right <= c.right && b.top >= c.top && b.bottom <= c.bottom, right: c.right - b.right, bottom: c.bottom - b.bottom, w: b.width };
    })()`);
    check(r.inside && r.right < 40 && r.bottom < 40, `V0.scroll-to-bottom ${name}: the arrow is not in the bottom right corner ${JSON.stringify(r)}`);
    check(r.w >= (mobile ? 44 : 32), `V0.scroll-to-bottom ${name}: the arrow is ${r.w} px wide`);
    await shot(`scroll-to-bottom-${name}.png`);
    await evaluate("document.querySelector('.cv-endb').click()");
    await waitFor("(() => { const c = document.querySelector('.convo'); return c.scrollHeight - c.scrollTop - c.clientHeight < 24 && !document.querySelector('.cv-endb'); })()", { what: "the end, without the arrow" });
  } catch (e) {
    failures.push(`V0.scroll-to-bottom ${name}: ${e.message}`);
  }
});

// V0.conversation-jumps: scrolled up in a long conversation, a bar beside the end arrow jumps to the owner's previous
// and next message and to the next card that waits for him; a jump lands with the target in view and marked, and the
// work stays folded. Messages that arrive meanwhile are counted on the arrow ("3 new"). Desktop and phone, nothing
// wider than the screen; on the desktop [ ] and w do the same.
for (const [name, w, h, mobile, tabs] of [
  ["phone", 390, 844, true, ".m-tabs button"],
  ["desktop", 1280, 800, false, ".th .tabs [role=tab]"],
]) section(`V0.conversation-jumps ${name}`, async ({ evaluate, waitFor, settle, navigate, openScreen, shot, key }) => {
  const url = "?mock=rail&jumps=1&open=t_jumps";
  try {
    if (mobile) await openScreen({ url }, w, h);
    else await navigate(`${origin}/${url}`, "!!document.querySelector('.th #composer')");
    await evaluate(`[...document.querySelectorAll('${tabs}')].find((x) => x.textContent.trim() === 'Conversation')?.click()`);
    await waitFor("document.querySelectorAll('.convo [data-stop=own]').length === 6 && !!document.querySelector('.convo [data-stop=needs]')", { what: "the long conversation" });
    await settle();
    check(!(await evaluate("!!document.querySelector('.cv-jb')")), `V0.conversation-jumps ${name}: the bar shows at the end`);
    const top = async () => {
      await evaluate(`(() => { const c = document.querySelector('.convo'); c.scrollTop = 0; c.dispatchEvent(new Event('scroll')); })()`);
      await waitFor("!!document.querySelector('.cv-jb .cv-jp')", { what: "the jump bar" });
      await settle();
    };
    // The marked stop: which one (its place among the stops of its kind), whether it stands in view, and the folds.
    // The mark is brief (1.6 s, conversation-ui.tsx), shorter than a poll can take on a loaded runner, so the page
    // records the stop that gains it (watchHit, armed before the press) and the wait reads that record, not the
    // class, which may already be gone (V0.jump-mark-recorded).
    const watchHit = () => evaluate(`(() => {
      window.__cvHitObs?.disconnect();
      window.__cvHit = null;
      const gained = (x) => x.nodeType === 1 && x.classList.contains('cv-hit');
      const o = new MutationObserver((ms) => { for (const m of ms) {
        if (m.type === 'attributes' && gained(m.target) && !/\\bcv-hit\\b/.test(m.oldValue ?? '')) window.__cvHit = m.target;
        for (const n of m.addedNodes ?? []) { if (gained(n)) window.__cvHit = n; n.querySelectorAll?.('.cv-hit').forEach((x) => { window.__cvHit = x; }); }
      } });
      o.observe(document.querySelector('.convo'), { subtree: true, childList: true, attributes: true, attributeFilter: ['class'], attributeOldValue: true });
      window.__cvHitObs = o;
      return true;
    })()`);
    const landed = (kind) => `(() => {
      const c = document.querySelector('.convo'), b = c.getBoundingClientRect(), x = window.__cvHit;
      if (!x || !x.isConnected || x.dataset.stop !== '${kind}') return null;
      const r = x.getBoundingClientRect();
      return { at: [...c.querySelectorAll('[data-stop=${kind}]')].indexOf(x), inView: r.top >= b.top - 1 && r.top < b.bottom - 20, folds: c.querySelectorAll('.foldw').length, open: c.querySelectorAll('.foldw.open').length };
    })()`;
    const jumpTo = async (press, kind, at, what) => {
      await watchHit();
      await press();
      // The run asks for reduced motion, so the jump is instant. The wait returns what it saw, in one read.
      const r = await waitFor(`(() => { const r = ${landed(kind)}; return !!r && r.at === ${at} && r.inView && r; })()`, { what });
      check(r.folds > 0 && r.open === 0, `V0.conversation-jumps ${name}: ${what}: a fold opened ${JSON.stringify(r)}`);
    };
    await top();
    const bar = await evaluate(`(() => {
      const c = document.querySelector('.convo').getBoundingClientRect(), b = document.querySelector('.cv-jb').getBoundingClientRect();
      // The controls: the card jump, the pair (its two halves), the arrow.
      const sizes = [...document.querySelectorAll('.cv-jb > *, .cv-jo')].map((x) => { const r = x.getBoundingClientRect(); return [Math.round(r.width), Math.round(r.height)]; });
      return { inside: b.left >= c.left && b.right <= c.right && b.bottom <= c.bottom, sizes, needs: !!document.querySelector('.cv-jn'), wide: document.documentElement.scrollWidth > innerWidth || document.querySelector('.convo').scrollWidth > document.querySelector('.convo').clientWidth };
    })()`);
    check(bar.inside && !bar.wide, `V0.conversation-jumps ${name}: the bar is not inside the conversation, or something is wider than the screen ${JSON.stringify(bar)}`);
    check(bar.needs, `V0.conversation-jumps ${name}: no jump to the card that waits ${JSON.stringify(bar)}`);
    check(bar.sizes.length === 5 && bar.sizes.every(([bw, bh]) => bw >= (mobile ? 44 : 36) && bh >= (mobile ? 42 : 34)), `V0.conversation-jumps ${name}: a control is too small ${JSON.stringify(bar.sizes)}`);
    // From the very top the first message is just below the landing line: next goes to it, then to the second.
    await jumpTo(() => evaluate("document.querySelectorAll('.cv-jo')[1].click()"), "own", 0, "next message");
    await jumpTo(() => evaluate("document.querySelectorAll('.cv-jo')[1].click()"), "own", 1, "next message again");
    await jumpTo(() => evaluate("document.querySelectorAll('.cv-jo')[0].click()"), "own", 0, "previous message");
    await jumpTo(() => evaluate("document.querySelector('.cv-jn').click()"), "needs", 0, "the card that waits");
    await shot(`conversation-jumps-${name}.png`);
    // Three messages arrive while the owner reads further up: the view stays, the arrow counts them.
    const y = await evaluate("document.querySelector('.convo').scrollTop");
    await evaluate("['One more thing.', 'And another.', 'Done.'].forEach((t) => window.__fyrMockSay('t_jumps', t))");
    await waitFor("document.querySelector('.cv-endb .cv-new')?.textContent === '3 new'", { what: "3 new on the arrow" });
    await settle();
    const after = await evaluate(`(() => { const c = document.querySelector('.convo').getBoundingClientRect(), b = document.querySelector('.cv-endb').getBoundingClientRect(); return { y: document.querySelector('.convo').scrollTop, inside: b.left >= c.left && b.right <= c.right, wide: document.documentElement.scrollWidth > innerWidth, label: document.querySelector('.cv-endb').getAttribute('aria-label') }; })()`);
    check(Math.abs(after.y - y) < 2, `V0.conversation-jumps ${name}: the view moved from ${y} to ${after.y} when messages arrived`);
    check(after.inside && !after.wide && /3 new/.test(after.label), `V0.conversation-jumps ${name}: the arrow with its count ${JSON.stringify(after)}`);
    await shot(`conversation-jumps-new-${name}.png`);
    await evaluate("document.querySelector('.cv-endb').click()");
    await waitFor("(() => { const c = document.querySelector('.convo'); return c.scrollHeight - c.scrollTop - c.clientHeight < 24 && !document.querySelector('.cv-endb'); })()", { what: "the end, without the bar" });
    if (!mobile) {
      // The keys, from the top: ] the first message, ] the second, [ the first, w the card.
      await top();
      await evaluate("document.activeElement?.blur()");
      await jumpTo(() => key("]", "BracketRight"), "own", 0, "] next message");
      await jumpTo(() => key("]", "BracketRight"), "own", 1, "] next message again");
      await jumpTo(() => key("[", "BracketLeft"), "own", 0, "[ previous message");
      await jumpTo(() => key("w", "KeyW"), "needs", 0, "w the card that waits");
    }
  } catch (e) {
    failures.push(`V0.conversation-jumps ${name}: ${e.message}`);
  }
});

// V0.79: on the phone, `/` at the start of the composer lists the commands above it, inside the screen, rows 44 px
// tall; a tap fills `/name ` and the argument hint shows above the field.
section('V0.79', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  const typeIn = (v) => evaluate(`(() => { const el = document.querySelector('.m-cmp .in'); el.focus(); el.value = ${JSON.stringify(v)}; el.dispatchEvent(new Event('input', { bubbles: true })); })()`);
  await openScreen({ url: "?mock=rail&open=t_triage" }, 360, 640);
  await typeIn("/re");
  await waitFor(`document.querySelectorAll('.slash.m .slash-i').length > 0`, { what: "the / list" });
  await settle();
  const r = await evaluate(`(() => {
    const l = document.querySelector('.slash.m').getBoundingClientRect();
    const c = document.querySelector('.m-cmp').getBoundingClientRect();
    const rows = [...document.querySelectorAll('.slash.m .slash-i')];
    return { top: l.top, bottom: l.bottom, left: l.left, right: l.right, cmp: c.top, vw: innerWidth, vh: innerHeight,
      names: rows.map((x) => x.querySelector('.slash-n').textContent), minH: Math.min(...rows.map((x) => x.getBoundingClientRect().height)),
      wide: document.documentElement.scrollWidth > innerWidth };
  })()`);
  check(r.names[0] === "/research" && r.names.includes("/review") && r.names.includes("/security-review"), `V0.79 phone: the list for "/re" is ${JSON.stringify(r.names)}`);
  check(r.top >= 0 && r.left >= 0 && r.right <= r.vw + 0.5 && r.bottom <= r.cmp + 0.5 && !r.wide, `V0.79 phone: the list is not inside the screen above the composer ${JSON.stringify(r)}`);
  check(r.minH >= 44, `V0.79 phone: a row is ${r.minH} px tall`);
  await tapCenter(".slash.m .slash-i", "document.querySelector('.m-cmp .in').value === '/research '");
  const h = await evaluate(`({ list: !!document.querySelector('.slash.m'), hint: document.querySelector('.slash-hint')?.textContent ?? '' })`);
  check(!h.list && /\/research\s+<question>/.test(h.hint), `V0.79 phone: after the tap the list stays or the hint is "${h.hint}"`);
  await typeIn("");
} catch (e) {
  failures.push(`V0.79 phone / list: ${e.message}`);
}
});

// V0.new-thread-skills: on the phone's New thread, the Skills tile opens the list of every command without a `/` typed:
// inside the screen, rows 44 px tall, the tile 44 px or more; a tap puts `/name ` before what was typed.
section('V0.new-thread-skills', async (h) => {
  const { evaluate, settle, tapCenter, openScreen, shot } = h;
try {
  await openScreen({ url: "?mock=rail&new", ready: "!!document.querySelector('.m-new .m-capb.skills')" }, 360, 640);
  await evaluate(`(() => { const el = document.querySelector('.m-new .m-ta'); el.value = 'fix the login bug'; el.dispatchEvent(new Event('input', { bubbles: true })); el.blur(); })()`);
  const tile = await evaluate(`(() => { const b = document.querySelector('.m-new .m-capb.skills').getBoundingClientRect(); return { h: b.height, right: b.right, vw: innerWidth, text: document.querySelector('.m-new .m-capb.skills').textContent }; })()`);
  check(tile.h >= 44 && tile.right <= tile.vw + 0.5 && /Skills/.test(tile.text), `V0.new-thread-skills: the tile ${JSON.stringify(tile)}`);
  await tapCenter(".m-new .m-capb.skills", "document.querySelectorAll('.m-new .slash.m .slash-i').length > 8");
  await settle();
  await shot("new-thread-skills.png");
  const r = await evaluate(`(() => {
    const l = document.querySelector('.m-new .slash.m').getBoundingClientRect();
    const rows = [...document.querySelectorAll('.m-new .slash.m .slash-i')];
    return { top: l.top, left: l.left, right: l.right, vw: innerWidth, n: rows.length, focused: document.activeElement?.tagName,
      minH: Math.min(...rows.map((x) => x.getBoundingClientRect().height)), wide: document.documentElement.scrollWidth > innerWidth,
      names: rows.map((x) => x.querySelector('.slash-n').textContent) };
  })()`);
  check(r.top >= 0 && r.left >= 0 && r.right <= r.vw + 0.5 && !r.wide && r.minH >= 44, `V0.new-thread-skills: the list is out of the screen or its rows small ${JSON.stringify(r)}`);
  check(r.focused !== "TEXTAREA", `V0.new-thread-skills: the tile focused the prompt (the keyboard would cover the list)`);
  check(r.names.includes("/review"), `V0.new-thread-skills: the list ${JSON.stringify(r.names)}`);
  const nth = `.m-new .slash.m .slash-i:nth-child(${r.names.indexOf("/review") + 1})`;
  await evaluate(`document.querySelector('${nth}').scrollIntoView({ block: 'nearest' })`);
  await settle();
  await tapCenter(nth, "document.querySelector('.m-new .m-ta').value === '/review fix the login bug'");
  const after = await evaluate(`({ list: !!document.querySelector('.m-new .slash.m'), v: document.querySelector('.m-new .m-ta').value })`);
  check(!after.list && after.v === "/review fix the login bug", `V0.new-thread-skills: after the tap ${JSON.stringify(after)}`);
} catch (e) {
  failures.push(`V0.new-thread-skills: ${e.message}`);
}
});

// V0.143: an agent that does not respond says so above the composer, since when and why, with Restart; the same
// line on desktop and phone (one component), the button inside the screen and 44 px tall on the phone.
for (const [front, w, h] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.143 ${front}`, async ({ send, evaluate, navigate, openScreen }) => {
try {
  const row = front === "phone" ? ".m-app .m-status.stuck" : ".th .sys.live.stuck";
  if (front === "desktop") {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&open=t_stuck`, `!!document.querySelector('${row}')`);
  } else await openScreen({ url: "?mock=rail&open=t_stuck", ready: `!!document.querySelector('${row}')` }, w, h);
  const r = await evaluate(`(() => {
    const el = document.querySelector('${row}'), btn = el?.querySelector('button'), b = btn?.getBoundingClientRect(), e = el?.getBoundingClientRect();
    return { text: el?.querySelector('.ell')?.textContent ?? '', btn: btn?.textContent ?? '', disabled: !!btn?.disabled, spin: !!el?.querySelector('.spin'),
      box: b ? { left: b.left, right: b.right, top: b.top, bottom: b.bottom, h: b.height } : null, row: e ? { right: e.right } : null, vw: innerWidth, vh: innerHeight };
  })()`);
  check(/^Not responding since \d\d:\d\d · it did not take a message/.test(r.text), `V0.143 ${front}: the status line says "${r.text}"`);
  check(r.btn === "Restart agent" && !r.disabled && !r.spin, `V0.143 ${front}: no enabled Restart, or it still spins (${JSON.stringify(r)})`);
  check(!!r.box && r.box.left >= 0 && r.box.right <= r.vw + 0.5 && r.box.bottom <= r.vh + 0.5 && r.row.right <= r.vw + 0.5, `V0.143 ${front}: Restart or its line is out of the screen ${JSON.stringify(r)}`);
  if (front === "phone") check(r.box.h >= 44, `V0.143 phone: Restart is ${r.box.h} px tall, under 44`);
} catch (e) {
  failures.push(`V0.143 ${front}: ${e.message}`);
}
});

// V0.small-surfaces-align: buttons and chips that sit side by side on one line share their height and corner radius,
// on desktop and phone, and the phone's own Merge button in an inbox row is a tap target (40 px or more).
const SIBLINGS = `(() => {
  const bad = [];
  for (const el of document.querySelectorAll('body *')) {
    if (!/flex|grid/.test(getComputedStyle(el).display)) continue;
    const kids = [...el.children].filter((c) => { const s = getComputedStyle(c), r = c.getBoundingClientRect();
      return r.width && r.height <= 56 && (c.tagName === 'BUTTON' || /ui-btn|\\bbtn\\b|chip|ui-badge/.test(c.className || '')) && (s.borderTopWidth !== '0px' || s.backgroundColor !== 'rgba(0, 0, 0, 0)' || s.backgroundImage !== 'none'); });
    const lines = {};
    for (const k of kids) { const r = k.getBoundingClientRect(); (lines[Math.round((r.top + r.bottom) / 12)] ??= []).push(k); }
    for (const g of Object.values(lines)) {
      if (g.length < 2) continue;
      const hs = g.map((k) => Math.round(k.getBoundingClientRect().height)), rs = g.map((k) => getComputedStyle(k).borderTopLeftRadius);
      if (new Set(hs).size > 1 || new Set(rs).size > 1) bad.push(g.map((k, i) => k.textContent.trim().slice(0, 16) + ' ' + hs[i] + 'px r' + rs[i]).join(' | '));
    }
  }
  return bad;
})()`;
for (const [front, w, h] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.small-surfaces-align ${front}`, async ({ send, evaluate, navigate, openScreen }) => {
  for (const [url, ready] of [["?mock=1&open=t_ask", ".ask, .m-ask"], ["?mock=1", ".rneed"], ["?mock=1&open=t_done&tab=changes", ".chc, .ui-card"]]) {
    try {
      if (front === "desktop") {
        await send("Emulation.setTouchEmulationEnabled", { enabled: false });
        await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
        await navigate(`${origin}/${url}`, `!!document.querySelector('${ready}')`);
      } else await openScreen({ url, ready: `!!document.querySelector('${ready}')` }, w, h);
      const bad = await evaluate(SIBLINGS);
      check(!bad.length, `V0.small-surfaces-align ${front} ${url}: buttons on one line differ in height or radius: ${bad.join(' ; ')}`);
      if (front === "phone" && url === "?mock=1") {
        const hs = await evaluate(`[...document.querySelectorAll('.rneed .btn')].map((b) => b.getBoundingClientRect().height)`);
        check(hs.length > 0 && hs.every((x) => x >= 40), `V0.small-surfaces-align phone: the row's Merge button is ${JSON.stringify(hs)} px tall, under 40`);
      }
    } catch (e) {
      failures.push(`V0.small-surfaces-align ${front} ${url}: ${e.message}`);
    }
  }
});

// V0.header-one-block (#60): the thread header is the title (two lines at most), one row of chips and the tabs, on
// desktop and phone.
// The desktop runs at the owner's window from #60 (1259 × 676), with a long title.
for (const [front, w, h] of [["desktop", 1259, 676], ["phone", 390, 844]]) section(`V0.header-one-block ${front}`, async ({ send, evaluate, navigate, openScreen, shot }) => {
try {
  const head = front === "phone" ? ".m-tth" : ".th .thh";
  const ready = `!!document.querySelector('${head}')`;
  if (front === "desktop") {
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&longtitle=1&open=t_longtitle`, ready);
  } else await openScreen({ url: "?mock=rail&longtitle=1&open=t_longtitle", ready }, w, h);
  const r = await evaluate(`(() => {
    const hd = document.querySelector('${head}'), box = (e) => e?.getBoundingClientRect();
    const tt = document.querySelector('${front === "phone" ? ".m-tt" : ".th .tt"}'), lh = parseFloat(getComputedStyle(tt).lineHeight);
    return { h: box(hd).height,
      lines: Math.round((tt.clientHeight - parseFloat(getComputedStyle(tt).paddingTop) - parseFloat(getComputedStyle(tt).paddingBottom)) / lh), full: tt.scrollHeight > tt.clientHeight,
      lefts: ${front === "phone" ? "[]" : "['.th .tt', '.th .chips', '.th .tabs'].map((s) => Math.round(box(document.querySelector(s)).left))"} };
  })()`);
  check(r.lines <= 2 && r.full, `V0.header-one-block ${front}: the long title shows ${r.lines} lines (clamped: ${r.full})`);
  // desktop: 14 padding + 2 × 26 title + 12 + 24 chips + 12 + 34 tabs + 1 border; phone: the header as V0.17 measures it, without a line under the chips
  const most = front === "phone" ? 200 : 149;
  check(r.h <= most + 0.5, `V0.header-one-block ${front}: the header is ${r.h.toFixed(1)} px tall, over ${most}`);
  if (front === "desktop") check(new Set(r.lefts).size === 1, `V0.header-one-block desktop: the title, chips and tabs do not share a left edge ${JSON.stringify(r.lefts)}`);
  await shot(`header-one-block-${front}.png`);
} catch (e) {
  failures.push(`V0.header-one-block ${front}: ${e.message}`);
}
});

// V0.header-meters-narrow: on a narrow desktop window (half a screen) the header's meters fold, so the title keeps its
// room and Pin, Snooze, Settle and ⋯ stay inside the header; a wide window keeps the labelled meters. t_w2 has meters and a heavy-job chip.
section("V0.header-meters-narrow", async ({ send, evaluate, navigate, waitFor, frames }) => {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=1&open=t_w2`, "!!document.querySelector('.thh .tmenu-b') && !!document.querySelector('.thh .tlm')");
  for (const w of [1280, 1100, 1000, 900, 780]) {
    try {
      if (w !== 1280) {
        await send("Emulation.setDeviceMetricsOverride", { width: w, height: 800, deviceScaleFactor: 1, mobile: false });
        await waitFor(`innerWidth === ${w}`, { what: `window width ${w}` });
        await frames();
      }
      const r = await evaluate(`(() => {
        const hd = document.querySelector('.thh').getBoundingClientRect(), pad = parseFloat(getComputedStyle(document.querySelector('.thh')).paddingRight);
        const out = [...document.querySelectorAll('.thh .tr > *, .thh .acts > *')].filter((e) => e.getBoundingClientRect().right > hd.right - pad + 0.5).map((e) => e.className || e.tagName);
        return { thh: Math.round(hd.width), tt: Math.round(document.querySelector('.thh .tt').getBoundingClientRect().width), out, labels: [...document.querySelectorAll('.thh .tlm small')].filter((e) => e.offsetWidth > 0).length, vw: innerWidth,
          sameLine: document.querySelector('.thh .tt').getBoundingClientRect().top === document.querySelector('.thh .acts').getBoundingClientRect().top };
      })()`);
      check(!r.out.length, `V0.header-meters-narrow ${w}: leaves the header: ${JSON.stringify(r.out)}`);
      check(r.tt >= 160, `V0.header-meters-narrow ${w}: the meters squeeze the title to ${r.tt} px (header ${r.thh} px)`);
      if (w === 1280) check(r.labels === 2, `V0.header-meters-narrow ${w}: the meters lost their labels (${r.labels})`);
      // V0.header-title-row: a short title keeps its line beside the buttons in a narrow header too.
      check(r.sameLine, `V0.header-title-row ${w}: the short title left the buttons' line (header ${r.thh} px)`);
    } catch (e) {
      failures.push(`V0.header-meters-narrow ${w}: ${e.message}`);
    }
  }
  // V0.header-title-row: a long title in a header of 640 px or less (a half-screen window) gets its own line, the whole width,
  // and the buttons go under it; in a wide header it stays beside them. t_w3 has a long title.
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=1&open=t_w3`, "!!document.querySelector('.thh .tmenu-b') && /Migrate/.test(document.querySelector('.thh .tt')?.textContent ?? '')");
  for (const w of [1280, 1000, 780]) {
    try {
      if (w !== 1280) {
        await send("Emulation.setDeviceMetricsOverride", { width: w, height: 800, deviceScaleFactor: 1, mobile: false });
        await waitFor(`innerWidth === ${w}`, { what: `window width ${w}` });
        await frames();
      }
      const r = await evaluate(`(() => {
        const h = document.querySelector('.thh'), cs = getComputedStyle(h), tt = h.querySelector('.tt').getBoundingClientRect(), acts = h.querySelector('.acts').getBoundingClientRect();
        return { thh: Math.round(h.getBoundingClientRect().width), inner: Math.round(h.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight)), tt: Math.round(tt.width), below: acts.top >= tt.bottom - 0.5 };
      })()`);
      if (w === 780) check(r.inner <= 640, `V0.header-title-row 780: the header is ${r.inner} px inside, so this run tests no narrow header`);
      if (r.inner <= 640) check(r.below && r.tt >= r.inner - 1, `V0.header-title-row ${w}: the long title does not have its own line ${JSON.stringify(r)}`);
      else check(!r.below, `V0.header-title-row ${w}: a wide header moved the buttons under the title ${JSON.stringify(r)}`);
    } catch (e) {
      failures.push(`V0.header-title-row ${w}: ${e.message}`);
    }
  }
});

// V0.187: an entry of the conversation clips what leaves its box (content-visibility, V0.41's list work), so a message's
// Copy has to lie inside its entry to be seen. On the desktop it shows on hover, under the message.
section("V0.187 message copy", async ({ send, evaluate, waitFor, navigate }) => {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail&runs=1&open=t_run`, "!!document.querySelector('.msgw>.msgcp')");
  // Headless Chrome reports (hover: none), so the desktop's rules are in force only once the touch ones are gone.
  const at = await evaluate(`(() => {
    const dropHoverNone = (list) => {
      for (let i = list.cssRules.length - 1; i >= 0; i--) {
        const rule = list.cssRules[i];
        if (rule instanceof CSSMediaRule && /hover:\\s*none/.test(rule.conditionText)) list.deleteRule(i);
        else if (rule.cssRules) dropHoverNone(rule);
      }
    };
    for (const sheet of document.styleSheets) dropHoverNone(sheet);
    const w = [...document.querySelectorAll('.msgw')].filter((m) => m.querySelector(':scope>.msgcp')).pop();
    w.scrollIntoView({ block: "center" });
    const b = w.getBoundingClientRect();
    return { x: b.left + b.width / 2, y: b.top + b.height / 2 };
  })()`);
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: at.x, y: at.y });
  // The hover fades Copy in: wait until it is fully shown, not a fixed time.
  await waitFor(`getComputedStyle([...document.querySelectorAll('.msgw')].filter((m) => m.querySelector(':scope>.msgcp')).pop().querySelector(':scope>.msgcp')).opacity === '1'`, { soft: true });
  const r = await evaluate(`(() => {
    const w = [...document.querySelectorAll('.msgw')].filter((m) => m.querySelector(':scope>.msgcp')).pop();
    const c = w.querySelector(':scope>.msgcp'), b = c.getBoundingClientRect(), e = c.closest('.convo-in>*').getBoundingClientRect(), m = w.getBoundingClientRect();
    return { opacity: getComputedStyle(c).opacity, inEntry: b.top >= e.top - 0.5 && b.bottom <= e.bottom + 0.5, under: b.top >= m.bottom - 0.5,
      hit: document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2) === c, gap: e.bottom - m.bottom };
  })()`);
  check(r.opacity === "1", `V0.187: Copy does not show on hover ${JSON.stringify(r)}`);
  check(r.inEntry && r.hit, `V0.187: the entry clips the message's Copy ${JSON.stringify(r)}`);
  check(r.under, `V0.187: Copy covers the message ${JSON.stringify(r)}`);
});

// V0.tooltips: a title shows in Fyr's own tooltip, not the browser's: held back while the pointer rests on it (and put
// back when it leaves), after a wait the first time and at once for the next, with its key as a key cap, inside the
// window and clear of its anchor, gone on a press; on keyboard focus too, and Escape closes it. A finger opens none.
section("V0.tooltips", async ({ send, evaluate, navigate, waitFor, key, tapCenter, openScreen }) => {
  // V0.calm-5x: desktop thread header holds 1 primary button (Settle) + ⋯ (More actions).
  await navigate(`${origin}/?mock=rail&open=t_mapperf`, "!!document.querySelector('.th [title*=\"(e)\"]') && !!document.querySelector('.th .tmenu-b[title=\"More actions\"]')");
  const at = (sel) => evaluate(`(() => { const e = document.querySelector(${JSON.stringify(sel)}); e.dataset.tipTest = ${JSON.stringify(sel)}; const b = e.getBoundingClientRect(); return { x: b.left + b.width / 2, y: b.top + b.height / 2 }; })()`);
  const TIP = `(() => { const t = document.querySelector('.ftip'); const b = t.getBoundingClientRect(); return { on: t.classList.contains('on'), words: t.querySelector('.ftip-t')?.textContent ?? '', keys: [...t.querySelectorAll('kbd')].map((k) => k.textContent), inView: b.left >= 0 && b.top >= 0 && b.right <= innerWidth && b.bottom <= innerHeight, box: [b.left, b.top, b.right, b.bottom] }; })()`;
  const settle = await at(".th [title*=\"(e)\"]");
  const more = await at(".th .tmenu-b[title=\"More actions\"]");
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: settle.x, y: settle.y });
  const first = await evaluate(`({ tip: ${TIP}, title: document.querySelector('[data-tip-test*="(e)"]').getAttribute('title') })`);
  check(!first.tip.on && first.title === null, `V0.tooltips: the first tooltip opened at once, or the browser's title stayed (${JSON.stringify(first)})`);
  const a = await waitFor(`(() => { const t = ${TIP}; return t.on && t; })()`, { soft: true, what: "the tooltip" });
  check(!!a && /^Settle now/.test(a.words) && a.keys.join() === "e" && a.inView, `V0.tooltips: the Settle tooltip is wrong (${JSON.stringify(a)})`);
  const anchorBox = await evaluate(`(() => { const b = document.querySelector('[data-tip-test*="(e)"]').getBoundingClientRect(); return [b.left, b.top, b.right, b.bottom]; })()`);
  check(!!a && (a.box[3] <= anchorBox[1] + 0.5 || a.box[1] >= anchorBox[3] - 0.5), `V0.tooltips: the tooltip covers its button (${JSON.stringify({ a, anchorBox })})`);
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: more.x, y: more.y });
  const b = await evaluate(`({ tip: ${TIP}, settleTitle: document.querySelector('[data-tip-test*="(e)"]').getAttribute('title') })`);
  check(b.tip.on && b.tip.words === "More actions" && /^Settle now/.test(b.settleTitle ?? ""), `V0.tooltips: the next tooltip did not open at once, or the last title did not come back (${JSON.stringify(b)})`);
  await send("Input.dispatchMouseEvent", { type: "mousePressed", x: more.x, y: more.y, button: "left", buttons: 1, clickCount: 1 });
  const pressed = await evaluate(TIP);
  await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: more.x, y: more.y, button: "left", buttons: 0, clickCount: 1 });
  check(!pressed.on, `V0.tooltips: a press does not close the tooltip (${JSON.stringify(pressed)})`);
  await key("Escape");
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: 640, y: 795 });
  await waitFor(`!document.querySelector('.ftip.on')`, { soft: true });
  // keyboard: Tab to the first element with a title; its tooltip opens, Escape closes it
  await navigate(`${origin}/?mock=rail&open=t_mapperf`, "!!document.querySelector('.th [title]')");
  let focused = null;
  for (let i = 0; i < 40 && !focused; i++) {
    await key("Tab");
    focused = await evaluate(`document.activeElement?.getAttribute('title') || null`);
  }
  const kt = focused ? await waitFor(`(() => { const t = ${TIP}; return t.on && t; })()`, { soft: true }) : null;
  check(!!kt && kt.on && focused.startsWith(kt.words), `V0.tooltips: keyboard focus shows no tooltip (${JSON.stringify({ focused, kt })})`);
  await key("Escape");
  check(!(await evaluate(TIP)).on, "V0.tooltips: Escape does not close the tooltip");
  // a finger: no tooltip
  await openScreen({ url: "?mock=rail", ready: "!!document.querySelector('.m-app [title]')" }, 390, 844);
  await evaluate(`document.querySelector('.m-app [title]').dataset.tipTouch = '1'`);
  await tapCenter("[data-tip-touch]", "true");
  await new Promise((r) => setTimeout(r, 700));
  check(!(await evaluate(TIP)).on, "V0.tooltips: a tap opened a tooltip");
});

// V0.149, V0.run-cards-in-conversation: a command the agent wants the owner to run is a Run card in the conversation,
// where the agent asked, and it scrolls with the messages; the same component on the desktop and the phone: the full command wraps (no sideways scroll), a Nix store path is shortened until pressed, the
// buttons are inside the screen and 44 px tall on the phone; a `! cmd` block in a message is a Copy-only card.
for (const [front, w, h] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.149 ${front}`, async ({ send, evaluate, navigate, openScreen, tapCenter, waitFor, shot }) => {
try {
  const url = "?mock=rail&runs=1&open=t_run";
  // V0.one-decision: the waiting request is one anchor line in the conversation (its card is in the dock), and the
  // agent's Copy-only block of the same command is folded to one line.
  const ready = "document.querySelectorAll('.convo-in .runc:not(.prose)').length === 1 && !!document.querySelector('.convo-in .runc-anchor') && !!document.querySelector('.runc-fold') && !!document.querySelector('.dockrun')";
  if (front === "desktop") {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/${url}`, `${ready}`);
  } else await openScreen({ url, ready }, w, h);
  await evaluate(`document.querySelector('.convo-in .runc-fold .ui-disc-btn')?.click()`);
  await waitFor(`!!document.querySelector('.convo-in .runc-fold .runc-cmd')`, { soft: true });
  const r = await evaluate(`(() => {
    const cards = [...document.querySelectorAll('.runc')];
    const cmds = [...document.querySelectorAll('.runc-cmd')];
    const btns = [...document.querySelectorAll('.runc-b button')].filter((b) => b.getBoundingClientRect().height > 0);
    const first = document.querySelector('.convo-in .runc-anchor');
    const fold = document.querySelector('.convo-in .runc-fold');
    return {
      vw: innerWidth, wide: document.documentElement.scrollWidth > innerWidth,
      sideways: cmds.filter((c) => c.scrollWidth > c.clientWidth + 1).length,
      outside: cards.filter((c) => { const b = c.getBoundingClientRect(); return b.width > 0 && (b.left < -0.5 || b.right > innerWidth + 0.5); }).length,
      minH: Math.min(...btns.map((b) => b.getBoundingClientRect().height)),
      title: first?.querySelector('b')?.textContent ?? '', why: first?.querySelector('.ell')?.textContent ?? '',
      anchorH: first?.getBoundingClientRect().height ?? 0,
      cmd: fold?.querySelector('.runc-cmd')?.textContent ?? '', labels: [...first.querySelectorAll('.runc-b button')].map((b) => b.textContent),
      docked: first?.querySelector('.runc-anchor-go')?.textContent ?? '',
      dock: (() => { const d = document.querySelector('.dockrun'); if (!d) return null; const b = d.getBoundingClientRect(), c = document.querySelector('#composer')?.getBoundingClientRect();
        return { why: d.querySelector('.q')?.textContent ?? '', cmd: d.querySelector('.runc-cmd')?.textContent ?? '', labels: [...d.querySelectorAll('.runc-b button')].map((x) => x.textContent),
          inside: b.left >= -0.5 && b.right <= innerWidth + 0.5 && b.bottom <= innerHeight + 0.5, aboveComposer: !c || b.bottom <= c.top + 0.5,
          minH: Math.min(...[...d.querySelectorAll('.runc-b button')].map((x) => x.getBoundingClientRect().height)),
          cmdClip: (() => { const k = d.querySelector('.runc-cmd'); return k.scrollHeight - k.clientHeight; })(),
          gaps: (() => { const ks = [...d.querySelector('.ab').children].map((x) => x.getBoundingClientRect()); return ks.slice(1).map((x, i) => Math.round(x.top - ks[i].bottom)); })() }; })(),
      second: [...document.querySelectorAll('.convo-in .runc:not(.prose)')][0]?.querySelector('.runc-res')?.textContent ?? '',
      prose: fold?.querySelector('.runc-cmd')?.textContent ?? '', proseBtns: [...document.querySelectorAll('.runc.prose button')].map((b) => b.textContent),
      foldLine: fold?.querySelector('.ui-disc-btn')?.textContent ?? '', foldH: fold?.querySelector('.ui-disc-btn')?.getBoundingClientRect().height ?? 0,
      header: [...document.querySelectorAll('.offb button')].map((b) => b.textContent),
      beforeMsg: !!(first.compareDocumentPosition(fold) & Node.DOCUMENT_POSITION_FOLLOWING),
      afterUser: !!(first.compareDocumentPosition(document.querySelector('.you')) & Node.DOCUMENT_POSITION_PRECEDING),
      innerScroll: [...document.querySelectorAll('.runc-out')].filter((o) => o.scrollHeight > o.clientHeight + 1 && getComputedStyle(o).overflowY !== 'visible').length,
      moves: (() => { const c = document.querySelector('.convo'), a = first.getBoundingClientRect().top, t = c.scrollTop; c.scrollTop = t > 40 ? t - 40 : t + 40; const m = first.getBoundingClientRect().top !== a; c.scrollTop = t; return m; })(),
    };
  })()`);
  check(r.afterUser && r.beforeMsg, `V0.run-cards-in-conversation ${front}: the card is not where the agent asked ${JSON.stringify(r)}`);
  check(r.moves && r.innerScroll === 0, `V0.run-cards-in-conversation ${front}: the card does not scroll with the messages, or its output scrolls by itself ${JSON.stringify(r)}`);
  check(!r.wide && r.sideways === 0 && r.outside === 0, `V0.149 ${front}: a command scrolls sideways or a card leaves the screen ${JSON.stringify(r)}`);
  check(r.title === "Run as root on desk" && r.why === "Mount the SD card and mint the badge onto it", `V0.149 ${front}: the card's title or why ${JSON.stringify(r)}`);
  check(r.cmd.includes("/nix/store/prc4…-nfc-mint") && r.cmd.startsWith("sudo /nix/store/prc4…-"), `V0.149 ${front}: the command is not shortened in the middle: ${r.cmd}`);
  // V0.next-step-dock, V0.one-decision: the waiting request's card is in the dock above the composer; the conversation
  // keeps one line that points there, not the command a second time.
  check(r.labels.length === 0 && r.docked === "Run card below ↓", `V0.one-decision ${front}: the waiting request's place in the conversation is not one anchor line ${JSON.stringify(r.labels)} "${r.docked}"`);
  if (front === "phone") check(r.anchorH >= 44 && r.foldH >= 44, `V0.one-decision phone: the anchor (${r.anchorH} px) or the folded command (${r.foldH} px) is under 44 px`);
  check(r.dock && r.dock.why === "Mount the SD card and mint the badge onto it" && r.dock.cmd === "udisksctl mount -b /dev/sdc1 …", `V0.next-step-dock ${front}: the dock ${JSON.stringify(r.dock)}`);
  check(r.dock && r.dock.labels.join("|") === "Run as root|Copy|Not now", `V0.next-step-dock ${front}: the dock's buttons are ${JSON.stringify(r.dock?.labels)}`);
  check(r.dock && r.dock.inside && r.dock.aboveComposer, `V0.next-step-dock ${front}: the dock leaves the screen or covers the composer ${JSON.stringify(r.dock)}`);
  // V0.dock-run-spacing: the dock's command is not clipped, and its rows (why, command, root line, buttons) do not touch
  check(r.dock && r.dock.cmdClip <= 1 && r.dock.gaps.every((g) => g >= 6), `V0.dock-run-spacing ${front}: the dock's command is clipped by ${r.dock?.cmdClip} px or its rows are ${JSON.stringify(r.dock?.gaps)} px apart`);
  if (front === "phone") check(r.dock && r.dock.minH >= 44, `V0.next-step-dock phone: a dock button is ${r.dock?.minH} px tall, under 44`);
  check(r.second.startsWith("Failed (exit 1)"), `V0.149 ${front}: the failed run says "${r.second}"`);
  check(r.prose.startsWith("sudo /nix/store/prc4…-") && r.proseBtns.length === 0 && /The same as the Run card below/.test(r.foldLine), `V0.one-decision ${front}: the Copy-only block of the waiting command is not folded ${JSON.stringify(r)}`);
  check(!r.header.some((x) => /Run/.test(x)), `V0.149 ${front}: a run request shows as a header button ${JSON.stringify(r.header)}`);
  if (front === "phone") check(r.minH >= 44, `V0.149 phone: a button is ${r.minH} px tall, under 44`);
  // V0.next-step-chips: the optional next steps are chips under the newest message, after the conversation's cards; an
  // optional command has no card until it runs, and its chip opens a short card with the whole command.
  const ch = await evaluate(`(() => {
    const c = [...document.querySelectorAll('.convo-in .nstep')];
    const last = document.querySelector('.convo-in .nsteps');
    return { paint: last ? getComputedStyle(last).contentVisibility : null, labels: c.map((b) => b.textContent.trim()), marks: c.map((b) => b.querySelectorAll('svg.ui-chev').length).join(), minH: Math.min(...c.map((b) => b.getBoundingClientRect().height)),
      clip: Math.max(...c.map((b) => { const r = document.createRange(); r.selectNodeContents(b); const t = r.getBoundingClientRect(), x = b.getBoundingClientRect(); return Math.max(x.top - t.top, t.bottom - x.bottom, b.scrollHeight - b.clientHeight); })), cards: document.querySelectorAll('.convo-in .runc:not(.prose)').length,
      afterMsg: !!last && !!(document.querySelector('.runc-fold').compareDocumentPosition(last) & Node.DOCUMENT_POSITION_FOLLOWING),
      outside: c.filter((b) => { const x = b.getBoundingClientRect(); return x.left < -0.5 || x.right > innerWidth + 0.5; }).length };
  })()`);
  check(ch.labels.join("|") === "Fix the badge build|Dry-run the minting against a copy of the badge database before the real run, and keep its log" && ch.marks === "0,1" && ch.afterMsg && ch.cards === 1 && ch.outside === 0, `V0.next-step-chips ${front}: the chips ${JSON.stringify(ch)}`);
  // V0.nstep-wrap: a long next step wraps inside its pill; the thread's one-line .chip rule cut its first and last lines
  check(ch.clip <= 1, `V0.nstep-wrap ${front}: a chip's text runs ${ch.clip} px outside its pill`);
  if (front === "phone") check(ch.minH >= 44, `V0.next-step-chips phone: a chip is ${ch.minH} px tall, under 44`);
  // V0.nstep-hover-clip: the row does not contain paint, so a chip's hover lift and shadow are not cut at its box
  check(ch.paint === "visible", `V0.nstep-hover-clip ${front}: the next-step row has content-visibility ${ch.paint}`);
  await evaluate("(() => { const b = [...document.querySelectorAll('.nstep.run')][0]; b.scrollIntoView({ block: 'center' }); b.click(); })()");
  await waitFor("!!document.querySelector('.nsteps .chiprun .runc-cmd')", { soft: true });
  const op = await evaluate(`(() => { const d = document.querySelector('.nsteps .chiprun'); return d ? { cmd: d.querySelector('.runc-cmd')?.textContent ?? '', labels: [...d.querySelectorAll('.runc-b button')].map((x) => x.textContent) } : null; })()`);
  check(op && op.cmd.startsWith("nix flake check\nnix run .#badges") && op.labels.join("|") === "Run|Copy|Not now", `V0.next-step-chips ${front}: the opened chip ${JSON.stringify(op)}`);
  await shot(`chips-${front}.png`);
  // V0.chiprun-squashed: the card stands at its content's height and the row's width; the dock card's max-height and side
  // margins squashed it to an empty bar
  const box = await evaluate(`(() => { const d = document.querySelector('.nsteps .chiprun'), b = d?.querySelector('.ab'); if (!d || !b) return null; const r = d.getBoundingClientRect(), last = d.querySelector('.runc-b').getBoundingClientRect(); return { h: Math.round(r.height), cut: Math.round(last.bottom - r.bottom), scroll: b.scrollHeight - b.clientHeight, inset: Math.round(r.left - d.parentElement.getBoundingClientRect().left) }; })()`);
  check(box && box.h > 80 && box.cut <= 0 && box.scroll <= 1 && box.inset === 0, `V0.chiprun-squashed ${front}: the opened chip's card is cut or inset: ${JSON.stringify(box)}`);
  await evaluate("document.querySelector('.nstep.run').click()");
  await shot(`runcard-${front}.png`);
  // A press on the command shows the full store path.
  await evaluate("(() => { const f = document.querySelector('.runc-fold'); f.open = true; f.querySelector('.runc-cmd').scrollIntoView({ block: 'center' }); })()");
  if (front === "phone") await tapCenter(".runc-fold .runc-cmd", "document.querySelector('.runc-fold .runc-cmd').textContent.includes('prc4lv5v5kppd7rgz3h2fh9wq3n4zj9y')");
  else await evaluate("document.querySelector('.runc-fold .runc-cmd').click()");
  const full = await evaluate("({ t: document.querySelector('.runc-fold .runc-cmd').textContent, side: document.querySelector('.runc-fold .runc-cmd').scrollWidth > document.querySelector('.runc-fold .runc-cmd').clientWidth + 1 })");
  check(full.t.includes("prc4lv5v5kppd7rgz3h2fh9wq3n4zj9y") && !full.side, `V0.149 ${front}: the press does not show the full command, or it scrolls ${JSON.stringify(full)}`);
  // V0.dock-cmd-scroll: pressing the dock's collapsed command opens .dock-full, which grows past 2 lines and scrolls.
  if (front === "phone") await tapCenter(".dockrun .runc-cmd", "!!document.querySelector('.dockrun .dock-full .runc-cmd')");
  else await evaluate("document.querySelector('.dockrun .runc-cmd').click()");
  await waitFor("!!document.querySelector('.dockrun .dock-full .runc-cmd')", { soft: true });
  const dockExp = await evaluate(`(() => {
    const k = document.querySelector('.dockrun .dock-full .runc-cmd');
    if (!k) return null;
    const cs = getComputedStyle(k);
    return { h: k.clientHeight, clip: k.scrollHeight - k.clientHeight, side: k.scrollWidth > k.clientWidth + 1, oy: cs.overflowY };
  })()`);
  check(dockExp && dockExp.h > 60 && dockExp.clip <= 1 && !dockExp.side && dockExp.oy === "auto", `V0.dock-cmd-scroll ${front}: expanded dock command is clipped or not scrollable ${JSON.stringify(dockExp)}`);
  // Run in the dock sends the press with the digest the card showed.
  await evaluate("document.querySelector('.dockrun .runc-b .btn.p').click()");
  const sent = await evaluate("(window.__fyrCommands || []).filter((c) => c.action === 'action.run').map((c) => c.args)");
  check(sent.length === 1 && sent[0].on === "thread" && sent[0].action === "run-1" && sent[0].digest === "d-run-1", `V0.149 ${front}: Run sent ${JSON.stringify(sent)}`);
  // V0.run-card-rerun: once run-1 succeeds, Run again moves out of the first slot and asks before re-running.
  await waitFor("!!document.querySelector('#runc-run-1.runc.ok')", { soft: true });
  const okCard = await evaluate(`(() => {
    const c = document.querySelector('#runc-run-1.runc.ok');
    if (!c) return null;
    const bs = [...c.querySelectorAll('.runc-b button')];
    return { labels: bs.map((b) => b.textContent), minH: Math.min(...bs.map((b) => b.getBoundingClientRect().height)) };
  })()`);
  check(okCard && okCard.labels.join("|") === "Copy|Close|Run again", `V0.run-card-rerun ${front}: succeeded card buttons ${JSON.stringify(okCard)}`);
  if (front === "phone") check(okCard && okCard.minH >= 44, `V0.run-card-rerun phone: button height ${okCard?.minH} < 44`);
  await evaluate("(() => { const b = [...document.querySelectorAll('#runc-run-1 .runc-b button')].find((x) => x.textContent === 'Run again'); b.scrollIntoView({ block: 'center' }); b.click(); })()");
  await waitFor("!!document.querySelector('.cfm')", { soft: true });
  const cfm = await evaluate(`(() => {
    const c = document.querySelector('.cfm');
    if (!c) return null;
    const runs = (window.__fyrCommands || []).filter((x) => x.action === 'action.run').length;
    return { title: c.querySelector('.cfm-t')?.textContent ?? '', runs };
  })()`);
  check(cfm && cfm.title === "Run again?" && cfm.runs === 1, `V0.run-card-rerun ${front}: single press must confirm without running ${JSON.stringify(cfm)}`);
  await evaluate("([...document.querySelectorAll('.cfm button')].find((b) => b.textContent.trim().startsWith('Cancel'))).click()");
  await waitFor("!document.querySelector('.cfm')", { soft: true });
  const afterCancel = await evaluate("(window.__fyrCommands || []).filter((c) => c.action === 'action.run').length");
  check(afterCancel === 1, `V0.run-card-rerun ${front}: Cancel sent a run (${afterCancel})`);
  await evaluate("(() => { const b = [...document.querySelectorAll('#runc-run-1 .runc-b button')].find((x) => x.textContent === 'Run again'); b.click(); })()");
  await waitFor("!!document.querySelector('.cfm')", { soft: true });
  await evaluate("document.querySelector('.cfm .btn.p, .cfm .m-bt.p').click()");
  await waitFor("!document.querySelector('.cfm')", { soft: true });
  const afterConfirm = await evaluate("(window.__fyrCommands || []).filter((c) => c.action === 'action.run').map((c) => c.args)");
  check(afterConfirm.length === 2 && afterConfirm[1].action === "run-1" && afterConfirm[1].digest === "d-run-1", `V0.run-card-rerun ${front}: confirm did not re-run ${JSON.stringify(afterConfirm)}`);
  // No polkit agent: Run as root is off and the card says why.
  if (front === "desktop") await navigate(`${origin}/${url}&rootprompt=no`, ready);
  else await openScreen({ url: `${url}&rootprompt=no`, ready }, w, h);
  const no = await evaluate("({ off: document.querySelector('.dockrun .runc-b button').disabled, line: document.querySelector('.dockrun .runc-root')?.textContent ?? '' })");
  check(no.off && /^No password prompt can show on desk: no polkit authentication agent/.test(no.line), `V0.149 ${front}: without a polkit agent ${JSON.stringify(no)}`);
  await shot(`runcard-${front}-nopolkit.png`);
  // V0.root-any-host: where the host takes this device's passkey, one run button and the password beside it.
  const at = (q) => (front === "desktop" ? navigate(`${origin}/${url}${q}`, `${ready} && !!document.querySelector('.dockrun .runc-b')`) : openScreen({ url: `${url}${q}`, ready: `${ready} && !!document.querySelector('.dockrun .runc-b')` }, w, h));
  const LABELS = "[...document.querySelectorAll('.dockrun .runc-b button')].map((b) => b.textContent.trim()).filter(Boolean).join('|')";
  await at("&root=ready&rootkey=1");
  await waitFor(`${LABELS}.includes('Use password')`, { soft: true });
  const rdy = await evaluate(LABELS);
  check(rdy === "Run as root|Use password|Copy|Not now", `V0.root-any-host ${front}: a card on a host that takes the passkey has ${rdy}`);
  // Not set up, and no password prompt there: the setup stands in the place of the buttons, whole and inside the card.
  await at("&root=terminal&rootprompt=no&rootkey=1");
  await waitFor(`${LABELS}.startsWith('Set up passkey')`, { soft: true });
  const off = await evaluate(LABELS);
  check(off === "Set up passkey|Copy|Not now", `V0.root-any-host ${front}: a card that cannot run yet has ${off}`);
  await evaluate("[...document.querySelectorAll('.dockrun .runc-b button')].find((b) => b.textContent.trim() === 'Set up passkey').click()");
  await waitFor("/fyr root key add ab12-cd34-ef56-7890/.test(document.querySelector('.dockrun .rootsetup')?.textContent ?? '')", { soft: true });
  const su = await evaluate(`(() => { const s = document.querySelector('.dockrun .rootsetup'), b = document.querySelector('.dockrun .ab'); if (!s) return null; const bs = [...s.querySelectorAll('button')].map((x) => x.getBoundingClientRect().height); return { cmd: /fyr root key add ab12-cd34-ef56-7890/.test(s.textContent), row: !!document.querySelector('.dockrun .runc-b'), side: s.scrollWidth - s.clientWidth, cut: s.scrollHeight - s.clientHeight, minH: Math.min(...bs), reach: getComputedStyle(b).overflowY !== 'hidden' || b.scrollHeight <= b.clientHeight + 1 }; })()`);
  check(su && su.cmd && !su.row && su.side <= 1 && su.cut <= 1 && su.reach && (front === "desktop" || su.minH >= 44), `V0.root-any-host ${front}: the setup in the card ${JSON.stringify(su)}`);
  await shot(`runcard-${front}-rootsetup.png`);
  // V0.dock-cmd-scroll: in Your round, a Run card starts expanded in .dock-full, shows the whole command without
  // clipping, and a long script grows up to 40dvh and scrolls vertically.
  const roundReady = "!!document.querySelector('.rd-in')";
  if (front === "desktop") await navigate(`${origin}/?mock=rail&runs=1&round`, roundReady);
  else await openScreen({ url: "?mock=rail&runs=1&round", ready: roundReady }, w, h);
  for (let i = 0; i < 8 && !(await evaluate("!!document.querySelector('.rd-in .dockrun .runc-cmd')")); i++) {
    await sleep(600);
    await evaluate("document.querySelector('.rd-later')?.click()");
    await waitFor("!!document.querySelector('.rd-in')", { soft: true });
  }
  await waitFor("!!document.querySelector('.rd-in .dockrun .dock-full .runc-cmd')", { soft: true });
  const rdShort = await evaluate(`(() => {
    const k = document.querySelector('.rd-in .dockrun .dock-full .runc-cmd');
    if (!k) return null;
    const cs = getComputedStyle(k);
    return { h: k.clientHeight, clip: k.scrollHeight - k.clientHeight, side: k.scrollWidth > k.clientWidth + 1, oy: cs.overflowY };
  })()`);
  check(rdShort && rdShort.h > 60 && rdShort.clip <= 1 && !rdShort.side && rdShort.oy === "auto", `V0.dock-cmd-scroll ${front}: Your round command is clipped or not scrollable ${JSON.stringify(rdShort)}`);
  await evaluate(`(() => {
    const script = Array.from({ length: 30 }, (_, i) => 'echo "step ' + (i + 1) + ': verify host state"').join('\\n');
    window.__fyrThread('t_run', { offers: [{ id: 'run-1', on: 'thread', label: 'Run as root', run: 'script', argv: ['bash', '-euo', 'pipefail', '-c', script], cwd: '/home/owner/src/badges', request: true, command: script, why: 'Run the multi-step check', root: true, by: 'agent', digest: 'd-run-1-long' }] });
  })()`);
  await waitFor("document.querySelector('.rd-in .dockrun .dock-full .runc-cmd')?.textContent.includes('step 30')", { soft: true });
  const rdLong = await evaluate(`(() => {
    const k = document.querySelector('.rd-in .dockrun .dock-full .runc-cmd');
    if (!k) return null;
    k.scrollTop = 120;
    const cs = getComputedStyle(k);
    return { h: k.clientHeight, sh: k.scrollHeight, st: Math.round(k.scrollTop), oy: cs.overflowY };
  })()`);
  check(rdLong && rdLong.h >= 200 && rdLong.sh > rdLong.h && rdLong.st >= 100 && rdLong.oy === "auto", `V0.dock-cmd-scroll ${front}: long script in Your round does not grow or scroll ${JSON.stringify(rdLong)}`);
} catch (e) {
  failures.push(`V0.149 ${front}: ${e.message}`);
}
});

// V0.33: on the phone, a message the agent has not read waits after "Agent is here", dimmed, with
// Waiting and a Cancel that fits the screen; Cancel strikes it through with Send again.
section('V0.33', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await openScreen({ url: "?mock=rail&open=t_mapperf" }, 390, 844);
  await waitFor(`!!document.querySelector('.m-app .youw.pend .dlb') && !!document.querySelector('.m-app .here')`, { soft: true });
  const r = await evaluate(`(() => {
    const here = document.querySelector('.m-app .here');
    const pend = [...document.querySelectorAll('.m-app .youw.pend')];
    const last = pend[pend.length - 1];
    const btn = last?.querySelector('.dlb');
    const b = btn?.getBoundingClientRect();
    const hereAbove = !!here && !!last && (here.compareDocumentPosition(last) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0;
    const read = [...document.querySelectorAll('.m-app .youw:not(.pend) .dl')].map((x) => x.textContent);
    const first = pend[0];
    return { here: here?.textContent ?? '', pend: pend.length, hereAbove, word: last?.querySelector('.dl span')?.textContent ?? '', btn: btn?.textContent ?? '',
      box: b ? { left: b.left, right: b.right, top: b.top, bottom: b.bottom, h: b.height } : null, vw: innerWidth, vh: visualViewport.height,
      cmp: document.querySelector('.m-cmp')?.getBoundingClientRect().top ?? 0, opacity: last ? getComputedStyle(last.querySelector('.you')).opacity : '', read,
      firstWord: first?.querySelector('.dl span')?.textContent ?? '', firstBtn: first?.querySelector('.dlb')?.textContent ?? '' };
  })()`);
  check(/Agent is here/.test(r.here) && r.pend === 2 && r.hereAbove, `V0.33 phone: no pending message after "Agent is here" (${JSON.stringify(r)})`);
  check(r.word === "Waiting" && r.btn === "Cancel", `V0.33 phone: the pending message does not say Waiting with Cancel ("${r.word}", "${r.btn}")`);
  // Decision 0048: the message the agent already has says Next step and offers no Cancel.
  check(r.firstWord === "Next step" && r.firstBtn === "", `decision 0048 phone: the accepted message does not say Next step without Cancel ("${r.firstWord}", "${r.firstBtn}")`);
  check(Number(r.opacity) < 1, `V0.33 phone: the pending message is not dimmed (opacity ${r.opacity})`);
  check(!!r.box && r.box.left >= 0 && r.box.right <= r.vw + 0.5 && r.box.bottom <= r.cmp + 0.5 && r.box.h >= 36, `V0.33 phone: Cancel is out of reach ${JSON.stringify(r.box)} (composer at ${r.cmp})`);
  check(r.read.length === 1 && r.read[0] === "Read", `V0.33 phone: only the last read message says Read (${JSON.stringify(r.read)})`);
  await tapCenter(".m-app .youw.pend .dlb", "!!document.querySelector('.m-app .youw.gone')");
  const c = await evaluate(`(() => { const g = document.querySelector('.m-app .youw.gone'); return { pend: document.querySelectorAll('.m-app .youw.pend').length, here: !!document.querySelector('.m-app .here'), word: g?.querySelector('.dl span')?.textContent ?? '', again: g?.querySelector('.dlb')?.textContent ?? '', strike: g ? getComputedStyle(g.querySelector('.you')).textDecorationLine : '' }; })()`);
  check(c.pend === 1 && c.here, `V0.33 phone: after Cancel the cancelled message still waits, or the accepted one went (${JSON.stringify(c)})`);
  check(c.word === "Cancelled" && c.again === "Send again" && /line-through/.test(c.strike), `V0.33 phone: a cancelled message is not struck through with Send again (${JSON.stringify(c)})`);
} catch (e) {
  failures.push(`V0.33 phone delivery: ${e.message}`);
}
});

// V0.message-links-files: on both fronts the paths the host has are links and the one it has not stays text; a press
// opens the file viewer at the named line inside the screen, Back leaves it, an image opens the image viewer and a
// binary file a note.
for (const [front, w, hh] of [["phone", 390, 844], ["desktop", 1280, 800]])
section(`V0.message-links-files ${front}`, async (h) => {
  const { send, evaluate, waitFor, navigate, openScreen } = h;
try {
  if (front === "desktop") {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&open=t_mapperf&files`, `!!document.querySelector('.md-path')`);
  } else await openScreen({ url: "?mock=rail&open=t_mapperf&files", ready: `!!document.querySelector('.md-path')` }, w, hh);
  await waitFor(`document.querySelectorAll('.md-path.on').length >= 5`, { soft: true });
  const links = await evaluate(`JSON.stringify([...document.querySelectorAll('.md-path')].map((e) => [e.dataset.path, e.dataset.line ?? '', e.classList.contains('on'), e.tabIndex]))`);
  check(links === JSON.stringify([["src/map/lasso.test.ts", "9", true, 0], ["vitest.config.ts", "", true, 0], ["public/marker.png", "", true, 0], ["dist/tiles.bin", "", true, 0], ["cad/ring.stl", "", true, 0], ["src/map/old.ts", "", false, -1]]), `V0.message-links-files ${front}: the paths ${links}`);
  // V0.forwarded-ports: the link to a server on the thread's host reads as written and opens through the front.
  const local = await evaluate(`(() => { const a = document.querySelector('.md a.md-local[data-port="51204"]'); return { text: a?.querySelector('code')?.textContent ?? '', href: a?.getAttribute('href') ?? '', blank: a?.target ?? '' }; })()`);
  check(local.text === "http://localhost:51204/__vitest__/" && /^https:\/\/forward\.invalid\/[^/]+\/51204\/__vitest__\/$/.test(local.href) && local.blank === "_blank", `V0.forwarded-ports ${front}: the link to the thread's server ${JSON.stringify(local)}`);
  await evaluate(`document.querySelector('.md-path.on[data-line]').click()`);
  await waitFor(`!!document.querySelector('.fv .fv-hit')`, { soft: true });
  const v = await evaluate(`(() => {
    const hit = document.querySelector('.fv .fv-hit')?.getBoundingClientRect();
    const name = document.querySelector('.fv .fv-name');
    const n = name?.getBoundingClientRect();
    const body = document.querySelector('.fv .fv-body');
    return { name: name?.textContent ?? '', nameIn: !!n && n.left >= 0 && n.right <= innerWidth, hit: document.querySelector('.fv .fv-hit')?.textContent ?? '', hitIn: !!hit && hit.top >= 52 && hit.bottom <= innerHeight,
      nums: document.querySelector('.fv .fv-nums')?.textContent.split('\\n').length ?? 0, left: body?.scrollLeft ?? -1, wide: document.documentElement.scrollWidth > innerWidth,
      small: [...document.querySelectorAll('.fv .pv-fh button, .fv .pv-fh a')].filter((b) => b.getClientRects().length && b.getBoundingClientRect().height < ${front === "phone" ? 36 : 20}).length };
  })()`);
  check(v.name === "lasso.test.ts:9" && v.nameIn, `V0.message-links-files ${front}: the header does not show the file's name and line (${JSON.stringify(v)})`);
  check(v.hit === "  beforeEach(() => {" && v.hitIn && v.nums === 26, `V0.message-links-files ${front}: the named line is not marked in view (${JSON.stringify(v)})`);
  check(v.left === 0 && !v.wide && v.small === 0, `V0.message-links-files ${front}: the viewer scrolled sideways, is wider than the screen or has a small control (${JSON.stringify(v)})`);
  await evaluate(`history.back()`);
  await waitFor(`!document.querySelector('.fv')`, { soft: true });
  check(await evaluate(`!document.querySelector('.fv') && !!document.querySelector('.md-path.on')`), `V0.message-links-files ${front}: Back did not leave the viewer for the thread`);
  await evaluate(`[...document.querySelectorAll('.md-path.on')].find((e) => e.dataset.path.endsWith('.png')).click()`);
  await waitFor(`!!document.querySelector('.pv-full:not(.fv) img')`, { soft: true });
  check(await evaluate(`!!document.querySelector('.pv-full:not(.fv) img')`), `V0.message-links-files ${front}: an image did not open in the image viewer`);
  await evaluate(`history.back()`);
  await waitFor(`!document.querySelector('.pv-full')`, { soft: true });
  await evaluate(`[...document.querySelectorAll('.md-path.on')].find((e) => e.dataset.path.endsWith('.bin')).click()`);
  await waitFor(`!!document.querySelector('.fv .fv-note')`, { soft: true });
  const note = await evaluate(`document.querySelector('.fv .fv-note')?.textContent ?? ''`);
  check(/not text/.test(note), `V0.message-links-files ${front}: a binary file's note ("${note}")`);
  // V0.stl-preview: an STL opens in the image viewer, drawn (or, in a browser without WebGL, the note that says so)
  await evaluate(`history.back()`);
  await waitFor(`!document.querySelector('.fv')`, { soft: true });
  await evaluate(`[...document.querySelectorAll('.md-path.on')].find((e) => e.dataset.path.endsWith('.stl')).click()`);
  await waitFor(`!!document.querySelector('.pv-full .stl-cv, .pv-full .stl-note:not(:empty)') && !/Loading/.test(document.querySelector('.pv-full .stl-note')?.textContent ?? '')`, { soft: true });
  const stl = await evaluate(`(() => { const c = document.querySelector('.pv-full .stl-cv'); const b = c?.getBoundingClientRect(); return { tris: Number(c?.dataset.triangles ?? 0), fills: !!b && b.width > 200 && b.height > 200 && b.right <= innerWidth, touch: c ? getComputedStyle(c).touchAction : '', note: document.querySelector('.pv-full .stl-note')?.textContent ?? '' }; })()`);
  check((stl.tris === 1024 && stl.fills && stl.touch === "none") || /WebGL/.test(stl.note), `V0.stl-preview ${front}: the model is not drawn in the viewer (${JSON.stringify(stl)})`);
} catch (e) {
  failures.push(`V0.message-links-files ${front}: ${e.message}`);
}
});

// V0.message-links-threads: on both fronts a known thread id in inline code, bare prose, or a markdown link renders
// human-readably (with inline-code pill styling stripped) and opens that thread on press; an unknown id stays verbatim.
for (const [front, w, hh] of [["phone", 390, 844], ["desktop", 1280, 800]])
section(`V0.message-links-threads ${front}`, async (h) => {
  const { send, evaluate, waitFor, navigate, openScreen } = h;
try {
  if (front === "desktop") {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&open=t_mapperf&threads`, `!!document.querySelector('.md-thread.on')`);
  } else await openScreen({ url: "?mock=rail&open=t_mapperf&threads", ready: `!!document.querySelector('.md-thread.on')` }, w, hh);
  const items = await evaluate(`JSON.stringify([...document.querySelectorAll('.md-thread')].map((e) => {
    const cs = getComputedStyle(e);
    return {
      raw: e.dataset.thread ?? '',
      text: e.textContent ?? '',
      on: e.classList.contains('on'),
      tab: e.tabIndex,
      bg: cs.backgroundColor,
      bw: cs.borderTopWidth,
    };
  }))`);
  const parsed = JSON.parse(items);
  const byRaw = (r) => parsed.find((x) => x.raw === r);
  const codeHit = byRaw("t_search");
  const bareHit = byRaw("t_babysit");
  const customHit = byRaw("t_lasso");
  const miss = byRaw("t_not_a_thread");
  check(codeHit && codeHit.on && codeHit.text === "Search index" && codeHit.tab === 0 && codeHit.bw === "0px", `V0.message-links-threads ${front}: inline code thread link (${JSON.stringify(codeHit)})`);
  check(bareHit && bareHit.on && bareHit.text === "Babysit PR #4170" && bareHit.tab === 0, `V0.message-links-threads ${front}: bare prose thread link (${JSON.stringify(bareHit)})`);
  check(customHit && customHit.on && customHit.text === "the lasso thread" && customHit.tab === 0, `V0.message-links-threads ${front}: custom-label thread link (${JSON.stringify(customHit)})`);
  check(miss && !miss.on && miss.text === "t_not_a_thread" && miss.tab === -1, `V0.message-links-threads ${front}: unknown id stayed unlinked (${JSON.stringify(miss)})`);
  // Pressing the thread link opens that thread on both desktop and phone.
  await evaluate(`document.querySelector('.md-thread.on[data-thread="t_search"]').click()`);
  const titleSel = front === "phone" ? ".m-tt" : ".tt";
  await waitFor(`document.querySelector('${titleSel}')?.textContent?.trim() === 'Search index'`, { soft: true });
  const opened = await evaluate(`document.querySelector('${titleSel}')?.textContent?.trim() ?? ''`);
  check(opened === "Search index", `V0.message-links-threads ${front}: pressing thread link did not open Search index (got ${JSON.stringify(opened)})`);
} catch (e) {
  failures.push(`V0.message-links-threads ${front}: ${e.message}`);
}
});

// V0.24: a message that fails to render shows an error card; the thread, its composer and the
// rest of the conversation stay. (Found live: one bad field blanked the whole client.)
section('V0.24', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await openScreen({ url: "?mock=rail&open=t_mapperf&crash=1" }, 390, 844);
  await waitFor(`!!document.querySelector('.crash')`, { soft: true });
  const r = await evaluate(`({ card: document.querySelector('.crash')?.textContent ?? '', header: !!document.querySelector('.m-tth'), composer: !!document.querySelector('.m-cmp'), body: document.body.innerText.length })`);
  check(/could not be shown/.test(r.card), `V0.24 crash card: no error card ("${r.card}")`);
  check(r.header && r.composer, `V0.24 crash card: the thread did not stay (header ${r.header}, composer ${r.composer})`);
  check(r.body > 200, `V0.24 crash card: the page is nearly empty (${r.body} characters)`);
} catch (e) {
  failures.push(`V0.24 crash card: ${e.message}`);
}
});

// SPEC 0.5 V0.26: on the desktop, a long tool group shows the last 3 calls behind "+N more tools",
// and the thread ⋯ menu moves the thread to a project from the keyboard.
section('V0.26', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail&open=t_mapperf`, "!!document.querySelector('.th .tl.fold')");
  // V0.41: the finished run is one folded line; its steps show after one tap
  const f = await evaluate(`({ folds: document.querySelectorAll('.th .tl.fold').length, grp: document.querySelectorAll('.th .tl.grp').length, out: [...document.querySelectorAll('.th .cv.out .cl')].pop()?.textContent ?? '' })`);
  check(f.folds === 1 && f.grp === 1, `V0.41 desktop: expected one folded line and only the live step open (${JSON.stringify(f)})`);
  check(/run that test alone/.test(f.out), `V0.41 desktop: the live run's newest message is not an outcome ("${f.out}")`);
  await evaluate(`document.querySelector('.th .tl.fold')?.click()`);
  await settle();
  await evaluate(`document.querySelector('.th .tl.grp')?.click()`);
  await waitFor(`!!document.querySelector('.th .tl.more')`, { soft: true });
  const g = await evaluate(`({ more: document.querySelector('.th .tl.more')?.textContent ?? '', rows: document.querySelectorAll('.th .tl.row').length })`);
  check(/\+5 more tools/.test(g.more), `V0.26 desktop: no "+5 more tools" row in the 8-call group ("${g.more}")`);
  check(g.rows === 4, `V0.26 desktop: the opened group shows ${g.rows} rows, expected the more row and 3 calls`);
  await evaluate(`document.querySelector('.th .tl.more')?.click()`);
  await waitFor(`!document.querySelector('.th .tl.more')`, { soft: true });
  const g2 = await evaluate(`({ more: !!document.querySelector('.th .tl.more'), rows: document.querySelectorAll('.th .tl.row').length })`);
  check(!g2.more && g2.rows === 8, `V0.26 desktop: "+N more tools" does not show every call (${g2.rows} rows)`);

  await navigate(`${origin}/?mock=rail&open=t_triage`, "!!document.querySelector('.thh .tmenu-b')");
  await evaluate(`document.querySelector('.thh .tmenu-b')?.focus()`);
  await key("Enter");
  // The menu opens a render after the key and moves the focus into itself in an effect after that: wait for the
  // focus, not just the menu, or a slow page is read between the two (V0.layout-flakes).
  await waitFor(`!!document.querySelector('.tmenu-l[role=menu]') && !!document.activeElement?.closest('.tmenu-l[role=menu]')`, { soft: true });
  // One read: the first entry can change between two (Mark seen becomes Mark unseen 1.5 s after the thread opens).
  const m = await evaluate(`({ menu: !!document.querySelector('.tmenu-l[role=menu]'), portaled: document.querySelector('.tmenu-l[role=menu]')?.parentElement === document.body, focused: document.activeElement?.textContent ?? '', first: document.querySelector('.tmenu-l[role=menu] [role=menuitem]:not([aria-disabled=true])')?.textContent ?? '' })`);
  check(m.menu && m.portaled, `V0.26 desktop: the thread ⋯ menu does not open portaled on body (${JSON.stringify(m)})`);
  // V0.dialogs-review amends V0.26: the ⋯ menu has the action list's one order, so its focus starts on its first
  // entry that is on, not on Project…; Project… is one key away (`p` acts while the menu is open).
  check(m.focused !== "" && m.focused === m.first, `V0.26 desktop: the ⋯ menu does not focus its first entry ("${m.focused.slice(0, 80)}", first "${m.first}")`);
  check(await evaluate(`[...document.querySelectorAll('.tmenu-l[role=menu] [role=menuitem]')].some((b) => /^Project…/.test(b.textContent) && b.querySelector('kbd')?.textContent === 'p')`), "V0.26 desktop: the ⋯ menu has no Project… with its key");
  await send("Input.dispatchKeyEvent", { type: "keyDown", key: "p", code: "KeyP", text: "p", windowsVirtualKeyCode: 80 });
  await send("Input.dispatchKeyEvent", { type: "keyUp", key: "p", code: "KeyP" });
  // The picker's search takes the focus in an effect after the dialog is drawn: wait for both (V0.layout-flakes).
  await waitFor(`!!document.querySelector('.dlg .plist') && !!document.activeElement?.classList.contains('pq')`, { soft: true });
  const d = await evaluate(`({ dlg: !!document.querySelector('.dlg .plist'), focus: document.activeElement?.classList.contains('pq') })`);
  check(d.dlg && d.focus, "V0.26 desktop: Project… does not open the project picker with the search focused");
  await send("Input.insertText", { text: "garden" }); // V0.61: Enter picks a project by its exact name (any case)
  await settle();
  await key("Enter");
  await waitFor(`!document.querySelector('.dlg') && /Garden/.test(document.querySelector('.thh .tdc')?.textContent ?? '')`, { soft: true });
  const r = await evaluate(`({ dlg: !!document.querySelector('.dlg'), chip: document.querySelector('.thh .tdc')?.textContent ?? '' })`);
  check(!r.dlg && /Garden/.test(r.chip), `V0.26, V0.61 desktop: Enter on an exact project name does not move the thread there (chip "${r.chip}")`);
} catch (e) {
  failures.push(`V0.26 desktop: ${e.message}`);
}
});

// V0.menu-keeps-focus: the ⋯ menu keeps the keyboard's place when the thread changes under it. Its own section:
// the hook that changes the thread (__fyrThread) outranks the mock's later answers for that thread.
section('V0.menu-keeps-focus', async (h) => {
  const { evaluate, waitFor, navigate, key } = h;
try {
  await navigate(`${origin}/?mock=rail&open=t_triage`, "!!document.querySelector('.thh .tmenu-b') && typeof window.__fyrThread === 'function'");
  await evaluate(`document.querySelector('.thh .tmenu-b')?.focus()`);
  await key("Enter");
  await waitFor(`!!document.activeElement?.closest('.tmenu-l[role=menu]')`, { what: "the focus inside the ⋯ menu" });
  // V0.calm-5x: Mark seen / Mark unseen sit behind More… in the ⋯ menu.
  await evaluate(`[...document.querySelectorAll('.tmenu-l[role=menu] [role=menuitem]')].find((b) => b.textContent.trim() === 'More…')?.click()`);
  await waitFor(`[...document.querySelectorAll('.tmenu-l[role=menu] [role=menuitem]')].some((b) => /^Mark (un)?seen/.test(b.textContent))`, { what: "More… to reveal Mark seen" });
  // V0.menu-keeps-focus: an entry that is swapped for another while it has the focus (the thread was marked seen
  // under the open menu) hands the focus to the entry in its place, so the menu's keys still reach the menu.
  const seenEntry = `[...document.querySelectorAll('.tmenu-l[role=menu] [role=menuitem]')].find((b) => /^Mark (un)?seen/.test(b.textContent))`;
  const was = await evaluate(`(() => { const b = ${seenEntry}; b?.focus(); return document.activeElement === b ? b.textContent : ''; })()`);
  check(/^Mark (un)?seen/.test(was), `V0.menu-keeps-focus desktop: the ⋯ menu has no seen entry to focus ("${was}")`);
  await evaluate(`window.__fyrThread('t_triage', { attention: { state: ${JSON.stringify(/^Mark seen/.test(was) ? "seen" : "done")}, section: "seen", reason: "" } })`);
  await waitFor(`(() => { const b = ${seenEntry}; return !!b && b.textContent !== ${JSON.stringify(was)} && document.activeElement === b; })()`, { soft: true });
  const kept = await evaluate(`({ entry: (${seenEntry})?.textContent ?? '', inMenu: !!document.activeElement?.closest('.tmenu-l[role=menu]'), focused: (document.activeElement?.textContent ?? '').slice(0, 80) })`);
  check(kept.entry !== was && kept.inMenu && kept.focused === kept.entry, `V0.menu-keeps-focus desktop: the swapped entry lost the focus (was "${was}", now ${JSON.stringify(kept)})`);
  // The menu's keys still reach it: an arrow moves on from the entry, and Esc closes the menu.
  await key("ArrowDown");
  const moved = await evaluate(`({ inMenu: !!document.activeElement?.closest('.tmenu-l[role=menu]'), focused: (document.activeElement?.textContent ?? '').slice(0, 80) })`);
  check(moved.inMenu && moved.focused !== kept.entry, `V0.menu-keeps-focus desktop: ArrowDown does not move on from the swapped entry (${JSON.stringify(moved)})`);
  await key("Escape");
  check(await evaluate(`!document.querySelector('.tmenu-l[role=menu]') && document.activeElement?.classList.contains('tmenu-b')`), "V0.menu-keeps-focus desktop: Esc does not close the menu and return the focus to ⋯");
} catch (e) {
  failures.push(`V0.menu-keeps-focus desktop: ${e.message}`);
}
});

// V0.stop-after-send (1): right after a send to a running thread, Stop waits a moment on both fronts. On the phone
// Send keeps its place, so a second tap on it does not stop the run; on the desktop the Stop button is off and Esc Esc
// from the field does not stop it. Stop comes back after the hold.
section("V0.stop-after-send", async ({ send, evaluate, waitFor, navigate, openScreen, shot }) => {
  // Keys and taps without the harness's settle: the hold is 4 s, and a settle may take longer on a slow runner.
  const press = async (k) => {
    const vk = { Enter: 13, Escape: 27 }[k];
    await send("Input.dispatchKeyEvent", k === "Enter" ? { type: "keyDown", key: k, code: k, text: "\r", windowsVirtualKeyCode: vk } : { type: "rawKeyDown", key: k, code: k, windowsVirtualKeyCode: vk });
    await send("Input.dispatchKeyEvent", { type: "keyUp", key: k, code: k });
  };
  const tap = async (sel) => {
    const c = await evaluate(`(() => { const r = document.querySelector(${JSON.stringify(sel)}).getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; })()`);
    await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: c[0], y: c[1] }] });
    await send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
  };
  try {
    await navigate(`${origin}/?mock=1&open=t_w2`, "!!document.querySelector('#composer')");
    const stopBtn = `[...document.querySelectorAll('.cmpw .btn')].find((b) => /^Stop/.test(b.textContent))`;
    await evaluate(`document.querySelector('#composer').focus()`);
    await send("Input.insertText", { text: "use the cached tiles" });
    await press("Enter");
    await waitFor(`document.querySelector('#composer').value === ''`, { what: "the field to empty after the send" });
    await shot("stop-after-send-desktop.png");
    const d = await evaluate(`(() => { const b = ${stopBtn}; return { has: !!b, off: !!b?.disabled, title: b?.title ?? '' }; })()`);
    check(d.has && d.off && /Just sent/.test(d.title), `V0.stop-after-send desktop: Stop is not held right after a send (${JSON.stringify(d)})`);
    await press("Escape");
    await press("Escape");
    await waitFor(`!!(${stopBtn}) && !(${stopBtn}).disabled`, { what: "Stop to come back after the hold", timeout: 8000 });
  } catch (e) {
    failures.push(`V0.stop-after-send desktop: ${e.message}`);
  }
  try {
    await openScreen({ url: "?mock=1&open=t_w2" }, 390, 844);
    await waitFor(`document.querySelector('.m-send')?.getAttribute('aria-label') === 'Stop the run'`, { what: "Stop in Send's place on a running thread" });
    await evaluate(`document.querySelector('.m-cmp .in').focus()`);
    await send("Input.insertText", { text: "use the cached tiles" });
    await tap(".m-send");
    await waitFor(`document.querySelector('.m-cmp .in').value === ''`, { what: "the field to empty after the send" });
    await shot("stop-after-send-phone.png");
    const label = await evaluate(`document.querySelector('.m-send')?.getAttribute('aria-label') ?? ''`);
    check(label === "Send", `V0.stop-after-send phone: Stop took Send's place right after the send (${label})`);
    await tap(".m-send"); // the second tap of a double tap: lands on Send, which has nothing to send
    await waitFor(`document.querySelector('.m-send')?.getAttribute('aria-label') === 'Stop the run'`, { what: "Stop back after the hold on a run that still goes on", timeout: 8000 });
  } catch (e) {
    failures.push(`V0.stop-after-send phone: ${e.message}`);
  }
});

// SPEC 0.5 V0.79: on the desktop, `/` in the composer opens the list; ArrowDown moves, Enter picks and does not
// send; Escape closes the list and leaves the text.
section('V0.79', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail&open=t_triage`, "!!document.querySelector('#composer')");
  await evaluate(`document.querySelector('#composer').focus()`);
  await send("Input.insertText", { text: "/" });
  await waitFor(`document.querySelectorAll('.cmpw .slash .slash-i').length > 0`, { what: "the / list" });
  const l = await evaluate(`({ names: [...document.querySelectorAll('.cmpw .slash .slash-n')].map((x) => x.textContent), on: document.querySelector('.cmpw .slash .slash-i.on .slash-n')?.textContent ?? '' })`);
  check(l.names.length === 8 && l.on === "/compact", `V0.79 desktop: the "/" list is ${JSON.stringify(l)}`);
  await key("ArrowDown");
  const on = await evaluate(`document.querySelector('.cmpw .slash .slash-i.on .slash-n')?.textContent ?? ''`);
  check(on === "/context", `V0.79 desktop: ArrowDown moved to "${on}"`);
  await key("Enter");
  const p = await evaluate(`({ v: document.querySelector('#composer').value, list: !!document.querySelector('.cmpw .slash') })`);
  check(p.v === "/context " && !p.list, `V0.79 desktop: Enter did not pick /context (${JSON.stringify(p)})`);
  await evaluate(`(() => { const el = document.querySelector('#composer'); el.value = ''; el.dispatchEvent(new Event('input', { bubbles: true })); })()`);
  await send("Input.insertText", { text: "/rev" });
  await waitFor(`!!document.querySelector('.cmpw .slash')`, { what: "the / list for /rev" });
  await key("Escape");
  const x = await evaluate(`({ v: document.querySelector('#composer').value, list: !!document.querySelector('.cmpw .slash'), focus: document.activeElement?.id ?? '' })`);
  check(x.v === "/rev" && !x.list && x.focus === "composer", `V0.79 desktop: Escape did not just close the list (${JSON.stringify(x)})`);
  await evaluate(`(() => { const el = document.querySelector('#composer'); el.value = ''; el.dispatchEvent(new Event('input', { bubbles: true })); })()`);
} catch (e) {
  failures.push(`V0.79 desktop / list: ${e.message}`);
}
});

// SPEC 0.5 V0.42: on the desktop, the new thread's Change opens the folder picker from the keyboard; a typed path
// completes with Tab, Enter opens the folder, Enter again picks it; Esc closes only the picker.
section('V0.42', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail`);
  await evaluate(`localStorage.setItem("fyr.lastProject", "p_web"); localStorage.setItem("fyr.projectFilter", ""); true`);
  await navigate(`${origin}/?mock=rail&dialog=new`, "!!document.querySelector('.dlg .ntmore summary')");
  // Decision 0049 (Pillar 5.2): when a project is chosen, Folder override is tucked inside More.
  const moreClosed = await evaluate(`!document.querySelector('.dlg .ntmore')?.open`);
  check(moreClosed, "V0.42 desktop: Folder should start tucked inside More when a project is chosen");
  await evaluate(`document.querySelector('.dlg .ntmore summary')?.click()`);
  await waitFor(`!!document.querySelector('.dlg .fline .ell') && document.querySelector('.dlg .fline .ell').getBoundingClientRect().height > 0`, { soft: true });
  // V0.dialogs-review round 2 (17): the row says "The project's folder" (the Project row above shows the path); the
  // path itself is the row's tooltip and what the thread starts in.
  const before = await evaluate(`(() => { const e = document.querySelector('.dlg .fline .ell'); return e ? e.textContent + ' | ' + e.title : ''; })()`);
  check(/^The project's folder \| .*\/src\/acme\/web$/.test(before), `V0.42 desktop: a new thread in acme/web does not start in its folder ("${before}")`);
  await evaluate(`[...document.querySelectorAll('.dlg .fline .btn')].find(b => b.textContent.trim() === 'Change…')?.focus()`);
  await key("Enter");
  await waitFor(`!!document.querySelector('.fpick .fsec h4')`, { soft: true });
  const o = await evaluate(`({ picker: !!document.querySelector('.fpick'), focus: document.activeElement?.classList.contains('pq') && !!document.activeElement.closest('.fpick'), first: document.querySelector('.fpick .fsec h4')?.textContent ?? '' })`);
  check(o.picker && o.focus, `V0.42 desktop: Change does not open the folder picker with its field focused (${JSON.stringify(o)})`);
  check(o.first === "Recent", `V0.55 desktop: the picker offers a project folder that is already picked ("${o.first}")`);
  // acme and acme-platform-… share "acme": Tab completes to the common start; Enter opens the exact name.
  // V0.picker-held-key: each key follows the typing at once, as a fast typist's does, before the typed folder's
  // listing has loaded (it loads in an effect after paint); the picker holds the key until it has.
  await send("Input.insertText", { text: "~/src/ac" });
  await key("Tab");
  await waitFor(`document.querySelector('.fpick .pq')?.value === '~/src/acme'`, { soft: true });
  const v = await evaluate(`document.querySelector('.fpick .pq')?.value ?? ''`);
  check(v === "~/src/acme", `V0.42 desktop: Tab does not complete the common start ("${v}")`);
  await key("Enter");
  await waitFor(`document.querySelector('.fpick .pq')?.value === '~/src/acme/'`, { soft: true });
  const v2 = await evaluate(`document.querySelector('.fpick .pq')?.value ?? ''`);
  check(v2 === "~/src/acme/", `V0.42 desktop: Enter does not open the exact folder ("${v2}")`);
  await send("Input.insertText", { text: "o" });
  await key("Tab");
  await waitFor(`document.querySelector('.fpick .pq')?.value === '~/src/acme/ops/'`, { soft: true });
  const v3 = await evaluate(`document.querySelector('.fpick .pq')?.value ?? ''`);
  check(v3 === "~/src/acme/ops/", `V0.42 desktop: Tab does not complete the one match ("${v3}")`);
  await key("Enter");
  await waitFor(`!document.querySelector('.fpick')`, { soft: true });
  const r = await evaluate(`({ picker: !!document.querySelector('.fpick'), dlg: !!document.querySelector('.dlg'), folder: document.querySelector('.dlg .fline .ell')?.textContent ?? '' })`);
  check(!r.picker && r.dlg && r.folder === "~/src/acme/ops", `V0.42 desktop: Enter does not pick the typed folder (${JSON.stringify(r)})`);
  await evaluate(`[...document.querySelectorAll('.dlg .fline .btn')].find(b => b.textContent.trim() === 'Change…')?.focus()`);
  await key("Enter");
  await waitFor(`!!document.querySelector('.fpick .fpr')`, { soft: true });
  await key("ArrowDown");
  const row = await evaluate(`document.activeElement?.classList.contains('fpr') ?? false`);
  check(row, "V0.42 desktop: ArrowDown does not reach the first folder row");
  await key("Escape");
  const e2 = await evaluate(`({ picker: !!document.querySelector('.fpick'), dlg: !!document.querySelector('.dlg') })`);
  check(!e2.picker && e2.dlg, `V0.42 desktop: Esc does not close only the picker (${JSON.stringify(e2)})`);
  await key("Escape");
} catch (e) {
  failures.push(`V0.42 desktop folder picker: ${e.message}`);
}
});

// V0.43: on the desktop, "Ask the agent to fix this check" posts the owner's message to the thread.
section('V0.43', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=1&open=t_block&tab=pr`, "!!document.querySelector('.th .prv-ask')");
  const before = await evaluate(`({ ask: document.querySelector('.th .prv-ask')?.textContent ?? '', status: document.querySelector('.th .prv-st')?.textContent ?? '' })`);
  check(before.ask === "Ask the agent to fix this check", `V0.43 desktop: no "Ask the agent to fix this check" on the failed check ("${before.ask}")`);
  check(/^Blocked: /.test(before.status), `V0.43 desktop: status line "${before.status}"`);
  await evaluate(`document.querySelector('.th .prv-ask')?.click()`);
  await waitFor(`/Sent to the agent/.test(document.querySelector('.th .prv-note')?.textContent ?? '')`, { soft: true });
  const note = await evaluate(`document.querySelector('.th .prv-note')?.textContent ?? ''`);
  check(/Sent to the agent: fix lint/.test(note), `V0.43 desktop: no confirmation after asking ("${note}")`);
  await evaluate(`[...document.querySelectorAll('.th .tabs [role=tab]')].find(e => e.textContent === 'Conversation')?.click()`);
  await waitFor(`[...document.querySelectorAll('.th .you')].some(e => e.textContent.includes('The check lint failed'))`, { soft: true });
  const posted = await evaluate(`[...document.querySelectorAll('.th .you')].map(e => e.textContent).find(t => t.includes('The check lint failed')) ?? ''`);
  check(/The check lint failed: https:\/\/github\.com\/.*\. Find the cause and fix it\./.test(posted), `V0.43 desktop: the owner's message is not in the conversation ("${posted.slice(0, 120)}")`);
} catch (e) {
  failures.push(`V0.43 desktop: ${e.message}`);
}
});

// V0.runs-on-sheet: the sheet's one choice, and a pick of the first other provider that can run, as the owner makes it.
const SHEET_PICK = '.ho-b select[aria-label="Provider and model"]';
const pickOther = `(() => { const s = document.querySelector('${SHEET_PICK}'); const own = s.selectedOptions[0].parentElement;
  const o = [...s.options].find((x) => x.parentElement !== own && !x.disabled); s.value = o.value; s.dispatchEvent(new Event('change', { bubbles: true })); return o.textContent; })()`;

// V0.model-choice (#18): New thread and Hand over show provider and model as one readable choice ("Claude · Opus
// 5.5"), effort beside it only for a model that takes it; V0.runs-on-sheet: the thread's sheet names what changes.
for (const front of ["desktop", "phone"]) section(`V0.model-choice ${front}`, async ({ send, evaluate, navigate, openScreen, waitFor, tapCenter, settle, shot }) => {
try {
  const phone = front === "phone";
  const root = phone ? ".m-new" : ".dlg";
  const sel = `${root} .agp select[aria-label="Provider and model"]`; // V0.agent-pill: the pill's provider · model part, both fronts
  if (phone) await openScreen({ url: "?mock=rail&new", ready: `!!document.querySelector('${sel}')` }, 390, 844);
  else await navigate(`${origin}/?mock=rail&dialog=new`, `!!document.querySelector('${sel}')`);
  const n = await evaluate(`(() => { const s = document.querySelector('${sel}');
    return { picked: s.selectedOptions[0]?.textContent ?? '', groups: [...s.querySelectorAll('optgroup')].length, opts: [...s.options].map((o) => o.textContent),
      chip: [...(s.closest('.ags')?.querySelectorAll('.agt') ?? [])].map((e) => e.textContent).join(' · '), provider: !!document.querySelector('${root} select[aria-label="Provider"]'),
      effort: !!document.querySelector('${root} select[aria-label="Effort"]') }; })()`);
  check(/^[^·]+ · [A-Z]/.test(n.picked) && n.groups >= 1 && n.opts.every((o) => / · /.test(o)) && !n.provider, `V0.model-choice ${front}: New thread's choice ${JSON.stringify(n)}`);
  check(n.chip === n.picked, `V0.model-choice ${front}: the pill says "${n.chip}", the choice "${n.picked}"`);
  await shot(`model-choice-new-${front}.png`);
  // The thread's sheet: one choice that starts on what it runs on; another provider names the mapping.
  if (phone) {
    await openScreen({ url: "?mock=rail&open=t_triage", ready: "!!document.querySelector('.m-tth')" }, 390, 844);
    await evaluate(`document.querySelector('.m-tth button[aria-label="Thread actions"]').click()`);
    await waitFor(`[...document.querySelectorAll('.m-sheet button')].some((b) => /Change model or provider/.test(b.textContent))`, { what: "the thread sheet" });
    await evaluate(`[...document.querySelectorAll('.m-sheet button')].find((b) => /Change model or provider/.test(b.textContent)).click()`);
  } else {
    await navigate(`${origin}/?mock=rail&open=t_triage`, "!!document.querySelector('.thh .tmenu-b')");
    await evaluate(`document.querySelector('.thh .tmenu-b').click()`);
    await waitFor(`!!document.querySelector('.tmenu-l [role=menuitem]')`, { what: "the ⋯ menu" });
    await evaluate(`[...document.querySelectorAll('.tmenu-l [role=menuitem]')].find((b) => /Change model or provider/.test(b.textContent)).click()`);
  }
  await waitFor(`!!document.querySelector('${SHEET_PICK}')`, { what: "the sheet's choice" });
  await evaluate(pickOther);
  await waitFor(`!!document.querySelector('.ho-map')`, { what: "the mapping line" });
  await settle();
  const h = await evaluate(`(() => { const s = document.querySelector('${SHEET_PICK}');
    return { to: s.selectedOptions[0]?.textContent ?? '', map: document.querySelector('.ho-map').textContent, effort: !!document.querySelector('.ho-b select[aria-label="Effort"]'),
      h: Math.round(s.getBoundingClientRect().height) }; })()`);
  check(/^[^·]+ · /.test(h.to) && /(→|^Keeps )/.test(h.map), `V0.model-choice ${front}: Hand over ${JSON.stringify(h)}`);
  if (phone) check(h.h >= 44, `V0.model-choice phone: Hand over's choice is ${h.h} px tall, under 44`);
  await shot(`model-choice-handover-${front}.png`);
} catch (e) {
  failures.push(`V0.model-choice ${front}: ${e.message}`);
}
});

// V0.runs-on-sheet (#501): one sheet for the provider, model, effort and host. The Agent row in Details opens it on what
// the thread runs on; a model or effort change is sent in place with no divider; another provider or host says what
// happens to the conversation; while a run is live or a question is open the reason stands in words and only the
// provider waits; a quota wait opens it on another provider. Long names and many providers never widen it or hide its
// buttons.
for (const [w, ht] of [[1280, 800], [1024, 600], [390, 844], [360, 640], [320, 568]]) section(`V0.runs-on-sheet ${w}`, async ({ evaluate, openScreen, waitFor, settle, shot }) => {
  const ctx = `V0.runs-on-sheet ${w}x${ht}`;
  const phone = w < 700;
  const root = phone ? ".m-sheet" : ".dlg";
  const read = `(() => { const r = document.querySelector('${root}'), b = r.getBoundingClientRect(), s = r.querySelector('${SHEET_PICK}'), df = r.querySelector('.df').getBoundingClientRect(), go = r.querySelector('.df .btn.p');
    const vis = [...r.querySelectorAll('.ho-b > *, .ho-plan, .df .btn, select')].filter((e) => { const q = e.getBoundingClientRect(); return q.right > b.right + 0.5 || q.left < b.left - 0.5 || (e.tagName === 'BUTTON' && e.scrollWidth > e.clientWidth + 1); }).map((e) => e.className || e.tagName);
    return { picked: s?.selectedOptions[0]?.textContent ?? '', groups: s?.querySelectorAll('optgroup').length ?? 0, off: s ? [...s.options].filter((o) => o.disabled).map((o) => [o.textContent, o.title]) : [],
      effort: r.querySelector('select[aria-label="Effort"]')?.value ?? null, map: r.querySelector('.ho-map')?.textContent ?? '', line: r.querySelector('.ho-rung')?.textContent.trim() ?? '',
      waits: r.querySelector('.ho-waits')?.textContent ?? '', held: !!r.querySelector('.ho-waits.on'), err: r.querySelector('.err')?.textContent ?? '', note: r.querySelector('.ho-note')?.textContent ?? '', also: r.querySelector('.ho-wt input')?.checked ?? null,
      go: go.textContent.replace('⏎', '').trim(), goOff: go.disabled, wide: vis, inView: df.bottom <= innerHeight + 0.5 && df.top >= 0, under: ${phone} ? Math.round(b.bottom - df.bottom) : 0, page: document.documentElement.scrollWidth <= innerWidth,
      small: ${phone} ? [...r.querySelectorAll('.ho-b select, .df .btn, .ho-b .htab, .ho-b .btn')].map((e) => Math.round(e.getBoundingClientRect().height)).filter((h) => h < 44) : [] }; })()`;
  const fits = (d, at) => check(d.wide.length === 0 && d.inView && d.under <= 51 && d.page && d.small.length === 0, `${ctx} ${at}: does not fit ${JSON.stringify({ wide: d.wide, inView: d.inView, under: d.under, page: d.page, small: d.small })}`);
  const openIt = async (url) => {
    await openScreen({ url, ready: `!!document.querySelector('${phone ? ".m-chipsd" : ".thh .tdc"}')` }, w, ht);
    await evaluate(`document.querySelector('${phone ? ".m-chipsd" : ".thh .tdc"}').click()`);
    await waitFor(`!!document.querySelector('button.agp')`, { what: "the Agent row" });
    await evaluate(`document.querySelector('button.agp').click()`);
    await waitFor(`!!document.querySelector('${root} ${SHEET_PICK}')`, { what: "the sheet" });
    await settle();
  };
  const set = (sel, find) => evaluate(`(() => { const s = document.querySelector('${sel}'); const o = [...s.options].find((x) => ${find}); s.value = o.value; s.dispatchEvent(new Event('change', { bubbles: true })); })()`);
  const planned = () => waitFor(`!document.querySelector('${root} .ho-wait')`, { what: "what happens to the conversation" });
  const sent = (a) => evaluate(`(window.__fyrCommands ?? []).filter((c) => c.action === '${a}').map((c) => c.args)`);
  try {
    // The thread's own choice first, and nothing to press yet.
    await openIt("?mock=rail&manyprov=1&open=t_poly");
    let d = await evaluate(read);
    check(/^Claude · Opus 5\.5$/.test(d.picked) && d.groups === 9 && d.goOff && d.line === "Nothing is changed yet." && !d.map && !d.waits, `${ctx}: does not open on what runs the thread ${JSON.stringify(d)}`);
    check(JSON.stringify(d.off) === '[["Claude (acme) · needs setup","Needs a login."]]', `${ctx}: a provider that needs setup ${JSON.stringify(d.off)}`);
    fits(d, "open");
    await shot(`runs-on-own-${w}.png`);
    // Another provider with long names: the consequence, and it fits.
    await set(SHEET_PICK, `/^Acme Platform/.test(x.textContent)`);
    await planned();
    await settle();
    d = await evaluate(read);
    check(d.go === "Hand over" && !d.goOff && /conversation/.test(d.line) && !/Full history|rung|resume/i.test(d.line) && /→/.test(d.map), `${ctx}: another provider ${JSON.stringify(d)}`);
    fits(d, "long names");
    await shot(`runs-on-long-${w}.png`);
    // The model in place: one command with only what changed, no divider.
    await set(SHEET_PICK, `x.textContent === 'Claude · Sonnet 5.5'`);
    await settle();
    d = await evaluate(read);
    check(d.go === "Change model" && !d.goOff && d.line === "Keeps the conversation. The next message uses it.", `${ctx}: a model change ${JSON.stringify(d)}`);
    await evaluate(`document.querySelector('${root} .df .btn.p').click()`);
    await waitFor(`!document.querySelector('${root}')`, { what: "the sheet closes" });
    const m = await sent("thread.setModel");
    check(m.length === 1 && JSON.stringify(m[0]) === '{"model":"claude-sonnet-5-5"}' && (await sent("thread.handover")).length === 0, `${ctx}: the model change sent ${JSON.stringify(m)}`);
    check(!(await evaluate(`!!document.querySelector('.hodiv')`)), `${ctx}: a model change left a divider`);

    // A live run: the effort can change; the provider waits, in words, before and after it is picked.
    await openIt("?mock=rail&open=t_mapperf");
    d = await evaluate(read);
    check(d.waits === "To change provider, wait for the run to end. The model and effort can change now." && !d.held && !d.err, `${ctx}: a live run does not say why the provider waits ${JSON.stringify(d)}`);
    fits(d, "live run");
    await set(`${root} select[aria-label="Effort"]`, `x.value === 'max'`);
    await settle();
    d = await evaluate(read);
    check(d.go === "Change effort" && !d.goOff && /at the latest/.test(d.line), `${ctx}: the effort during a run ${JSON.stringify(d)}`);
    await evaluate(pickOther);
    await planned();
    await settle();
    d = await evaluate(read);
    check(d.goOff && /^To change provider, wait for the run to end\./.test(d.waits) && d.held && !d.err, `${ctx}: another provider during a run ${JSON.stringify(d)}`);
    fits(d, "live run, other provider");
    await shot(`runs-on-live-${w}.png`);

    // Another host: the host's own providers, what stays behind, and the button that says so.
    await openIt("?mock=rail&hosts=2&open=t_poly");
    await evaluate(`[...document.querySelectorAll('${root} .hostf .htab')].find((b) => /lab/.test(b.textContent)).click()`);
    await planned();
    await settle();
    d = await evaluate(read);
    check(d.go === "Move to lab and settle here" && !d.goOff && /conversation/.test(d.line) && /stay/.test(d.note) && /^Claude · /.test(d.picked), `${ctx}: a move to another host ${JSON.stringify(d)}`);
    fits(d, "another host");
    await shot(`runs-on-host-${w}.png`);

    // A quota wait opens on another provider; "Hand over all" takes the others too.
    await openScreen({ url: "?mock=rail&quotaw=1&open=t_quotaw", ready: "!!document.querySelector('[data-wait] .sys-acts')" }, w, ht);
    await evaluate(`[...document.querySelectorAll('[data-wait] .sys-acts .btn')].at(-1).click()`);
    await waitFor(`!!document.querySelector('${root} ${SHEET_PICK}')`, { what: "the sheet from the quota wait" });
    await planned();
    await settle();
    d = await evaluate(read);
    check(/^Claude \(work account\)/.test(d.picked) && d.also === true && d.go === "Hand over 3 threads" && !d.goOff, `${ctx}: Hand over all ${JSON.stringify(d)}`);
    fits(d, "hand over all");
    await shot(`runs-on-quota-${w}.png`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// V0.quiet-header (amends V0.thread-chips): the header's chip row holds the state, at most one chip that needs the owner
// and the quiet details line, nothing else (the phone's heavy-job chip stands there for its stated reason). The same
// thread shows the same attention chip on both fronts; no token count is in the header (SPEC U17). A press on the chip
// opens the PR tab on that PR; the details line opens the details (popover or sheet) with every PR, and a PR there
// opens its tab.
for (const front of ["desktop", "phone"]) section(`V0.quiet-header ${front}`, async ({ evaluate, navigate, openScreen, waitFor, tapCenter, settle, shot }) => {
try {
  const phone = front === "phone";
  const row = phone ? ".m-chips" : ".thh .chips";
  const att = phone ? ".m-prb .m-chip.att" : ".chip.att";
  const details = phone ? ".m-chipsd" : ".thh .tdc";
  const url = "?mock=1&open=t_stack";
  if (phone) await openScreen({ url, ready: `!!document.querySelector('${row} ${att}')` }, 390, 844);
  else await navigate(`${origin}/${url}`, `!!document.querySelector('${row} ${att}')`);
  await settle();
  const r = await evaluate(`(() => { const row = document.querySelector('${row}');
    // each item of the row: a tap wrapper (the phone's 44 px button) counts as the chip it holds
    const kind = (e) => e.matches('.st, :has(> .st)') ? 'state' : e.matches('.att, :has(> .att)') ? 'attention' : e.matches('${phone ? ".m-chipsd" : ".tdc"}') ? 'details' : e.matches('.hqc, :has(> .hqc), .peek') ? 'aside' : 'other:' + e.className;
    const kinds = [...row.children].filter((e) => e.getBoundingClientRect().width > 0).map(kind);
    return { kinds, att: [...row.querySelectorAll('${att}')].map((e) => e.textContent.trim()), line: document.querySelector('${details}').textContent.trim(),
      tokCount: /\btok\b/.test(document.querySelector('${phone ? ".m-tth" : ".thh"}').textContent),
      short: ${phone} ? [...row.children].filter((e) => e.matches('button')).map((e) => Math.round(e.getBoundingClientRect().height)).filter((h) => h < 44) : [] }; })()`);
  const counts = r.kinds.reduce((m, k) => ((m[k] = (m[k] ?? 0) + 1), m), {});
  check(counts.state === 1 && (counts.attention ?? 0) <= 1 && counts.details === 1 && r.kinds.every((k) => !k.startsWith("other")), `V0.quiet-header ${front}: the chip row holds more than the state, one attention chip and the details line ${JSON.stringify(r.kinds)}`);
  check(r.att.join("|") === "stack #7203 review +1", `V0.quiet-header ${front}: the attention chip ${JSON.stringify(r.att)}`);
  check(/Opus 5\.5/.test(r.line) && /acme\/api/.test(r.line) && !r.tokCount, `V0.quiet-header ${front}: the details line "${r.line}", or a count of tok in the header (${r.tokCount})`);
  if (phone) check(r.short.length === 0, `V0.quiet-header phone: a tap target under 44 px ${JSON.stringify(r.short)}`);
  await shot(`quiet-header-${front}.png`);
  await evaluate(`document.querySelector('${row} ${att}').closest('a, button').click()`);
  await waitFor(`[...document.querySelectorAll('[role=tab][aria-selected=true]')].some((b) => /^PR/.test(b.textContent))`, { what: "the PR tab" });
  const on = await evaluate(`[...document.querySelectorAll('${row} ${att}.on')].length`);
  check(on === 1, `V0.quiet-header ${front}: the pressed chip is not marked as the current PR`);
  // the details: every PR, in the same order on both fronts; a press on one opens the PR tab on it and closes them
  if (phone) await tapCenter(details, "document.querySelectorAll('.m-sheet .tdpr').length > 0");
  else {
    await evaluate(`document.querySelector('${details}').click()`);
    await waitFor(`document.querySelectorAll('.lcpop .tdpr').length > 0`, { what: "the details popover" });
  }
  await settle();
  const d = await evaluate(`[...document.querySelectorAll('${phone ? ".m-sheet" : ".lcpop"} .tdpr')].map((e) => e.textContent.trim())`);
  check(d.join("|") === "stack #7203 review|stack #7202 running|api #7201 ready|api #7200 merged", `V0.quiet-header ${front}: the details' PRs ${JSON.stringify(d)}`);
  await shot(`quiet-header-details-${front}.png`);
  await evaluate(`document.querySelectorAll('${phone ? ".m-sheet" : ".lcpop"} .tdpr')[1].click()`);
  await waitFor(`!document.querySelector('${phone ? ".m-sheet" : ".lcpop .tdpr"}')`, { what: "the details close" });
  await settle();
  const sel = await evaluate(`document.querySelector('.prv-sw .on, .prv-sw [aria-selected=true], .prv-sw [aria-pressed=true]')?.textContent ?? document.querySelector('.prv h2, .prv-t, .prv-title')?.textContent ?? ''`);
  check(/7202/.test(sel), `V0.quiet-header ${front}: a PR in the details does not open the PR tab on it ("${sel.slice(0, 80)}")`);
} catch (e) {
  failures.push(`V0.quiet-header ${front}: ${e.message}`);
}
});

// SPEC 0.5 V0.45, V0.runs-on-sheet: the thread ⋯ menu opens what runs the thread; the dialog says what happens to the conversation, and a
// confirmed handover leaves a divider that names both profiles.
section('V0.45', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await navigate(`${origin}/?mock=rail&open=t_triage`, "!!document.querySelector('.thh .tmenu-b')");
  await evaluate(`document.querySelector('.thh .tmenu-b')?.click()`);
  await waitFor(`!!document.querySelector('.tmenu-l [role=menuitem]')`, { soft: true });
  const it = await evaluate(`[...document.querySelectorAll('.tmenu-l [role=menuitem]')].map(b => b.textContent)`);
  check(it.some((x) => /Change model or provider…/.test(x)), `V0.45 desktop: no Change model or provider… in the ⋯ menu (${JSON.stringify(it)})`);
  await evaluate(`[...document.querySelectorAll('.tmenu-l [role=menuitem]')].find(b => /Change model or provider/.test(b.textContent))?.click()`);
  await waitFor(`!!document.querySelector('${SHEET_PICK}')`, { soft: true });
  await evaluate(pickOther);
  await waitFor(`!!document.querySelector('.dlg .ho-rung') && !document.querySelector('.dlg .ho-wait')`, { soft: true });
  const d = await evaluate(`({ dlg: !!document.querySelector('.dlg .ho-rung'), rung: document.querySelector('.dlg .ho-rung')?.textContent ?? '', to: document.querySelector('.dlg select')?.selectedOptions[0]?.textContent ?? '' })`);
  check(d.dlg && /^(Keeps the conversation|The new agent starts by reading|The current agent writes a summary)/.test(d.rung) && d.to !== "", `V0.45 desktop: the dialog does not show the target and the rung (${JSON.stringify(d)})`);
  const hw = await evaluate(PROFILE_WORDS);
  check(hw.length === 0, `V0.50 desktop: the handover dialog says profile (${JSON.stringify(hw)})`);
  await evaluate(`[...document.querySelectorAll('.dlg .df .btn')].find(b => b.textContent.trim().startsWith('Hand over'))?.click()`);
  await waitFor(`!document.querySelector('.dlg') && !!document.querySelector('.th .hodiv')`, { soft: true });
  const r = await evaluate(`({ dlg: !!document.querySelector('.dlg'), div: document.querySelector('.th .hodiv')?.textContent ?? '' })`);
  check(!r.dlg && r.div.startsWith("Handed over from ") && r.div.includes(` to ${d.to.replace(/ · [^·]*$/, "")}`), `V0.45 desktop: no divider after the handover (${JSON.stringify(r)})`);
} catch (e) {
  failures.push(`V0.45 desktop: ${e.message}`);
}
});

// SPEC V0.119 (amends V0.50): the gear at the bottom of the desktop rail opens Settings: the nav with four pages on the
// left, Providers open with its three providers; the dialog keeps one size on every page.
const COMMANDS = (action) => `(window.__fyrCommands ?? []).filter((c) => c.action === ${JSON.stringify(action)})`;
// V0.lens-quiet: the project filter (.pfb, both fronts) and the phone's section lens (.m-lensb) are menu buttons.
// LENS_ITEMS presses one, as the owner would, reads its menu's entries and closes it with Esc; LENS_PICK picks the
// entry whose label starts with `start`. LENS_PROJECTS is the project menu without its "All projects" entry.
const LENS_SEL = `.ctxm.lensm:not([data-ghost]), .m-scrim:not([data-ghost]) .m-sheet.lensm`;
const LENS_GONE = `.ctxm.lensm, .m-scrim .m-sheet.lensm`;
const LENS_WAIT = `async (gone) => { for (let i = 0; i < 100 && !!document.querySelector(gone ? ${JSON.stringify(LENS_GONE)} : ${JSON.stringify(LENS_SEL)}) === gone; i++) await new Promise((r) => setTimeout(r, 20)); }`;
const LENS_ITEMS = (btn) => `(async () => { const w = ${LENS_WAIT}; const b = document.querySelector(${JSON.stringify(btn)}); if (!b) return []; b.click(); await w(false); const m = document.querySelector(${JSON.stringify(LENS_SEL)}); if (!m) return [];
  const out = [...m.querySelectorAll('[role=menuitem]')].map((e) => ({ name: e.querySelector('.ctxm-t .ell')?.textContent ?? '', n: Number((/: (\\d+) thread/.exec(e.title) ?? [])[1] ?? -1), h: Math.round(e.getBoundingClientRect().height), on: e.getAttribute('aria-current') === 'true', count: e.querySelector('.lc')?.textContent ?? '',
    /* V0.menu-portal: nothing draws over the entry, at its far end either (the menu reaches past the inbox) */ top: (() => { const r = e.getBoundingClientRect(), y = r.top + r.height / 2; return [r.left + 8, r.right - 8].every((x) => e.contains(document.elementFromPoint(x, y))); })() }));
  m.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); await w(true);
  /* V0.lens-esc-commit: a lens that stayed open would take the next tap on its scrim; say so here, not in a later wait */ if (document.querySelector(${JSON.stringify(LENS_SEL)})) throw new Error('the lens did not close on Escape'); return out; })()`;
const LENS_PROJECTS = (root = "") => `${LENS_ITEMS(root + ".pfb")}.then((xs) => xs.slice(1))`;
const LENS_PICK = (btn, start) => `(async () => { const w = ${LENS_WAIT}; document.querySelector(${JSON.stringify(btn)})?.click(); await w(false);
  const it = [...document.querySelectorAll('${LENS_SEL} [role=menuitem]')].find((e) => (e.querySelector('.ctxm-t .ell')?.textContent ?? '').startsWith(${JSON.stringify(start)})); it?.click(); await w(true); return !!it; })()`;

section('V0.119 settings', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.rail .rgear')");
  const g = await evaluate(`(() => { const b = document.querySelector('.rail .rgear'); if (!b) return null; const r = b.getBoundingClientRect(); b.click(); return { below: r.top > window.innerHeight / 2, inside: r.bottom <= window.innerHeight + 0.5, noFoot: !document.querySelector('.rail .foot') }; })()`);
  check(!!g && g.below && g.inside && g.noFoot, `V0.50 desktop: no gear at the bottom of the rail (${JSON.stringify(g)})`);
  await waitFor(`document.querySelectorAll('.setpane .prow').length === 3`, { soft: true });
  await settle();
  const RECT = `(() => { const r = document.querySelector('.setpane')?.getBoundingClientRect(); return r ? [Math.round(r.width), Math.round(r.height)].join('x') : ''; })()`;
  const d = await evaluate(`({ title: document.querySelector('.setpane .setph h1')?.textContent ?? '', nav: [...document.querySelectorAll('.setpane .stn-i .stn-t')].map(e => e.textContent), caps: [...document.querySelectorAll('.setpane .stn-cap')].map(e => e.textContent).join('|'), on: document.querySelector('.setpane .stn-i[aria-current=page]')?.dataset.page ?? '', rows: document.querySelectorAll('.setpane .prow').length, size: ${RECT}, dlg: !!document.querySelector('.dlg') })`);
  check(!d.dlg && d.title === "Settings" && d.nav.join("|") === "This device|Sign-in|Hosts|Providers|Projects|Usage" && d.on === "providers" && d.rows === 3 && d.caps === "Only on this device|On your hosts" /* Decision 0049 (Pillar 5.1): 6 Settings pages in two scopes */, `V0.119 desktop: Settings is wrong (${JSON.stringify(d)})`);
  // SPEC V0.115, Decision 0049 (Pillar 5.1): Fyr's own calls is one unified group with a collapsible Per job disclosure.
  await waitFor(`!!document.querySelector('.setpane section.sacalls .sajobs-wrap button[aria-expanded]')`, { soft: true });
  await evaluate(`document.querySelector('.setpane section.sacalls .sajobs-wrap button[aria-expanded]')?.click()`);
  await waitFor(`document.querySelectorAll('.setpane section.sacalls select').length >= 4`, { soft: true });
  const sa = await evaluate(`(() => { const el = document.querySelector('.setpane .stp'); if (!el?.querySelector('section.sacalls')) return null;
    return { selects: [...el.querySelectorAll('section.sacalls select')].map(s => s.getAttribute('aria-label')), lines: [...el.querySelectorAll('.sajob .sr-d')].map(e => e.textContent),
      model: el.querySelector('select[aria-label="Model"]')?.selectedOptions[0]?.textContent ?? '', same: el.querySelector('select[aria-label="Thread titles"]')?.selectedOptions[0]?.textContent ?? '' }; })()`);
  check(!!sa && sa.selects.join("|") === "Provider|Model|Thread titles|Project setup" && sa.model === "Haiku (claude-haiku-5-5)" && sa.same === "Same as default" && sa.lines.length === 2 && sa.lines.every((l) => l === "Runs on Claude · claude-haiku-5-5"),
    `V0.115 desktop: the System agents section is wrong (${JSON.stringify(sa)})`);
  await shot("settings-providers-desktop.png");
  // The same size on all pages; each page shows its heading.
  const sizes = {};
  for (const page of ["projects", "hosts", "devices", "device", "usage", "providers"]) {
    await evaluate(`document.querySelector('.setpane .stn-i[data-page=${page}]').click()`);
    await waitFor(`document.querySelector('.setpane .stp')?.dataset.page === '${page}'`, { soft: true });
    await settle();
    sizes[page] = await evaluate(RECT);
    if (page !== "providers") await shot(`settings-${page}-desktop.png`);
  }
  check(new Set(Object.values(sizes)).size === 1 && sizes.providers === d.size, `V0.119 desktop: Settings pane changes size between pages (${JSON.stringify({ first: d.size, ...sizes })})`);
  // ↓ in the nav moves to the next page; the page follows the focus.
  await evaluate(`document.querySelector('.setpane .stn-i[data-page=providers]').focus()`);
  await key("ArrowDown");
  const kn = await evaluate(`({ page: document.querySelector('.setpane .stp')?.dataset.page, focus: document.activeElement?.dataset?.page })`);
  check(kn.page === "projects" && kn.focus === "projects", `V0.119 desktop: ↓ in the nav does not move to Projects (${JSON.stringify(kn)})`);
  // V0.settings-focus-sync: clicking a page and pressing ↓ right away keeps the focus on the next nav item (no
  // deferred effect or rAF from the click steals it onto the new page's heading).
  await evaluate(`document.querySelector('.setpane .stn-i[data-page=providers]').click()`);
  await waitFor(`document.querySelector('.setpane .stp')?.dataset.page === 'providers'`, { soft: true });
  await evaluate(`document.querySelector('.setpane .stn-i[data-page=providers]').focus()`);
  await send("Input.dispatchKeyEvent", { type: "rawKeyDown", key: "ArrowDown", code: "ArrowDown", windowsVirtualKeyCode: 40 });
  await send("Input.dispatchKeyEvent", { type: "keyUp", key: "ArrowDown", code: "ArrowDown" });
  await waitFor(`document.querySelector('.setpane .stp')?.dataset.page === 'projects'`, { soft: true });
  await frames();
  const kr = await evaluate(`({ page: document.querySelector('.setpane .stp')?.dataset.page, focus: document.activeElement?.dataset?.page })`);
  check(kr.page === "projects" && kr.focus === "projects", `V0.settings-focus-sync desktop: a click followed at once by ↓ in the nav loses the focus (${JSON.stringify(kr)})`);
  // A provider is a sub-page; its models are rows, not a text box; no key is in the page.
  await evaluate(`document.querySelector('.setpane .stn-i[data-page=providers]').click()`);
  await waitFor(`document.querySelectorAll('.setpane .prow').length === 3`, { soft: true });
  await evaluate(`document.querySelector('.setpane .prow[data-sub=claude]').click()`);
  await waitFor(`document.querySelectorAll('.setpane .model').length === 3`, { soft: true });
  await settle();
  const o = await evaluate(`({ ta: !!document.querySelector('.setpane .stp textarea'), keys: [...document.querySelectorAll('.setpane input[type=password]')].map(i => i.value), crumb: document.querySelector('.setpane .crumb')?.textContent ?? '', title: document.querySelector('.setpane .stp-h h2')?.textContent ?? '', models: [...document.querySelectorAll('.setpane .model .sr-t')].map(e => e.textContent), star: document.querySelector('.setpane .model .star[aria-pressed=true]')?.closest('.model')?.querySelector('.sr-t')?.textContent ?? '' })`);
  check(!o.ta && o.keys.every((k) => k === "") && /Providers/.test(o.crumb) && o.title === "Claude" && o.models.join("|") === "Opus 5.5|Sonnet 5.5|Haiku 5.5" && o.star === "Opus 5.5", `V0.119 desktop: the provider page is wrong (${JSON.stringify(o)})`);
  await shot("settings-provider-desktop.png");
  // Reorder from the keyboard: the second model's grip, Alt+↑, one provider.update with the two ids swapped; the focus stays on the moved row's grip.
  await evaluate(`document.querySelectorAll('.setpane .model .grip')[1].focus()`);
  await key("ArrowUp", "ArrowUp", 1);
  await waitFor(`${COMMANDS("provider.update")}.length === 1 && document.querySelector('.setpane .model .sr-t')?.textContent === 'Sonnet 5.5'`, { soft: true });
  const ro = await evaluate(`({ cmds: ${COMMANDS("provider.update")}.map(c => c.args), focus: document.activeElement?.getAttribute('aria-label') ?? '' })`);
  check(ro.cmds.length === 1 && JSON.stringify(ro.cmds[0].models) === JSON.stringify(["claude-sonnet-5-5", "claude-opus-5-5", "claude-haiku-5-5"]) && ro.focus === "Move Sonnet 5.5, 1 of 3", `V0.119 desktop: Alt+↑ on a grip does not move the model (${JSON.stringify(ro)})`);
  // Esc on a sub-page goes to its list and focuses the row it came from; Esc again closes Settings.
  await key("Escape");
  await waitFor(`document.querySelector('.setpane .stp')?.dataset.page === 'providers' && document.activeElement?.dataset?.sub === 'claude'`, { soft: true });
  const esc = await evaluate(`({ page: document.querySelector('.setpane .stp')?.dataset.page, focus: document.activeElement?.dataset?.sub ?? '' })`);
  check(esc.page === "providers" && esc.focus === "claude", `V0.119 desktop: Esc on a provider does not go back to its row (${JSON.stringify(esc)})`);
  await key("Escape");
  check(await evaluate(`!document.querySelector('.setpane')`), "V0.119 desktop: Esc on a page does not close Settings");
} catch (e) {
  failures.push(`V0.119 desktop: ${e.message}`);
}
});

// SPEC V0.119, V0.24: Settings closes every way, on every page, at desktop heights and on the phone. The owner could
// not close it (17 Nov): a host that never updated itself (a NixOS host) sent "updates": null, the Automation page threw
// on it, and the error left the app unable to render, so Close, Esc and the backdrop did nothing. The mock's second host
// (&hosts=2) sends that null. Desktop at 700 and 900 px: open Settings at Automation (both hosts' Updates show, no crash
// card), then close it by the × (a real mouse click at its centre, which must be the ×), Esc, and a press on the
// backdrop; each time the dialog is gone and the gear opens it again. Back is not a way on the desktop: V0.145 (5) keeps
// dialogs out of the history. Phone: Automation is a screen; its Back goes to the Settings list, and the browser's back
// from there leaves Settings.
for (const [w, hh, phone] of [[1280, 700, false], [1280, 900, false], [390, 844, true]]) section(`V0.119 settings closes ${phone ? "phone" : `desktop ${hh}`}`, async (h) => {
  const { send, evaluate, waitFor, settle, navigate, tapCenter } = h;
  const ctx = `V0.119 settings closes ${phone ? "phone" : `desktop ${w}x${hh}`}`;
try {
  // Decision 0049 (Pillar 5.1): each host's Updates & Automation tab sits behind its host tab on Hosts (and legacy
  // ?settings=automation redirects there), showing desk's updates and lab's null-updates host without a crash card.
  const UPD = `(() => { const h = document.querySelector('.stp .htabs .htab[aria-selected=true]')?.dataset.host; const t = document.querySelector('.stp')?.textContent ?? ''; return (h === 'desk' ? /v1\\.0\\.0/.test(t) && !!document.querySelector('section[aria-label="Updates"]') : false) && !document.querySelector('.crash'); })()`;
  const UPD_OF = (name) => `(() => { const b = [...document.querySelectorAll('.stp .htabs .htab')].find((x) => x.dataset.host === '${name}'); b?.click(); return true; })()`;
  // V0.host-tabs-visible: the switcher itself is on screen at its own height, not collapsed to its border. Clicking a tab
  // through the DOM works even when the strip is invisible, so the strip is measured, not just its tabs.
  const stripOf = () => evaluate(`(() => { const b = document.querySelector('.stp .htabs, .m-settings .htabs'); if (!b) return null; const r = b.getBoundingClientRect(), on = b.querySelector('.htab.on') ?? b.querySelector('.htab'); const o = on?.getBoundingClientRect(); return { h: Math.round(r.height), w: Math.round(r.width), top: Math.round(r.top), bottom: Math.round(r.bottom), vh: innerHeight, onH: o ? Math.round(o.height) : 0 }; })()`);
  const stripShown = async () => { const s = await stripOf(); return !!s && s.h >= 30 && s.onH >= 30 && s.bottom > s.top && s.bottom <= s.vh && s.w > 0; };
  // V0.settings-ia: the list that threw on "updates": null (the code is `v.updates.slice`) is Update history on the
  // host's Updates & Automation tab: opening it on lab (null) and desk (rows) renders without a crash card.
  const history = async () => {
    for (const [host, want] of [["lab", "empty"], ["desk", "rows"]]) {
      await navigate(`${origin}/?mock=rail&hosts=2&${phone ? "settings" : "dialog=settings&page"}=hosts/${host}/updates`, `!!document.querySelector('section[aria-label="Update history"] .sg-c') || !!document.querySelector('.crash')`);
      const r = await evaluate(`({ crash: [...document.querySelectorAll('.crash')].map((e) => e.textContent), rows: document.querySelectorAll('section[aria-label="Update history"] .sg-c .sr').length, empty: /No updates yet on this host/.test(document.querySelector('section[aria-label="Update history"]')?.textContent ?? ''), host: document.querySelector('.stp')?.dataset.page })`);
      check(!r.crash.length && r.host === `hosts/${host}` && (want === "empty" ? r.empty && r.rows === 0 : r.rows >= 2 && !r.empty), `${ctx}: ${host}'s Update history does not show without a crash (${JSON.stringify(r)})`);
    }
  };
  if (phone) {
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: true });
    await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
    await history();
    await navigate(`${origin}/?mock=rail&hosts=2&settings=automation`, "!!document.querySelector('.m-settings .stp')");
    await waitFor(UPD, { soft: true });
    check(await evaluate(UPD), `${ctx}: legacy ?settings=automation does not show desk's Updates without a crash (${await evaluate("[...document.querySelectorAll('.crash')].map((e) => e.textContent).join(' | ')")})`);
    check(await stripShown(), `${ctx}: Hosts Updates tab strip is not shown (${JSON.stringify(await stripOf())})`);
    // The null-updates host has its own tab: opening it is no crash either.
    await evaluate(UPD_OF("lab"));
    await waitFor(`document.querySelector('.stp .htabs .htab[aria-selected=true]')?.dataset.host === 'lab'`, { soft: true });
    const labUpd = await evaluate(`({ crash: [...document.querySelectorAll('.crash')].map((e) => e.textContent), line: /nix-d8b9560/.test(document.body.textContent) })`);
    check(!labUpd.crash.length && labUpd.line, `${ctx}: lab's Updates tab does not show its version without a crash (${JSON.stringify(labUpd)})`);
    await tapCenter(".m-settings .m-nh .b44[aria-label=Back]", "!document.querySelector('.m-settings .stp')");
    await waitFor("!!document.querySelector('.m-settings .stn') && !document.querySelector('.m-settings .stp')", { soft: true });
    check(await evaluate("!!document.querySelector('.m-settings .stn') && !document.querySelector('.m-settings .stp')"), `${ctx}: Back on Hosts does not go to the Settings list`);
    await evaluate("history.back()");
    await waitFor("!document.querySelector('.m-settings') && !!document.querySelector('.m-app')", { soft: true });
    check(await evaluate("!document.querySelector('.m-settings')"), `${ctx}: back from the Settings list does not leave Settings`);
    return;
  }
  await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
  await history();
  await navigate(`${origin}/?mock=rail&hosts=2`, "!!document.querySelector('.rail .rgear')");
  // A page that throws can leave the app re-rendering without end, so a step never returns: the closes have 60 s.
  await Promise.race([closes(), sleep(60_000).then(() => { throw new Error("Settings did not close within 60 s (the page stopped answering)"); })]);
  async function closes() {
  const open = async (how) => {
    await evaluate("document.querySelector('.rail .rgear').click()");
    await waitFor("!!document.querySelector('.setpane .stn-i[data-page=providers]')", { soft: true });
    await evaluate("document.querySelector('.setpane .stn-i[data-page=providers]')?.click()");
    await waitFor(`document.querySelector('.setpane .stp')?.dataset.page === 'providers' && !!document.querySelector('.setpane .htabs')`, { soft: true });
    check(await stripShown(), `V0.host-tabs-visible desktop ${hh}: Providers' host tab strip is not shown (${JSON.stringify(await stripOf())})`);
    await settle();
    const s = await evaluate(`({ open: !!document.querySelector('.setpane'), page: document.querySelector('.setpane .stp')?.dataset.page ?? null, crash: [...document.querySelectorAll('.crash')].map((e) => e.textContent) })`);
    check(s.open && s.page === "providers" && !s.crash.length, `${ctx}: Settings at Providers before closing by ${how} (${JSON.stringify(s)})`);
  };
  const mouse = async (x, y) => {
    await send("Input.dispatchMouseEvent", { type: "mouseMoved", x, y });
    await send("Input.dispatchMouseEvent", { type: "mousePressed", x, y, button: "left", buttons: 1, clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", x, y, button: "left", buttons: 0, clickCount: 1 });
  };
  const gone = async (how) => {
    await waitFor("!document.querySelector('.setpane')", { soft: true });
    check(await evaluate("!document.querySelector('.setpane')"), `${ctx}: ${how} does not close Settings`);
  };
  // The ×: in the window, and the element at its centre is the × (nothing covers it).
  await open("the ×");
  const x = await evaluate(`(() => { const b = document.querySelector('.setpane .setph .x'); if (!b) return null; const r = b.getBoundingClientRect(), cx = r.left + r.width / 2, cy = r.top + r.height / 2, top = document.elementFromPoint(cx, cy); return { c: [cx, cy], inView: r.top >= 0 && r.bottom <= innerHeight && r.left >= 0 && r.right <= innerWidth, hit: !!top && (top === b || b.contains(top)), top: top?.className ?? null }; })()`);
  check(!!x && x.inView && x.hit, `${ctx}: the × is out of view or covered (${JSON.stringify(x)})`);
  if (x) await mouse(x.c[0], x.c[1]);
  await gone("the ×");
  await open("Esc");
  await h.key("Escape");
  await gone("Esc");
  // The lighthouse mark in the rail navigates to Status (home) and closes Settings.
  await open("the lighthouse mark");
  await evaluate("document.querySelector('.rail .brand').click()");
  await gone("the lighthouse mark");
  // And it opens again.
  await open("reopening");
  }
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// SPEC V0.119 (3): save at once. A colour swatch on a project's page sends one project.update with the colour and no
// name, and "Saved" shows beside the title for 2 s.
section('V0.119 (3)', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await navigate(`${origin}/?mock=rail&dialog=settings&page=projects/p_web`, "!!document.querySelector('.setpane .pedit .sw')");
  await settle();
  const pg = await evaluate(`({ save: [...document.querySelectorAll('.setpane .pedit button')].some(b => b.textContent.trim() === 'Save'), tabs: [...document.querySelectorAll('.setpane .pedit .set-tabs [role=tab]')].map(e => e.textContent.replace(/\\d+$/, '').trim()), groups: [...document.querySelectorAll('.setpane .pedit .set-tabpanel > .sg > .sg-h .sg-t')].map(e => e.textContent), title: document.querySelector('.setpane .stp-h h2')?.textContent })`);
  check(!pg.save && pg.tabs.join("|") === "General|Agents & Policy|Playbook|Schedule & Lifecycle" && pg.groups.join("|") === "Identity|Folder|Group|Show on this device" && pg.title === "acme/web", `V0.119 desktop: the project page (${JSON.stringify(pg)})`);
  await shot("settings-project-desktop.png");
  await evaluate(`document.querySelector('.setpane .pedit .sw:not(.on)').click()`);
  await waitFor(`${COMMANDS("project.update")}.length >= 1 && !!document.querySelector('.setpane .stp-h .saved')`, { soft: true });
  const c = await evaluate(`({ cmds: ${COMMANDS("project.update")}.map(c => Object.keys(c.args).sort().join(',')), saved: !!document.querySelector('.setpane .stp-h .saved') })`);
  check(c.cmds.length === 1 && c.cmds[0] === "color,id" && c.saved, `V0.119 desktop: a swatch does not save its colour alone at once (${JSON.stringify(c)})`);
  // It goes again; that it shows for 2 s is test/saved.test.ts's, on a fake clock.
  check(await waitFor(`!document.querySelector('.setpane .stp-h .saved')`, { soft: true }), "V0.119 desktop: Saved never goes");
} catch (e) {
  failures.push(`V0.119 desktop save at once: ${e.message}`);
}
});

// SPEC V0.119 (5), V0.calm-5x: the rail hides the bell while notifications are not blocked (Settings → This device
// holds the toggle); when notifications are blocked it shows and opens Settings on This device.
section('V0.119 (5)', async (h) => {
  const { evaluate, navigate } = h;
try {
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.rail .rgear')");
  check(!(await evaluate(`!!document.querySelector('.rail .bell')`)), "V0.119 desktop: the rail still shows the bell while notifications are not blocked");
} catch (e) {
  failures.push(`V0.119 desktop bell: ${e.message}`);
}
});

// SPEC V0.119: every page in the dark theme renders (screenshots only).
section('V0.119', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "dark" }] });
  for (const page of ["providers", "providers/claude", "providers/new", "projects", "projects/p_fyr", "hosts", "hosts/add", "hosts/desk", "devices", "device", "usage"]) {
    await navigate(`${origin}/?mock=rail&dialog=settings&page=${page}`, "!!document.querySelector('.setpane .stp-h h2')");
    await settle();
    await shot(`settings-${page.replace("/", "-")}-dark-desktop.png`);
  }
} catch (e) {
  failures.push(`V0.119 desktop dark: ${e.message}`);
} finally {
  await send("Emulation.setEmulatedMedia", { features: [] });
}
});

// SPEC V0.119 (4), phone: the Reorder mode shows ↑ and ↓ of 44 px and no × or star; ↓ on the first row swaps it with
// the second (one provider.update); Done brings the rows back. The phone's More sheet lost Notifications and Theme.
section('V0.119 (4), phone', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
  await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
  await navigate(`${origin}/?mock=rail&settings=providers/claude`, "document.querySelectorAll('.m-settings .model').length === 3");
  await settle();
  await tapCenter(".m-settings .btn.reo", "!!document.querySelector('.m-settings .model .mv')");
  const r = await evaluate(`({ mv: [...document.querySelectorAll('.m-settings .model .mv .xb')].map(b => Math.round(b.getBoundingClientRect().height)), others: document.querySelectorAll('.m-settings .model [aria-label^="Remove"], .m-settings .model .star, .m-settings .model [role=switch]').length })`);
  check(r.mv.length === 6 && r.mv.every((h) => h >= 44) && r.others === 0, `V0.119 phone: the Reorder mode (${JSON.stringify(r)})`);
  await shot("settings-reorder-phone.png");
  await tapCenter(".m-settings .model .mv .xb[aria-label='Move Opus 5.5 down']", `${COMMANDS("provider.update")}.length === 1`);
  await waitFor(`document.querySelector('.m-settings .model .sr-t')?.textContent === 'Sonnet 5.5'`, { soft: true });
  const sw = await evaluate(`${COMMANDS("provider.update")}.map(c => c.args.models)`);
  check(sw.length === 1 && JSON.stringify(sw[0]) === JSON.stringify(["claude-sonnet-5-5", "claude-opus-5-5", "claude-haiku-5-5"]), `V0.119 phone: ↓ on the first model does not swap it (${JSON.stringify(sw)})`);
  await tapCenter(".m-settings .sg-h .btn.p", "!document.querySelector('.m-settings .model .mv')");
  // V0.120: an On row ends in its switch (× is only on a hand-typed model that is off).
  check(await evaluate(`document.querySelectorAll('.m-settings .model [role=switch]').length === 3`), "V0.119 phone: Done does not bring the rows back");

  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.m-ih .mmore')");
  await tapCenter(".m-ih .mmore", "!!document.querySelector('.m-sheet .m-mi')");
  await waitFor(`/need you/.test([...document.querySelectorAll('.m-sheet .m-mi')].find((b) => b.textContent.startsWith('Settings'))?.textContent ?? '')`, { soft: true });
  const more = await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi')].map((b) => ({ label: b.querySelector('.ell')?.firstChild?.textContent ?? '', right: b.querySelector('.w')?.textContent ?? '', sub: b.querySelector('small')?.textContent ?? '' }))`);
  check(more.map((x) => x.label).join("|") === "Select threads|Status|Changes|Host load|Settings" && more.find((x) => x.label === "Settings")?.right === "3 need you" && more.find((x) => x.label === "Settings")?.sub === "Sign-in 1 · Providers 1 · Projects 1" /* V0.settings-ia, V0.playbook-surface, V0.ux-shell-routing-scope: Filter by project lives in ScopeFilterBar and tool details lives in Settings → This device */, `V0.119 phone: the More sheet (${JSON.stringify(more)})`);
} catch (e) {
  failures.push(`V0.119 phone: ${e.message}`);
} finally {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
}
});

// SPEC V0.120: the model chooser. A provider's Models group has On (★, a switch, the default's locked) and Off (by
// name, New marked); a switch sends the whole on-list; Refresh sends provider.refreshModels; Gone and Added by hand
// show on DeepSeek; a provider with 40 models has a search that filters both parts and says "N of 40 match".
section('V0.120', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail&dialog=settings&page=providers/claude`, "document.querySelectorAll('.setpane .model').length === 3 && document.querySelectorAll('.setpane .omodel').length === 3");
  const m = await evaluate(`({ subs: [...document.querySelectorAll('.setpane .models .sg-sub')].map(e => e.textContent), on: [...document.querySelectorAll('.setpane .model .sr-t')].map(e => e.textContent), off: [...document.querySelectorAll('.setpane .omodel .sr-t')].map(e => e.textContent),
    newTag: !!document.querySelector('.setpane .omodel[data-model="claude-fable-5-2"] .tag.new'), sw: document.querySelectorAll('.setpane .model [role=switch][aria-checked=true]').length, line: document.querySelector('.setpane .models .mchk')?.textContent ?? '' })`);
  check(m.subs.join("|") === "On · offered in every model picker, in this order|Off · 3" && m.on.join("|") === "Opus 5.5|Sonnet 5.5|Haiku 5.5" && m.off.join("|") === "Fable 5.2New|Haiku 5.4|Sonnet 5.4" && m.newTag && m.sw === 3 && /^Checked \d+ min ago$/.test(m.line),
    `V0.120 desktop: the Models group (${JSON.stringify(m)})`);
  await shot("models-desktop.png");
  // The default's switch is locked: pressing it says why on its row and sends nothing.
  await evaluate(`document.querySelector('.setpane .model[data-model="claude-opus-5-5"] [role=switch]').click()`);
  await waitFor(`/Star another model first/.test(document.querySelector('.setpane .model[data-model="claude-opus-5-5"]')?.textContent ?? '')`, { soft: true });
  const lk = await evaluate(`({ err: document.querySelector('.setpane .model[data-model="claude-opus-5-5"] .sr-d.err')?.textContent ?? '', cmds: ${COMMANDS("provider.update")}.length })`);
  check(lk.err === "Star another model first." && lk.cmds === 0, `V0.120 desktop: the default's switch is not locked (${JSON.stringify(lk)})`);
  // Turning Fable on puts it at the end of On.
  await evaluate(`document.querySelector('.setpane .omodel[data-model="claude-fable-5-2"] [role=switch]').click()`);
  await waitFor(`document.querySelectorAll('.setpane .model').length === 4`, { soft: true });
  const on = await evaluate(`({ cmds: ${COMMANDS("provider.update")}.map(c => c.args.models), last: [...document.querySelectorAll('.setpane .model')].pop()?.dataset.model })`);
  check(on.cmds.length === 1 && JSON.stringify(on.cmds[0]) === JSON.stringify(["claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2"]) && on.last === "claude-fable-5-2", `V0.120 desktop: a switch does not turn the model on at the end (${JSON.stringify(on)})`);
  await evaluate(`[...document.querySelectorAll('.setpane .models .sg-h .lnk')].find(b => b.textContent === 'Check now')?.click()`);
  await waitFor(`${COMMANDS("provider.refreshModels")}.length === 1`, { soft: true });
  const rf = await evaluate(`({ cmds: ${COMMANDS("provider.refreshModels")}.map(c => c.args.id), line: document.querySelector('.setpane .models .mchk')?.textContent ?? '' })`);
  check(rf.cmds.join() === "claude" && rf.line === "Checked just now", `V0.120 desktop: Refresh (${JSON.stringify(rf)})`);
  // DeepSeek: Gone on an on model, × only on the hand-typed model that is off.
  await navigate(`${origin}/?mock=rail&dialog=settings&page=providers/claudeDeepseek&providers=checkfail`, "document.querySelectorAll('.setpane .model').length === 3");
  const ds = await evaluate(`({ gone: !!document.querySelector('.setpane .model[data-model="deepseek-coder"] .tag.gone'), hand: !!document.querySelector('.setpane .omodel[data-model="my-finetune-v3"] .tag'), x: [...document.querySelectorAll('.setpane .models [aria-label^="Remove"]')].map(b => b.getAttribute('aria-label')), foot: (() => { const f = document.querySelector('.setpane .models .sg-f.err'); return f ? f.textContent.slice(0, f.textContent.length - (f.querySelector('.sg-how')?.textContent.length ?? 0)) : ''; })() /* V0.settings-calm: without the How it works after it */, line: document.querySelector('.setpane .models .mchk')?.textContent ?? '' })`);
  check(ds.gone && ds.hand && ds.x.join() === "Remove my-finetune-v3" && /^Could not list the models: .*401\. The list below is the one from yesterday; it still works\.$/.test(ds.foot) && ds.line === "Last checked yesterday 14:02",
    `V0.120 desktop: DeepSeek's marks and failed check (${JSON.stringify(ds)})`);
  await shot("models-failed-desktop.png");
  // 40 models: search filters both parts; the header counts the matches; reorder is off while it has text.
  await navigate(`${origin}/?mock=rail&dialog=settings&page=providers/router&providers=many`, "!!document.querySelector('.setpane .models input[type=search]')");
  await evaluate(`document.querySelector('.setpane .models input[type=search]').focus()`);
  await send("Input.insertText", { text: "sonnet" });
  await settle();
  const sr = await evaluate(`({ line: document.querySelector('.setpane .models .mchk')?.textContent ?? '', rows: [...document.querySelectorAll('.setpane .models :is(.model,.omodel)')].map(r => r.dataset.model), more: document.querySelector('.setpane .models .more')?.textContent ?? '', grips: document.querySelectorAll('.setpane .models .grip').length })`);
  // While searching, Off shows three matches and "Show N more".
  const hidden = Number(sr.line.split(" ")[0]) - sr.rows.length;
  check(/^\d+ of 40 match$/.test(sr.line) && sr.rows.length > 0 && sr.rows.every((x) => x.includes("sonnet")) && (hidden === 0 ? sr.more === "" : sr.more === `Show ${hidden} more`) && sr.grips === 0, `V0.120 desktop: the search over 40 models (${JSON.stringify(sr)})`);
  await shot("models-search-desktop.png");
  // A thread on a model that is off: its chip and its sheet say "(off)".
  await navigate(`${origin}/?mock=rail&open=t_triage`, "!!document.querySelector('.thh .tmenu-b')");
  // V0.quiet-header: the agent pill is in the details the header's quiet line opens
  await evaluate(`document.querySelector('.thh .tdc').click()`);
  await waitFor(`!!document.querySelector('.lcpop .agp')`, { soft: true });
  const chip = await evaluate(`[...document.querySelectorAll('.lcpop .agp .ags.agm .agt')].map(e => e.textContent).join('|')`);
  await evaluate(`document.querySelector('.thh .tdc').click()`);
  await evaluate(`document.querySelector('.thh .tmenu-b')?.click()`);
  await waitFor(`!!document.querySelector('.tmenu-l [role=menuitem]')`, { soft: true });
  await evaluate(`[...document.querySelectorAll('.tmenu-l [role=menuitem]')].find(b => /Change model or provider/.test(b.textContent))?.click()`);
  await waitFor(`!!document.querySelector('.dlg .ho-from')`, { soft: true });
  const ho = await evaluate(`document.querySelector('.dlg .ho-from')?.textContent ?? ''`);
  check(/opus 5\.4 \(off\)/.test(chip) && /Now Claude · Opus 5\.4 \(off\)/.test(ho), `V0.120 desktop: a model that is off ("${chip}", "${ho}")`);
  await shot("handover-off-desktop.png");
} catch (e) {
  failures.push(`V0.120 desktop: ${e.message}`);
}
});

// Found live 16 Nov, after the V0.120 deploy (&providers=live is shaped like the live rows): the Providers rows say
// how many of the reported models are on; a Claude login whose check only had Fyr's known list says so in the foot;
// OpenRouter's 380 models render with search, "Show N more" and Refresh, on the desktop and the phone.
for (const [w, h, phone] of [[1280, 800, false], [390, 844, true]]) section(`live providers ${w}`, async ({ send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, shot }) => {
  const at = phone ? ".m-settings" : ".setpane";
  const url = (page) => (phone ? `${origin}/?mock=rail&providers=live&settings=${page}` : `${origin}/?mock=rail&providers=live&dialog=settings&page=${page}`);
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: phone, maxTouchPoints: phone ? 5 : 0 });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: phone });
    await navigate(url("providers"), `document.querySelectorAll('${at} .prow').length === 3`);
    const rows = await evaluate(`[...document.querySelectorAll('${at} .prow .sr-d')].map(e => e.textContent)`);
    check(rows[0]?.includes("3 of 4 models on") && rows[2]?.includes("1 of 380 models on"), `live ${w}: the Providers rows (${JSON.stringify(rows)})`);
    await navigate(url("providers/claudeAlt"), `document.querySelectorAll('${at} .model').length === 3`);
    const c = await evaluate(`({ off: document.querySelectorAll('${at} .omodel').length, foot: document.querySelector('${at} .models .sg-f')?.textContent ?? '' })`);
    check(c.off === 1 && /Fyr's known list/.test(c.foot), `live ${w}: a Claude login on the known list (${JSON.stringify(c)})`);
    await navigate(url("providers/claudeDeepseek"), `document.querySelectorAll('${at} .omodel').length > 0`);
    const o = await evaluate(`({ on: document.querySelectorAll('${at} .model').length, off: document.querySelectorAll('${at} .omodel').length, sub: [...document.querySelectorAll('${at} .models .sg-sub')].map(e => e.textContent), more: document.querySelector('${at} .models .more')?.textContent ?? '', refresh: [...document.querySelectorAll('${at} .models .lnk')].some(b => b.textContent === 'Check now'), search: document.querySelector('${at} .models input[type=search]')?.placeholder ?? '' })`);
    check(o.on === 1 && o.off === 8 && o.sub[1] === "Off · 379" && o.more === "Show 371 more" && o.refresh && o.search === "Search 380 models", `live ${w}: OpenRouter's 380 models (${JSON.stringify(o)})`);
    await evaluate(`document.querySelector('${at} .models input[type=search]').focus()`);
    await send("Input.insertText", { text: "anthropic" });
    await settle();
    const q = await evaluate(`({ line: document.querySelector('${at} .models .mchk')?.textContent ?? '', rows: [...document.querySelectorAll('${at} .models :is(.model,.omodel)')].map(r => r.dataset.model) })`);
    check(q.line === "38 of 380 match" && q.rows.length === 4 && q.rows.every((x) => x.startsWith("anthropic/")), `live ${w}: the search over 380 models (${JSON.stringify(q)})`);
    await shot(`live-openrouter-${phone ? "phone" : "desktop"}.png`);
  } catch (e) {
    failures.push(`live ${w}: ${e.message}`);
  }
});

// V0.provider-link-settings (#499): an account on several hosts has one row above the host tabs, naming its hosts, and
// under a tab only a pointer to it; its page lists each host's login and models and unlinks; two hosts with one login
// are offered as one, and a host that does not store the link is named on that row.
for (const [w, h, phone] of [[1280, 800, false], [390, 844, true], [320, 568, true]]) section(`provider links ${w}`, async ({ send, evaluate, waitFor, settle, navigate, shot }) => {
  const ctx = `provider links ${w}`;
  const at = phone ? ".m-settings" : ".setpane";
  const url = (mode, page) => `${origin}/?mock=rail&hosts=2&linked=${mode}&${phone ? "settings=" : "dialog=settings&page="}${page}`;
  const read = `(() => { const t = (e) => e?.textContent.trim() ?? ''; const g = document.querySelector('${at} .plinks');
    return { rows: [...(g?.querySelectorAll('.prow') ?? [])].map((r) => [t(r.querySelector('.sr-t')), t(r.querySelector('.sr-d')), t(r.querySelector('.pst'))]), offer: t(g?.querySelector('.plink-offer .sr-d')), alert: !!g?.querySelector('.plink-offer [role=alert]'),
      pointer: t(document.querySelector('${at} .hpart .plink .sr-d')), full: [...document.querySelectorAll('${at} .hpart .prow:not(.plink) .sr-t')].map(t),
      hosts: [...document.querySelectorAll('${at} .plink-host')].map((r) => [r.dataset.host, t(r.querySelector('.sr-d')), t(r.querySelector('.pst'))]), differ: t(document.querySelector('${at} .plink-differ .sr-d')),
      wide: [...document.querySelectorAll('${at} :is(.plinks,.plink-hosts) *')].filter((e) => e.getBoundingClientRect().right > innerWidth + 0.5).length, small: ${phone} ? [...document.querySelectorAll('${at} :is(.plinks,.plink-hosts) button')].map((e) => Math.round(e.getBoundingClientRect().height)).filter((x) => x < 44) : [] }; })()`;
  const fits = (d, what) => check(d.wide === 0 && d.small.length === 0, `${ctx} ${what}: past the edge or under 44 px ${JSON.stringify([d.wide, d.small])}`);
  const press = (sel, word) => evaluate(`[...document.querySelectorAll('${at} ${sel} button')].find((b) => b.textContent === '${word}').click()`);
  const sent = () => evaluate(`(window.__fyrCommands ?? []).filter((c) => c.action.startsWith('front.provider')).map((c) => [c.action, c.args])`);
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: phone, maxTouchPoints: phone ? 5 : 0 });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: phone });
    // Linked, with a long name: one row, and a pointer under the tab.
    await navigate(url("long", "providers"), `!!document.querySelector('${at} .plinks .prow') && !!document.querySelector('${at} .hpart .plink')`);
    await settle();
    let d = await evaluate(read);
    check(d.rows.length === 1 && d.rows[0][0].startsWith("Claude (acme") && d.rows[0][1].startsWith("desk and lab") && !d.offer, `${ctx}: the account's one row ${JSON.stringify(d)}`);
    check(d.pointer === "Listed above, with lab" && !d.full.some((x) => x.startsWith("Claude (acme")), `${ctx}: a second full row under the host ${JSON.stringify(d)}`);
    fits(d, "linked");
    await shot(`plinks-linked-${w}.png`);
    // One login missing: the row says on which host, and opens it.
    await navigate(url("login", "providers"), `!!document.querySelector('${at} .plinks .prow')`);
    await settle();
    d = await evaluate(read);
    check(d.rows[0]?.[1].includes("lab needs a login") && d.rows[0][2] === "Needs a login", `${ctx}: a login missing on lab ${JSON.stringify(d.rows)}`);
    await evaluate(`document.querySelector('${at} .plinks .prow').click()`);
    await waitFor(`document.querySelectorAll('${at} .plink-host').length === 2`, { what: "the account's page" });
    await settle();
    d = await evaluate(read);
    check(d.hosts[1][0] === "lab" && d.hosts[1][2] === "Needs a login" && d.hosts[1][1].startsWith("Shown below") && d.hosts[0][2] === "Ready" && /Opus/.test(d.hosts[0][1]), `${ctx}: each host's login and models ${JSON.stringify(d.hosts)}`);
    fits(d, "page");
    // Unlink: two plain providers again.
    await press(".plink-hosts", "Unlink");
    await waitFor(`!document.querySelector('${at} .plink-host')`, { what: "the unlinked page" });
    check(JSON.stringify((await sent()).map((c) => c[0])) === '["front.providerUnlink"]', `${ctx}: unlink sent ${JSON.stringify(await sent())}`);
    // The logins differ: full rows under the hosts again, and the page says so.
    await navigate(url("differ", "providers/desk/claude"), `!!document.querySelector('${at} .plink-differ')`);
    d = await evaluate(read);
    check(/different accounts/.test(d.differ), `${ctx}: logins that differ ${JSON.stringify(d.differ)}`);
    await shot(`plinks-differ-${w}.png`);
    await navigate(url("differ", "providers"), `document.querySelectorAll('${at} .hpart .prow').length === 3`);
    d = await evaluate(read);
    check(!d.rows.length && !d.offer && !d.pointer && d.full[0] === "Claude", `${ctx}: logins that differ still show as one ${JSON.stringify(d)}`);
    // The offer: one press links.
    await navigate(url("offer", "providers"), `!!document.querySelector('${at} .plink-offer')`);
    await press(".plink-offer", "Link");
    await waitFor(`!!document.querySelector('${at} .plinks .prow')`, { what: "the linked row" });
    d = await evaluate(read);
    check(!d.offer && d.rows.length === 1 && (await sent()).length === 1, `${ctx}: the offer did not link ${JSON.stringify(d)}`);
    // A host that does not store it is named, and the offer stays to finish it.
    await navigate(url("fail", "providers"), `!!document.querySelector('${at} .plink-offer')`);
    await press(".plink-offer", "Link");
    await waitFor(`!!document.querySelector('${at} .plink-offer [role=alert]')`, { what: "the failure" });
    await settle();
    d = await evaluate(read);
    check(/^Stored on desk, not on lab\. lab needs an update/.test(d.offer) && !d.rows.length, `${ctx}: a partly stored link ${JSON.stringify(d)}`);
    fits(d, "partly stored");
    await shot(`plinks-partly-${w}.png`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// V0.provider-mcp: a Claude provider's MCP servers, one component on the desktop and the phone. The rows say each
// server's status and where it is configured; Sign in only where one is needed, Remove only where Fyr can remove it
// (not a plugin's or a connector's); the note says which providers share the config; Add server opens a form in place
// whose fields follow the transport; Sign in shows the link and the field for the redirect address. All at 44 px on
// the phone (the screens pass measures that).
for (const [w, h, phone] of [[1280, 800, false], [390, 844, true]]) section(`provider mcp ${w}`, async ({ send, evaluate, waitFor, settle, navigate, shot }) => {
  const at = phone ? ".m-settings" : ".setpane";
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: phone, maxTouchPoints: phone ? 5 : 0 });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: phone });
    await navigate(phone ? `${origin}/?mock=rail&settings=providers/claude` : `${origin}/?mock=rail&dialog=settings&page=providers/claude`, `document.querySelectorAll('${at} .mcps').length === 6`);
    const row = (n) => `document.querySelector('${at} .mcps[data-mcp="${n}"]')`;
    const btns = (n) => `[...(${row(n)}?.querySelectorAll('button') ?? [])].map(b => b.textContent.trim())`;
    const r = await evaluate(`({ shared: document.querySelector('${at} .mcpshared')?.textContent ?? '', line: document.querySelector('${at} .mcp .mchk')?.textContent ?? '',
      docs: ${btns("docs-search")}, tracker: ${btns("tracker")}, plugin: ${btns("plugin:acme:tools")}, conn: ${btns("claude.ai Acme Docs")}, render: ${row("render")}?.textContent ?? '' })`);
    check(/^Shared with DeepSeek/.test(r.shared) && /^Checked/.test(r.line) && r.docs.join("|") === "Sign in|Remove…" && r.tracker.join("|") === "Sign out|Remove…" && r.plugin.join("|") === "Sign in" && r.conn.length === 0 && /Failed/.test(r.render) && /uvx/.test(r.render),
      `mcp ${w}: the rows (${JSON.stringify(r)})`);
    // Add server: the form in place, URL and headers for HTTP, command, arguments and env for stdio.
    await evaluate(`[...document.querySelectorAll('${at} .mcp button')].find(b => b.textContent.trim() === 'Add server…').click()`);
    await waitFor(`!!document.querySelector('${at} .mcpadd select[aria-label=Transport]')`);
    const http = await evaluate(`[...document.querySelectorAll('${at} .mcpadd .fld > span')].map(e => e.textContent)`);
    await evaluate(`(() => { const s = document.querySelector('${at} .mcpadd select'); s.value = 'stdio'; s.dispatchEvent(new Event('change', { bubbles: true })); })()`);
    await settle();
    const stdio = await evaluate(`[...document.querySelectorAll('${at} .mcpadd .fld > span')].map(e => e.textContent)`);
    check(http.join("|").startsWith("Name|Transport|URL|Headers") && stdio.join("|").startsWith("Name|Transport|Command|Arguments") && /Environment/.test(stdio.join("|")), `mcp ${w}: the Add form (${JSON.stringify({ http, stdio })})`);
    await evaluate(`(() => { const s = document.querySelector('${at} .mcpadd select'); s.value = 'http'; s.dispatchEvent(new Event('change', { bubbles: true })); })()`);
    await evaluate(`document.querySelector('${at} section.mcp').scrollIntoView({ block: 'start' })`);
    await settle();
    await shot(`provider-mcp-add-${phone ? "phone" : "desktop"}.png`);
    await evaluate(`[...document.querySelectorAll('${at} .mcpadd button')].find(b => b.textContent.trim() === 'Cancel').click()`);
    // Sign in: the link and the field for the address the browser ends on.
    await evaluate(`${row("docs-search")}.querySelector('button').click()`);
    await waitFor(`!!document.querySelector('${at} .mcp .login a.loginlink')`);
    const l = await evaluate(`({ link: document.querySelector('${at} .mcp .login a.loginlink')?.getAttribute('href') ?? '', field: document.querySelector('${at} .mcp .login .fld > span')?.textContent ?? '', line: document.querySelector('${at} .mcp .login .setd')?.textContent ?? '' })`);
    check(/^https:\/\/auth\.example\.com\//.test(l.link) && l.field === "Address the browser ended on" && /docs-search/.test(l.line), `mcp ${w}: the sign-in (${JSON.stringify(l)})`);
    await evaluate(`document.querySelector('${at} section.mcp').scrollIntoView({ block: 'start' })`);
    await settle();
    await shot(`provider-mcp-${phone ? "phone" : "desktop"}.png`);
  } catch (e) {
    failures.push(`mcp ${w}: ${e.message}`);
  }
});

// SPEC V0.121: one project order. Settings → Projects has a grip per row on the desktop; Alt+↑ sends
// front.projectOrder with the whole list; the inbox's project chips and New thread's project list follow at once.
section('V0.121', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.ib .pfb')");
  const chipsOf = `${LENS_PROJECTS(".ib ")}.then((xs) => xs.map((x) => x.name))`;
  const before = await evaluate(chipsOf);
  await shot("chips-before-desktop.png");
  await navigate(`${origin}/?mock=rail&dialog=settings&page=projects`, "document.querySelectorAll('.setpane .pli.g .grip').length > 3");
  const rows = await evaluate(`[...document.querySelectorAll('.setpane .pli.g .plb')].map(b => b.dataset.sub)`);
  const names = await evaluate(`[...document.querySelectorAll('.setpane .pli.g .pln')].map(e => e.textContent)`);
  check(JSON.stringify(names) === JSON.stringify([...names].sort((a, b) => a.localeCompare(b))), `V0.121 desktop: with no order set, Settings → Projects is by name (${JSON.stringify(names)})`);
  await shot("projects-desktop.png");
  // Move the second chip's project above the first one's, from the keyboard (Alt+↑ until it passes it).
  const j = names.indexOf(before[1]);
  const k = names.indexOf(before[0]);
  check(j > k && k >= 0, `V0.121 desktop: the chips are not in the Settings order before a reorder (${JSON.stringify({ before, names })})`);
  await evaluate(`document.querySelectorAll('.setpane .pli.g .grip')[${j}].focus()`);
  for (let n = 0; n < j - k; n++) await key("ArrowUp", "ArrowUp", 1);
  await waitFor(`${COMMANDS("front.projectOrder")}.length === ${j - k}`, { soft: true });
  const want = [...rows];
  want.splice(k, 0, ...want.splice(j, 1));
  const po = await evaluate(`({ cmds: ${COMMANDS("front.projectOrder")}.map(c => c.args.ids), rows: [...document.querySelectorAll('.setpane .pli.g .plb')].map(b => b.dataset.sub), focus: document.activeElement?.getAttribute('aria-label') ?? '' })`);
  check(po.cmds.length === j - k && JSON.stringify(po.cmds.at(-1)) === JSON.stringify(want) && JSON.stringify(po.rows) === JSON.stringify(want) && po.focus.startsWith(`Move ${before[1]}, ${k + 1} of `),
    `V0.121 desktop: Alt+↑ on a project's grip (${JSON.stringify({ ...po, want })})`);
  await shot("projects-after-desktop.png");
  await key("Escape");
  await waitFor(`!document.querySelector('.setpane')`, { soft: true });
  await settle();
  // The names in the new order; the chips and New thread's list show a part of it (projects with threads; no quiet
  // ones), in that order.
  const nameOf = Object.fromEntries(rows.map((id, i) => [id, names[i]]));
  const wantNames = want.map((id) => nameOf[id]);
  const inOrder = (xs) => xs.every((x, i) => i === 0 || wantNames.indexOf(xs[i - 1]) < wantNames.indexOf(x));
  const after = await evaluate(chipsOf);
  check(after.length === before.length && after.length > 1 && inOrder(after) && JSON.stringify(after) !== JSON.stringify(before), `V0.121 desktop: the chips do not follow the new order (${JSON.stringify({ before, after, wantNames })})`);
  await shot("chips-after-desktop.png");
  await key("c");
  await waitFor(`!!document.querySelector('.dlg .ppick')`, { soft: true });
  await evaluate(`document.querySelector('.dlg .ppick').click()`);
  await waitFor(`document.querySelectorAll('.lcpop .nt-pop .plist .pli:not(.new):not(.none)').length > 1`, { soft: true });
  const nt = await evaluate(`[...document.querySelectorAll('.lcpop .nt-pop .plist .pli:not(.new):not(.none) .pln')].map(e => e.textContent)`);
  check(nt.length > 1 && nt.every((n) => wantNames.includes(n)) && inOrder(nt), `V0.121 desktop: New thread's projects do not follow the new order (${JSON.stringify({ nt, wantNames })})`);
  await shot("new-thread-after-desktop.png");
} catch (e) {
  failures.push(`V0.121 desktop: ${e.message}`);
}
});

// SPEC V0.121, phone: Settings → Projects has Reorder beside New project; the mode shows ↑ and ↓ of 44 px in place
// of the thread count; ↓ on the first row sends front.projectOrder with the first two swapped; Done leaves the mode.
// The phone's chips follow a set order (&order=). The provider page shows both parts of the model chooser.
section('V0.121, phone', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
  await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
  await navigate(`${origin}/?mock=rail&settings=projects`, "document.querySelectorAll('.m-settings .pli').length > 3");
  await shot("projects-phone.png");
  const ids = await evaluate(`[...document.querySelectorAll('.m-settings .pli')].map(b => b.dataset.sub)`);
  await tapCenter(".m-settings .btn.reo", "!!document.querySelector('.m-settings .pli.mvrow .mv')");
  const r = await evaluate(`({ mv: [...document.querySelectorAll('.m-settings .pli.mvrow .mv .xb')].map(b => Math.round(b.getBoundingClientRect().height)), counts: document.querySelectorAll('.m-settings .pli .plc').length, done: !!document.querySelector('.m-settings .btn.p') })`);
  check(r.mv.length === ids.length * 2 && r.mv.every((h) => h >= 44) && r.counts === 0 && r.done, `V0.121 phone: the Reorder mode (${JSON.stringify(r)})`);
  await shot("projects-reorder-phone.png");
  const first = await evaluate(`document.querySelector('.m-settings .pli.mvrow .pln')?.textContent ?? ''`);
  await tapCenter(`.m-settings .pli.mvrow .mv .xb[aria-label="Move ${first} down"]`, `${COMMANDS("front.projectOrder")}.length === 1`);
  const sent = await evaluate(`${COMMANDS("front.projectOrder")}.map(c => c.args.ids)`);
  check(JSON.stringify(sent[0]) === JSON.stringify([ids[1], ids[0], ...ids.slice(2)]), `V0.121 phone: ↓ on the first project (${JSON.stringify({ sent, ids })})`);
  await tapCenter(".m-settings .btn.p", "!document.querySelector('.m-settings .pli.mvrow')");
  // The phone's chips in a set order.
  await navigate(`${origin}/?mock=rail&order=p_dot,p_home,p_web`, "!!document.querySelector('.m-screen .pfb')");
  const pc = (await evaluate(LENS_PROJECTS(".m-screen "))).slice(0, 3).map((x) => x.name);
  check(pc.join("|") === "dotfiles|Garden|acme/web", `V0.121 phone: the chips do not follow the order (${JSON.stringify(pc)})`);
  await shot("chips-after-phone.png");
  // The provider page on the phone: both parts, the switch 44 px wide at least as a row target.
  await navigate(`${origin}/?mock=rail&settings=providers/claude`, "document.querySelectorAll('.m-settings .model').length === 3 && document.querySelectorAll('.m-settings .omodel').length === 3");
  const pm = await evaluate(`({ subs: document.querySelectorAll('.m-settings .models .sg-sub').length, reo: !!document.querySelector('.m-settings .models .btn.reo'), refresh: [...document.querySelectorAll('.m-settings .models .lnk')].some(b => b.textContent === 'Check now') })`);
  check(pm.subs === 2 && pm.reo && pm.refresh, `V0.120 phone: the Models group (${JSON.stringify(pm)})`);
  await shot("models-phone.png");
  await navigate(`${origin}/?mock=rail&open=t_triage`, "!!document.querySelector('.m-app')");
  await shot("thread-off-phone.png");
} catch (e) {
  failures.push(`V0.121 phone: ${e.message}`);
} finally {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
}
});

// SPEC 0.5 V0.80: the rail's load line sits above the quota inside the rail and covers no other rail item; a hot
// working thread's row shows its CPU, coloured, inside its row. V0.99: the figure sits in a ring, the ring carries the
// level; V0.163: the heavy jobs' use as a percentage bar ("95 %", "+1" while one waits), no pips.
section('V0.80', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.rail .rld .rldr') && !!document.querySelector('#sec-working .sec')");
  await evaluate(`document.querySelector('#sec-working .sec')?.click()`);
  await waitFor("!!document.querySelector('.one .tcpu')", { what: "the hot thread's CPU chip in Moving" });
  // V0.load-card, V0.ux-inbox-vocabulary-queue: the host's interactive popover opens on click (never hover), beside the rail, inside the window
  await evaluate(`document.querySelector('.rail .rldr').click()`);
  await waitFor(`!!document.querySelector('.lcpop .hpop')`, { what: "the host's load popover" });
  const card = await evaluate(`(() => { const p = document.querySelector('.lcpop'), b = p.getBoundingClientRect(), rail = document.querySelector('.rail').getBoundingClientRect();
    return { text: p.innerText, inside: b.left >= rail.right && b.right <= innerWidth && b.top >= 0 && b.bottom <= innerHeight, verdict: p.querySelector('.lcl').textContent }; })()`);
  await shot("load-card-desktop.png");
  await evaluate(`document.querySelector('.rail .rldr').click()`);
  await waitFor(`!document.querySelector('.lcpop')`, { what: "the load popover to close" });
  check(card.inside && card.verdict === "Overloaded", `V0.load-card desktop: the card leaves the window or has no verdict (${JSON.stringify(card)})`);
  const r = await evaluate(`(() => {
    const rail = document.querySelector('.rail').getBoundingClientRect();
    const ld = document.querySelector('.rail .rld'), b = ld.getBoundingClientRect();
    const fig = ld.querySelector('.rldr .hmr.ld .hmv'), row = ld.querySelector('.rldr'), pips = null, bar = ld.querySelector('.hmr.job');
    const bb = bar?.getBoundingClientRect(), rb = row.getBoundingClientRect();
    const others = [...document.querySelectorAll('.rail > *')].filter((e) => !e.contains(ld)).map((e) => e.getBoundingClientRect());
    const hit = others.filter((o) => o.width && o.height && o.left < b.right - 0.5 && b.left < o.right - 0.5 && o.top < b.bottom - 0.5 && b.top < o.bottom - 0.5).length;
    const q = document.querySelector('.rail .rq')?.getBoundingClientRect();
    const tc = [...document.querySelectorAll('.one')].find((x) => x.dataset.id === 't_mapperf');
    const jr = tc, js = jr?.querySelector('.tslot'), jb = js?.getBoundingClientRect(), jrr = jr?.getBoundingClientRect();
    const c = tc?.querySelector('.tcpu'), u = tc?.querySelector('.tuse'), cr = u?.getBoundingClientRect(), rr = tc?.getBoundingClientRect();
    return { text: fig.textContent, hot: row.classList.contains('hot'), tip: ${JSON.stringify(card.text)},
      pips: pips ? pips.querySelectorAll('i').length : 0, held: pips ? pips.querySelectorAll('i.on').length : 0, wait: (pips ?? bar)?.querySelector('em')?.textContent ?? '',
      bar: bar?.querySelector('.hmv')?.textContent ?? '', barHot: !!bar?.classList.contains('hot'), barFill: bar ? Math.round(bar.querySelector('.hmb i').getBoundingClientRect().width / bar.querySelector('.hmb').getBoundingClientRect().width * 100) : -1,
      barIn: !!bb && bb.left >= rb.left - 0.5 && bb.right <= rb.right + 0.5 && bb.bottom <= rb.bottom + 0.5,
      inside: b.left >= rail.left - 0.5 && b.right <= rail.right + 0.5 && b.top >= rail.top && b.bottom <= rail.bottom, hit,
      aboveQuota: !q || b.bottom <= q.top + 0.5,
      cpu: c?.textContent ?? '', cpuHot: !!c?.classList.contains('hot'), inRow: !!cr && cr.top >= rr.top - 0.5 && cr.bottom <= rr.bottom + 0.5,
      job: js?.textContent ?? '', jobIn: !!jb && jb.top >= jrr.top - 0.5 && jb.bottom <= jrr.bottom + 0.5 && jb.right <= Math.min(jrr.right, js.closest('.ell').getBoundingClientRect().right) + 0.5 };
  })()`);
  check(r.text === "130%" && r.hot && /10 now/.test(r.tip) && /CPU waits\s+46 % of the time/.test(r.tip), `V0.80 desktop: the rail's load is wrong (${JSON.stringify(r)})`);
  // V0.queue-in-moving, V0.ux-inbox-vocabulary-queue: legacy slots normalize into the unified queue model at decode.
  const why = await evaluate(`(() => { const w = document.querySelector('#sec-working .one[data-id=t_search] .tslot'); return { text: w?.textContent ?? '', title: w?.getAttribute('title') ?? '', inside: !!w && !!w.closest('#sec-working') }; })()`);
  check(why.text === "Queued 1st · test job" && why.title.includes("needs ≈ 30 % CPU, 5 % free") && why.inside, `S2 desktop: the unified queue does not render the waiting job (${JSON.stringify(why)})`);
  check(r.pips === 0 && r.bar === "95%+1" && r.barHot && r.barFill === 95 && r.barIn, `V0.163 desktop: the rail's heavy-job bar is not a percentage (${JSON.stringify(r)})`);
  check(r.inside && r.hit === 0 && r.aboveQuota, `V0.80 desktop: the load line is outside the rail, covers an item or sits below the quota (${JSON.stringify(r)})`);
  check(r.cpu === "2.6c" && r.cpuHot && r.inRow, `V0.80, V0.thread-load-chip desktop: the hot thread's CPU is missing or outside its row (${JSON.stringify(r)})`);
  // Decision 0029 S1 (V0.142): the ring is hot from the 3.4× slowdown; the popover names it; a holder's row names its job via unified HeavyEntry.
  check(/New jobs run 3\.4× slower/.test(r.tip) && /Measured by cgroups/.test(r.tip), `V0.142 desktop: the popover lacks the slowdown or the provider (${JSON.stringify(r)})`);
  check(/^Running · yarn build/.test(r.job) && r.jobIn, `V0.142 desktop: the holder's job is missing or outside its row (${JSON.stringify(r)})`);
} catch (e) {
  failures.push(`V0.80 desktop: ${e.message}`);
}
});

// Decision 0029 S1 (V0.142): the phone's row of a slot holder names its job the same way, first on its line and not
// cut (the phone shows no ring, V0.99 (3)).
section('V0.142', async (h) => {
  const { send, evaluate, navigate, settle, waitFor } = h;
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
    await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
    await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.m-lensb')");
    await evaluate(LENS_PICK(".m-lensb", "Moving"));
    await waitFor("[...document.querySelectorAll('.tslot')].some((x) => x.textContent.includes('yarn build'))", { what: "the Working section's holder with a job" });
    await settle();
    const r = await evaluate(`(() => {
      const s = [...document.querySelectorAll('.tslot')].find((x) => x.textContent.includes('yarn build')), row = s.closest('.one');
      const a = row.getBoundingClientRect(), b = s.getBoundingClientRect();
      return { text: s.textContent, inside: b.top >= a.top - 0.5 && b.bottom <= a.bottom + 0.5 && b.right <= Math.min(a.right, s.closest('.ell').getBoundingClientRect().right) + 0.5, vw: innerWidth };
    })()`);
    check(/^Running · yarn build/.test(r.text) && r.inside, `V0.142 phone: the holder's job is missing or outside its row (${JSON.stringify(r)})`);
    // Decision 0029 S2: the phone's queue says why the next job waits too, inside the screen.
    const w = await evaluate(`(() => { const e = document.querySelector('#m-sec-working [data-id=t_search] .tslot'); return { text: e?.textContent ?? '', title: e?.getAttribute('title') ?? '', inside: !!e }; })()`);
    check(w.text === "Queued 1st · test job" && w.title.includes("needs ≈ 30 % CPU, 5 % free") && w.inside, `S2 phone: the queue does not show the waiting job (${JSON.stringify(w)})`);
  } catch (e) {
    failures.push(`V0.142 phone: ${e.message}`);
  }
});

// Decision 0029 S5: a frozen job's row says "Paused: memory" first on its line, not cut, on the desktop and the
// phone (the phone's Working section).
section('S5 paused', async (h) => {
  const { send, evaluate, navigate, waitFor, settle } = h;
  const read = `(() => { ${RENDER_ROWS} const s = [...document.querySelectorAll('.tslot')].find((x) => /paused: memory/i.test(x.textContent)); if (!s) return null; const a = s.closest('.one').getBoundingClientRect(), b = s.getBoundingClientRect(), e = s.closest('.ell').getBoundingClientRect(); return { text: s.textContent, inside: b.top >= a.top - 0.5 && b.bottom <= a.bottom + 0.5 && b.right <= Math.min(a.right, e.right) + 0.5 }; })()`;
  try {
    await navigate(`${origin}/?mock=rail&paused=1`, "!!document.querySelector('#sec-working .sec')");
    await evaluate(`document.querySelector('#sec-working .sec')?.click()`);
    await waitFor("[...document.querySelectorAll('.tslot')].some((x) => /paused: memory/i.test(x.textContent))", { what: "the paused row on desktop" });
    const r = await evaluate(read);
    check(r && r.text === "Paused: memory · yarn build" && r.inside, `S5 desktop: the paused job's row is wrong (${JSON.stringify(r)})`);
  } catch (e) {
    failures.push(`S5 desktop: ${e.message}`);
  }
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
    await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
    await navigate(`${origin}/?mock=rail&paused=1`, "!!document.querySelector('.m-lensb')");
    await evaluate(LENS_PICK(".m-lensb", "Moving"));
    await waitFor("[...document.querySelectorAll('.tslot')].some((x) => /paused: memory/i.test(x.textContent))", { what: "the paused row on the phone" });
    await settle();
    const r = await evaluate(read);
    check(r && r.text === "Paused: memory · yarn build" && r.inside, `S5 phone: the paused job's row is wrong (${JSON.stringify(r)})`);
  } catch (e) {
    failures.push(`S5 phone: ${e.message}`);
  }
});

// V0.195: a thread whose turn ended on a background command that went quiet. On the desktop and at 390 × 844 the row and
// the line above the composer (one component) name the command and, first, that it has made no progress for how long.
section('V0.195 background wait', async (h) => {
  const { send, evaluate, navigate, waitFor, settle } = h;
  const url = `${origin}/?mock=rail&bgwait=1`;
  const row = "[...document.querySelectorAll('.one')].find((r) => r.textContent.includes('Deploy check'))";
  const read = `(() => { const e = document.querySelector('[data-bg-wait]'); if (!e) return null; const r = e.getBoundingClientRect(); return { text: e.textContent, stuck: e.classList.contains('stuck'), inside: r.left >= 0 && r.right <= innerWidth, seen: r.height > 0 && r.bottom <= innerHeight }; })()`;
  const ok = (r, rowText, who) => {
    // V0.stall-on-row (1): the stall leads the row's line, so its cut end never hides it.
    check(rowText && rowText.includes("Waiting on Wait for both experiments to finish: no progress for 12 min"), `V0.195 ${who}: the row reads ${JSON.stringify(rowText)}`);
    check(r && r.text === "Waiting on Wait for both experiments to finish: no progress for 12 min" && r.stuck, `V0.195 ${who}: the line is ${JSON.stringify(r)}`);
    check(r && r.inside && r.seen, `V0.195 ${who}: the line is outside the screen (${JSON.stringify(r)})`);
  };
  try {
    await navigate(url, "!!document.querySelector('#sec-working .sec')");
    await evaluate(`document.querySelector('#sec-working .sec')?.click()`);
    await waitFor(`!!${row}`, { what: "the waiting thread's row" });
    const text = await evaluate(`${row}.textContent`);
    await evaluate(`${row}.click()`);
    await waitFor("!!document.querySelector('[data-bg-wait]')", { what: "the wait line" });
    await settle();
    ok(await evaluate(read), text, "desktop");
  } catch (e) {
    failures.push(`V0.195 desktop: ${e.message}`);
  }
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
    await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
    await navigate(url, "!!document.querySelector('.m-lensb')");
    await evaluate(LENS_PICK(".m-lensb", "Moving"));
    await waitFor(`!!${row}`, { what: "the waiting thread's row" });
    const text = await evaluate(`${row}.textContent`);
    await evaluate(`${row}.click()`);
    await waitFor("!!document.querySelector('[data-bg-wait]')", { what: "the wait line" });
    await settle();
    ok(await evaluate(read), text, "phone");
  } catch (e) {
    failures.push(`V0.195 phone: ${e.message}`);
  }
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await evaluate(`localStorage.clear(); sessionStorage.clear()`);
    await navigate(`${origin}/?mock=1`, "!!document.querySelector('.ib .lrz')");
  } catch (e) {
    failures.push(`V0.195 cleanup: ${e.message}`);
  }
});

// Decision 0032, V0.188: the memory guard's chart in Settings → Automation (?guard=1 feeds it, ?settings=automation opens
// it). On the desktop and at 390 × 844: the chart is a figure with a lane per frozen thread (Map perf, Babysit), hatched
// frozen stretches, a band for each time memory was short, nothing wider than the screen, and the row of the frozen
// thread starts "undeclared · paused 3/8".
section('V0.188 guard', async (h) => {
  const { send, evaluate, navigate, waitFor, settle } = h;
  const read = `(() => { const f = document.querySelector('[data-guard-chart]'); if (!f) return null; f.scrollIntoView({ block: 'center' }); const r = f.getBoundingClientRect(), s = f.querySelector('svg').getBoundingClientRect(); return { lanes: f.querySelectorAll('[data-lane]').length, frozen: f.querySelectorAll('.g-frozen').length, short: f.querySelectorAll('.g-short').length, inside: r.left >= 0 && r.right <= innerWidth + 0.5 && s.right <= innerWidth + 0.5, wide: document.documentElement.scrollWidth > innerWidth, alt: f.querySelector('svg').getAttribute('aria-label'), h: s.height }; })()`;
  const ok = (r, who) => {
    check(r && r.lanes === 2 && r.frozen === 4 && r.short === 2, `V0.188 ${who}: the chart has ${JSON.stringify(r)}, want 2 lanes, 4 frozen stretches and 2 short bands`);
    check(r && r.inside && !r.wide, `V0.188 ${who}: the chart is wider than the screen (${JSON.stringify(r)})`);
    check(r && r.alt.startsWith("Memory was short 2 times") && r.h > 40, `V0.188 ${who}: the chart's text alternative or height is wrong (${JSON.stringify(r)})`);
  };
  try {
    // While all is well (no guard history in the mock) Diagnostics on Load & Diagnostics is folded, and its header says the state in one line.
    await navigate(`${origin}/?mock=rail&dialog=settings&page=hosts/desk/load`, `!!document.querySelector('section[aria-label="Diagnostics"]')`);
    const q = await evaluate(`(() => { const s = document.querySelector('section[aria-label="Diagnostics"]'); return { shut: !s.querySelector('section'), sum: s.querySelector('.sg-sum')?.textContent ?? '', bad: !!s.querySelector('.sg-sum.bad') }; })()`);
    check(q.shut && q.sum.length > 0 && !q.bad, `V0.automation-folds desktop: a quiet host's Diagnostics is not folded with a summary (${JSON.stringify(q)})`);
    // Decision 0049 (Pillar 5.1): rail gear -> Hosts -> host -> Load & Diagnostics tab.
    await navigate(`${origin}/?mock=rail&guard=1&undeclared=paused`, "!!document.querySelector('.rail .rgear')");
    await evaluate(`document.querySelector('.rail .rgear').click()`);
    await waitFor("!!document.querySelector('.setpane .stn-i[data-page=hosts]')", { what: "Settings' pages" });
    await evaluate(`document.querySelector('.setpane .stn-i[data-page=hosts]').click()`);
    await waitFor("!!document.querySelector('.setpane .sr.host')", { what: "the Hosts page" });
    await evaluate(`document.querySelector('.setpane .sr.host').click()`);
    await waitFor(`!!document.querySelector('.setpane .set-tabs [role=tab]')`, { what: "the host tabs" });
    await evaluate(`[...document.querySelectorAll('.setpane .set-tabs [role=tab]')].find((b) => /Load & Diagnostics/.test(b.textContent))?.click()`);
    await waitFor(`!!document.querySelector('section[aria-label="Diagnostics"]')`, { what: "the Diagnostics section" });
    // V0.automation-folds, V0.settings-ia: Diagnostics is folded to one line while all is well, and open by itself, its
    // groups whole, while it reports something wrong: here memory is short and a thread is frozen.
    const g = await evaluate(`(() => { const s = document.querySelector('section[aria-label="Diagnostics"]'); return { open: !!s.querySelector('section'), expanded: s.querySelector('.sg-fb')?.getAttribute('aria-expanded') }; })()`);
    check(g.open && g.expanded === "true", `V0.automation-folds desktop: Diagnostics reports memory short and is not open (${JSON.stringify(g)})`);
    await evaluate(unfold("Diagnostics"));
    await waitFor("!!document.querySelector('[data-guard-chart]')", { what: "the guard chart" });
    await settle();
    ok(await evaluate(read), "desktop");
  } catch (e) {
    failures.push(`V0.188 desktop: ${e.message}`);
  }
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
    await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
    await navigate(`${origin}/?mock=rail&guard=1&undeclared=paused&settings=hosts/desk/diagnostics`, `!!document.querySelector('section[aria-label="Memory guard"]')`); // the link opens the section
    await waitFor("!!document.querySelector('[data-guard-chart]')", { what: "the guard chart" });
    await settle();
    ok(await evaluate(read), "phone");
    await navigate(`${origin}/?mock=rail&guard=1&undeclared=paused`, "!!document.querySelector('.m-lensb')");
    await evaluate(LENS_PICK(".m-lensb", "Moving"));
    await waitFor("document.body.innerText.includes('undeclared · paused 3/8')", { what: "the guard's words on the frozen thread's row" });
  } catch (e) {
    failures.push(`V0.188 phone: ${e.message}`);
  }
  // The tab goes on with another section: leave it as a fresh one (the page's storage, a mobile emulation, the URL).
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await evaluate(`localStorage.clear(); sessionStorage.clear()`);
    await navigate(`${origin}/?mock=1`, "!!document.querySelector('.ib .lrz')");
  } catch (e) {
    failures.push(`V0.188 cleanup: ${e.message}`);
  }
});

// SPEC V0.164 (design/rogue-agents/SPEC.md 12.7): undeclared heavy work. At 1280 × 800 and 390 × 844, light and dark: the
// row keeps its height and starts with the mark and the word in the beam ink; the meter has a hatched part and the rail a
// button that opens the thread or a menu (it does not scroll at 1000 px); the strip is one block under the header and the
// conversation keeps its scroll; the phone's Settings buttons are 44 px high; nothing is wider than the screen. V0.209:
// work that merely runs has no strip and no buttons; Remove and the thresholds send the owner's commands.
// ?undeclared=1 (Map perf), =paused, =2 (two threads) feed it.
// V0.row-text-line-height: a row's box as rendered. `content-visibility: auto` holds a placeholder height until the row's
// first frame, so a check that reads a row just put in the page (its height, or what lies inside it) renders it first.
const RENDER_ROWS = `for (const row of document.querySelectorAll('.list .one')) row.style.contentVisibility = 'visible';`;
const UND_INK = `(() => { const p = document.createElement('i'); p.style.color = 'var(--beam-ink)'; document.body.append(p); const c = getComputedStyle(p).color; p.remove(); return c; })()`;
const UND_COMMANDS = (action) => `(window.__fyrCommands || []).filter((c) => c.action === '${action}').map((c) => c.args)`;
for (const dark of [false, true]) section(`V0.164 desktop${dark ? " dark" : ""}`, async ({ send, evaluate, waitFor, settle, navigate, key, shot }) => {
  const ctx = `V0.164 desktop${dark ? " dark" : ""}`;
  const tag = dark ? "dark" : "light";
  try {
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: dark ? "dark" : "light" }] });
    const rowH = `(() => { ${RENDER_ROWS} const r = document.querySelector('.one[data-id="t_mapperf"]'); return r ? Math.round(r.getBoundingClientRect().height * 10) / 10 : 0; })()`;
    await navigate(`${origin}/?mock=rail`, "!!document.querySelector('#sec-working .sec')");
    await evaluate(`document.querySelector('#sec-working .sec')?.click()`);
    await waitFor("!!document.querySelector('.one[data-id=\"t_mapperf\"]')", { what: "Map perf row" });
    const base = await evaluate(rowH);
    // The rows.
    await navigate(`${origin}/?mock=rail&undeclared=2`, "!!document.querySelector('#sec-working .sec')");
    await evaluate(`(() => { const h = document.querySelector('#sec-working .sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
    await waitFor("document.querySelectorAll('.one .tund').length === 2", { what: "undeclared rows" });
    const r = await evaluate(`(() => {
      const ink = ${UND_INK};
      const t = [...document.querySelectorAll('.one .tund')].map((e) => ({ id: e.closest('.one').dataset.id, text: e.textContent, color: getComputedStyle(e).color, iconW: e.querySelector('.und-ic').getBoundingClientRect().width,
        inside: e.getBoundingClientRect().right <= e.closest('.ell').getBoundingClientRect().right + 0.5 }));
      const qTitle = document.querySelector('.one[data-id="t_search"] .tslot')?.getAttribute('title') ?? '';
      return { ink, t, h: ${rowH}, why: qTitle.includes('(Map perf uses 52 % undeclared +1)') };
    })()`);
    check(r.t.map((x) => x.id).sort().join() === "t_babysit,t_mapperf" && r.t.every((x) => x.color === r.ink && x.iconW > 8 && x.inside), `${ctx}: the rows' marks are missing, not in the beam ink or cut (${JSON.stringify(r)})`);
    check(r.t.find((x) => x.id === "t_mapperf").text === "undeclared · 2.8 GB · 2.1 cores" && r.t.find((x) => x.id === "t_babysit").text === "undeclared · 1.6 GB · 1.2 cores", `${ctx}: the rows' words are wrong (${JSON.stringify(r.t)})`);
    // V0.rows-quiet: a plain row is one line; the flagged one puts its uncut mark on one more line, no more
    check(r.h >= base && r.h <= base + 20, `${ctx}: the flagged row is ${r.h} px, the plain one ${base} px`);
    check(r.why, `${ctx}: the wait reason does not name the undeclared use`);
    // V0.ux-inbox-vocabulary-queue: subtle state dot on the rail host meter; clicking opens the unified interactive popover with undeclared threads.
    const m = await evaluate(`(() => {
      const bar = document.querySelector('.rail .hmr.job'), parts = [...bar.querySelectorAll('.hmb i')], und = bar.querySelector('.hmb i.und');
      const trk = bar.querySelector('.hmb').getBoundingClientRect();
      const b = document.querySelector('.rail .rldr'), dot = b?.querySelector('.rld-dot.und'), rail = document.querySelector('.rail').getBoundingClientRect();
      const br = b?.getBoundingClientRect();
      return { parts: parts.length, hatch: und ? getComputedStyle(und).backgroundImage.startsWith('repeating-linear-gradient') : false, fits: parts.every((p) => p.getBoundingClientRect().right <= trk.right + 0.5),
        dot: !!dot, noMicro: !document.querySelector('.rail .rund'), aria: b?.getAttribute('aria-label') ?? '', bright: br ? br.right <= rail.right + 0.5 && br.left >= rail.left - 0.5 : false };
    })()`);
    check(m.parts === 2 && m.hatch && m.fits, `${ctx}: the meter has no hatched undeclared part (${JSON.stringify(m)})`);
    check(m.dot && m.noMicro && /2 undeclared/.test(m.aria) && m.bright, `${ctx}: the rail's host meter undeclared dot is wrong (${JSON.stringify(m)})`);
    await shot(`undeclared-row-${tag}-desktop.png`);
    await evaluate(`document.querySelector('.rail .rldr').click()`);
    await waitFor(`!!document.querySelector('.lcpop .hpop .hpund-b')`, { what: "the host popover with undeclared threads" });
    const tip = await evaluate(`document.querySelector('.lcpop').innerText`);
    check(/82 % undeclared/.test(tip) && /Undeclared\s+Map perf \(acme\/web\)\s*2\.8 GB · 2\.1 cores for \d+ min/.test(tip) && /Babysit PR #4170 \(acme\/web\)\s*1\.6 GB · 1\.2 cores for \d+ s/.test(tip), `${ctx}: the host popover does not name the undeclared work (${JSON.stringify(tip)})`);
    const items = await evaluate(`[...document.querySelectorAll('.lcpop .hpund-b')].map((e) => e.textContent.replace(/\\s+/g, ' ').trim())`);
    check(items.join("|") === "Map perf · 2.8 GB · 2.1 cores|Babysit PR #4170 · 1.6 GB · 1.2 cores", `${ctx}: the popover's undeclared list is ${JSON.stringify(items)}`);
    await shot(`undeclared-rail-card-${tag}-desktop.png`);
    await evaluate(`document.querySelector('.lcpop .hpund-b').click()`);
    await waitFor(`!!document.querySelector('.th .ql.und')`, { what: "the opened thread" });
    await settle();
    // V0.209: running work has no strip; an older host's notice stays one machine line.
    const s = await evaluate(`({ n: document.querySelectorAll('.undb').length, ql: document.querySelector('.ql.und .qlh')?.textContent ?? '', docW: document.documentElement.scrollWidth <= innerWidth })`);
    check(s.n === 0 && s.docW, `${ctx}: running work shows a strip (${JSON.stringify(s)})`);
    check(s.ql === "Fyr told the agent: heavy work it did not ask for (2.8 GB, 2.1 cores); ask before a heavy job", `${ctx}: the conversation's machine line is "${s.ql}"`);
    await evaluate(`document.querySelector('.ql.und').scrollIntoView({ block: 'center' })`);
    await shot(`undeclared-machine-line-${tag}-desktop.png`);
    // The rail does not scroll at 1000 px with two hosts and state dots.
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 1000, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&hosts=2&undeclared=2`, "!!document.querySelector('.rail .rld-dot.und') && document.querySelectorAll('.rail .rmid .rldr').length === 2");
    const rs = await evaluate(`(() => { const rail = document.querySelector('.rail'), mid = rail.querySelector('.rmid'); const b = document.querySelector('.rail .rldr').getBoundingClientRect();
      return { railScroll: rail.scrollHeight - rail.clientHeight, midScroll: mid.scrollHeight - mid.clientHeight, doc: document.documentElement.scrollHeight - document.documentElement.clientHeight, btn: b.height > 0 && b.bottom <= innerHeight }; })()`);
    check(rs.railScroll <= 0 && rs.midScroll <= 0 && rs.doc <= 0 && rs.btn, `${ctx}: the rail scrolls at 1000 px with two hosts (${JSON.stringify(rs)})`);
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    // Paused: the harbour strip without buttons, the row's words.
    await navigate(`${origin}/?mock=rail&undeclared=paused&open=t_mapperf`, "!!document.querySelector('.th .undb.paused')");
    const p = await evaluate(`(() => { const e = document.querySelector('.undb.paused'); return { text: e.querySelector('.undb-b').innerText.replace(/\\s+/g, ' '), btns: e.querySelectorAll('button').length, head: getComputedStyle(e.querySelector('b')).color,
      harbour: (() => { const p = document.createElement('i'); p.style.color = 'var(--harbour)'; document.body.append(p); const c = getComputedStyle(p).color; p.remove(); return c; })(), row: document.querySelector('.one[data-id="t_mapperf"] .tund')?.textContent ?? '', h: Math.round(e.getBoundingClientRect().height) }; })()`);
    check(p.text === "Paused by Fyr: memory is short on laptop (6 % free). Frozen, not killed; it resumes when memory has recovered for 30 s, or after 10 min unless memory stalls. node test/layout.e2e.mjs · 2.8 GB · undeclared" && p.btns === 0 && p.head === p.harbour && p.row === "undeclared · paused: memory" && p.h <= 72, `${ctx}: the paused strip or row is wrong (${JSON.stringify(p)})`);
    await shot(`undeclared-thread-strip-paused-${tag}-desktop.png`);
    // Settings → Hosts → the host → Load: what runs, what Fyr learned, the thresholds; nothing asks for a decision.
    await navigate(`${origin}/?mock=rail&undeclared=1&dialog=settings&page=hosts/desk/load`, `!!document.querySelector('.setpane section[aria-label="Heavy work Fyr did not expect"]')`);
    await evaluate(unfold("Heavy work Fyr did not expect", "Learned commands", "What counts as heavy"));
    await settle();
    const st = await evaluate(`(() => { const d = document.querySelector('.setpane'); const sec = (l) => d.querySelector('section[aria-label="' + l + '"]');
      const rows = (l) => [...(sec(l)?.querySelectorAll('.sr') ?? [])];
      return { page: d.querySelector('.stp').dataset.page, groups: [...d.querySelectorAll('section.sg')].map((s) => s.getAttribute('aria-label')).filter(Boolean),
        now: rows('What counts as heavy').map((e) => e.querySelector('.sr-d').textContent), vals: rows('What counts as heavy').map((e) => e.querySelector('input').value),
        und: rows('Heavy work Fyr did not expect').map((e) => e.innerText.replace(/\\s+/g, ' ').trim()), added: rows('Learned commands').map((e) => e.innerText.replace(/\\s+/g, ' ').trim()),
        noSlot: !/slot|reservation/i.test([...d.querySelectorAll('section.sg')].filter((s) => /did not expect|Learned|counts as heavy/.test(s.getAttribute('aria-label') || '')).map((s) => s.innerText).join(' ')) }; })()`);
    check(st.page.startsWith("hosts") && st.groups.join("|").includes("Heavy work Fyr did not expect|What counts as heavy|Kill and rerun|Service commands|Learned commands|Measured jobs") /* V0.settings-ia: Running now, then Rules */, `${ctx}: the groups are ${st.groups.join("|")}`);
    check(st.now.join("|") === "Now 1.0 of laptop's 4 cores|Now 1.1 GB of laptop's 14 GB|Shorter bursts (a typecheck, one test file) never count" && st.vals.join() === "25,8,45", `${ctx}: the thresholds are wrong (${JSON.stringify([st.now, st.vals])})`);
    check(st.und.length === 1 && /^Map perf acme\/web · node test\/layout\.e2e\.mjs · 2\.8 GB \(20 %\) · 2\.1 cores \(52 %\) · \d+ min ?Open$/.test(st.und[0]), `${ctx}: Undeclared now is ${JSON.stringify(st.und)}`);
    check(st.added.length === 1 && /build · learned /.test(st.added[0]) && st.noSlot, `${ctx}: the learned commands are ${JSON.stringify([st.added, st.noSlot])}`);
    await shot(`undeclared-settings-${tag}-desktop.png`);
    await evaluate(`document.querySelector('.setpane section[aria-label="Heavy work Fyr did not expect"]').scrollIntoView({ block: 'start' })`);
    await shot(`undeclared-settings-now-${tag}-desktop.png`);
    await evaluate(`document.querySelector('.setpane section[aria-label="What counts as heavy"]').scrollIntoView({ block: 'start' })`);
    await shot(`undeclared-settings-thresholds-${tag}-desktop.png`);
    // A threshold saves; Remove.
    await evaluate(`(() => { const i = document.querySelector('.setpane section[aria-label="What counts as heavy"] input'); i.focus(); i.value = '30'; i.dispatchEvent(new Event('input', { bubbles: true })); })()`);
    await key("Enter");
    await waitFor(`${UND_COMMANDS("host.undeclaredSettings")}.length === 1`, { what: "the threshold to be sent" });
    const set = await evaluate(UND_COMMANDS("host.undeclaredSettings"));
    check(set[0].cpu === 0.3 && !("memory" in set[0]), `${ctx}: the threshold sent ${JSON.stringify(set)}`);
    // V0.settings-ia: nothing adds a learned command back, so Remove… asks in place: the second press sends it.
    await evaluate(`[...document.querySelectorAll('.setpane section[aria-label="Learned commands"] .btn')].find((b) => b.textContent === 'Remove…').click()`);
    await waitFor(`!!document.querySelector('.setpane section[aria-label="Learned commands"] .cfmb .btn.danger')`, { what: "Remove… to ask in place" });
    check((await evaluate(`${UND_COMMANDS("host.heavyRemove")}.length`)) === 0, `${ctx}: the first press of Remove… sent the command`);
    await evaluate(`document.querySelector('.setpane section[aria-label="Learned commands"] .cfmb .btn.danger').click()`);
    await waitFor(`!document.querySelector('.setpane section[aria-label="Learned commands"]')`, { what: "Remove to take a pattern out" });
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
  await send("Emulation.setEmulatedMedia", { features: [] });
});

for (const dark of [false, true]) section(`V0.164 phone${dark ? " dark" : ""}`, async ({ send, evaluate, waitFor, settle, openScreen, tapCenter, shot }) => {
  const ctx = `V0.164 phone${dark ? " dark" : ""}`;
  const tag = dark ? "dark" : "light";
  const W = 390;
  try {
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: dark ? "dark" : "light" }] });
    const working = async (url, ready) => {
      await openScreen({ url, ready }, W, 844);
      await evaluate(LENS_PICK(".m-lensb", "Moving"));
      await waitFor(`[...document.querySelectorAll('.one')].some((x) => x.querySelector('.t')?.textContent === 'Map perf')`, { what: "the Working rows" });
      await settle();
    };
    const rowH = `(() => { const r = [...document.querySelectorAll('.one')].find((x) => x.querySelector('.t')?.textContent === 'Map perf'); return r ? Math.round(r.getBoundingClientRect().height * 10) / 10 : 0; })()`;
    await working("?mock=rail", "!!document.querySelector('.m-lensb')");
    const base = await evaluate(rowH);
    await working("?mock=rail&undeclared=2", "!!document.querySelector('.m-lensb')");
    await waitFor(`document.querySelectorAll('.one .tund').length === 2`, { what: "the marks on the phone's rows" });
    const r = await evaluate(`(() => ({ t: [...document.querySelectorAll('.one .tund')].map((e) => [e.closest('.one').querySelector('.t').textContent, e.textContent, getComputedStyle(e).color === ${UND_INK}, e.getBoundingClientRect().right <= innerWidth]), h: ${rowH}, wide: document.documentElement.scrollWidth > innerWidth }))()`);
    check(r.t.length === 2 && r.t.every((x) => x[2] && x[3]) && r.t.find((x) => x[0] === "Map perf")[1] === "undeclared · 2.8 GB · 2.1 cores", `${ctx}: the rows' marks (${JSON.stringify(r)})`);
    check(r.h === base && !r.wide, `${ctx}: the flagged row is ${r.h} px against ${base} px, or the page is wider than the screen`);
    await shot(`undeclared-row-${tag}-phone.png`);
    // V0.209: running work has no strip on the phone either.
    await openScreen({ url: "?mock=rail&undeclared=1&open=t_mapperf", ready: "!!document.querySelector('.m-thread .ql.und')" }, W, 844);
    const s = await evaluate(`(() => { const conv = document.querySelector('.m-thread .convo'); return { n: document.querySelectorAll('.undb').length, convH: conv ? Math.round(conv.getBoundingClientRect().height) : 0, scroll: conv ? getComputedStyle(conv).overflowY : '', wide: document.documentElement.scrollWidth > innerWidth, ql: document.querySelector('.ql.und .qlh')?.textContent ?? '' }; })()`);
    check(s.n === 0 && !s.wide, `${ctx}: running work shows a strip (${JSON.stringify(s)})`);
    check(s.convH > 150 && /auto|scroll/.test(s.scroll), `${ctx}: the conversation lost its room or scroll (${JSON.stringify(s)})`);
    check(s.ql.startsWith("Fyr told the agent: heavy work it did not ask for (2.8 GB, 2.1 cores)"), `${ctx}: the line is "${s.ql}"`);
    await openScreen({ url: "?mock=rail&undeclared=paused&open=t_mapperf", ready: "!!document.querySelector('.m-thread .undb.paused')" }, W, 844);
    const pp = await evaluate(`({ btns: document.querySelectorAll('.undb button').length, wide: document.documentElement.scrollWidth > innerWidth, head: document.querySelector('.undb b').textContent })`);
    check(pp.btns === 0 && !pp.wide && pp.head === "Paused by Fyr: memory is short on laptop (6 % free).", `${ctx}: the paused strip (${JSON.stringify(pp)})`);
    await shot(`undeclared-thread-strip-paused-${tag}-phone.png`);
    // Settings: every button and field of the new groups is 44 px high; nothing is wider than the screen.
    await openScreen({ url: "?mock=rail&undeclared=2&settings=hosts/desk/load", ready: "!!document.querySelector('.set.phone section[aria-label=\"Heavy work Fyr did not expect\"]')" }, W, 844);
    const g = await evaluate(`(() => { const labels = ['Heavy work Fyr did not expect', 'Learned commands', 'Service commands', 'What counts as heavy'];
      const secs = labels.map((l) => document.querySelector('.set.phone section[aria-label="' + l + '"]'));
      const ctl = secs.flatMap((s) => s ? [...s.querySelectorAll('button, input, select')] : []).filter((e) => e.getBoundingClientRect().height > 0);
      return { have: secs.map((s) => !!s), n: ctl.length, minH: Math.min(...ctl.map((e) => e.getBoundingClientRect().height)), small: ctl.filter((e) => e.getBoundingClientRect().height < 44).map((e) => e.getAttribute('aria-label') || e.textContent),
        off: secs.filter(Boolean).flatMap((s) => [...s.querySelectorAll('*')]).filter((e) => { const b = e.getBoundingClientRect(); return b.width && (b.right > innerWidth + 0.5 || b.left < -0.5); }).map((e) => e.className || e.tagName),
        wide: document.documentElement.scrollWidth > innerWidth }; })()`);
    check(g.have.every(Boolean) && g.minH >= 44 && g.off.length === 0 && !g.wide, `${ctx}: Settings' new groups on the phone (${JSON.stringify(g)})`);
    await evaluate(`document.querySelector('.set.phone section[aria-label="Heavy work Fyr did not expect"]').scrollIntoView({ block: 'start' })`);
    await shot(`undeclared-settings-${tag}-phone.png`);
    await evaluate(`document.querySelector('.set.phone section[aria-label="Learned commands"]').scrollIntoView({ block: 'start' })`);
    await shot(`undeclared-settings-learned-${tag}-phone.png`);
    await evaluate(`document.querySelector('.set.phone section[aria-label="What counts as heavy"]').scrollIntoView({ block: 'start' })`);
    await shot(`undeclared-settings-thresholds-${tag}-phone.png`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
  await send("Emulation.setEmulatedMedia", { features: [] });
});

section('V0.141', async (h) => {
  const { send, evaluate, waitFor, settle, navigate } = h;
  for (const ht of [700, 900]) {
    const ctx = `V0.141 desktop 1280x${ht}`;
    try {
      await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: ht, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/?mock=rail&hosts=2`, "document.querySelectorAll('.rail .rmid .rldr').length === 2");
      await settle();
      const r = await evaluate(`(() => {
        const vh = innerHeight, de = document.documentElement;
        const rail = document.querySelector('.rail'), rb = rail.getBoundingClientRect();
        const items = [...rail.children].filter((e) => !e.classList.contains('rmid') && e.getBoundingClientRect().height > 0);
        const box = (e) => { const b = e.getBoundingClientRect(); return { c: e.className, top: Math.round(b.top), bottom: Math.round(b.bottom) }; };
        const out = items.map(box).filter((b) => b.top < 0 || b.bottom > vh);
        const first = box(rail.firstElementChild), last = box(items[items.length - 1]);
        const mid = rail.querySelector('.rmid'), rings = [...mid.querySelectorAll('.rldr')].map((e) => e.getBoundingClientRect());
        const buttons = ['.rail .rchg', '.rail .rgear'].map((q) => document.querySelector(q)).filter(Boolean).length;
        return { vh, first, last, out, sections: rail.querySelectorAll('.ri[data-sec]').length, buttons,
          docScroll: de.scrollHeight - de.clientHeight, scrollY, bodyScroll: document.body.scrollHeight - document.body.clientHeight,
          railTop: Math.round(rb.top), railBottom: Math.round(rb.bottom), railScroll: rail.scrollHeight - rail.clientHeight,
          midScroll: mid.scrollHeight - mid.clientHeight, midH: mid.clientHeight,
          sideBySide: rings.length === 2 && Math.abs(rings[0].top - rings[1].top) < 1,
          hints: [...rail.querySelectorAll('.ri .k')].filter((k) => k.getBoundingClientRect().height > 0).length, keys: rail.querySelectorAll('.ri .k').length };
      })()`);
      check(r.first.c.split(" ").includes("brand") && r.first.top >= 0 && r.last.c.includes("rgear") && r.last.bottom <= r.vh, `${ctx}: the rail's first or last item is outside the window (${JSON.stringify(r)})`);
      check(r.out.length === 0 && r.sections === 1 && r.buttons === 2, `${ctx}: a section or a bottom item is outside the window (${JSON.stringify(r)})`);
      check(r.docScroll <= 0 && r.bodyScroll <= 0 && r.scrollY === 0, `${ctx}: the document scrolls (${JSON.stringify(r)})`);
      check(r.railTop >= 0 && r.railBottom <= r.vh && r.railScroll <= 0, `${ctx}: the rail is not the window's height or scrolls as a whole (${JSON.stringify(r)})`);
      // V0.167: the hosts' meters stack (two rows each), no longer side by side.
      // V0.167, V0.189: the rail is compact under 1010 px, so at 900 the key hints go and the middle shows everything.
      if (ht === 900) check(r.midScroll <= 0 && r.hints === 0, `${ctx}: the rail's middle does not show everything, or the rail is not compact (${JSON.stringify(r)})`);
      else check(r.hints === 0 && r.midH >= 40, `${ctx}: the rail is not compact or its middle has no room (${JSON.stringify(r)})`);
      // The middle scrolls on its own: a wheel over it moves it, not the document.
      await evaluate(`document.querySelector('.rail .rmid').scrollTop = 1e6`);
      const y = await evaluate(`[scrollY, document.documentElement.scrollTop]`);
      check(y[0] === 0 && y[1] === 0, `${ctx}: scrolling the rail's middle scrolled the document (${JSON.stringify(y)})`);
    } catch (e) {
      failures.push(`${ctx}: ${e.message}`);
    }
  }
});

// SPEC V0.166: the phone shows each host's load. With 2 hosts that report a load, one offline and 4 providers, at
// 390 × 844 and 360 × 640: the inbox header holds one strip button (44 px, inside the header, nothing past the screen's
// edge) with a card per host that has a load (two at most, then "+n"; the offline host is named in its label); each
// card's ring figure and heavy-jobs % equal the desktop rail's for the same mock state; the connection keeps its dot
// only. A tap opens the Host load sheet: every host (the offline one says Offline), the rail's tooltip lines (Heavy
// jobs, Running, waiting), and the provider quotas. Back closes it.
for (const [w, ht] of [[390, 844], [360, 640]]) section(`V0.166 phone ${w}x${ht}`, async (h) => {
  const { evaluate, waitFor, settle, navigate, openScreen } = h;
  const ctx = `V0.166 phone ${w}x${ht}`;
  try {
    // the desktop rail first, for the same mock state
    await navigate(`${origin}/?mock=rail&hosts=2`, "document.querySelectorAll('.rail .rmid .rldr').length === 2");
    const desk = await evaluate(`[...document.querySelectorAll('.rail .rmid .rldr')].map((c) => ({ fig: c.querySelector('.hmr.ld .hmv').textContent, heavy: (c.querySelector('.hmr.job .hmv')?.textContent ?? '').replace(/\\s/g, '') }))`);
    await openScreen({ url: "?mock=rail&hosts=2", ready: "!!document.querySelector('.m-load .mlh')" }, w, ht);
    await settle();
    const r = await evaluate(`(() => {
      const b = document.querySelector('.m-load'), bb = b.getBoundingClientRect(), hd = document.querySelector('.m-ih').getBoundingClientRect();
      const cards = [...b.querySelectorAll('.mlh')].map((c) => ({ fig: c.querySelector('.hmr.ld .hmv')?.textContent ?? '', off: c.classList.contains('off'), names: [c.querySelector('.hmn'), c.querySelector('.hmr.job .hmv')].filter(Boolean).map((x) => x.textContent.replace(/\\s/g, '')) }));
      const conn = document.querySelector('.m-conn .ell')?.getBoundingClientRect(); // V0.calm-chrome: absent while connected
      return { h: Math.round(bb.height), inHeader: bb.top >= hd.top - 0.5 && bb.bottom <= hd.bottom + 0.5 && bb.left >= 0 && bb.right <= innerWidth, over: document.documentElement.scrollWidth - innerWidth,
        cards, more: b.querySelector('.mlmore')?.textContent ?? '', connHidden: !conn || conn.width <= 1, label: b.getAttribute('aria-label') };
    })()`);
    check(r.h >= 44 && r.inHeader && r.over <= 0, `${ctx}: the strip is not a 44 px button inside the header (${JSON.stringify(r)})`);
    check(r.cards.length === 2 && r.cards.every((c) => !c.off) && r.more === "+1" && /host-b: offline/.test(r.label), `${ctx}: the strip does not show the two live hosts and "+1" for the offline one (${JSON.stringify(r)})`);
    check(r.cards[0].names[0] === "desk" && r.cards[1].names[0] === "lab" && r.connHidden, `${ctx}: the cards do not name their hosts, or the connection still writes its name (${JSON.stringify(r)})`);
    check(r.cards.every((c, i) => c.fig === desk[i].fig && (c.names[1] ?? "") === desk[i].heavy), `${ctx}: the strip's figures differ from the desktop rail's (phone ${JSON.stringify(r.cards)}, desktop ${JSON.stringify(desk)})`);
    await evaluate(`document.querySelector('.m-load').click()`);
    await waitFor(`!!document.querySelector('.m-sheet[aria-label="Host load"] .m-lsheet')`);
    await settle();
    // V0.host-tabs: a tab per host (each with its own load %, the offline one marked), one host's meters, card,
    // leftovers and provider quotas below it.
    const SHEET = `(() => {
      const sh = document.querySelector('.m-sheet[aria-label="Host load"]'), tabs = [...sh.querySelectorAll('.htabs .htab')], secs = [...sh.querySelectorAll('.mls[aria-label]')];
      const b = sh.getBoundingClientRect();
      return { tabs: tabs.map((t) => ({ host: t.dataset.host, on: t.getAttribute('aria-selected') === 'true', off: t.classList.contains('off'), meta: t.querySelector('.htab-m')?.textContent ?? '' })),
        hosts: secs.map((x) => x.getAttribute('aria-label')), off: secs.filter((x) => x.classList.contains('off')).map((x) => x.querySelector('.mlsn small').textContent),
        lines: sh.querySelector('.lcard')?.innerText ?? '', quotas: sh.querySelectorAll('.qlist > *').length, fig: sh.querySelector('.mlsh .hmr.ld .hmv')?.textContent ?? '',
        inside: b.left >= 0 && b.right <= innerWidth + 0.5 && b.bottom <= innerHeight + 0.5 };
    })()`;
    const s = await evaluate(SHEET);
    check(s.tabs.map((t) => t.host).join() === "desk,host-b,lab" && s.tabs[0].on && !s.tabs[1].on && s.tabs[0].meta.endsWith("%") && s.tabs[1].off && s.tabs[1].meta === "", `${ctx}: the sheet's host tabs (${JSON.stringify(s.tabs)})`);
    check(s.hosts.join() === "desk,Quota" && s.off.length === 0 && s.fig === desk[0].fig, `${ctx}: the sheet shows one host behind its tab (${JSON.stringify(s)})`);
    check(/Heavy jobs/i.test(s.lines) && /CPU\s+\d+ % of the host/.test(s.lines) && /Running\s/.test(s.lines) && /Waiting\s/.test(s.lines), `${ctx}: the sheet does not say what the rail's tooltip says (${JSON.stringify(s)})`);
    // The quota panel names the shown host's providers only (desk has two; lab's two come with its tab).
    check(s.quotas === 2 && s.inside, `${ctx}: the sheet's provider quotas are not the shown host's, or it leaves the screen (${JSON.stringify(s)})`);
    await evaluate(`(() => { [...document.querySelectorAll('.m-sheet[aria-label="Host load"] .htabs .htab')].find((t) => t.dataset.host === 'host-b')?.click(); return true; })()`);
    await waitFor(`document.querySelector('.m-sheet[aria-label="Host load"] .mls[aria-label="host-b"]')`, { what: "the offline host's tab" });
    await settle();
    const off = await evaluate(SHEET);
    check(off.hosts.join() === "host-b,Quota" && off.off.length === 1 && /^Offline/.test(off.off[0]) && off.tabs[1].on && off.inside, `${ctx}: the offline host behind its tab (${JSON.stringify(off)})`);
    await evaluate(`history.back()`);
    await waitFor(`!document.querySelector('.m-sheet[aria-label="Host load"]')`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// V0.heavy-queue: the host's one queue of heavy jobs. ?queue=1: two jobs run, Search index waits first for room with an
// estimate, Babysit's command is held while memory is short, and w3's killed job waits to run again. Desktop at
// 1280 × 800: the rows say the state in the shared row ("Queued 1st · …", "Held: memory short · …"); the rail's card
// lists the queue in its order without buttons (a hover card); the open thread's header chip opens a card with Run now
// and Cancel, Cancel asks once more in place, and each press sends host.heavyQueue. Nothing opens by itself.
section("V0.heavy-queue desktop", async ({ evaluate, waitFor, settle, navigate }) => {
  const ctx = "V0.heavy-queue desktop";
  try {
    await navigate(`${origin}/?mock=rail&queue=1`, "!!document.querySelector('#sec-working .sec')");
    await evaluate(`document.querySelector('#sec-working .sec')?.click()`);
    await waitFor("!!document.querySelector('.one[data-id=t_search] .hq-queued')", { what: "queued row in Moving" });
    const rows = await evaluate(`({ search: document.querySelector('.one[data-id=t_search] .hq-queued')?.textContent ?? '', babysit: document.querySelector('.one[data-id=t_babysit] .tslot')?.textContent ?? '', pop: !!document.querySelector('.hqpop') })`);
    check(/^Queued 1st · fyr: make test · <1 min$/.test(rows.search) && /^Held: memory short · go test/.test(rows.babysit) && !rows.pop, `${ctx}: the rows' words (${JSON.stringify(rows)})`);
    await evaluate(`document.querySelector('.rail .rldr').click()`);
    await waitFor(`!!document.querySelector('.lcpop .hq-r')`, { what: "the queue in the host's popover" });
    const card = await evaluate(`(() => { const p = document.querySelector('.lcpop'), b = p.getBoundingClientRect(); return { order: [...p.querySelectorAll('.hq-r')].map((r) => r.dataset.thread + ' ' + r.querySelector('.hq-n').textContent), titles: [...p.querySelectorAll('.hq-r .hq-t')].map((el) => el.textContent.trim()), buttons: p.querySelectorAll('.hq button').length, inside: b.right <= innerWidth + 0.5 && b.bottom <= innerHeight + 0.5 }; })()`);
    check(JSON.stringify(card.order) === JSON.stringify(["t_search #1", "t_babysit #2", "t_w3 #3", "t_w2 ·", "t_mapperf ·"]) && card.titles.every((t) => t && !/\bt_[a-z0-9]+/i.test(t)) && card.buttons >= 6 && card.inside, `${ctx}: the rail popover's interactive queue (${JSON.stringify(card)})`);
    await evaluate(`document.querySelector('.rail .rldr').click()`);
    // Multi-host stamped refs (?hosts=2): heavy-job queue still renders human-readable thread titles, never raw t_ ids.
    await navigate(`${origin}/?mock=rail&hosts=2&queue=1`, "!!document.querySelector('.rail .rldr')");
    await evaluate(`document.querySelector('.rail .rldr').click()`);
    await waitFor(`!!document.querySelector('.lcpop .hq-r')`, { what: "the stamped queue in the host's popover" });
    const stampedTitles = await evaluate(`[...document.querySelectorAll('.lcpop .hq-r .hq-t')].map((el) => el.textContent.trim())`);
    check(JSON.stringify(stampedTitles) === JSON.stringify(["Search index", "Babysit PR #4170", "Unknown thread", "Unknown thread", "Map perf"]), `${ctx}: multi-host heavy queue names (${JSON.stringify(stampedTitles)})`);
    await evaluate(`document.querySelector('.rail .rldr').click()`);
    await navigate(`${origin}/?mock=rail&queue=1&open=t_search`, "!!document.querySelector('.th .hqc')");
    const chip = await evaluate(`({ text: document.querySelector('.th .hqc').textContent, open: !!document.querySelector('.hqpop') })`);
    check(chip.text.startsWith("Queued 1st · fyr: make test") && !chip.open, `${ctx}: the header chip (${JSON.stringify(chip)})`);
    await evaluate(`document.querySelector('.th .hqc').click()`);
    await waitFor(`!!document.querySelector('.hqpop .hq-acts')`, { what: "the chip's card" });
    await settle();
    const pop = await evaluate(`(() => { const p = document.querySelector('.hqpop'), b = p.getBoundingClientRect(); return { text: p.innerText, inside: b.left >= 0 && b.right <= innerWidth + 0.5 && b.bottom <= innerHeight + 0.5, focus: p.contains(document.activeElement) && document.activeElement.tagName !== 'BUTTON' }; })()`);
    check(/Waits: needs/.test(pop.text) && /Run now/.test(pop.text) && /Cancel/.test(pop.text) && pop.inside, `${ctx}: the chip's card (${JSON.stringify(pop)})`);
    await evaluate(`[...document.querySelectorAll('.hqpop .hq-acts button')].find((b) => b.textContent === 'Cancel').click()`);
    await waitFor(`[...document.querySelectorAll('.hqpop .hq-acts button')].some((b) => b.textContent === 'Cancel job?')`, { what: "Cancel's confirm" });
    check(await evaluate(`${COMMANDS("host.heavyQueue")}.length === 0`), `${ctx}: the first press on Cancel sent the command`);
    await evaluate(`[...document.querySelectorAll('.hqpop .hq-acts button')].find((b) => b.textContent === 'Cancel job?').click()`);
    await waitFor(`${COMMANDS("host.heavyQueue")}.length === 1`, { what: "the cancel" });
    const sent = await evaluate(`${COMMANDS("host.heavyQueue")}.map((c) => c.args)`);
    check(JSON.stringify(sent[0]) === JSON.stringify({ thread: "t_search", action: "cancel" }), `${ctx}: the cancel's args (${JSON.stringify(sent)})`);
    const gone = await waitFor(`!document.querySelector('.th .hqc')`, { soft: true, timeout: 12_000 });
    check(gone !== false, `${ctx}: the cancelled job's chip stays`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// The same on the phone at 390 × 844: the load sheet lists the queue with Run now and Cancel at 44 px (touch), nothing
// past the screen's edge; Run now on Babysit sends host.heavyQueue and moves it first. The thread's chip sits on its
// chip row and a tap opens a sheet with the same buttons.
section("V0.heavy-queue phone", async ({ evaluate, waitFor, settle, openScreen, tapCenter }) => {
  const ctx = "V0.heavy-queue phone";
  try {
    await openScreen({ url: "?mock=rail&queue=1", ready: "!!document.querySelector('.m-load .mlh') && !!document.querySelector('#m-sec-working .m-sec')" }, 390, 844);
    await evaluate(`document.querySelector('#m-sec-working .m-sec')?.click()`);
    await waitFor("!!document.querySelector('[data-id=t_search] .hq-queued')", { what: "queued row in Moving on phone" });
    await evaluate(`document.querySelector('.m-load').click()`);
    await waitFor(`!!document.querySelector('.m-sheet[aria-label="Host load"] .hq-r')`, { what: "the queue in the load sheet" });
    await settle();
    const SHEET = `(() => { const sh = document.querySelector('.m-sheet[aria-label="Host load"]');
      const btns = [...sh.querySelectorAll('.hq button')];
      return { order: [...sh.querySelectorAll('.hq-r')].map((r) => r.dataset.thread), small: btns.filter((b) => b.getBoundingClientRect().height < 44).length, n: btns.length,
        wide: [...sh.querySelectorAll('.hq, .hq-r, .hq button')].some((e) => e.getBoundingClientRect().right > innerWidth + 0.5) || document.documentElement.scrollWidth > innerWidth }; })()`;
    const s = await evaluate(SHEET);
    check(JSON.stringify(s.order) === JSON.stringify(["t_search", "t_babysit", "t_w3", "t_w2", "t_mapperf"]) && s.n >= 6 && s.small === 0 && !s.wide, `${ctx}: the sheet's queue (${JSON.stringify(s)})`);
    await evaluate(`[...document.querySelectorAll('.hq-r[data-thread=t_babysit] .hq-acts button')].find((b) => b.textContent === 'Run now').scrollIntoView({ block: 'center' })`);
    await evaluate(`[...document.querySelectorAll('.hq-r[data-thread=t_babysit] .hq-acts button')].find((b) => b.textContent === 'Run now').click()`);
    await waitFor(`${COMMANDS("host.heavyQueue")}.length === 1`, { what: "Run now" });
    const moved = await waitFor(`document.querySelector('.m-sheet[aria-label="Host load"] .hq-r')?.dataset.thread === 't_babysit'`, { soft: true, timeout: 12_000 });
    const sent = await evaluate(`${COMMANDS("host.heavyQueue")}.map((c) => c.args)`);
    check(JSON.stringify(sent[0]) === JSON.stringify({ thread: "t_babysit", action: "front" }) && moved !== false, `${ctx}: Run now (${JSON.stringify(sent)}, moved ${moved})`);
    await openScreen({ url: "?mock=rail&queue=1&open=t_search", ready: "!!document.querySelector('.m-chips .hqc.phone')" }, 390, 844);
    const chip = await evaluate(`(() => { const c = document.querySelector('.m-chips .hqc.phone'), b = c.getBoundingClientRect(); return { text: c.textContent, inside: b.right <= innerWidth + 0.5, sheet: !!document.querySelector('.hqsheet') }; })()`);
    check(chip.text.startsWith("Queued 1st") && chip.inside && !chip.sheet, `${ctx}: the thread's chip (${JSON.stringify(chip)})`);
    await tapCenter(".m-chips .hqc.phone", "!!document.querySelector('.hqsheet .hq-acts')");
    await settle();
    const sh = await evaluate(`[...document.querySelectorAll('.hqsheet .hq-acts button')].map((b) => [b.textContent, Math.round(b.getBoundingClientRect().height)])`);
    check(sh.length === 2 && sh.every(([, hgt]) => hgt >= 44), `${ctx}: the chip's sheet (${JSON.stringify(sh)})`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// SPEC V0.176: leftover processes. ?leftovers=1: Map perf left a Chrome and a mockup server, Nix flake update a
// port-forward under timeout, Babysit PR #4170 a dev server its agent kept, a test binary belongs to no thread, and two
// settled threads' worktrees are listed. Desktop at 1280 × 800, light and dark: the rail shows "5 left" under the host's
// meters (the rail does not scroll at 1000 px) and a press opens Settings → Automation at "Leftover processes"; the open
// thread has one strip under the header with Keep and End; End sends host.leftoverEnd for each and the strip goes.
// Phone at 390 × 844: the same strip with 44 px buttons under the text, the load sheet's line, and Settings' groups
// with 44 px controls; nothing is wider than the screen.
const LFT_COMMANDS = (action) => `(window.__fyrCommands || []).filter((c) => c.action === '${action}').map((c) => c.args)`;
for (const dark of [false, true]) section(`V0.176 desktop${dark ? " dark" : ""}`, async ({ send, evaluate, waitFor, settle, navigate, shot }) => {
  const ctx = `V0.176 desktop${dark ? " dark" : ""}`;
  const tag = dark ? "dark" : "light";
  try {
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: dark ? "dark" : "light" }] });
    await navigate(`${origin}/?mock=rail&leftovers=1`, "!!document.querySelector('.rail .rld-dot.lft')");
    const r = await evaluate(`(() => { const b = document.querySelector('.rail .rldr'), dot = b?.querySelector('.rld-dot.lft'), br = b.getBoundingClientRect(), rail = document.querySelector('.rail').getBoundingClientRect();
      return { dot: !!dot, noMicro: !document.querySelector('.rail .rlft'), aria: b.getAttribute('aria-label') ?? '', inside: br.right <= rail.right + 0.5 && br.left >= rail.left - 0.5 && br.height > 0 }; })()`);
    check(r.dot && r.noMicro && /5 leftover/.test(r.aria) && r.inside, `${ctx}: the rail's host meter leftover dot is wrong (${JSON.stringify(r)})`);
    // V0.ux-inbox-vocabulary-queue: clicking the rail host meter opens the interactive AnchoredOverlay popover with Keep/End leftover actions.
    await evaluate(`document.querySelector('.rail .rldr').click()`);
    await waitFor(`!!document.querySelector('.lcpop .hpop .hplft-r')`, { what: "the leftovers in the host popover" });
    const lc = await evaluate(`(() => { const p = document.querySelector('.lcpop'), b = p.getBoundingClientRect(), rail = document.querySelector('.rail').getBoundingClientRect();
      return { text: p.innerText, rows: [...p.querySelectorAll('.hplft-r .hplft-t')].map((x) => x.textContent), keepEnd: p.querySelectorAll('.hplft-a button').length, beside: b.left >= rail.right, inside: b.bottom <= innerHeight && b.top >= 0 }; })()`);
    check(/Leftover processes/i.test(lc.text) && /^chromium/.test(lc.rows[0]) && lc.rows[0].includes("1.9 GB") && lc.rows.length === 5 && lc.keepEnd >= 5 && lc.beside && lc.inside, `${ctx}: the host popover's leftovers are wrong (${JSON.stringify(lc)})`);
    await shot(`leftovers-rail-${tag}-desktop.png`);
    await evaluate(`document.querySelector('.rail .rldr').click()`);
    await navigate(`${origin}/?mock=rail&leftovers=1&settings=hosts/laptop/leftovers`, `!!document.querySelector('.setpane section[aria-label="Leftover processes"]')`);
    await evaluate(unfold("Unused worktrees"));
    await settle();
    const st = await evaluate(`(() => { const d = document.querySelector('.setpane'), sec = d.querySelector('section[aria-label="Leftover processes"]'), wt = d.querySelector('section[aria-label="Unused worktrees"]');
      const r = sec.getBoundingClientRect(), dr = d.querySelector('.stp').getBoundingClientRect();
      return { rows: [...sec.querySelectorAll('.sr')].map((e) => e.innerText.replace(/\\s+/g, ' ').trim()), visible: r.top >= dr.top - 1 && r.top <= dr.bottom,
        wt: [...wt.querySelectorAll('.sr')].map((e) => [e.querySelector('.sr-d').textContent, e.querySelectorAll('button').length]) }; })()`);
    check(st.rows.length === 5 && /^chromium · 9 processes · 1\.9 GB Map perf · acme\/web · ends in \d+ min ?Open ?Keep ?End…$/.test(st.rows[0]) && st.visible, `${ctx}: Settings' leftovers are wrong (${JSON.stringify(st)})`);
    check(st.rows.some((x) => /^vite · 3 processes · 180 MB .* kept for \d+ h by the agent: the dev server the owner asked for ?Open ?End…$/.test(x)) && st.rows.some((x) => /^engine\.test · 8 MB of no thread · ends in 1 min ?Keep ?End…$/.test(x)), `${ctx}: a kept or an orphan row is wrong (${JSON.stringify(st.rows)})`);
    check(st.wt.length === 3 && st.wt[0][1] === 1 && st.wt[1][1] === 0 && st.wt[2][1] === 1 && /pushed and clean · Fyr removes it in \d+ h$/.test(st.wt[0][0]) && /kept: 2 commits not pushed$/.test(st.wt[1][0]) && /local and clean · Fyr removes it in \d+ h$/.test(st.wt[2][0]), `${ctx}: the worktrees are wrong (${JSON.stringify(st.wt)})`);
    await shot(`leftovers-settings-${tag}-desktop.png`);
    await evaluate(`[...document.querySelectorAll('.setpane section[aria-label="Unused worktrees"] .btn')].find((b) => b.textContent === 'Remove').click()`);
    await waitFor(`document.querySelectorAll('.setpane section[aria-label="Unused worktrees"] .sr').length === 2`, { what: "Remove to take the worktree out" });
    // The thread's strip.
    await navigate(`${origin}/?mock=rail&leftovers=1&open=t_mapperf`, "!!document.querySelector('.th .lftb')");
    await settle();
    const s = await evaluate(`(() => { const e = document.querySelector('.th .lftb'), th = document.querySelector('.th'), conv = document.querySelector('.convo'), b = e.getBoundingClientRect(), c = conv.getBoundingClientRect();
      return { n: document.querySelectorAll('.lftb').length, text: e.querySelector('.lftb-b').innerText, btns: [...e.querySelectorAll('.btn')].map((x) => x.textContent), full: Math.abs(b.width - th.getBoundingClientRect().width) < 1,
        h: Math.round(b.height), below: b.bottom <= c.top + 0.5, convH: Math.round(c.height), wide: document.documentElement.scrollWidth > innerWidth }; })()`);
    check(s.n === 1 && /^2 leftover processes: chromium \(1\.9 GB\), http\.server · Fyr ends them in \d+ min$/.test(s.text) && s.btns.join("|") === "Keep|End", `${ctx}: the strip is wrong (${JSON.stringify(s)})`);
    check(s.full && s.h <= 48 && s.below && s.convH > 150 && !s.wide, `${ctx}: the strip is not one block under the header (${JSON.stringify(s)})`);
    await shot(`leftovers-thread-strip-${tag}-desktop.png`);
    await evaluate(`[...document.querySelectorAll('.th .lftb .btn')].find((b) => b.textContent === 'End').click()`);
    await waitFor(`!document.querySelector('.th .lftb')`, { what: "End to end the thread's leftovers" });
    const sent = await evaluate(LFT_COMMANDS("host.leftoverEnd"));
    check(sent.map((x) => x.id).join() === "41022@100,41090@101", `${ctx}: End sent ${JSON.stringify(sent)}`);
    // The rail does not scroll at 1000 px with two hosts and state dots.
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 1000, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&hosts=2&undeclared=2&leftovers=1`, "!!document.querySelector('.rail .rld-dot.lft') && document.querySelectorAll('.rail .rmid .rldr').length === 2");
    const rs = await evaluate(`(() => { const rail = document.querySelector('.rail'), mid = rail.querySelector('.rmid'), b = document.querySelector('.rail .rldr').getBoundingClientRect();
      return { railScroll: rail.scrollHeight - rail.clientHeight, midScroll: mid.scrollHeight - mid.clientHeight, btn: b.height > 0 && b.bottom <= innerHeight }; })()`);
    check(rs.railScroll <= 0 && rs.midScroll <= 0 && rs.btn, `${ctx}: the rail scrolls at 1000 px with two hosts (${JSON.stringify(rs)})`);
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    // V0.leftovers-strip-cap: 211 leftovers group by name and cap, so the strip stays compact and the popover fits inside the window.
    await navigate(`${origin}/?mock=rail&leftovers=many&open=t_mapperf`, "!!document.querySelector('.th .lftb')");
    await settle();
    const sm = await evaluate(`(() => { const e = document.querySelector('.th .lftb'), conv = document.querySelector('.convo'), b = e.getBoundingClientRect(), c = conv.getBoundingClientRect();
      return { text: e.querySelector('.lftb-b').innerText, h: Math.round(b.height), convH: Math.round(c.height), wide: document.documentElement.scrollWidth > innerWidth }; })()`);
    check(/^211 leftover processes: chromium \(1\.9 GB\), dbus-daemon ×190 \(380 MB\), http\.server, \+19 more · Fyr ends them in \d+ min$/.test(sm.text) && sm.h <= 64 && sm.convH > 150 && !sm.wide, `${ctx}: many-leftovers strip is wrong (${JSON.stringify(sm)})`);
    await evaluate(`document.querySelector('.rail .rldr').click()`);
    await waitFor(`!!document.querySelector('.lcpop .hplft-more')`, { what: "the many-leftovers host popover" });
    const lcm = await evaluate(`(() => { const p = document.querySelector('.lcpop'), b = p.getBoundingClientRect();
      return { rows: [...p.querySelectorAll('.hplft-r')].length, more: p.querySelector('.hplft-more')?.textContent ?? '', inside: b.bottom <= innerHeight && b.top >= 0 }; })()`);
    check(lcm.rows === 6 && /^\+\d+ more in Settings$/.test(lcm.more) && lcm.inside, `${ctx}: many-leftovers host popover is wrong (${JSON.stringify(lcm)})`);
    await shot(`leftovers-many-${tag}-desktop.png`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
  await send("Emulation.setEmulatedMedia", { features: [] });
});

for (const dark of [false, true]) section(`V0.176 phone${dark ? " dark" : ""}`, async ({ send, evaluate, waitFor, settle, openScreen, shot }) => {
  const ctx = `V0.176 phone${dark ? " dark" : ""}`;
  const tag = dark ? "dark" : "light";
  const W = 390;
  try {
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: dark ? "dark" : "light" }] });
    await openScreen({ url: "?mock=rail&leftovers=1&open=t_mapperf", ready: "!!document.querySelector('.m-thread .lftb')" }, W, 844);
    const s = await evaluate(`(() => { const e = document.querySelector('.m-thread .lftb'), t = e.querySelector('.lftb-b').getBoundingClientRect(), bs = [...e.querySelectorAll('.btn')].map((b) => b.getBoundingClientRect());
      return { text: e.querySelector('.lftb-b').innerText, labels: [...e.querySelectorAll('.btn')].map((b) => b.textContent), minH: Math.min(...bs.map((b) => b.height)), under: bs.every((b) => b.top >= t.bottom - 0.5),
        inside: [e, ...e.querySelectorAll('*')].every((x) => { const b = x.getBoundingClientRect(); return b.right <= innerWidth + 0.5 && b.left >= -0.5; }), wide: document.documentElement.scrollWidth > innerWidth }; })()`);
    check(/^2 leftover processes: chromium \(1\.9 GB\), http\.server · Fyr ends them in \d+ min$/.test(s.text) && s.labels.join("|") === "Keep|End" && s.minH >= 44 && s.under && s.inside && !s.wide, `${ctx}: the phone's strip is wrong (${JSON.stringify(s)})`);
    await shot(`leftovers-thread-strip-${tag}-phone.png`);
    // The load sheet shows interactive leftovers with Keep / End buttons (>= 44 px touch targets).
    await openScreen({ url: "?mock=rail&leftovers=1", ready: "!!document.querySelector('.m-load .mlh')" }, W, 844);
    await settle();
    await evaluate(`document.querySelector('.m-load').click()`);
    await waitFor(`!!document.querySelector('.m-sheet[aria-label="Host load"] .m-lsheet .hplft-r')`, { what: "the sheet's interactive leftovers" });
    const l = await evaluate(`(() => { const sec = document.querySelector('.m-lsheet section[aria-label="Leftover processes"]'), b = sec.getBoundingClientRect(); const btns = [...sec.querySelectorAll('.hplft-a button')]; return { text: sec.innerText, rows: [...sec.querySelectorAll('.hplft-r .hplft-t')].map((x) => x.textContent), minH: Math.min(...btns.map((x) => x.getBoundingClientRect().height)), inside: b.right <= innerWidth + 0.5 }; })()`);
    check(/Leftover processes/i.test(l.text) && /^chromium/.test(l.rows[0]) && l.rows.length === 5 && l.minH >= 44 && l.inside, `${ctx}: the sheet's leftovers are wrong (${JSON.stringify(l)})`);
    await shot(`leftovers-load-sheet-${tag}-phone.png`);
    await evaluate(`history.back()`);
    await waitFor(`!document.querySelector('.m-sheet[aria-label="Host load"]')`);
    // Settings: 44 px controls, nothing past the screen's edge.
    await openScreen({ url: "?mock=rail&leftovers=1&settings=automation/leftovers" /* the link from before V0.settings-ia still lands on the host's page */, ready: "!!document.querySelector('.set.phone section[aria-label=\"Leftover processes\"]')" }, W, 844);
    const g = await evaluate(`(() => { const secs = ['Leftover processes', 'Unused worktrees'].map((l) => document.querySelector('.set.phone section[aria-label="' + l + '"]'));
      const ctl = secs.flatMap((s) => s ? [...s.querySelectorAll('button')] : []).filter((e) => e.getBoundingClientRect().height > 0);
      return { have: secs.map((s) => !!s), n: ctl.length, minH: Math.min(...ctl.map((e) => e.getBoundingClientRect().height)),
        off: secs.filter(Boolean).flatMap((s) => [...s.querySelectorAll('*')]).filter((e) => { const b = e.getBoundingClientRect(); return b.width && (b.right > innerWidth + 0.5 || b.left < -0.5); }).map((e) => e.className || e.tagName),
        wide: document.documentElement.scrollWidth > innerWidth }; })()`);
    check(g.have.every(Boolean) && g.n >= 10 && g.minH >= 44 && g.off.length === 0 && !g.wide, `${ctx}: Settings' leftover groups on the phone (${JSON.stringify(g)})`);
    await evaluate(`document.querySelector('.set.phone section[aria-label="Leftover processes"]').scrollIntoView({ block: 'start' })`);
    await shot(`leftovers-settings-${tag}-phone.png`);
    // V0.leftovers-strip-cap: 211 leftovers on the phone stay compact, keep buttons >= 44 px and leave the conversation usable.
    await openScreen({ url: "?mock=rail&leftovers=many&open=t_mapperf", ready: "!!document.querySelector('.m-thread .lftb')" }, W, 844);
    const sm = await evaluate(`(() => { const e = document.querySelector('.m-thread .lftb'), conv = document.querySelector('.convo'), b = e.getBoundingClientRect(), c = conv.getBoundingClientRect(), bs = [...e.querySelectorAll('.btn')].map((x) => x.getBoundingClientRect());
      return { text: e.querySelector('.lftb-b').innerText, h: Math.round(b.height), convH: Math.round(c.height), minH: Math.min(...bs.map((x) => x.height)), inside: b.bottom < innerHeight && bs.every((x) => x.bottom <= innerHeight), wide: document.documentElement.scrollWidth > innerWidth }; })()`);
    check(/^211 leftover processes: chromium \(1\.9 GB\), dbus-daemon ×190 \(380 MB\), http\.server, \+19 more · Fyr ends them in \d+ min$/.test(sm.text) && sm.h <= 140 && sm.convH > 200 && sm.minH >= 44 && sm.inside && !sm.wide, `${ctx}: many-leftovers phone strip is wrong (${JSON.stringify(sm)})`);
    await shot(`leftovers-many-${tag}-phone.png`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
  await send("Emulation.setEmulatedMedia", { features: [] });
});

// SPEC V0.167: the rail's middle at 1280 × 900 with 2 hosts and 4 providers, light and dark: no element of it is wider
// than the rail or sticks out of it; no scrollbar shows (none is drawn and nothing scrolls); each host is its two
// labelled meters, "ld" and "job", with the legend first in its tooltip; the parts are at least 8 px apart and no
// rule is drawn between them.
for (const dark of [false, true]) section(`V0.167 desktop 1280x900${dark ? " dark" : ""}`, async (h) => {
  const { send, evaluate, settle, navigate } = h;
  const ctx = `V0.167 desktop 1280x900${dark ? " dark" : ""}`;
  try {
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 900, deviceScaleFactor: 1, mobile: false });
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: dark ? "dark" : "light" }] });
    await navigate(`${origin}/?mock=rail&hosts=2`, "document.querySelectorAll('.rail .rmid .rldr').length === 2");
    await settle();
    const r = await evaluate(`(() => {
      const rail = document.querySelector('.rail').getBoundingClientRect(), mid = document.querySelector('.rail .rmid'), cs = getComputedStyle(mid);
      const out = [...mid.querySelectorAll('*')].filter((e) => { const b = e.getBoundingClientRect(); return b.width && (b.left < rail.left - 0.5 || b.right > rail.right + 0.5 || e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflow === 'visible'); }).map((e) => e.className);
      const hosts = [...mid.querySelectorAll('.rldr')].map((c) => ({ keys: [...c.querySelectorAll('.hmk')].map((k) => k.textContent).join(), aria: c.getAttribute('aria-label') ?? '' }));
            return { out, hosts, bar: mid.offsetWidth - mid.clientWidth, sw: cs.scrollbarWidth, scroll: mid.scrollHeight - mid.clientHeight, quota: !!document.querySelector('.rail .rq, .rail .rqr'),
        borders: [mid.querySelector('.rld')].map((e) => getComputedStyle(e).borderTopWidth) };
    })()`);
    check(r.out.length === 0, `${ctx}: part of the rail's middle sticks out of the rail (${JSON.stringify(r.out)})`);
    check(r.bar === 0 && r.sw === "none" && r.scroll <= 0, `${ctx}: the rail's middle shows a scrollbar or scrolls (${JSON.stringify(r)})`);
    check(r.hosts.length === 2 && r.hosts[0].keys === "ld,job" && r.hosts.every((x) => x.keys.startsWith("ld") && /^\w+: load /.test(x.aria)), `${ctx}: a host is not its two labelled meters with the legend (${JSON.stringify(r.hosts)})`);
    // V0.quota-in-thread: the quota left the rail for the thread's header
    check(!r.quota && r.borders.every((b) => b === "0px"), `${ctx}: the rail still shows a quota, or a rule is drawn (${JSON.stringify(r)})`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
  await send("Emulation.setEmulatedMedia", { features: [] });
});

// SPEC V0.152: the rail's middle is one card per host and a quota grid. With two hosts and four providers at 1280 × 1000
// (room for all) and 1280 × 700, in light and dark: each card is centred in the rail and holds its ring (the load as a
// share of the cores, "130%"), its host's short name with the full name on hover, and its slot meter with its own
// tooltip; "1 waits" in the hot colour only while a job waits; the quota lines are one 2-column grid, each with its
// provider's initial (Claude and Claude (work account) apart: C and W), its value right-aligned, red only from 80 %,
// and a tooltip naming the provider and its host; nothing in the middle leaves the rail's width.
section('V0.152', async (h) => {
  const { send, evaluate, settle, navigate } = h;
  for (const [ht, dark] of [[1000, false], [1000, true], [700, false]]) {
    const ctx = `V0.152 desktop 1280x${ht}${dark ? " dark" : ""}`;
    try {
      await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: ht, deviceScaleFactor: 1, mobile: false });
      await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: dark ? "dark" : "light" }] });
      await navigate(`${origin}/?mock=rail&hosts=2`, "document.querySelectorAll('.rail .rmid .rldr').length === 2");
      await settle();
      const r = await evaluate(`(() => {
        const rail = document.querySelector('.rail').getBoundingClientRect(), mid = document.querySelector('.rail .rmid');
        const cx = (e) => { const b = e.getBoundingClientRect(); return b.left + b.width / 2; };
        const cards = [...mid.querySelectorAll('.rldr')].map((c) => ({ fig: c.querySelector('.hmr.ld .hmv').textContent, name: c.querySelector('.hmn')?.textContent ?? '', full: c.querySelector('.hmn')?.title ?? '',
          meter: !!c.querySelector('.hmr.job'), aria: c.getAttribute('aria-label') ?? '', note: c.querySelector('.hmr.job .hmv')?.textContent ?? '', noteHot: !!c.querySelector('.hmr.job.hot') }));
        const ld = mid.querySelector('.rld');
        const qs = [...mid.querySelectorAll('.rqr')].map((q) => ({ ini: q.querySelector('i').textContent, v: q.querySelector('span').textContent, hot: q.querySelector('span').classList.contains('hot'), tip: q.title.split('\\n')[0],
          left: Math.round(q.getBoundingClientRect().left), top: Math.round(q.getBoundingClientRect().top), right: q.getBoundingClientRect().right }));
        const wide = [...mid.querySelectorAll('*')].filter((e) => { const b = e.getBoundingClientRect(); return b.width && (b.left < rail.left - 0.5 || b.right > rail.right + 0.5); }).map((e) => e.className);
        return { cards, qs, wide, cols: new Set(qs.map((q) => q.left)).size, rows: new Set(qs.map((q) => q.top)).size,
          centred: Math.abs(cx(ld) - (rail.left + rail.width / 2)) < 2 ,
          signal: getComputedStyle(document.documentElement).getPropertyValue('--signal-ink').trim(), midScroll: mid.scrollHeight - mid.clientHeight };
      })()`);
      const [desk, lab] = r.cards;
      check(desk.fig === "130%" && /^\d+%$/.test(lab.fig), `${ctx}: a ring's figure is not a share of the cores (${JSON.stringify(r.cards)})`);
      check(desk.name === "desk" && lab.name === "lab" && desk.full === "desk" && lab.full === "lab", `${ctx}: the cards do not name their hosts (${JSON.stringify(r.cards)})`);
      check(desk.meter && r.cards.every((c) => !c.meter || /heavy jobs use \d+ %/.test(c.aria)), `${ctx}: a slot meter's host does not say what it is (${JSON.stringify(r.cards)})`);
      check(desk.note === "95%+1" && desk.noteHot && lab.note === "", `${ctx}: the meter's word is wrong or shows when nothing waits (${JSON.stringify(r.cards)})`);
      check(r.qs.length === 0, `${ctx}: the rail still holds a quota grid (V0.quota-in-thread moved it to the thread's header) (${JSON.stringify(r.qs)})`);
      check(r.centred && r.wide.length === 0, `${ctx}: the rail's middle is off-centre or wider than the rail (${JSON.stringify({ centred: r.centred, wide: r.wide })})`);
      if (ht === 1000) check(r.midScroll <= 0, `${ctx}: the rail's middle scrolls with room for all (${r.midScroll} px)`);
    } catch (e) {
      failures.push(`${ctx}: ${e.message}`);
    }
  }
  await send("Emulation.setEmulatedMedia", { features: [] });
});

// SPEC 0.5 V0.118, amended by V0.update-off-top: the update's line on top shows only for a failure and while it waits
// with Restart now; it is a line in the layout, never over a control. In those phases, at the desktop and the phone
// width, with the thread open (its composer and send button) and with the details opened, the line's box overlaps no
// button, field or composer outside it (the rail's buttons included), sits below the top safe area and inside the
// screen; a failure stays with Details and ×. In the other phases (build, test, switch, a success) there is no line on
// top but the quiet mark: in the rail above the connection on the desktop, in the inbox header on the phone (44 px),
// inside the screen and over no control, named by the sentence, which a press shows (a card on the desktop, a sheet
// on the phone); a success's mark goes by itself. A client-only update shows neither.
// V0.deploy-done-hold: a success lives 5 s from when the page first sees it, and under load the page's start alone
// took that long, so the done phase measures a held success (?okhold=1) and then checks, on a page without the hold,
// that the success goes by its own timer.
const OVER_CONTROLS = (sel) => `(() => {
  const e = document.querySelector('${sel}');
  if (!e) return null;
  const b = e.getBoundingClientRect();
  const hits = [...document.querySelectorAll('button, textarea, input, select, [contenteditable=true], .cmp, .m-cmp, .rail .ri, .m-send')]
    .filter((o) => !e.contains(o) && !o.contains(e))
    .map((o) => {
      // the part of the control that shows: its box cut by every scrolling or clipping ancestor
      const r = o.getBoundingClientRect(), v = { left: r.left, top: r.top, right: r.right, bottom: r.bottom };
      for (let a = o.parentElement; a; a = a.parentElement) {
        if (getComputedStyle(a).overflow === 'visible') continue;
        const c = a.getBoundingClientRect();
        v.left = Math.max(v.left, c.left); v.top = Math.max(v.top, c.top); v.right = Math.min(v.right, c.right); v.bottom = Math.min(v.bottom, c.bottom);
      }
      return { o, r: { ...v, width: Math.max(0, v.right - v.left), height: Math.max(0, v.bottom - v.top) } };
    })
    .filter(({ o, r }) => r.width > 0.5 && r.height > 0.5 && getComputedStyle(o).visibility !== 'hidden')
    .filter(({ r }) => r.left < b.right - 0.5 && b.left < r.right - 0.5 && r.top < b.bottom - 0.5 && b.top < r.bottom - 0.5)
    .map(({ o }) => (o.getAttribute('aria-label') || o.textContent || o.className).trim().slice(0, 30));
  const pos = getComputedStyle(e).position;
  return { top: b.top, bottom: b.bottom, left: b.left, right: b.right, width: b.width, height: b.height, vw: innerWidth, vh: innerHeight, pos, hits, text: e.textContent,
    label: e.getAttribute('aria-label') ?? '', inRail: !!e.closest('.rail'), inHeader: !!e.closest('.m-ih'),
    btns: [...e.querySelectorAll('button')].map((x) => x.getAttribute('aria-label') || x.textContent.trim()) };
})()`;
const PHASES = ["build", "test", "drain", "switch", "failed", "done"];
const ON_TOP = new Set(["drain", "failed"]); // V0.update-off-top
const MARK_TEXT = { build: /^Updating Fyr · building the new version/, test: /^Updating Fyr · running the tests/, switch: /^Restarting Fyr/, done: /^Fyr is updated/ };
// One section per size and phase: a success waits 5 s to go by itself, so they run side by side.
for (const [label, w, h, mobile] of [["desktop", 1280, 800, false], ["phone", 390, 844, true], ["phone", 360, 640, true]]) {
  for (const ph of PHASES) section(`V0.118 ${label} ${w}×${h} ${ph}`, async ({ send, evaluate, waitFor, settle, navigate, openScreen }) => {
    const ctx = `V0.118 ${label} ${w}×${h} ${ph}`;
    const top = ON_TOP.has(ph);
    // the phone's mark is in the inbox header, so the phone opens the inbox for it, not a thread
    const thread = top || !mobile ? "&open=t_mapperf" : "";
    const open = async (q) => {
      if (mobile) await openScreen({ url: `?mock=rail${thread}&deploy=${ph}${q}` }, w, h);
      else {
        await send("Emulation.setTouchEmulationEnabled", { enabled: false });
        await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
        await navigate(`${origin}/?mock=rail${thread}&deploy=${ph}${q}`, "!!document.querySelector('.cmp')");
      }
    };
    try {
      await open(ph === "done" ? "&okhold=1" : "");
      if (!top) {
        await waitFor(`!!document.querySelector('.umk')`, { soft: true });
        const m = await evaluate(OVER_CONTROLS(".umk"));
        check(!!m, `${ctx}: no update mark`);
        if (!m) return;
        check(!(await evaluate(`!!document.querySelector('.dbn')`)), `${ctx}: a line on top while the update needs no press`);
        check(MARK_TEXT[ph].test(m.label), `${ctx}: the mark is not named by the sentence ("${m.label}")`);
        check(mobile ? m.inHeader : m.inRail, `${ctx}: the mark is not in the ${mobile ? "inbox header" : "rail"} (${JSON.stringify(m)})`);
        check(m.hits.length === 0, `${ctx}: the mark covers ${JSON.stringify(m.hits)} (${JSON.stringify(m)})`);
        check(m.top >= (mobile ? INSETS.top : 0) - 0.5 && m.left >= -0.5 && m.right <= m.vw + 0.5 && m.bottom <= m.vh, `${ctx}: the mark is outside the screen or the safe area (${JSON.stringify(m)})`);
        if (mobile) check(m.width >= 44 && m.height >= 44, `${ctx}: the mark is smaller than 44 px (${JSON.stringify(m)})`);
        // a press shows the sentence: a card beside the rail, a sheet on the phone
        await evaluate(`document.querySelector('.umk').click()`);
        const shown = mobile ? `document.querySelector('.m-sheet .umk-t')?.textContent ?? ''` : `document.querySelector('.lcpop .umk-t')?.textContent ?? ''`;
        await waitFor(`${shown} !== ''`, { soft: true });
        check(MARK_TEXT[ph].test(await evaluate(shown)), `${ctx}: a press on the mark does not show the sentence`);
        if (ph === "done") {
          // Without the hold the success's mark goes by its own timer: it records itself dismissed (#85) and goes.
          await evaluate(`localStorage.removeItem('fyr.deploy.dismissed')`);
          await open("");
          const gone = `!document.querySelector('.umk') && !document.querySelector('.dbn') && /^done:/.test(localStorage.getItem('fyr.deploy.dismissed') ?? '')`;
          await waitFor(gone, { soft: true, timeout: 30_000 });
          check(await evaluate(gone), `${ctx}: a success does not go by itself`);
        }
        return;
      }
      await waitFor(`!!document.querySelector('.dbn')`, { soft: true });
      const b = await evaluate(OVER_CONTROLS(".dbn"));
      check(!!b, `${ctx}: no update status`);
      if (!b) return;
      check(!(await evaluate(`!!document.querySelector('.umk')`)), `${ctx}: the mark shows beside the line on top`);
      if (process.env.FYR_SHOTS && w !== 360) writeFileSync(join(process.env.FYR_SHOTS, `deploy-${ph}-${label}.png`), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
      check(b.pos !== "fixed" && b.pos !== "absolute", `${ctx}: the status floats (position ${b.pos})`);
      check(b.hits.length === 0, `${ctx}: the status covers ${JSON.stringify(b.hits)} (${JSON.stringify(b)})`);
      check(b.top >= (mobile ? INSETS.top : 0) - 0.5 && b.left >= -0.5 && b.right <= b.vw + 0.5 && b.bottom <= b.vh, `${ctx}: outside the screen or the safe area (${JSON.stringify(b)})`);
      if (ph === "drain") {
        check(/waiting for 2 threads to finish/.test(b.text), `${ctx}: text "${b.text}"`);
        check(b.btns.includes("Restart now"), `${ctx}: no Restart now (V0.83) ${JSON.stringify(b.btns)}`);
      }
      if (ph === "failed") check(b.btns.includes("Details") && b.btns.includes("Dismiss"), `${ctx}: a failure lacks Details or Dismiss ${JSON.stringify(b.btns)}`);
      // the details, opened by a press, are in the layout too
      await evaluate(`(document.querySelector('.dbn .dbn-x') || [...document.querySelectorAll('.dbn button')].find((x) => x.textContent.trim() === 'Details'))?.click()`);
      await settle();
      const o = await evaluate(OVER_CONTROLS(".dbn"));
      check(!!o && o.hits.length === 0 && o.bottom <= o.vh, `${ctx} opened: the status covers ${JSON.stringify(o?.hits)} (${JSON.stringify(o)})`);
      if (ph === "failed") {
        await evaluate(`document.querySelector('.dbn button[aria-label=Dismiss]')?.click()`);
        await settle();
        check(!(await evaluate(`!!document.querySelector('.dbn')`)), `${ctx}: Dismiss does not hide the failure`);
      }
    } catch (e) {
      failures.push(`${ctx}: ${e.message}`);
    }
  });
  section(`V0.118 ${label} ${w}×${h} client`, async ({ evaluate, settle, navigate, openScreen }) => {
  try {
    if (mobile) await openScreen({ url: `?mock=rail&open=t_mapperf&deploy=client` }, w, h);
    else await navigate(`${origin}/?mock=rail&open=t_mapperf&deploy=client`, "!!document.querySelector('.cmp')");
    await settle();
    check(!(await evaluate(`!!document.querySelector('.dbn, .umk')`)), `V0.118 ${label} ${w}: a client-only update shows a status`);
  } catch (e) {
    failures.push(`V0.118 ${label} client: ${e.message}`);
  }
  });
}

// V0.lock-sheet-on-top: the header marks' overlays (the lock mark of a read-only device, the update mark) open on top of
// everything and their buttons take a press, on both fronts and in every kind of skin. A glass skin (aurora) gives the
// phone header a backdrop-filter, which made the header the containing block of a sheet left inside it: the sheet was
// squeezed into the 52 px header and the list drew over Set up unlock.
const SHEET_ON_TOP = (mobile) => `(() => {
  const p = document.querySelector(${JSON.stringify(mobile ? ".m-sheet" : ".lcpop")});
  if (!p) return null;
  const r = p.getBoundingClientRect();
  const hit = (el) => { const b = el.getBoundingClientRect(), x = b.left + b.width / 2, y = b.top + b.height / 2, top = document.elementFromPoint(x, y); return { what: (el.textContent || el.className).trim().slice(0, 40), ok: !!top && (top === el || el.contains(top)), top: top ? String(top.className || top.tagName) : null, inView: b.top >= 0 && b.bottom <= innerHeight && b.left >= 0 && b.right <= innerWidth }; };
  return { text: p.querySelector(".umk-t")?.textContent ?? "", secure: isSecureContext, h: Math.round(r.height), top: Math.round(r.top), bottom: Math.round(r.bottom), vh: innerHeight, parts: [...p.querySelectorAll(".umk-t, button")].map(hit), btns: [...p.querySelectorAll("button")].map((b) => b.textContent.trim()) };
})()`;
for (const [label, w, h, mobile] of [["desktop", 1280, 800, false], ["phone", 390, 844, true], ["phone", 360, 640, true]]) {
  for (const skin of ["warm", "aurora"]) section(`V0.lock-sheet-on-top ${label} ${w}×${h} ${skin}`, async ({ send, evaluate, waitFor, settle, navigate, openScreen }) => {
    const storage = { "fyr.skin": skin };
    for (const [mark, q, want] of [[".lockmk", "&readonly=setup", "Set up unlock"], [".umk:not(.lockmk)", "&deploy=build", null]]) {
      const ctx = `V0.lock-sheet-on-top ${label} ${w}×${h} ${skin} ${mark}`;
      try {
        if (mobile) await openScreen({ url: `?mock=rail${q}`, storage, ready: `!!document.querySelector(${JSON.stringify(mark)})` }, w, h);
        else {
          await send("Emulation.setTouchEmulationEnabled", { enabled: false });
          await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
          await navigate(`${origin}/?mock=rail${q}`, `!!document.querySelector(${JSON.stringify(mark)})`, storage);
        }
        await evaluate(`document.querySelector(${JSON.stringify(mark)}).click()`);
        await waitFor(`!!document.querySelector(${JSON.stringify(mobile ? ".m-sheet .umk-t" : ".lcpop .umk-t")})`, { soft: true });
        await settle();
        const s = await evaluate(SHEET_ON_TOP(mobile));
        check(!!s, `${ctx}: a press on the mark opens no overlay`);
        if (!s) continue;
        if (want) check(s.btns.includes(want), `${ctx}: the overlay does not offer ${want} (${JSON.stringify(s)})`);
        check(s.h >= (mobile ? 80 : 32) && s.bottom <= s.vh + 0.5, `${ctx}: the overlay is squeezed or off screen (${JSON.stringify(s)})`);
        for (const x of s.parts) check(x.ok && x.inView, `${ctx}: "${x.what}" is under ${x.top} or off screen, so it takes no press (${JSON.stringify(s)})`);
      } catch (e) {
        failures.push(`${ctx}: ${e.message}`);
      }
    }
  });
}

// V0.unlock-every-screen: on a read-only device every press that merges leads to the unlock, on the screen it was made
// on, and the merge goes once the device is unlocked. Each page is opened straight on its screen, as a notification or a
// link opens it: on the phone nothing of the inbox was ever drawn. `press` is the presses that lead to the merge, in
// order, made with real pointer events; `sent` is how many commands the host then takes.
{
  const btn = (scope, re) => `[...document.querySelectorAll(${JSON.stringify(scope)})].find((b) => ${re}.test(b.textContent.trim()) && !b.disabled && b.getBoundingClientRect().height > 0)`;
  const dialog = btn("button.commit", "/merge/i"); // "Squash and merge" where the dialog offers the method
  const all = btn(".df button, .cfm-f button", "/^Merge all/");
  // Two more green PRs, in threads of the workspace, so that a batch has several merges.
  const greens = `(() => { for (const [id, n] of [['t_w3', 5001], ['t_s1', 5002]]) {
    const head = String(n).repeat(10), url = 'https://github.com/acme/web/pull/' + n;
    window.__fyrThread(id, { changes: [{ id: 'c_' + n, key: 'pr:acme/web#' + n, kind: 'code', title: 'Green ' + n, targets: ['repo:github.com/acme/web'], phase: 'review', phaseBy: 'observed', ready: 'Merge',
      need: { cause: 'ready', text: 'Merge', head }, pr: { url, repo: 'acme/web', number: n, state: 'OPEN', checks: 'pass', review: 'APPROVED', head, mergeState: 'CLEAN' }, conditions: [], evidence: [],
      offers: [{ id: 'fyr.merge', label: 'Merge', run: 'fyr', effect: 'pr.merge', primary: true, by: 'observed', digest: 'x' }], createdAt: new Date().toISOString(), updatedAt: new Date().toISOString() }] });
  } })()`;
  const ENTRIES = [
    { name: "the merge card in the thread", url: "?mock=1&open=t_effect", press: [btn(".dcard button", "/^Merge/")], sent: 1 },
    { name: "a row's Merge", url: "?mock=1", press: [btn(".rneed button", "/^Merge/"), dialog], sent: 1 },
    { name: "the change card's Merge", url: "?mock=1&changes", press: [btn(".chneed.ready button", "/^Merge/"), dialog], sent: 1 },
    { name: "the PR tab and the Merge dialog", url: "?mock=1&open=t_s2&tab=pr", press: [btn(".prv-merge", "/^Merge/"), dialog], sent: 1 },
    { name: "Merge all green on the board", url: "?mock=1&changes", prep: greens, press: [btn(".bdgreen", "/^Merge all green .3/"), all], sent: 3 },
    { name: "Merge all ready in a workspace", url: "?mock=1&goals=1&ws=goal_search", prep: `${greens}, [...document.querySelectorAll('[role=radio], [role=tab], .ui-seg button')].find((b) => /^Changes/.test(b.textContent))?.click()`, press: [btn(".ws-chg-bar button", "/^Merge all ready .2/"), all], sent: 2 },
    { name: "one merge in the Round", url: "?mock=1&calm=1&merges=1&round", grace: true, press: [btn(".rd .dcard button", "/^Merge/")], sent: 1 },
    { name: "several merges in the Round", url: "?mock=1&calm=1&merges=4&round", grace: true, press: [btn('.rd [data-key="1"]', "/^Merge 4/")], sent: 4 },
  ];
  const CARD = "document.querySelector('.lockask')";
  const cardBtn = (word) => btn(".lockask button", `/^${word}$/`);
  const sent = `(window.__fyrCommands ?? []).filter((x) => /^(action\\.run|thread\\.answer|pr\\.merge)$/.test(x.action)).length`;
  for (const [w, hh, phone] of [[1280, 800, false], [390, 844, true]]) {
    const tools = (h) => {
      const { send, evaluate, waitFor, navigate, openScreen } = h;
      const press = async (expr) => {
        await waitFor(`!!(${expr})`, { what: `the button ${expr.slice(0, 160)}` });
        const [x, y] = await evaluate(`(() => { const b = ${expr}; if (!b.closest('.lockask')) b.scrollIntoView({ block: 'center' }); const r = b.getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; })()`);
        if (phone) {
          await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y }] });
          await sleep(40);
          await send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
        } else for (const type of ["mousePressed", "mouseReleased"]) await send("Input.dispatchMouseEvent", { type, x, y, button: "left", clickCount: 1 });
      };
      const open = async (e, passkey) => {
        if (phone) await openScreen({ url: `${e.url}&readonly=locked` }, w, hh);
        else {
          await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
          await navigate(`${origin}/${e.url}&readonly=locked`);
        }
        await evaluate(`(window.__fyrPasskey = ${JSON.stringify(passkey)}, ${e.prep ?? "0"}, true)`);
        if (e.grace) await sleep(1100); // ROUND_GRACE: a new card takes no press before
        for (const b of e.press) await press(b);
      };
      return { press, open };
    };
    for (const e of ENTRIES) section(`V0.unlock-every-screen ${phone ? "phone" : "desktop"}: ${e.name}`, async (h) => {
      const { evaluate, waitFor, settle, shot } = h;
      const { press, open } = tools(h);
      const ctx = `V0.unlock-every-screen ${phone ? "phone" : "desktop"}: ${e.name}`;
      const last = e.press.at(-1);
      try {
        // The passkey gives nothing: the card asks, on top of everything and without the focus; Not now ends every wait.
        await open(e, "cancel");
        await waitFor(`!!${CARD}`, { what: "the unlock to be asked for" });
        await settle();
        const c = await evaluate(`(() => { const c = ${CARD}; return { focus: c.contains(document.activeElement), text: c.innerText, wide: document.documentElement.scrollWidth - innerWidth,
          parts: [...c.querySelectorAll('p, button')].map((x) => { const r = x.getBoundingClientRect(), t = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); return { on: !!t && (t === x || x.contains(t)), h: r.height, b: x.tagName === 'BUTTON', in: r.left >= 0 && r.right <= innerWidth && r.top >= 0 && r.bottom <= innerHeight }; }) }; })()`);
        check(!c.focus && c.wide <= 0 && c.parts.every((x) => x.on && x.in && (!phone || !x.b || x.h >= 44)), `${ctx}: the unlock card (${JSON.stringify(c)})`);
        check(/passkey was not used/.test(c.text), `${ctx}: the card does not say why (${c.text})`);
        await shot(`unlock-${phone ? "phone" : "desktop"}-${ENTRIES.indexOf(e)}.png`);
        await press(cardBtn("Not now"));
        await waitFor(`!${CARD} && !!document.body && /was not unlocked/.test(document.body.innerText)`, { what: "Not now to end the wait with its reason" });
        await waitFor(`!!(${e.sent > 1 ? btn("button", "/^Merge/") : last})`, { what: "the merge button to take a press again" });
        const n = await evaluate(`({ sent: ${sent}, passkeys: window.__fyrLock.passkeys })`);
        check(n.sent === 0 && n.passkeys === 1, `${ctx}: one no is not one ask and no merge (${JSON.stringify(n)})`);
        // The passkey unlocks: every merge of the press goes, and nothing else had to be pressed.
        await evaluate("(sessionStorage.clear(), localStorage.clear(), true)"); // the Round keeps its cards over a load
        await open(e, "ok");
        await waitFor(`${sent} === ${e.sent}`, { what: `${e.sent} merges to go after the unlock` });
        const k = await evaluate(`({ passkeys: window.__fyrLock.passkeys, refused: window.__fyrLock.refused, card: !!${CARD} })`);
        check(k.passkeys === 1 && k.refused === 1 && !k.card, `${ctx}: not one unlock for one press (${JSON.stringify(k)})`);
      } catch (x) {
        failures.push(`${ctx}: ${x.message}`);
      }
    });
    section(`V0.unlock-every-screen ${phone ? "phone" : "desktop"}: the card's Unlock, and leaving`, async (h) => {
      const { evaluate, waitFor } = h;
      const { press, open } = tools(h);
      const ctx = `V0.unlock-every-screen ${phone ? "phone" : "desktop"}`;
      try {
        await open(ENTRIES[3], "cancel");
        await waitFor(`!!${CARD}`, { what: "the card over the Merge dialog" });
        await evaluate(`window.__fyrPasskey = "ok"`);
        await press(cardBtn("Unlock"));
        await waitFor(`${sent} === 1 && !${CARD} && !(${dialog})`, { what: "the card's Unlock to send the merge" });
        // Closing the dialog that asked, and leaving the screen, are a no: nothing waits out of sight.
        await open(ENTRIES[3], "cancel");
        await waitFor(`!!${CARD}`, { what: "the card again" });
        await press(btn(".df button, .cfm-f button", "/^Cancel/"));
        await waitFor(`!${CARD}`, { what: "closing the dialog to end the ask" });
        await open(ENTRIES[0], "cancel");
        await waitFor(`!!${CARD}`, { what: "the card on the thread" });
        await evaluate("history.back()");
        await waitFor(`!${CARD}`, { what: "leaving the thread to end the ask" });
        check((await evaluate(sent)) === 0, `${ctx}: a merge went out after the owner left`);
      } catch (x) {
        failures.push(`${ctx}: ${x.message}`);
      }
    });
  }
  // A press inside an agent's view reaches no listener of the page, and the page has had no other press: it is the owner's.
  section("V0.unlock-every-screen: a press in the live view", async ({ send, evaluate, poll, waitIn, waitFor, settle, navigate, attached }) => {
    try {
      await send("Target.setAutoAttach", { autoAttach: true, waitForDebuggerOnStart: false, flatten: true });
      attached.length = 0;
      await navigate(`${origin}/?mock=1&open=t_view&readonly=locked`, "!!document.querySelector('.th .lv-f')");
      await waitFor(`(document.querySelector('.th .lv-f')?.getBoundingClientRect().height ?? 0) > 120`);
      const frame = await poll(() => attached.filter((a) => a.targetInfo.type === "iframe").pop());
      const at = (el) => `(() => { const r = ${el}?.getBoundingClientRect(); return r && [r.left, r.top, r.width, r.height]; })()`;
      await settle();
      // V0.unlock-view-press-flake: the state the page sends draws the headline and the steps above the button and moves it
      // down, and until the frame's first paint the browser gives a mousedown to the page's iframe element, not to the frame.
      const drawn = `performance.getEntriesByName("first-paint").length && document.querySelector('[data-text="headline"]').textContent && document.querySelector("#steps li")`;
      const b = await waitIn(frame.sessionId, `${drawn} && ${at(`document.querySelector('[data-send="Open the PR"]')`)}`, { what: "the view to draw its state" });
      const f = await evaluate(at("document.querySelector('.th .lv-f')"));
      for (const type of ["mousePressed", "mouseReleased"]) await send("Input.dispatchMouseEvent", { type, x: f[0] + b[0] + b[2] / 2, y: f[1] + b[1] + b[3] / 2, button: "left", clickCount: 1 });
      await waitFor(`window.__fyrLock.passkeys === 1 && window.__fyrCommands.some((x) => x.action === 'thread.send')`, { what: "the view's press to unlock and be sent" });
      await send("Target.setAutoAttach", { autoAttach: false, waitForDebuggerOnStart: false, flatten: true });
    } catch (x) {
      failures.push(`V0.unlock-every-screen: a press in the live view: ${x.message}`);
    }
  });
}

// V0.54: with two hosts the phone rows name each thread's host and an offline host's rows say so; the offline
// thread's header carries "<host> offline since HH:MM · read-only" inside the screen; one host shows no host at all.
section('V0.54', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await openScreen({ url: "?mock=rail&hosts=2" }, 390, 844);
  const rows = await evaluate(`[...document.querySelectorAll('.m-mv')].map(r => ({ label: r.getAttribute('aria-label'), off: r.querySelector('.m-off')?.textContent ?? '', host: r.querySelector('.rhm .hmark')?.dataset.host ?? '', right: r.getBoundingClientRect().right }))`);
  const off = rows.filter((r) => r.off);
  check(off.length >= 1 && off.every((r) => r.off === "host-b offline"), `V0.54 rows: offline host not named (${JSON.stringify(off)})`);
  // V0.rows-quiet: only a row off the default host (desk) or of an offline host carries its host's mark
  check(rows.some((r) => r.host === "host-b") && rows.every((r) => r.host !== "desk"), `V0.54 rows: the host marks (${JSON.stringify(rows.slice(0, 3))})`);
  check(rows.every((r) => r.right <= 390), "V0.54 rows: a row runs past the edge");
  await openScreen({ url: "?mock=rail&hosts=2&open=t_triage" }, 390, 844);
  const b = await evaluate(`(() => { const e = document.querySelector('.m-offl'); if (!e) return null; const r = e.getBoundingClientRect(); return { top: r.top, left: r.left, right: r.right, bottom: r.bottom, text: e.textContent, vh: innerHeight }; })()`);
  check(!!b, "V0.54 header: no offline line on the phone");
  if (b) {
    check(b.top >= INSETS.top && b.left >= 0 && b.right <= 390 && b.bottom < b.vh, `V0.54 header: offline line outside the screen (${JSON.stringify(b)})`);
    check(/^host-b offline since \d\d:\d\d · read-only$/.test(b.text), `V0.54 header: text "${b.text}"`);
  }
  await openScreen({ url: "?mock=rail&hosts=2&open=t_mapperf" }, 390, 844);
  // V0.quiet-header: with several hosts the header's details line ends in the host
  const chip = await evaluate(`document.querySelector('.m-chipsd .tdtxt')?.textContent ?? ''`);
  check(/ · desk$/.test(chip), `V0.54 header: an online thread's details line reads "${chip}"`);
  await openScreen({ url: "?mock=rail&open=t_mapperf" }, 390, 844);
  const none = await evaluate(`!document.querySelector('.m-hostc, .m-hostn, .m-offl, .rhm')`);
  check(none, "V0.54: one host still shows a host on the phone");
} catch (e) {
  failures.push(`V0.54 hosts: ${e.message}`);
}
});

// V0.settings-calm: the desktop Settings dialog draws one active nav item and no focus ring on the page's heading: on
// open (the focus starts on the heading, not on the first nav item), after a press with the mouse on another page, and
// on every page in both themes. The keyboard keeps its ring: ↓ in the nav moves the focus and the page together.
section("V0.settings-calm desktop", async (hn) => {
  const { send, evaluate, waitFor, settle, navigate } = hn;
  const ctx = "V0.settings-calm desktop";
  // What looks active in the nav: the page's item (.on), and any item that draws a ring (an outline, from the focus).
  const LOOK = `(() => { const ring = (e) => { const s = getComputedStyle(e); return s.outlineStyle !== 'none' && parseFloat(s.outlineWidth) > 0; };
    const h = document.querySelector('.setpane .stp-h h2'); const a = document.activeElement;
    return { page: document.querySelector('.setpane .stp')?.dataset.page ?? null, looks: [...document.querySelectorAll('.setpane .stn-i')].filter((b) => b.classList.contains('on') || ring(b)).map((b) => b.dataset.page),
      focus: a === h ? 'h2' : (a?.dataset?.page ?? a?.tagName ?? null), h2Ring: !!h && ring(h) }; })()`;
  const mouse = async (sel) => {
    const c = await evaluate(`(() => { const r = document.querySelector(${JSON.stringify(sel)})?.getBoundingClientRect(); return r ? [r.left + r.width / 2, r.top + r.height / 2] : null; })()`);
    check(!!c, `${ctx}: no ${sel}`);
    if (!c) return;
    await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: c[0], y: c[1] });
    await send("Input.dispatchMouseEvent", { type: "mousePressed", x: c[0], y: c[1], button: "left", buttons: 1, clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: c[0], y: c[1], button: "left", buttons: 0, clickCount: 1 });
  };
  for (const page of ["device", "devices", "hosts", "providers", "projects", "usage", "hosts/add", "hosts/desk", "projects/p_fyr"]) {
    const top = page.split("/")[0];
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "light" }] });
    await navigate(`${origin}/?mock=rail&hosts=2&dialog=settings&page=${page}`, `document.querySelector('.setpane .stp')?.dataset.page === ${JSON.stringify(page)}`);
    for (const dark of [false, true]) {
      if (dark) {
        await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "dark" }] });
        await hn.frames();
      }
      const l = await evaluate(LOOK);
      const tag = `${ctx} ${dark ? "dark" : "light"} ${page}`;
      check(l.focus === "h2" && !l.h2Ring, `${tag}: on open the focus is not on the heading, or the heading draws a ring ${JSON.stringify(l)}`);
      check(l.looks.join() === top, `${tag}: the nav shows ${l.looks.length} active items, not one (${top}) ${JSON.stringify(l)}`);
    }
  }
  await send("Emulation.setEmulatedMedia", { features: [] });
  // A press with the mouse on another page: the heading takes the focus without a ring, and one item looks active.
  await navigate(`${origin}/?mock=rail&hosts=2&dialog=settings&page=device`, `document.querySelector('.setpane .stp')?.dataset.page === 'device'`);
  await mouse(`.setpane .stn-i[data-page="hosts"]`);
  await waitFor(`document.querySelector('.setpane .stp')?.dataset.page === 'hosts' && document.activeElement === document.querySelector('.setpane .stp-h h2')`, { soft: true });
  const c = await evaluate(LOOK);
  check(c.page === "hosts" && c.focus === "h2" && !c.h2Ring && c.looks.join() === "hosts", `${ctx}: after a click on Hosts ${JSON.stringify(c)}`);
  // The keyboard keeps its ring: Tab into the nav, then ↓ moves the focus and the page together, still one item.
  await evaluate(`document.querySelector('.setpane .stn-i[data-page="hosts"]').focus()`);
  await send("Input.dispatchKeyEvent", { type: "keyDown", key: "ArrowDown", code: "ArrowDown", windowsVirtualKeyCode: 40 });
  await send("Input.dispatchKeyEvent", { type: "keyUp", key: "ArrowDown", code: "ArrowDown", windowsVirtualKeyCode: 40 });
  await waitFor(`document.querySelector('.setpane .stp')?.dataset.page === 'providers'`, { soft: true });
  const k = await evaluate(LOOK);
  check(k.page === "providers" && k.focus === "providers" && k.looks.join() === "providers", `${ctx}: ↓ in the nav ${JSON.stringify(k)}`);
});

// SPEC 0.5 V0.125 (decision 0026, amends V0.124 (5) and V0.119): Settings → Hosts is its own page, the same on the
// desktop and the phone. 1 the nav has five pages and Hosts its badge; 2 the Hosts page's rows and foot; 3 a changed
// id on the host's page and Trust; 4 a plain host's page and the way back; 5 This device's new row.
for (const [label, w, ht] of [
  ["desktop", 1280, 800],
  ["phone", 390, 844],
]) section(`V0.125 ${label}`, async (hn) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen, shot, key, tapCenter } = hn;
  const ctx = `V0.125 ${label}`;
  const phone = label === "phone";
  const root = phone ? ".m-settings" : ".setpane";
  const url = (page) => (phone ? `?mock=rail&hosts=2&settings=${page}` : `?mock=rail&hosts=2&dialog=settings&page=${page}`);
  const open = async (page, ready) => {
    if (phone) await openScreen({ url: url(page), ready }, w, ht);
    else await navigate(`${origin}/${url(page)}`, ready);
  };
  const step = async (name, fn) => {
    try {
      await fn();
    } catch (e) {
      failures.push(`${ctx} ${name}: ${e.message}`);
    }
  };
  const NAV = `[...document.querySelectorAll('${root} .stn-i')].map(b => ({ t: b.querySelector('.stn-t')?.textContent, s: b.querySelector('.stn-s')?.textContent, badge: b.querySelector('.stn-n')?.textContent ?? '' }))`;
  // 1. The nav.
  await step("nav", async () => {
    const ready = phone ? `document.querySelectorAll('.m-settings .stn-i').length === 6` : `document.querySelectorAll('.setpane .stn-i').length === 6`;
    await open(phone ? "" : "projects", ready);
    const n = await evaluate(NAV);
    const hosts = n.find((x) => x.t === "Hosts"), projects = n.find((x) => x.t === "Projects");
    check(n.map((x) => x.t).join("|") === "This device|Sign-in|Hosts|Providers|Projects|Usage", `${ctx}: the nav ${JSON.stringify(n)}`);
    // V0.settings-ia: the one count: lab's changed id. The release host-b holds back is not counted while host-b is
    // offline (no press reaches it); its row says so in a grey chip.
    check(hosts?.s === "4 hosts · 1 needs you" && hosts?.badge === "1", `${ctx}: the Hosts nav row ${JSON.stringify(hosts)}`);
    check(/^\d+ projects( · \d+ needs? you)?$/.test(projects?.s ?? "") && !/host/i.test(projects?.s ?? ""), `${ctx}: the Projects summary still counts hosts ${JSON.stringify(projects)}`);
    if (!phone) {
      const pj = await evaluate(`({ host: document.querySelectorAll('.setpane .sr.host').length, sub: [...document.querySelectorAll('.setpane .stp-sub')].map(e => e.textContent) })`);
      check(pj.host === 0 && !pj.sub.includes("Hosts"), `${ctx}: Projects still has a Hosts group ${JSON.stringify(pj)}`);
    } else {
      await open("projects", "document.querySelectorAll('.m-settings .pli').length > 3");
      const pj = await evaluate(`document.querySelectorAll('.m-settings .sr.host').length`);
      check(pj === 0, `${ctx}: Projects still has host rows (${pj})`);
    }
  });
  // 2. The Hosts page.
  await step("list", async () => {
    await open("hosts", `document.querySelectorAll('${root} .sr.host').length === 4`);
    const rows = await evaluate(`[...document.querySelectorAll('${root} .sr.host')].map(r => ({ tag: r.tagName, name: r.dataset.host, id: r.dataset.id ?? '', line: r.querySelector('.sr-d')?.textContent ?? '', bad: r.classList.contains('bad'), badge: r.querySelector('.pst')?.textContent ?? '', amber: r.querySelector('.pst.needs-login')?.textContent ?? '', btns: r.querySelectorAll('button').length, dot: r.querySelector('.hmark')?.className ?? '', h: r.getBoundingClientRect().height, self: r.querySelector('.tag')?.textContent ?? '' }))`);
    const by = Object.fromEntries(rows.map((r) => [r.name, r]));
    check(rows.map((r) => r.name).join("|") === "desk|host-b|lab|old-nuc", `${ctx}: the order ${JSON.stringify(rows.map((r) => r.name))}`);
    check(rows.every((r) => r.tag === "BUTTON" && r.btns === 0), `${ctx}: a row is not one button or holds a button ${JSON.stringify(rows)}`);
    check(/^online since \d\d:\d\d · up to date · this host · id F7QK$/.test(by.desk?.line) && by.desk?.self === "" && by.desk?.badge === "" && !by.desk?.bad && by.desk?.id === "F7QK-2M9X-AB34-CD56", `${ctx}: desk ${JSON.stringify(by.desk)}`);
    check(/^offline since \d\d:\d\d · 3 commits behind · holds back c705ef5 · tailnet · id M3RS$/.test(by["host-b"]?.line) && !by["host-b"]?.bad && by["host-b"]?.badge === "Update held back · offline" && by["host-b"]?.amber === "" /* V0.host-updates: it holds a release back; V0.settings-ia: offline, so it is state (grey), not a counted row (amber, red) */ && /off/.test(by["host-b"]?.dot), `${ctx}: the offline row ${JSON.stringify(by["host-b"])}`);
    check(/ · LAN · needs an update$/.test(by["old-nuc"]?.line) && by["old-nuc"]?.badge === "Update needed" && by["old-nuc"]?.amber === "" && !by["old-nuc"]?.bad /* not counted: its update is a command on that machine */, `${ctx}: old-nuc ${JSON.stringify(by["old-nuc"])}`);
    check(by.lab?.line === "Another host answers as lab: id B7LA, it was AX2C." && by.lab?.bad && by.lab?.badge === "Needs you" && by.lab?.amber === "Needs you" && /^hmark/.test(by.lab?.dot), `${ctx}: lab ${JSON.stringify(by.lab)}`); // V0.170: the mark; the line and the pill say the id changed
    if (phone) check(rows.every((r) => r.h >= 55.5), `${ctx}: a row under 56 px ${JSON.stringify(rows.map((r) => r.h))}`);
    const foot = await evaluate(`[...document.querySelectorAll('${root} section[aria-label="Hosts"] .sg-f')].map(e => e.firstChild?.textContent ?? '').join(' ')`); // V0.159: the installs panel has its own groups
    const how = await evaluate(`[...document.querySelectorAll('${root} section[aria-label="Hosts"] .sg-f > .sg-how')].map(e => e.textContent).join(' ')`);
    // V0.132 adds the order's sentence; V0.settings-calm keeps it behind How it works.
    check(foot === "The first host is the default for New project, New thread and the folder picker." && how === "How it worksThe order is kept on your hosts, so every device shows it.", `${ctx}: the foot "${foot}" and its how "${how}"`);
    // Decision 0049 (Pillar 5.1): Add a host navigates to the dedicated hosts/add sub-page holding PeersPanel.
    const addBtn = await evaluate(`[...document.querySelectorAll('${root} .btn.addh')].map((b) => b.textContent.trim()).join('|')`);
    check(addBtn === "Add a host", `${ctx}: Add a host button ${JSON.stringify(addBtn)}`);
    await open("hosts/add", `!!document.querySelector('${root} .peers .pinvite')`);
    const add = await evaluate(`({ groups: [...document.querySelectorAll('${root} .peers section.sg')].map((g) => g.getAttribute('aria-label')).join('|'), acts: [...document.querySelectorAll('${root} .peers .pinvite .btn, ${root} .peers .pjoin .btn')].map((b) => b.textContent.trim()).join('|') })`);
    check(add.groups === "Add a host|Found, not paired|Pairing" && add.acts === "Create invite|Join", `${ctx}: adding a host ${JSON.stringify(add)}`);
    await open("hosts", `document.querySelectorAll('${root} .sr.host').length === 4`);
    await shot(`hosts-${label}.png`);
    if (!phone) {
      await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "dark" }] });
      await settle();
      await shot(`hosts-${label}-dark.png`);
      await send("Emulation.setEmulatedMedia", { features: [] });
    }
  });
  // V0.180 (#264): a config that changed under fyrd is said at the top of Hosts (and hosts/add), on both fronts.
  await step("config changed", async () => {
    await open("hosts&config=changed", `!!document.querySelector('${root} .cfgchanged')`);
    const c = await evaluate(`(() => { const e = document.querySelector('${root} .cfgchanged'); const r = e.getBoundingClientRect(); return { t: e.textContent, l: r.left, r: r.right, vw: innerWidth }; })()`);
    check(/^Config changed; restart fyrd to apply\. .*systemctl reload fyr/.test(c.t) && c.l >= 0 && c.r <= c.vw, `${ctx}: the config note ${JSON.stringify(c)}`);
    await shot(`hosts-config-changed-${label}.png`);
  });
  // 3. lab's page: the changed id and Trust.
  await step("changed", async () => {
    await open("hosts/lab", `!!document.querySelector('${root} .note.bad')`);
    const pg = await evaluate(`(() => { const ids = [...document.querySelectorAll('${root} .idf')].map(e => e.getAttribute('aria-label')); const b = [...document.querySelectorAll('${root} .btn')].find(x => x.textContent.trim() === 'Trust B7LA…'); const r = b?.getBoundingClientRect();
      return { note: document.querySelector('${root} .note.bad')?.textContent ?? '', ids, trust: r ? { l: r.left, r: r.right, t: r.top, b: r.bottom, h: r.height } : null, vw: innerWidth, vh: innerHeight, pill: document.querySelector('${root} .stp .pst')?.textContent ?? '', titles: [...document.querySelectorAll('${root} .sr .sr-t')].map(e => e.textContent) }; })()`);
    check(pg.note.startsWith("Another host answers as lab.") && pg.ids.includes("id AX2C-7RTM-8PLQ-6VYD") && pg.ids.includes("id B7LA-4QZE-9KDF-3HXW") && pg.pill === "Needs you", `${ctx}: lab's page ${JSON.stringify(pg)}`);
    check(!pg.titles.includes("Trust"), `${ctx}: the ordinary Trust row shows beside a changed id ${JSON.stringify(pg.titles)}`);
    check(!!pg.trust && pg.trust.l >= 0 && pg.trust.r <= pg.vw && pg.trust.b <= pg.vh, `${ctx}: Trust B7LA outside the screen ${JSON.stringify(pg)}`);
    if (phone) check((pg.trust?.h ?? 0) >= 44, `${ctx}: Trust is ${pg.trust?.h} px high`);
    await shot(`host-changed-${label}.png`);
    if (!phone) {
      await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "dark" }] });
      await settle();
      await shot(`host-changed-${label}-dark.png`);
      await send("Emulation.setEmulatedMedia", { features: [] });
    }
    // V0.settings-ia: Trust is a security decision with no way back on the page: the first press only asks.
    await evaluate(`[...document.querySelectorAll('${root} .btn')].find(x => x.textContent.trim() === 'Trust B7LA…')?.click()`);
    await waitFor(`!!document.querySelector('${root} .trust .cfmb .btn.danger')`, { soft: true });
    const asked = await evaluate(`({ sent: ${COMMANDS("front.hostId")}.length, btns: [...document.querySelectorAll('${root} .trust .cfmb .btn')].map((b) => b.textContent.trim()).join('|'), focus: document.activeElement?.textContent?.trim() ?? '' })`);
    check(asked.sent === 0 && asked.btns === "Trust B7LA|Cancel" && asked.focus === "Cancel", `${ctx}: Trust… does not ask in place ${JSON.stringify(asked)}`);
    await evaluate(`document.querySelector('${root} .trust .cfmb .btn.danger')?.click()`);
    await waitFor(`!document.querySelector('${root} .note.bad')`, { soft: true });
    // Decision 0049 (Pillar 5.1): the ordinary id is on the About tab of the host detail view.
    await evaluate(`[...document.querySelectorAll('${root} .set-tabs [role=tab]')].find((b) => /About/.test(b.textContent))?.click()`);
    await waitFor(`!!document.querySelector('${root} .idf')`, { soft: true });
    const after = await evaluate(`({ note: !!document.querySelector('${root} .note.bad'), id: [...document.querySelectorAll('${root} .idf')].map(e => e.getAttribute('aria-label')), cmds: ${COMMANDS("front.hostId")}.map(c => c.args.host) })`);
    check(!after.note && after.id.join() === "id B7LA-4QZE-9KDF-3HXW" && after.cmds.join() === "B7LA-4QZE-9KDF-3HXW" /* the host's id, not its name */, `${ctx}: after Trust ${JSON.stringify(after)}`);
    // The phone goes back up (a reload would forget the mock's trust): the list, then the nav.
    if (phone) {
      await evaluate(`history.back()`);
      await waitFor(`document.querySelectorAll('.m-settings .sr.host').length === 4`, { soft: true });
      const lab = await evaluate(`document.querySelector('.m-settings .sr.host[data-host=lab]')?.classList.contains('bad')`);
      check(lab === false, `${ctx}: lab's row is still red after Trust`);
      await evaluate(`history.back()`);
      await waitFor(`document.querySelectorAll('.m-settings .stn-i').length === 6`, { soft: true });
    }
    const n = await evaluate(NAV);
    const hosts = n.find((x) => x.t === "Hosts");
    check(!hosts?.badge && hosts?.s === "4 hosts · 1 offline" /* host-b still holds a release back, but it is offline: nothing there can be pressed, so nothing is counted */, `${ctx}: the badge after Trust ${JSON.stringify(hosts)}`);
  });
  // 4. A plain host's page, and back to the list.
  await step("host", async () => {
    await open("hosts/host-b/about", `!!document.querySelector('${root} .idf.big')`); // V0.settings-ia: the id and the connection are in About, folded; the link opens it
    const pg = await evaluate(`({ id: document.querySelector('${root} .idf.big')?.getAttribute('aria-label'), copy: [...document.querySelectorAll('${root} .btn')].map(b => b.textContent.trim()), rows: [...document.querySelectorAll('${root} .sr')].map(r => [r.querySelector('.sr-t')?.textContent ?? '', r.querySelector('.sr-d')?.textContent ?? '']), pill: document.querySelector('${root} .stp .pst')?.textContent ?? '' })`);
    const row = (t) => pg.rows.find((r) => r[0] === t);
    check(pg.id === "id M3RS-QX7P-5LKA-2WNE" && pg.pill === "Offline", `${ctx}: host-b's id ${JSON.stringify(pg)}`);
    check(pg.copy.includes("Copy") || pg.copy.includes("Copied"), `${ctx}: no Copy ${JSON.stringify(pg.copy)}`);
    check(row("Address")?.[1] === "http://100.64.0.9:7778 · tailnet", `${ctx}: the Address row ${JSON.stringify(row("Address"))}`);
    check(/^Fyr follows it over its peer link/.test(row("Paired")?.[1] ?? ""), `${ctx}: the origin row ${JSON.stringify(pg.rows)}`);
    check(/^Unreachable\. Its threads show as last read/.test(pg.rows.find((r) => /^Offline since/.test(r[0]))?.[1] ?? ""), `${ctx}: the state row ${JSON.stringify(pg.rows)}`);
    await shot(`host-${label}.png`);
    if (!phone) {
      await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "dark" }] });
      await settle();
      await shot(`host-${label}-dark.png`);
      await send("Emulation.setEmulatedMedia", { features: [] });
      // Esc goes to the list, the focus on the row it came from.
      await key("Escape");
      await waitFor(`document.querySelector('.setpane .stp')?.dataset.page === 'hosts' && document.activeElement?.dataset?.host === 'host-b'`, { soft: true });
      const esc = await evaluate(`({ page: document.querySelector('.setpane .stp')?.dataset.page, focus: document.activeElement?.dataset?.host ?? '' })`);
      check(esc.page === "hosts" && esc.focus === "host-b", `${ctx}: Esc ${JSON.stringify(esc)}`);
      // The crumb too.
      await evaluate(`document.querySelector('.setpane .sr.host[data-host=lab]').click()`);
      await waitFor(`document.querySelector('.setpane .stp')?.dataset.page === 'hosts/lab'`, { soft: true });
      await evaluate(`document.querySelector('.setpane .crumb')?.click()`);
      await waitFor(`document.querySelector('.setpane .stp')?.dataset.page === 'hosts'`, { soft: true });
      check(await evaluate(`document.querySelector('.setpane .stp')?.dataset.page === 'hosts'`), `${ctx}: the crumb does not go back to Hosts`);
    } else {
      await open("hosts", `document.querySelectorAll('.m-settings .sr.host').length === 4`);
      await tapCenter(".m-settings .sr.host[data-host=host-b]", `document.querySelector('.m-settings .stp')?.dataset.page === 'hosts/host-b'`);
      await evaluate(`history.back()`);
      await waitFor(`document.querySelectorAll('.m-settings .sr.host').length === 4`, { soft: true });
      check(await evaluate(`document.querySelectorAll('.m-settings .sr.host').length === 4`), `${ctx}: Back does not return to the Hosts page`);
    }
  });
  // 5. This device holds How this device gets in (Decision 0049 Pillar 5.1); Sign-in holds pairing & auth policy. V0.one-client-per-device: the mock has a signed-out device.
  await step("device", async () => {
    await open("device", `!!document.querySelector('${root} .sr.howin')`);
    const dev = await evaluate(`({ t: document.querySelector('${root} .sr.howin .sr-t')?.textContent, d: document.querySelector('${root} .sr.howin .sr-d')?.textContent })`);
    check(dev.t === undefined && /^This device is the host itself \(localhost\)|^At .+, as owner\./.test(dev.d ?? ""), `${ctx}: This device howin ${JSON.stringify(dev)}`);
    await open("devices", `!!document.querySelector('${root} section[aria-label="Devices"]')`);
    const d = await evaluate(`({ groups: [...document.querySelectorAll('${root} .stp section.sg')].map((g) => g.getAttribute('aria-label')).join('|') })`);
    check(d.groups === "Waiting|Devices|Signed out|Add a device|Allow by code", `${ctx}: Sign-in ${JSON.stringify(d)}`);
    await shot(`device-${label}.png`);
    if (!phone) {
      await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "dark" }] });
      await settle();
      await shot(`device-${label}-dark.png`);
      await send("Emulation.setEmulatedMedia", { features: [] });
    }
  });
});

// SPEC V0.127 (decision 0016): from any front the owner configures every host it follows. Providers (with System
// agents) and Automation show one part per host, in the owner's order (decision 0031 2.6: none is "This install"), the same on the desktop and the phone. 1 the
// parts, their lines, the offline host read-only with its note; 2 a host's provider is its own page (providers/lab/
// claude) with its host's quota, and Esc goes back to its row; 3 every change names its host (args.host); 4 the phone's
// controls are 44 px and nothing runs past the edge.
for (const [label, w, ht] of [
  ["desktop", 1280, 800],
  ["phone", 390, 844],
]) section(`V0.127 ${label}`, async (hn) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen, shot, key } = hn;
  const ctx = `V0.127 ${label}`;
  const phone = label === "phone";
  const root = phone ? ".m-settings" : ".setpane";
  const url = (page) => (phone ? `?mock=rail&hosts=2&settings=${page}` : `?mock=rail&hosts=2&dialog=settings&page=${page}`);
  const open = async (page, ready) => {
    if (phone) await openScreen({ url: url(page), ready }, w, ht);
    else await navigate(`${origin}/${url(page)}`, ready);
  };
  const step = async (name, fn) => {
    try {
      await fn();
    } catch (e) {
      failures.push(`${ctx} ${name}: ${e.message}`);
    }
  };
  // V0.host-tabs: one tab per host in the owner's order, one active panel under them (not every host stacked).
  const pickHost = (name) =>
    evaluate(`(() => { const b = [...document.querySelectorAll('${root} .htabs .htab')].find((x) => x.dataset.host === ${JSON.stringify(name)}); b?.click(); return !!b; })()`);
  const waitHost = (name, ready) => waitFor(`document.querySelector('${root} .hpart[data-host=${JSON.stringify(name)}]') && (${ready})`);
  const PART = `(() => { const p = document.querySelector('${root} .hpart'); return p && { host: p.dataset.host, line: p.querySelector('.hpart-s')?.textContent ?? '', note: p.querySelector('.hnote')?.textContent ?? '', rows: [...p.querySelectorAll('.prow .sr-t')].map(e => e.textContent), add: document.querySelector('${root} .addp')?.disabled ?? null /* V0.settings-ia: Add provider is in the page's title line and adds on the host whose tab is open */, selects: [...p.querySelectorAll('select')].map(x => x.disabled) }; })()`;
  // 1. The Providers page: a tab per host, and each host's panel behind its tab.
  await step("providers", async () => {
    await open("providers", `document.querySelectorAll('${root} .htabs .htab').length === 4 && document.querySelectorAll('${root} .hpart').length === 1`);
    const tabs = await evaluate(`[...document.querySelectorAll('${root} .htabs .htab')].map((b) => ({ host: b.dataset.host, on: b.getAttribute('aria-selected') === "true", off: b.classList.contains("off"), badge: b.querySelector(".htab-b")?.textContent ?? "" }))`);
    check(tabs.map((x) => x.host).join("|") === "desk|host-b|lab|old-nuc" && tabs[0].on && tabs.every((x, i) => x.on === (i === 0)), `${ctx}: the host tabs ${JSON.stringify(tabs)}`);
    check(tabs[0].off === false && tabs[1].off && tabs[3].off, `${ctx}: the offline and unread hosts' tabs ${JSON.stringify(tabs)}`);
    // The amber count is what needs the owner on that host: on Providers, desk's work account needs a login.
    check(tabs[0].badge === "1", `${ctx}: desk's tab badge ${JSON.stringify(tabs[0])}`);
    const desk = await evaluate(PART);
    check(desk?.host === "desk" && /^Online since \d\d:\d\d$/.test(desk.line ?? "") && desk.rows.join("|") === "Claude|Claude (work account)|DeepSeek" && desk.add === false, `${ctx}: desk ${JSON.stringify(desk)}`);
    await pickHost("lab");
    await waitHost("lab", "true");
    await settle();
    const lab = await evaluate(PART);
    check(lab?.host === "lab" && /^Online since \d\d:\d\d$/.test(lab.line ?? "") && lab.rows.join("|") === "Claude|Z.ai" && !lab.note, `${ctx}: lab ${JSON.stringify(lab)}`);
    await shot(`hostsettings-providers-${label}.png`);
    // V0.host-ids: old-nuc reports no install id: its panel says so, and shows nothing of it.
    await pickHost("old-nuc");
    await waitHost("old-nuc", "true");
    await settle();
    const nuc = await evaluate(PART);
    check(nuc?.line === "Needs an update" && /^old-nuc runs a Fyr too old to have an id, so its settings cannot be read or changed from here\./.test(nuc.note) && nuc.rows.length === 0 && nuc.add === true /* disabled: nothing can be added on a host that cannot be read */, `${ctx}: the host with no id ${JSON.stringify(nuc)}`);
    await pickHost("host-b");
    await waitHost("host-b", "true");
    await settle();
    const off = await evaluate(PART);
    check(/^Offline since \d\d:\d\d$/.test(off?.line ?? "") && /^host-b is offline\. These are its settings as Fyr last read them at \d\d:\d\d; nothing here can be changed until it is back\.$/.test(off.note) && off.rows.join() === "Claude" && off.add === true && off.selects.length > 0 && off.selects.every(Boolean), `${ctx}: the offline host ${JSON.stringify(off)}`);
    // The old Host picker is gone: the one panel shows that host's own System agents.
    const sa = await evaluate(`document.querySelectorAll('${root} section.sacalls').length`);
    check(sa <= 1 && !(await evaluate(`!!document.querySelector('${root} select[aria-label="Host"]')`)), `${ctx}: System agents in the panel (${sa})`);
    if (!phone) {
      const nav = await evaluate(`document.querySelector('.setpane .stn-i[data-page=providers] .stn-s')?.textContent`);
      check(nav === "6 providers · 1 needs a login", `${ctx}: the Providers line counts every host "${nav}"`);
    }
    if (phone) {
      const small = await evaluate(`[...document.querySelectorAll('.m-settings .hpart button:not(:disabled), .m-settings .hpart select:not(:disabled), .m-settings .htabs .htab')].map(b => b.getBoundingClientRect()).filter(r => r.height > 0 && r.height < 44).length`);
      const wide = await evaluate(`document.scrollingElement.scrollWidth <= innerWidth && [...document.querySelectorAll('.m-settings .hpart')].every(p => p.getBoundingClientRect().right <= innerWidth)`);
      check(small === 0 && wide, `${ctx}: ${small} controls under 44 px, or past the edge (${wide})`);
    }
    await settle();
    await shot(`hostsettings-offline-${label}.png`);
    if (!phone) {
      await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "dark" }] });
      await settle();
      await shot(`hostsettings-offline-${label}-dark.png`);
      await send("Emulation.setEmulatedMedia", { features: [] });
    }
  });
  // 2. lab's Claude is its own page, with lab's quota; Esc goes back to lab's tab.
  await step("provider page", async () => {
    await open("providers", `document.querySelectorAll('${root} .htabs .htab').length === 4 && !!document.querySelector('${root} .hpart[data-host="desk"]')`);
    await pickHost("lab");
    await waitHost("lab", `document.querySelectorAll('${root} .hpart .prow').length === 2`);
    await settle();
    await evaluate(`document.querySelector('${root} .hpart[data-host="lab"] .prow')?.click()`);
    await waitFor(`document.querySelector('${root} .stp')?.dataset.page === 'providers/lab/claude'`, { soft: true });
    await settle();
    const pg = await evaluate(`({ lede: document.querySelector('${root} .stp-lede')?.textContent ?? '', search: location.search, q: document.querySelector('${root} .stp')?.textContent.includes('12 %') })`);
    check(pg.lede === "On lab." && pg.q, `${ctx}: lab's Claude ${JSON.stringify(pg)}`);
    await shot(`hostsettings-provider-${label}.png`);
    if (!phone) {
      await key("Escape");
      // V0.host-tabs: coming back from a provider's page stays on that provider's host tab.
      await waitFor(`document.querySelector('.setpane .stp')?.dataset.page === 'providers' && !!document.querySelector('.setpane .hpart[data-host="lab"]') && document.activeElement?.dataset?.sub === 'lab/claude'`, { soft: true });
      const esc = await evaluate(`({ page: document.querySelector('.setpane .stp')?.dataset.page, host: document.querySelector('.setpane .hpart')?.dataset.host ?? '', on: document.querySelector('.setpane .htabs .htab[aria-selected=true]')?.dataset.host ?? '', focus: document.activeElement?.dataset?.sub ?? '' })`);
      check(esc.page === "providers" && esc.host === "lab" && esc.on === "lab" && esc.focus === "lab/claude", `${ctx}: Esc ${JSON.stringify(esc)}`);
    }
  });
  // 3. Every change names its host; host Updates & Automation tab sends host.autoDeploy naming the chosen host.
  await step("commands", async () => {
    await open("providers", `document.querySelectorAll('${root} .htabs .htab').length === 4 && !!document.querySelector('${root} .hpart')`);
    await pickHost("lab");
    await waitHost("lab", `!!document.querySelector('${root} .hpart[data-host="lab"] .sajobs-wrap button[aria-expanded]')`);
    await evaluate(`document.querySelector('${root} .hpart[data-host="lab"] .sajobs-wrap button[aria-expanded]')?.click()`);
    await waitFor(`!!document.querySelector('${root} .hpart[data-host="lab"] select[aria-label="Thread titles"]')`);
    await settle();
    await evaluate(`(() => { const s = document.querySelector('${root} .hpart[data-host="lab"] select[aria-label="Thread titles"]'); s.value = s.options[1].value; s.dispatchEvent(new Event('change', { bubbles: true })); })()`);
    await waitFor(`${COMMANDS("host.systemAgents")}.length === 1`, { soft: true });
    const sa = await evaluate(`${COMMANDS("host.systemAgents")}.map(c => ({ ...c.args, host: c.host }))`);
    check(sa.length === 1 && sa[0].host === "B7LA-4QZE-9KDF-3HXW" && sa[0].job === "title", `${ctx}: System agents on lab ${JSON.stringify(sa)}`);
    // Switching Settings pages to Projects keeps the host the owner picked (lab) for repo Auto-merge rules.
    if (phone) {
      await evaluate(`document.querySelector('.m-settings .m-nh .b44[aria-label=Back]')?.click()`);
      await waitFor(`!!document.querySelector('.m-settings .stn-i[data-page=projects]')`);
    }
    const toPage = (id) => (phone ? `document.querySelector('.m-settings .stn-i[data-page=${id}]')?.click()` : `document.querySelector('.setpane .stn-i[data-page=${id}]')?.click()`);
    await evaluate(toPage("projects"));
    await waitFor(`document.querySelector('${root} .stp')?.dataset.page === 'projects' && document.querySelectorAll('${root} .htabs .htab').length === 4`);
    const kept = await evaluate(`({ tab: document.querySelector('${root} .htabs .htab[aria-selected=true]')?.dataset.host ?? '', panel: document.querySelector('${root} .hpart')?.dataset.host ?? '' })`);
    check(kept.tab === "lab" && kept.panel === "lab", `${ctx}: the picked host is not kept across pages (${JSON.stringify(kept)})`);
    // Host Updates & Automation tab: offline host-b has disabled switches; online lab toggles Auto-update naming lab's id.
    await open("hosts/lab/updates", `!!document.querySelector('${root} section[aria-label="Updates"] [role=switch]')`);
    const labSw = await evaluate(`[...document.querySelectorAll('${root} .stp [role=switch]')].map(x => x.disabled)`);
    await pickHost("host-b");
    await waitFor(`document.querySelector('${root} .stp')?.dataset.page === 'hosts/host-b'`, { soft: true });
    await settle();
    const offSw = await evaluate(`[...document.querySelectorAll('${root} .stp [role=switch]')].map(x => x.disabled)`);
    check(labSw.length >= 1 && labSw.every((d) => !d) && offSw.length >= 1 && offSw.every(Boolean), `${ctx}: Updates & Automation per host (${JSON.stringify({ labSw, offSw })})`);
    await pickHost("lab");
    await waitFor(`document.querySelector('${root} .stp')?.dataset.page === 'hosts/lab'`, { soft: true });
    await settle();
    await evaluate(`document.querySelector('${root} section[aria-label="Updates"] [role=switch]').click()`);
    await waitFor(`${COMMANDS("host.autoDeploy")}.length === 1`, { soft: true });
    const dep = await evaluate(`${COMMANDS("host.autoDeploy")}.map(c => ({ ...c.args, host: c.host }))`);
    check(dep.length === 1 && dep[0].host === "B7LA-4QZE-9KDF-3HXW" && dep[0].on === false, `${ctx}: auto-deploy on lab ${JSON.stringify(dep)}`);
    await shot(`hostsettings-automation-${label}.png`);
  });
});

// SPEC V0.132: New project, Change folder and New thread browse the chosen host's folders, the same on the desktop
// and the phone. 1 New project in Settings: the Host field (in the owner's order, the offline host named; decision 0031 2.6: no "(this install)"), lab's folders
// in the picker, project.create with host lab; 2 an offline host says so and nothing is sent; 3 New thread: with no
// project the owner picks the host and the picker is that host's, thread.create names it; a project locks the host.
for (const [label, w, ht] of [
  ["desktop", 1280, 800],
  ["phone", 390, 844],
]) section(`V0.132 ${label}`, async (hn) => {
  const { evaluate, waitFor, settle, navigate, openScreen, shot } = hn;
  const ctx = `V0.132 ${label}`;
  const phone = label === "phone";
  const root = phone ? ".m-app" : ".setpane";
  const dlgRoot = phone ? ".m-app" : ".dlg";
  const open = async (url, ready) => {
    if (phone) await openScreen({ url, ready }, w, ht);
    else await navigate(`${origin}/${url}`, ready);
    await waitFor(ready);
    await settle();
  };
  const step = async (name, fn) => {
    try {
      await fn();
    } catch (e) {
      failures.push(`${ctx} ${name}: ${e.message}`);
    }
  };
  // V0.host-tabs: a host is picked on the Host field's tab strip, each tab naming its host; old-nuc reports no install
  // id, so no call can name it and it has no tab.
  const setHost = (h, at = root) => evaluate(`(() => { const b = [...document.querySelectorAll('${at} .hostf .htab')].find((x) => x.dataset.host === ${JSON.stringify(h)}); b?.click(); return !!b; })()`);
  const HOSTS = `[...document.querySelectorAll('${root} .hostf .htab')].map((b) => b.dataset.host)`;
  const pickedHost = (at = root) => `document.querySelector('${at} .hostf .htab[aria-selected=true]')?.dataset.host ?? ''`;
  const click = (sel, text) => evaluate(`(() => { const b = [...document.querySelectorAll(${JSON.stringify(sel)})].find(x => x.textContent.trim().startsWith(${JSON.stringify(text)})); b?.click(); return !!b; })()`);
  const PICKER = `({ title: (document.querySelector('.fsheet .m-shh') ?? document.querySelector('.fmodal .dh b'))?.textContent ?? '', rows: [...document.querySelectorAll('.fpick .fsec.browse .fpr')].map(b => b.textContent.trim()), note: document.querySelector('.fnote')?.textContent ?? '' })`;
  const closePicker = () => evaluate(`(document.querySelector('.fsheet .m-fchg') ?? document.querySelector('.fmodal .dh button'))?.click()`);
  // 1. New project on lab.
  await step("new project", async () => {
    await open(phone ? "?mock=rail&hosts=2&settings=projects" : "?mock=rail&hosts=2&dialog=settings&page=projects", `document.querySelectorAll('${root} .pli').length > 3`);
    if (!(await click(`${root} button`, "New project"))) throw new Error("no New project button");
    await waitFor(`!!document.querySelector('${root} .hostf .htabs')`);
    const opts = await evaluate(HOSTS);
    // Slice 2b (decision 0031 2.1): old-nuc reports no install id, so no call can name it and it is not offered.
    check(opts.join("|") === "desk|host-b|lab", `${ctx}: the hosts offered ${JSON.stringify(opts)}`);
    if (phone) {
      const h = await evaluate(`Math.min(...[...document.querySelectorAll('${root} .hostf .htab')].map((b) => b.getBoundingClientRect().height))`);
      check(h >= 44, `${ctx}: the Host field's tabs are ${h} px high`);
    }
    await setHost("lab");
    await waitFor(`${pickedHost()} === 'lab'`);
    await click(`${root} button`, "Choose folder");
    await waitFor(`document.querySelectorAll('.fpick .fsec.browse .fpr').length > 0`);
    await settle();
    const pk = await evaluate(PICKER);
    check(/ on lab$/.test(pk.title) && pk.rows.some((r) => r.includes("lab-notes")) && pk.rows.every((r) => /lab-notes|experiments/.test(r)), `${ctx}: the picker shows lab's folders ${JSON.stringify(pk)}`);
    await shot(`hostfolders-picker-${label}.png`);
    await evaluate(`[...document.querySelectorAll('.fpick .fpr[data-row]:not([data-enter])')].find(b => b.textContent.includes('lab-notes'))?.click()`);
    await waitFor(`!document.querySelector('.fpick')`);
    await evaluate(`(() => { const i = document.querySelector('${root} .pform input'); i.value = 'Lab notes'; i.dispatchEvent(new Event('input', { bubbles: true })); })()`);
    await settle();
    await shot(`hostfolders-newproject-${label}.png`);
    await click(`${root} .pform button`, "Create project");
    await waitFor(`${COMMANDS("project.create")}.length === 1`, { soft: true });
    const c = await evaluate(`${COMMANDS("project.create")}.map(c => ({ ...c.args, host: c.host }))`);
    check(c.length === 1 && c[0].host === "B7LA-4QZE-9KDF-3HXW" /* the call names the host by id, not in args */ && c[0].folder === "/home/owner/lab-notes" && c[0].name === "Lab notes", `${ctx}: project.create ${JSON.stringify(c)}`);
  });
  // 2. An offline host: said plainly, nothing sent, no other host's folders.
  await step("offline", async () => {
    await open(phone ? "?mock=rail&hosts=2&settings=projects" : "?mock=rail&hosts=2&dialog=settings&page=projects", `document.querySelectorAll('${root} .pli').length > 3`);
    await click(`${root} button`, "New project");
    await waitFor(`!!document.querySelector('${root} .hostf .htabs')`);
    await setHost("host-b");
    await waitFor(`${pickedHost()} === 'host-b'`);
    await settle();
    const note = await evaluate(`document.querySelector('${root} .hostf .hbad')?.textContent ?? ''`);
    check(/^host-b is offline since \d\d:\d\d\. Its folders cannot be read/.test(note), `${ctx}: the offline note "${note}"`);
    await click(`${root} button`, "Choose folder");
    await waitFor(`!!document.querySelector('.fnote')`, { soft: true });
    const pk = await evaluate(PICKER);
    check(/^host-b is offline/.test(pk.note) && pk.rows.length === 0, `${ctx}: the picker of an offline host ${JSON.stringify(pk)}`);
    await shot(`hostfolders-offline-${label}.png`);
    await closePicker();
    await waitFor(`!document.querySelector('.fpick, .fnote')`, { soft: true });
    await evaluate(`(() => { const i = document.querySelector('${root} .pform input'); i.value = 'X'; i.dispatchEvent(new Event('input', { bubbles: true })); })()`);
    await click(`${root} .pform button`, "Create project");
    await settle();
    const after = await evaluate(`({ n: ${COMMANDS("project.create")}.length, err: document.querySelector('${root} .pform .err')?.textContent ?? '' })`);
    check(after.n === 0 && /^host-b is offline/.test(after.err), `${ctx}: a create on an offline host ${JSON.stringify(after)}`);
  });
  // 3. New thread: the host follows the project; with no project the owner picks it.
  await step("new thread", async () => {
    await open(phone ? "?mock=rail&hosts=2&new" : "?mock=rail&hosts=2&dialog=new", `!!document.querySelector('${dlgRoot} .hostf .htabs')`);
    const locked = await evaluate(`({ n: document.querySelectorAll('${dlgRoot} .hostf .htab').length, line: document.querySelector('${dlgRoot} .hostf > span')?.title ?? '' })`);
    // V0.139: host first; the Host field is always the owner's pick (it no longer follows the project). V0.dialogs-review: its
    // help is the label's tooltip in New thread, not a standing line.
    check(locked.n === 3 && /^The thread runs there\./.test(locked.line), `${ctx}: the Host field is the owner's pick ${JSON.stringify(locked)}`);
    // V0.new-thread-where-first: Host, then Project, then the prompt, on both fronts.
    const order = await evaluate(`(() => { const q = (s) => document.querySelector('${dlgRoot} ' + s); const [h, pr, t] = [q('.hostf'), q('.ppick, .m-ppick'), q('textarea[aria-label=Prompt]')]; const after = (a, b) => !!(a && b && a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING); return after(h, pr) && after(pr, t); })()`);
    check(order, `${ctx}: New thread's order is not Host, Project, prompt`);
    await evaluate(`document.querySelector('${dlgRoot} .ppick, ${dlgRoot} .m-ppick')?.click()`);
    await waitFor(`!!document.querySelector('.lcpop .nt-pop .plist, .m-psheet .plist')`, { soft: true });
    await settle();
    await click(`.lcpop .nt-pop button, .m-psheet button`, "No project");
    await settle();
    await setHost("lab", dlgRoot);
    await waitFor(`${pickedHost(dlgRoot)} === 'lab'`);
    await settle();
    await evaluate(`(document.querySelector('${dlgRoot} .m-fchg') ?? [...document.querySelectorAll('${dlgRoot} .fline .btn')][0])?.click()`);
    await waitFor(`document.querySelectorAll('.fpick .fsec.browse .fpr').length > 0`);
    const pk = await evaluate(PICKER);
    check(/ on lab$/.test(pk.title) && pk.rows.some((r) => r.includes("experiments")), `${ctx}: New thread's picker ${JSON.stringify(pk)}`);
    await evaluate(`[...document.querySelectorAll('.fpick .fpr[data-row]:not([data-enter])')].find(b => b.textContent.includes('experiments'))?.click()`);
    await waitFor(`!document.querySelector('.fpick')`);
    await evaluate(`(() => { const t = document.querySelector('${dlgRoot} textarea'); t.value = 'Map the arm'; t.dispatchEvent(new Event('input', { bubbles: true })); })()`);
    await settle();
    await shot(`hostfolders-newthread-${label}.png`);
    await evaluate(`[...document.querySelectorAll('${dlgRoot} button')].find(b => /^Start/.test(b.textContent.trim()))?.click()`);
    await waitFor(`${COMMANDS("thread.create")}.length === 1`, { soft: true });
    const c = await evaluate(`${COMMANDS("thread.create")}.map(c => ({ ...c.args, host: c.host }))`);
    check(c.length === 1 && c[0].host === "B7LA-4QZE-9KDF-3HXW" && c[0].cwd === "/home/owner/experiments" && !c[0].projectId, `${ctx}: thread.create ${JSON.stringify(c)}`);
  });
  // 4. The owner's host order: reorder on the Hosts page (grip and Alt+↑ on the desktop, the Reorder mode on the
  // phone); the first host is the default in New project and New thread, and the per-host groups follow it.
  await step("host order", async () => {
    await open(phone ? "?mock=rail&hosts=2&settings=hosts" : "?mock=rail&hosts=2&dialog=settings&page=hosts", `document.querySelectorAll('${root} .sr.host').length === 4`);
    const ROWS = `[...document.querySelectorAll('${root} .sr.host')].map(r => r.dataset.host).join('|')`;
    if (phone) {
      await click(`${root} button`, "Reorder");
      await waitFor(`!!document.querySelector('${root} .hreo.mvrow')`);
      await evaluate(`document.querySelector('${root} [aria-label="Move lab up"]').click()`);
    } else {
      await evaluate(`document.querySelectorAll('.setpane .hreo .grip')[2].focus()`);
      await hn.key("ArrowUp", "ArrowUp", 1);
    }
    await waitFor(`${COMMANDS("front.hostOrder")}.length === 1`, { soft: true });
    await waitFor(`${ROWS} === 'desk|lab|host-b|old-nuc'`, { soft: true });
    const o = await evaluate(`({ cmds: ${COMMANDS("front.hostOrder")}.map(c => c.args.ids.join('|')), rows: ${ROWS} })`);
    // ids, in the owner's order; old-nuc reports none and is left out (the front keeps it after the named ones)
    check(o.cmds.join() === "F7QK-2M9X-AB34-CD56|B7LA-4QZE-9KDF-3HXW|M3RS-QX7P-5LKA-2WNE" && o.rows === "desk|lab|host-b|old-nuc", `${ctx}: reorder the hosts ${JSON.stringify(o)}`);
    await shot(`hostorder-${label}.png`);
    // lab first (as set on another front): it is the default.
    const q = "?mock=rail&hosts=2&hostOrder=lab,desk";
    await open(phone ? `${q}&settings=projects` : `${q}&dialog=settings&page=projects`, `document.querySelectorAll('${root} .pli').length > 3`);
    await click(`${root} button`, "New project");
    await waitFor(`!!document.querySelector('${root} .hostf .htabs')`);
    const np = await evaluate(`(() => { const ts = [...document.querySelectorAll('${root} .hostf .htab')]; return { v: ts.find((b) => b.getAttribute('aria-selected') === 'true')?.dataset.host, first: ts[0]?.dataset.host }; })()`);
    check(np.v === "lab" && np.first === "lab", `${ctx}: New project's default host ${JSON.stringify(np)}`);
    await open(phone ? `${q}&settings=providers` : `${q}&dialog=settings&page=providers`, `document.querySelectorAll('${root} .htabs .htab').length === 4`);
    const parts = await evaluate(`[...document.querySelectorAll('${root} .htabs .htab')].map(p => p.dataset.host).join('|')`);
    check(parts.startsWith("lab|desk"), `${ctx}: the host tabs follow the order (${parts})`);
  });
});

// SPEC V0.project-archive, desktop and phone: 1 the project page's Archive sends project.archive, says so in an Undo
// toast and turns into Unarchive with the project's threads listed; Undo sends project.unarchive. 2 a project whose
// thread works or asks has Archive off, the reason in the row's text and on the button. 3 an archived project's
// thread is not in the inbox and the project is no filter chip. 4 Settings → Projects lists it under Archived
// projects; its page lists its threads, and a thread opens from there.
for (const [label, w, ht] of [
  ["desktop", 1280, 800],
  ["phone", 390, 844],
]) section(`V0.project-archive ${label}`, async (hn) => {
  const { evaluate, waitFor, settle, navigate, openScreen, shot } = hn;
  const ctx = `V0.project-archive ${label}`;
  const phone = label === "phone";
  const root = phone ? ".m-app" : ".setpane";
  const open = async (url, ready) => {
    if (phone) await openScreen({ url, ready }, w, ht);
    else {
      await hn.send("Emulation.setDeviceMetricsOverride", { width: w, height: ht, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, ready);
    }
    await waitFor(ready);
    await settle();
  };
  const page = (id, extra = "") => (phone ? `?mock=rail${extra}&settings=projects/${id}/lifecycle` : `?mock=rail${extra}&dialog=settings&page=projects/${id}/lifecycle`);
  const GROUP = `document.querySelector('${root} section[aria-label="Archive"]')`;
  const ARCH = `(() => { const g = ${GROUP}; const b = g?.querySelector('.parchb'); return { text: b?.textContent ?? '', disabled: !!b?.disabled, title: b?.title ?? '', desc: g?.querySelector('.sr-d')?.textContent ?? '', h: b ? Math.round(b.getBoundingClientRect().height) : 0, threads: [...(g?.querySelectorAll('.parth') ?? [])].map((r) => r.dataset.thread) }; })()`;
  const TOAST = phone ? ".m-toast" : ".toast";
  const step = async (name, fn) => {
    try {
      await fn();
    } catch (e) {
      failures.push(`${ctx} ${name}: ${e.message}`);
    }
  };
  await step("archive and undo", async () => {
    await open(page("p_dot"), `!!${GROUP}?.querySelector('.parchb')`);
    const a = await evaluate(ARCH);
    check(a.text === "Archive" && !a.disabled && /leave the inbox, the filter and the pickers/.test(a.desc), `${ctx}: the Archive row of an idle project ${JSON.stringify(a)}`);
    await evaluate(`${GROUP}.scrollIntoView({ block: 'center' })`);
    await settle();
    await shot(`project-archive-${label}.png`);
    await evaluate(`${GROUP}.querySelector('.parchb').click()`);
    await waitFor(`${COMMANDS("project.archive")}.length === 1 && /Unarchive/.test(${GROUP}?.querySelector('.parchb')?.textContent ?? '')`, { soft: true });
    const b = await evaluate(`({ ...${ARCH}, sent: ${COMMANDS("project.archive")}.map((c) => ({ ...c.args, host: c.host })), toast: document.querySelector('${TOAST}')?.textContent ?? '' })`);
    check(b.sent.length === 1 && /p_dot$/.test(b.sent[0].id) && b.text === "Unarchive" && !b.disabled && b.threads.includes("t_nix") && /Archived dotfiles/.test(b.toast) && /Undo/.test(b.toast), `${ctx}: after Archive ${JSON.stringify(b)}`);
    await shot(`project-archived-${label}.png`);
    await evaluate(`document.querySelector('${TOAST} button')?.click()`);
    await waitFor(`${COMMANDS("project.unarchive")}.length === 1 && ${GROUP}?.querySelector('.parchb')?.textContent === 'Archive'`, { soft: true });
    const c = await evaluate(`({ ...${ARCH}, sent: ${COMMANDS("project.unarchive")}.length })`);
    check(c.sent === 1 && c.text === "Archive" && c.threads.length === 0, `${ctx}: Undo of Archive ${JSON.stringify(c)}`);
  });
  await step("refused", async () => {
    await open(page("p_web"), `!!${GROUP}?.querySelector('.parchb')`);
    const a = await evaluate(ARCH);
    check(a.text === "Archive" && a.disabled && /^“.+” (is working|has an open question)/.test(a.title) && a.desc === a.title, `${ctx}: Archive while a thread works ${JSON.stringify(a)}`);
    await evaluate(`${GROUP}.scrollIntoView({ block: 'center' })`);
    await settle();
    await shot(`project-archive-refused-${label}.png`);
  });
  await step("inbox", async () => {
    const ready = `document.querySelectorAll('[data-id]').length > 3`;
    const unfoldSeen = `(() => { const h = document.querySelector(${JSON.stringify(phone ? "#m-sec-seen .m-sec" : "#sec-seen .sec")}); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`;
    await open("?mock=rail", ready);
    await evaluate(unfoldSeen);
    await waitFor(`!!document.querySelector('[data-id="t_nix"]')`, { soft: true });
    const before = await evaluate(`(async () => ({ row: !!document.querySelector('[data-id="t_nix"]'), chips: (await ${LENS_PROJECTS()}).map((x) => x.name) }))()`);
    await open("?mock=rail&archived=p_dot", ready);
    await evaluate(unfoldSeen);
    await settle();
    const after = await evaluate(`(async () => ({ row: !!document.querySelector('[data-id="t_nix"]'), chips: (await ${LENS_PROJECTS()}).map((x) => x.name) }))()`);
    check(before.row && before.chips.includes("dotfiles") && !after.row && after.chips.length > 0 && !after.chips.includes("dotfiles"), `${ctx}: the inbox of an archived project ${JSON.stringify({ before, after })}`);
    await shot(`inbox-archived-project-${label}.png`);
  });
  await step("archived list", async () => {
    const list = `${root} section[aria-label="Archived projects"]`;
    await open(phone ? "?mock=rail&archived=p_dot&settings=projects" : "?mock=rail&archived=p_dot&dialog=settings&page=projects", `!!document.querySelector('${list} .pli')`);
    const l = await evaluate(`({ archived: [...document.querySelectorAll('${list} .pli')].map((b) => b.dataset.sub), active: [...document.querySelectorAll('${root} section[aria-label="Projects"] [data-sub]')].map((b) => b.dataset.sub) })`);
    check(l.archived.length === 1 && /p_dot$/.test(l.archived[0]) && l.active.length > 3 && !l.active.some((x) => /p_dot$/.test(x)), `${ctx}: Settings → Projects ${JSON.stringify(l)}`);
    await evaluate(`document.querySelector('${list}').scrollIntoView({ block: 'center' })`);
    await settle();
    await shot(`projects-archived-${label}.png`);
    await evaluate(`document.querySelector('${list} .pli').click()`);
    await waitFor(`!!${GROUP}?.querySelector('.parth')`, { soft: true });
    const a = await evaluate(ARCH);
    check(a.text === "Unarchive" && a.threads.join() === "t_nix", `${ctx}: the archived project's page ${JSON.stringify(a)}`);
    if (phone) check(a.h >= 44, `${ctx}: Unarchive is ${a.h} px high`);
    await evaluate(`${GROUP}.querySelector('.parth').click()`);
    const tt = phone ? ".m-tt" : ".th .tt";
    await waitFor(`document.querySelector('${tt}')?.textContent === 'Nix flake update'`, { soft: true });
    const t = await evaluate(`document.querySelector('${tt}')?.textContent ?? ''`);
    check(t === "Nix flake update", `${ctx}: the archived project's thread did not open ("${t}")`);
  });
});

// SPEC V0.139: every screen that acts on a host says which. 1 New thread is host first: the first host in the owner's
// order, its projects only, its providers; another host switches them. 2 a project's screen: its host read-only under
// the header, its host's providers, Change folder on its host. 3 a project on an offline host is read-only and says
// so. 4 the desktop thread header names the host, as the phone's does.
for (const [label, w, ht] of [
  ["desktop", 1280, 800],
  ["phone", 390, 844],
]) section(`V0.139 ${label}`, async (hn) => {
  const { evaluate, waitFor, settle, navigate, openScreen, shot } = hn;
  const ctx = `V0.139 ${label}`;
  const phone = label === "phone";
  const root = phone ? ".m-app" : ".dlg";
  const open = async (url, ready) => {
    if (phone) await openScreen({ url, ready }, w, ht);
    else await navigate(`${origin}/${url}`, ready);
    await waitFor(ready);
    await settle();
  };
  const step = async (name, fn) => {
    try {
      await fn();
    } catch (e) {
      failures.push(`${ctx} ${name}: ${e.message}`);
    }
  };
  // V0.host-tabs: the Host field is a tab strip of the hosts a call can name (old-nuc reports none, so it has no tab).
  const setHost = (h) => evaluate(`(() => { const b = [...document.querySelectorAll('${root} .hostf .htab')].find((x) => x.dataset.host === ${JSON.stringify(h)}); b?.click(); return !!b; })()`);
  const pickedHost = `document.querySelector('${root} .hostf .htab[aria-selected=true]')?.dataset.host ?? ''`;
  const chipName = `(document.querySelector('${root} .ppick .pln, ${root} .m-ppick .pln')?.textContent ?? '')`;
  // 1. New thread, host first.
  await step("new thread", async () => {
    await open(phone ? "?mock=rail&hosts=2&hostOrder=lab,desk&new" : "?mock=rail&hosts=2&hostOrder=lab,desk&dialog=new", `!!document.querySelector('${root} .hostf .htabs')`);
    const s = await evaluate(`(() => { const host = document.querySelector('${root} .hostf'); const pick = document.querySelector('${root} .ppick, ${root} .m-ppick');
      return { first: !!host && !!pick && !!(host.compareDocumentPosition(pick) & Node.DOCUMENT_POSITION_FOLLOWING), v: host?.querySelector('.htab[aria-selected=true]')?.dataset.host, proj: ${chipName},
        provs: document.querySelector('${root} .agp .ags.agv select') ? [...document.querySelector('${root} .agp .ags.agv select').options].map(o => o.value) : null }; })()`);
    check(s.first && s.v === "lab" && s.proj === "Robot arm", `${ctx}: host first, lab, lab's project ${JSON.stringify(s)}`);
    // V0.model-choice: the choice is provider and model; its providers are the part before the NUL (both fronts: one pill)
    check([...new Set((s.provs ?? []).map((v) => v.split("\u0000")[0]))].join() === "claude,zai", `${ctx}: lab's providers ${JSON.stringify(s.provs)}`);
    await evaluate(`document.querySelector('${root} .ppick, ${root} .m-ppick').click()`);
    await waitFor(`!!document.querySelector('.lcpop .nt-pop .plist, .m-psheet .plist')`, { soft: true });
    await settle();
    const list = await evaluate(`[...document.querySelectorAll('.lcpop .nt-pop .plist .pln, .m-psheet .plist .pln')].map(e => e.textContent)`);
    check(list.includes("Robot arm") && !list.includes("Server ops") && !list.some((n) => /Garden|dotfiles/.test(n)), `${ctx}: lab's projects only ${JSON.stringify(list)}`);
    await shot(`hostaware-newthread-${label}.png`);
    if (phone) {
      await evaluate(`history.back()`);
      await waitFor(`!document.querySelector('.m-psheet')`, { soft: true });
    } else {
      await evaluate(`document.querySelector('${root} .ppick').click()`);
      await waitFor(`!document.querySelector('.lcpop .nt-pop')`, { soft: true });
    }
    await setHost("desk");
    await waitFor(`${pickedHost} === 'desk'`);
    await settle();
    const d = await evaluate(`({ proj: ${chipName}, provs: document.querySelector('${root} .agp .ags.agv select') ? [...document.querySelector('${root} .agp .ags.agv select').options].map(o => o.value) : null })`);
    check(d.proj !== "Robot arm" && d.proj !== "", `${ctx}: desk's project after the switch ${JSON.stringify(d)}`);
    check(!(d.provs ?? []).some((v) => v.startsWith("zai\u0000")), `${ctx}: desk's providers after the switch ${JSON.stringify(d.provs)}`);
  });
  // 2. A project's screen: its host, its providers, its folders.
  await step("project editor", async () => {
    const ed = phone ? ".m-app" : ".setpane";
    await open(phone ? "?mock=rail&hosts=2&project=p_arm" : "?mock=rail&hosts=2&dialog=settings&page=projects/p_arm", `!!document.querySelector('${ed} .hostrow')`);
    const s = await evaluate(`(() => { const r = document.querySelector('${ed} .hostrow'); const head = document.querySelector('${ed} .phead');
      return { name: r.querySelector('.hchip .mono')?.textContent, after: !!head && !!(head.compareDocumentPosition(r) & Node.DOCUMENT_POSITION_FOLLOWING) }; })()`);
    check(s.name === "lab" && s.after, `${ctx}: the project's host under its header ${JSON.stringify(s)}`);
    await shot(`hostaware-project-${label}.png`);
    await evaluate(`[...document.querySelectorAll('${ed} .pedit button')].find(b => b.textContent.trim().startsWith('Change'))?.click()`);
    await waitFor(`document.querySelectorAll('.fpick .fsec.browse .fpr').length > 0`);
    const t = await evaluate(`(document.querySelector('.fsheet .m-shh') ?? document.querySelector('.fmodal .dh b'))?.textContent ?? ''`);
    check(/ on lab$/.test(t), `${ctx}: Change folder browses lab ("${t}")`);
    await evaluate(`(document.querySelector('.fsheet .m-fchg') ?? document.querySelector('.fmodal .dh button'))?.click()`);
    await waitFor(`!document.querySelector('.fpick')`, { soft: true });
    await evaluate(`[...document.querySelectorAll('${ed} .pedit .set-tabs [role=tab]')].find((b) => /Agents & Policy/.test(b.textContent))?.click()`);
    await waitFor(`document.querySelectorAll('${ed} .pedit select').length > 0`, { soft: true });
    const provs = await evaluate(`[...document.querySelectorAll('${ed} .pedit select')].map(x => [...x.options].map(o => o.textContent).join('|'))`);
    check(provs.some((o) => o.includes("Z.ai")), `${ctx}: lab's providers in the defaults ${JSON.stringify(provs)}`);
  });
  // 3. A project on an offline host.
  await step("offline project", async () => {
    const ed = phone ? ".m-app" : ".setpane";
    await open(phone ? "?mock=rail&hosts=2&project=p_srv" : "?mock=rail&hosts=2&dialog=settings&page=projects/p_srv", `!!document.querySelector('${ed} .hostrow')`);
    const s = await evaluate(`({ line: [...document.querySelectorAll('${ed} .hostrow')].map((e) => e.textContent).join(' '), name: document.querySelector('${ed} .pname input')?.disabled ?? document.querySelector('${ed} .pname input')?.readOnly, change: [...document.querySelectorAll('${ed} .pedit button')].find(b => b.textContent.trim().startsWith('Change'))?.disabled })`);
    check(/host-b.*offline since \d\d:\d\d/.test(s.line) && /cannot be changed until it is back/.test(s.line) && s.name === true && s.change === true, `${ctx}: an offline host's project ${JSON.stringify(s)}`);
    await shot(`hostaware-offline-${label}.png`);
  });
  // 4. The thread header names the host (the phone did since V0.54).
  if (!phone)
    await step("thread header", async () => {
      await open("?mock=rail&hosts=2&open=t_mapperf", "!!document.querySelector('.thh .chips')");
      const c = await evaluate(`document.querySelector('.thh .tdc .tdtxt')?.textContent ?? ''`);
      check(/ · desk$/.test(c), `${ctx}: the header's details line "${c}"`);
    });
});

// SPEC V0.140: the display surfaces say which host, with several hosts. 1 each ring of the desktop rail's load names
// its host (under it, and first in its label); one host: no name. 2 a change card on the board names its thread's
// host, the same on the desktop and the phone.
section("V0.140 rail", async (hn) => {
  const { evaluate, waitFor, navigate } = hn;
  const ctx = "V0.140 rail";
  try {
    await navigate(`${origin}/?mock=rail&hosts=2`, "!!document.querySelector('.shell')");
    await waitFor("document.querySelectorAll('.rldr').length === 2");
    const r = await evaluate(`[...document.querySelectorAll('.rldr')].map(x => ({ name: x.querySelector('.hmn')?.textContent ?? '', label: x.getAttribute('aria-label') }))`);
    check(r.length === 2 && r[0].name === "desk" && r[1].name === "lab" && r.every((x) => x.label.startsWith(`${x.name}: load `)), `${ctx}: the rings name their hosts ${JSON.stringify(r)}`);
    await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.shell')");
    await waitFor("document.querySelectorAll('.rldr').length === 1");
    const one = await evaluate(`({ name: !!document.querySelector('.hmn'), label: document.querySelector('.rldr')?.getAttribute('aria-label') ?? '' })`);
    check(!one.name && one.label.startsWith("Load "), `${ctx}: one host names none ${JSON.stringify(one)}`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});
for (const [label, w, ht] of [
  ["desktop", 1280, 800],
  ["phone", 390, 844],
]) section(`V0.140 board ${label}`, async (hn) => {
  const { evaluate, waitFor, navigate, openScreen, shot } = hn;
  const ctx = `V0.140 board ${label}`;
  const phone = label === "phone";
  try {
    if (phone) await openScreen({ url: "?mock=1&hosts=2&changes", ready: "document.querySelectorAll('.bdfrom').length > 0" }, w, ht);
    else await navigate(`${origin}/?mock=1&hosts=2&changes`, "document.querySelectorAll('.bdfrom').length > 0");
    const cards = await evaluate(`[...document.querySelectorAll('.bdfrom')].map(b => b.querySelector('.bdhost')?.textContent ?? '')`);
    check(cards.length > 0 && cards.every((h) => h === "desk" || h === "host-b"), `${ctx}: every card names its host ${JSON.stringify(cards)}`);
    await shot(`hostdisplay-board-${label}.png`);
    if (phone) await openScreen({ url: "?mock=1&changes", ready: "document.querySelectorAll('.bdfrom').length > 0" }, w, ht);
    else await navigate(`${origin}/?mock=1&changes`, "document.querySelectorAll('.bdfrom').length > 0");
    check((await evaluate("document.querySelectorAll('.bdhost').length")) === 0, `${ctx}: one host: no host on the cards`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// V0.board-view: on the desktop the Changes board is a view in the main pane, like a thread, not a dialog: the rail's
// Changes opens it and marks itself, a thread opened from it takes the pane, Esc goes back to the status screen. A
// card's actions are behind its ⋯ (arrows move, Esc closes and gives the focus back), and a quiet row opens to its card.
section("V0.board-view", async ({ evaluate, waitFor, navigate }) => {
  const ctx = "V0.board-view";
  try {
    await navigate(`${origin}/?mock=1`, "!!document.querySelector('.rail .rchg')");
    await evaluate(`document.querySelector('.rail .rchg').click()`);
    await waitFor(`!!document.querySelector('.th.bdpane .board .bdcol')`, { soft: true });
    const v = await evaluate(`({ pane: !!document.querySelector('.th.bdpane .board'), dlg: !!document.querySelector('.dlg .board'), on: document.querySelector('.rail .rchg').getAttribute('aria-current'), url: location.search, first: document.querySelector('.bdcols > .bdcol')?.getAttribute('aria-label'), quiet: document.querySelectorAll('.bdq').length })`);
    check(v.pane && !v.dlg && v.on === "page" && /(^|[?&])changes(&|$)/.test(v.url.slice(1)) && v.first === "Your move" && v.quiet > 0, `${ctx}: the board in the main pane ${JSON.stringify(v)}`);
    // The ⋯ of the first card: Refresh now, Done and End change…; portaled to body unclipped, Esc closes it back to ⋯.
    await evaluate(`document.querySelector('.bdpane .chc .mmenu-b').click()`);
    await waitFor(`!!document.querySelector('.tmenu-l')`, { soft: true });
    const m = await evaluate(`(() => {
      const el = document.querySelector('.tmenu-l');
      const items = [...(el?.querySelectorAll('.ctxm-i .ell') ?? [])].map((e) => e.textContent);
      const last = [...(el?.querySelectorAll('.ctxm-i') ?? [])].at(-1);
      const r = last?.getBoundingClientRect();
      const hit = r ? document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2) : null;
      return {
        items,
        focus: document.activeElement?.classList.contains('ctxm-i'),
        portaled: el?.parentElement === document.body,
        unclipped: !!hit && !!el?.contains(hit),
      };
    })()`);
    check(m.items.includes("End change…") && m.items.includes("Refresh now") && m.focus && m.portaled && m.unclipped, `${ctx}: the card's ⋯ menu ${JSON.stringify(m)}`);
    await evaluate(`document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))`);
    await waitFor(`!document.querySelector('.tmenu-l')`, { soft: true });
    check(await evaluate(`!document.querySelector('.tmenu-l') && document.activeElement?.classList.contains('mmenu-b')`), `${ctx}: Esc does not close the ⋯ menu back to its button`);
    // A quiet row opens to its card in place, and folds back.
    const n0 = await evaluate(`document.querySelectorAll('.bdpane .chc').length`);
    await evaluate(`document.querySelector('.bdpane .bdq .bdqt').click()`);
    await waitFor(`document.querySelectorAll('.bdpane .chc').length === ${n0 + 1}`, { soft: true });
    check((await evaluate(`document.querySelectorAll('.bdpane .chc').length`)) === n0 + 1, `${ctx}: a quiet row does not open to its card`);
    // A thread opened from the board takes the pane; Changes again, then Esc, goes to the status screen.
    await evaluate(`document.querySelector('.bdpane .bdfrom').click()`);
    await waitFor(`!document.querySelector('.th.bdpane')`, { soft: true });
    check(await evaluate(`!document.querySelector('.th.bdpane') && new URLSearchParams(location.search).has('open') && !new URLSearchParams(location.search).has('changes')`), `${ctx}: a thread opened from the board does not take the pane`);
    await evaluate(`document.querySelector('.rail .rchg').click()`);
    await waitFor(`!!document.querySelector('.th.bdpane')`, { soft: true });
    await evaluate(`document.activeElement?.blur(); document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))`);
    await waitFor(`!document.querySelector('.th.bdpane')`, { soft: true });
    check(await evaluate(`!document.querySelector('.th.bdpane') && !!document.querySelector('.home') && !new URLSearchParams(location.search).has('changes')`), `${ctx}: Esc does not leave the board for the status screen`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// V0.35: a table in a message reads as cards on the phone: no cell is squeezed, nothing runs past the edge.
section('V0.35', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await openScreen({ url: "?mock=rail&open=t_triage" }, 390, 844);
  const r = await evaluate(`(() => {
    const tw = document.querySelector('.md .tblw'); if (!tw) return null;
    const cells = [...tw.querySelectorAll('td')].map(td => td.getBoundingClientRect());
    return { cards: getComputedStyle(tw.querySelector('tr')).display, narrow: Math.min(...cells.map(c => c.width)), right: Math.max(...cells.map(c => c.right)), vw: innerWidth, pageX: document.scrollingElement.scrollWidth <= innerWidth };
  })()`);
  check(!!r, "V0.35 table: no table in the message");
  if (r) {
    check(r.cards === "block", `V0.35 table: rows are not cards on the phone (${r.cards})`);
    check(r.narrow > 200, `V0.35 table: a cell is squeezed to ${Math.round(r.narrow)} px`);
    check(r.right <= r.vw && r.pageX, "V0.35 table: the table runs past the edge");
  }
} catch (e) {
  failures.push(`V0.35 table: ${e.message}`);
}
});

// V0.32: native feel on the phone: no page bounce, controls not selectable, message text is,
// and no browser menu on a long press outside text fields.
section('V0.32', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await openScreen({ url: "?mock=rail&open=t_triage" }, 390, 844);
  const r = await evaluate(`(() => {
    const cs = (el) => el ? getComputedStyle(el) : null;
    const btn = document.querySelector('.m-app button');
    const msg = document.querySelector('.m-app .prose, .m-app .msg');
    const ev = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
    document.querySelector('.m-app .m-tth, .m-app header')?.dispatchEvent(ev);
    return { over: cs(document.documentElement).overscrollBehaviorY, touch: cs(document.querySelector('.m-app')).touchAction,
      btn: cs(btn)?.userSelect, msg: cs(msg)?.userSelect ?? 'none', menuBlocked: ev.defaultPrevented };
  })()`);
  check(r.over === "none", `V0.32 native: the page can still be pulled (overscroll ${r.over})`);
  check(/manipulation/.test(r.touch), `V0.32 native: double tap can zoom (touch-action ${r.touch})`);
  check(r.btn === "none", `V0.32 native: buttons are selectable (${r.btn})`);
  check(r.msg === "text" || r.msg === "auto", `V0.32 native: message text is not selectable (${r.msg})`);
  check(r.menuBlocked, "V0.32 native: a long press opens the browser menu");
} catch (e) {
  failures.push(`V0.32 native: ${e.message}`);
}
});

// V0.31, V0.106: Settle from a row's menu settles that row's thread, in every state, while the open thread streams. The
// menu used to close on any scroll in the page, so the open thread following a run's output closed it under the pointer
// and the click opened the row instead. Desktop: the right-click menu; phone: the long-press sheet.
const SETTLE_ROWS = [
  // [id, title, section it starts in, what Settle does]
  ["t_triage", "Triage sprint issues", "seen", "leaves"], // done, unread inside Finished (V0.ux-inbox-vocabulary-queue)
  ["t_e2e", "Speed up e2e suite", "needs", "leaves"], // failed
  ["t_nix", "Nix flake update", "seen", "leaves"], // idle
  ["t_babysit", "Babysit PR #4170", "working", "leaves"], // running: Settle stops the run and settles (V0.203)
];
for (const [front, w, hh] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.31 settle from a row ${front}`, async ({ send, evaluate, waitFor, settle, navigate, openScreen }) => {
  const ctx = `V0.31 settle from a row (${front})`;
  const settles = (id) => `(window.__fyrCommands ?? []).filter((c) => c.action === 'thread.settle' && c.threadId === ${JSON.stringify(id)}).length`;
  const allSettles = `(window.__fyrCommands ?? []).filter((c) => c.action === 'thread.settle').map((c) => c.threadId)`;
  const mouse = async (x, y, button = "left") => {
    await send("Input.dispatchMouseEvent", { type: "mousePressed", x, y, button, clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", x, y, button, clickCount: 1 });
  };
  // The element's point, after scrolling it into view and letting that scroll end (a scroll that is still moving the
  // row closes its menu, rightly).
  const center = async (sel) => {
    if (!(await evaluate(`(() => { const el = ${sel}; if (!el) return false; el.scrollIntoView({ block: 'center', behavior: 'instant' }); return true; })()`))) return null;
    await settle();
    return evaluate(`(() => { const r = (${sel}).getBoundingClientRect(); return { x: r.left + Math.min(60, r.width / 2), y: r.top + r.height / 2 }; })()`);
  };
try {
  if (front === "desktop") {
    // The open thread runs and follows its output (t_mapperf streams below).
    await navigate(`${origin}/?mock=rail&open=t_mapperf`, "!!document.querySelector('.convo') && typeof window.__fyrBurst === 'function'");
    await evaluate(`window.__fyrBurst('t_mapperf', 40)`);
    await waitFor(`document.querySelector('.convo').scrollHeight > document.querySelector('.convo').clientHeight + 200`, { what: "the open thread to be taller than its pane" });
    await settle();
    // The open thread moves while the menu is open, as a streaming run does: its pane scrolls.
    const stream = async () => {
      await evaluate(`(() => { const c = document.querySelector('.convo'); c.scrollTop = 0; c.dispatchEvent(new Event('scroll')); c.scrollTop = 1e9; c.dispatchEvent(new Event('scroll')); })()`);
      await settle();
    };
    // V0.calm-5x: unfold Finished and Moving so all rows under test are drawn.
    await evaluate(`for (const k of ['seen', 'working']) { const h = document.querySelector('#sec-' + k + ' .sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); }`);
    await waitFor(`!!document.querySelector('.ib [data-id="t_copy"]') && !!document.querySelector('#sec-working [data-id="t_babysit"]')`, { what: "Finished and Moving rows" });
    await settle();
    const ids = await evaluate(`Object.fromEntries([...document.querySelectorAll('.ib [id^=sec-]')].map((s) => [s.id, [...s.querySelectorAll('[data-id]')].map((r) => r.dataset.id)]))`);
    const pin = await center(`document.querySelector('.ib [data-id="t_copy"]')`);
    if (!pin) throw new Error(`no row t_copy (${JSON.stringify(ids)})`);
    await mouse(pin.x, pin.y, "right");
    await settle();
    const pinItem = await center(`[...document.querySelectorAll('.ctxm-i')].find((b) => b.textContent.startsWith('Pin'))`);
    if (!pinItem) throw new Error(`no Pin in the menu of t_copy (${await evaluate(`JSON.stringify([...document.querySelectorAll('.ctxm-i')].map((b) => b.textContent))`)}, at ${JSON.stringify(pin)})`);
    await mouse(pinItem.x, pinItem.y);
    await waitFor(`!!document.querySelector('#sec-pinned [data-id="t_copy"]')`, { what: "t_copy to be pinned" });
    const rows = [...SETTLE_ROWS, ["t_copy", "Rewrite onboarding copy", "pinned", "leaves"]];
    // A folded section: Snoozed opens on a click on its header; its first row. It goes first and is folded again after:
    // V0.196 closes it by itself 10 s after the click, which the other rows take on a loaded machine.
    await evaluate(`document.querySelector('#sec-snoozed .sec')?.click()`);
    await waitFor(`!!document.querySelector('#sec-snoozed [data-id]')`, { what: "the Snoozed section to open" });
    rows.unshift([await evaluate(`document.querySelector('#sec-snoozed [data-id]').dataset.id`), "", "snoozed", "leaves"]);
    const foldSnoozed = async () => {
      await evaluate(`(() => { const h = document.querySelector('#sec-snoozed .sec'); if (h.getAttribute('aria-expanded') === 'true') h.click(); })()`);
      await waitFor(`document.querySelector('#sec-snoozed .sec').getAttribute('aria-expanded') !== 'true'`, { what: "the Snoozed section to fold" });
    };
    for (const [id, , sec, then] of rows) {
      const before = await evaluate(settles(id));
      const r = await center(`document.querySelector('#sec-${sec} [data-id="${id}"]')`);
      check(!!r, `${ctx}: no row ${id} in ${sec}`);
      if (!r) continue;
      await mouse(r.x, r.y, "right");
      await settle();
      await stream();
      const item = await center(`[...document.querySelectorAll('.ctxm .ctxm-i')].find((b) => b.textContent.startsWith('Settle'))`);
      check(!!item, `${ctx}: the menu of ${id} (${sec}) closed when the open thread scrolled, or has no Settle`);
      if (!item) continue;
      await mouse(item.x, item.y);
      await waitFor(`${settles(id)} > ${before}`, { soft: true });
      check((await evaluate(settles(id))) === before + 1, `${ctx}: Settle in the menu of ${id} (${sec}) sent no settle for it (sent: ${JSON.stringify(await evaluate(allSettles))})`);
      check(await evaluate(`!document.querySelector('.ctxm')`), `${ctx}: the menu stays open after Settle on ${id}`);
      if (then === "leaves") {
        await waitFor(`!document.querySelector('#sec-${sec} [data-id="${id}"]')`, { soft: true });
        check(await evaluate(`!document.querySelector('#sec-${sec} [data-id="${id}"]')`), `${ctx}: ${id} stays in ${sec} after Settle`);
      }
      if (sec === "snoozed") await foldSnoozed();
    }
    // The open thread itself, and a row whose Settle the host refuses (a question is open): disabled, with the reason.
    const before = await evaluate(settles("t_mapperf"));
    const own = await center(`document.querySelector('.ib [data-id="t_mapperf"]')`);
    await mouse(own.x, own.y, "right");
    await settle();
    await stream();
    const ownItem = await center(`[...document.querySelectorAll('.ctxm .ctxm-i')].find((b) => b.textContent.startsWith('Settle'))`);
    check(!!ownItem, `${ctx}: the open thread's menu closed when it scrolled`);
    if (ownItem) {
      await mouse(ownItem.x, ownItem.y);
      await waitFor(`${settles("t_mapperf")} > ${before}`, { soft: true });
      check((await evaluate(settles("t_mapperf"))) === before + 1, `${ctx}: Settle in the open thread's menu sent no settle for it`);
    }
    const ask = await center(`document.querySelector('.ib [data-id="t_lasso"]')`);
    await mouse(ask.x, ask.y, "right");
    await settle();
    const dis = await evaluate(`(() => { const b = [...document.querySelectorAll('.ctxm .ctxm-i')].find((b) => b.textContent.startsWith('Settle')); return b ? { disabled: b.getAttribute('aria-disabled'), title: b.querySelector('small')?.textContent ?? '' } : null; })()`); // V0.dialogs-review: the reason is the entry's second line, not a tooltip
    check(dis?.disabled === "true" && /question/i.test(dis.title), `${ctx}: an asking thread's Settle is not disabled with its reason (${JSON.stringify(dis)})`);
  } else {
    await openScreen({ url: "?mock=rail" }, w, hh);
    // V0.calm-5x: unfold Finished and Moving so rows under test are drawn.
    await evaluate(`for (const k of ['seen', 'working']) { const h = document.querySelector('#m-sec-' + k + ' .m-sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); }`);
    await waitFor(`!!document.querySelector('#m-sec-working .m-mv') && document.querySelectorAll('#m-sec-seen .m-mv').length > 1`, { what: "Finished and Moving rows on phone" });
    await settle();
    const rows = [...SETTLE_ROWS];
    await evaluate(`document.querySelector('#m-sec-snoozed .m-sec')?.click()`);
    await waitFor(`!!document.querySelector('#m-sec-snoozed .m-mv')`, { what: "the Snoozed section to open" });
    // First, and folded again after, as on the desktop (V0.196 closes it by itself after 10 s).
    rows.unshift(["", await evaluate(`document.querySelector('#m-sec-snoozed .m-mv').getAttribute('aria-label').split(',')[0]`), "snoozed", "leaves"]);
    const foldSnoozed = async () => {
      await evaluate(`(() => { const h = document.querySelector('#m-sec-snoozed .m-sec'); if (h.getAttribute('aria-expanded') === 'true') h.click(); })()`);
      await waitFor(`document.querySelector('#m-sec-snoozed .m-sec').getAttribute('aria-expanded') !== 'true'`, { what: "the Snoozed section to fold" });
    };
    for (const [id, title, sec, then] of rows) {
      const row = `[...document.querySelectorAll('#m-sec-${sec} .m-mv')].find((r) => r.getAttribute('aria-label').startsWith(${JSON.stringify(title + ",")}))`;
      const n0 = (await evaluate(allSettles)).length;
      const c = await center(row);
      check(!!c, `${ctx}: no row "${title}" in ${sec} (${await evaluate(`JSON.stringify([...document.querySelectorAll('#m-sec-${sec} .m-mv')].map((r) => r.getAttribute('aria-label')))`)})`);
      if (!c) continue;
      // A long press opens the actions sheet (see tapCenter: touchCancel, so no click lands on the sheet).
      await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: c.x, y: c.y }] });
      await waitFor(`!!document.querySelector('.m-sheet .m-mi')`, { what: `the actions sheet of "${title}"` });
      await send("Input.dispatchTouchEvent", { type: "touchCancel", touchPoints: [] });
      await settle();
      await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi')].find((b) => b.textContent.startsWith('Settle'))?.click()`);
      await waitFor(`${allSettles}.length > ${n0}`, { soft: true });
      const sent = (await evaluate(allSettles)).slice(n0);
      check(sent.length === 1 && (!id || sent[0] === id), `${ctx}: Settle in the sheet of "${title}" sent ${JSON.stringify(sent)}, not ${id || "its thread"}`);
      if (then === "leaves") {
        await waitFor(`!(${row})`, { soft: true });
        check(await evaluate(`!(${row})`), `${ctx}: "${title}" stays in ${sec} after Settle`);
      }
      if (sec === "snoozed") await foldSnoozed();
      await waitFor(`!document.querySelector('.m-sheet')`, { soft: true });
      await settle();
    }
  }
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// V0.31: a right-click on a thread row opens Fyr's menu; elsewhere nothing opens.
section('V0.31', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('[data-id]')");
  const rightClick = async (x, y) => {
    await send("Input.dispatchMouseEvent", { type: "mousePressed", x, y, button: "right", clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", x, y, button: "right", clickCount: 1 });
    await settle();
  };
  const row = await evaluate(`(() => { const r = document.querySelector('[data-id]').getBoundingClientRect(); return { x: r.left + 40, y: r.top + r.height / 2 }; })()`);
  await rightClick(row.x, row.y);
  const m = await evaluate(`(() => { const el = document.querySelector('.ctxm'); if (!el) return null; const r = el.getBoundingClientRect(); return { items: [...el.querySelectorAll('.ctxm-i .ell')].map(x => x.textContent), inside: r.right <= innerWidth && r.bottom <= innerHeight }; })()`);
  check(!!m && m.items[0] === "Open" && m.items.includes("More…"), `V0.31 menu: no Fyr menu on a thread row (${JSON.stringify(m)})`);
  check(!!m && m.inside, "V0.31 menu: the menu runs outside the window");
  await evaluate(`[...document.querySelectorAll('.ctxm-i')].find(x => x.querySelector('.ell')?.textContent === 'More…')?.click()`);
  await waitFor(`[...document.querySelectorAll('.ctxm-i .ell')].some(x => x.textContent === 'Copy link')`, { what: "More… to reveal Copy link" });
  await key("Escape");
  const gone = await evaluate(`!document.querySelector('.ctxm')`);
  check(gone, "V0.31 menu: Escape does not close the menu");
  const empty = await evaluate(`(() => { const r = document.querySelector('.th, .empty-th').getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.bottom - 120 }; })()`);
  await rightClick(empty.x, empty.y);
  const none = await evaluate(`!document.querySelector('.ctxm')`);
  check(none, "V0.31 menu: a menu opened where nothing should");
} catch (e) {
  failures.push(`V0.31 menu: ${e.message}`);
}
});

// V0.104: the owner pins a thread from the row's menu; it moves above every section with a pin mark, once. Unpin
// puts it back. The phone pins from the thread's ⋯ sheet and draws the same block on top of its list.
section('V0.104', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
let pinId = "";
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('#sec-working .sec')");
  await evaluate(`document.querySelector('#sec-working .sec')?.click()`);
  await waitFor("!!document.querySelector('#sec-working [data-id]')", { what: "Moving rows" });
  check(!(await evaluate(`!!document.querySelector('#sec-pinned')`)), "V0.104 pin: a Pinned block shows with nothing pinned");
  const row = await evaluate(`(() => { const el = [...document.querySelectorAll('#sec-working [data-id]')].pop(); el.scrollIntoView({ block: 'center', behavior: 'instant' }); const r = el.getBoundingClientRect(); return { id: el.dataset.id, x: r.left + 40, y: r.top + r.height / 2 }; })()`);
  pinId = row.id;
  const menuPick = async (label) => {
    await send("Input.dispatchMouseEvent", { type: "mousePressed", x: row.x, y: row.y, button: "right", clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: row.x, y: row.y, button: "right", clickCount: 1 });
    await settle();
    return evaluate(`(() => { const it = [...document.querySelectorAll('.ctxm-i')].find(x => x.querySelector('.ell')?.textContent === ${JSON.stringify(label)}); it?.click(); return !!it; })()`);
  };
  check(await menuPick("Pin"), "V0.104 pin: the row menu has no Pin");
  await waitFor(`!!document.querySelector('#sec-pinned [data-id="${pinId}"]')`, { soft: true });
  const r = await evaluate(`(() => {
    const blocks = [...document.querySelectorAll('.list > div')].filter(d => d.querySelector('[data-id]'));
    const pinned = document.querySelector('#sec-pinned [data-id="${pinId}"]');
    return { first: blocks[0]?.id, mark: !!pinned?.querySelector('.hd .pin'), once: document.querySelectorAll('.list [data-id="${pinId}"]').length };
  })()`);
  check(r.first === "sec-pinned", `V0.104 pin: the Pinned block is not on top (${r.first})`);
  check(r.mark, "V0.104 pin: the pinned row has no pin mark");
  check(r.once === 1, `V0.104 pin: the pinned row shows ${r.once} times`);
  if (process.env.FYR_SHOTS) writeFileSync(join(process.env.FYR_SHOTS, "pin-desktop.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
  // The row now sits in the Pinned block: right-click it there.
  Object.assign(row, await evaluate(`(() => { const el = document.querySelector('#sec-pinned [data-id="${pinId}"]'); el.scrollIntoView({ block: 'center', behavior: 'instant' }); const r = el.getBoundingClientRect(); return { x: r.left + 40, y: r.top + r.height / 2 }; })()`));
  check(await menuPick("Unpin"), "V0.104 pin: the pinned row's menu has no Unpin");
  await waitFor(`!document.querySelector('#sec-pinned')`, { soft: true });
  check(await evaluate(`!document.querySelector('#sec-pinned') && !!document.querySelector('#sec-working [data-id="${pinId}"]')`), "V0.104 pin: Unpin does not put the row back");
} catch (e) {
  failures.push(`V0.104 pin desktop: ${e.message}`);
}
try {
  await openScreen({ url: `?mock=rail&open=${pinId}` }, 390, 844);
  await tapCenter(".m-tr1 .b44:last-child", "!!document.querySelector('.m-sheet .m-mi')");
  check(await evaluate(`(() => { const b = [...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.querySelector('.ell')?.firstChild?.textContent === 'Pin'); b?.click(); return !!b; })()`), "V0.104 pin phone: the thread sheet has no Pin");
  await waitFor(`!document.querySelector('.m-sheet')`, { soft: true });
  await tapCenter('button[aria-label="Back to the inbox"]', "!!document.querySelector('.m-list')");
  await waitFor(`!!document.querySelector('#m-sec-pinned')`, { soft: true });
  const r = await evaluate(`(() => { const secs = [...document.querySelectorAll('.m-list > section')]; const p = document.querySelector('#m-sec-pinned'); return { first: secs[0]?.id, rows: p ? p.querySelectorAll('.pin').length : 0 }; })()`);
  check(r.first === "m-sec-pinned", `V0.104 pin phone: the Pinned block is not on top (${r.first})`);
  check(r.rows === 1, `V0.104 pin phone: the Pinned block has ${r.rows} marked rows`);
  if (process.env.FYR_SHOTS) writeFileSync(join(process.env.FYR_SHOTS, "pin-phone.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
} catch (e) {
  failures.push(`V0.104 pin phone: ${e.message}`);
}
});

// V0.185: until work is done is the last choice of the snooze list on both fronts: on for a working thread, off with
// the reason for an idle one. A snoozed row says so instead of a time.
section('V0.185', async (h) => {
  const { send, evaluate, waitFor, settle, navigate, tapCenter, key, openScreen } = h;
  const png = async (name) => process.env.FYR_SHOTS && writeFileSync(join(process.env.FYR_SHOTS, name), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
  // V0.dialogs-review (15): the list ends with "Pick a date and time…", so the choice is found by its words.
  const last = (sel) => `(() => { const b = [...document.querySelectorAll('${sel}')].filter((b) => b.textContent.includes('Until work is done')).pop(); return b ? { text: b.textContent, off: b.disabled } : null; })()`;
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&open=t_mapperf`, "!!document.querySelector('.ib [data-id=t_mapperf]')");
    await key("s");
    await waitFor(`!!document.querySelector('.menu .mi')`, { what: "the snooze menu" });
    const on = await evaluate(last(".menu .mi"));
    check(on?.text.includes("Until work is done") && on.text.includes("at most 24 h") && !on.off, `V0.185 desktop: the choice for a working thread: ${JSON.stringify(on)}`);
    await settle();
    await png("snooze-done-desktop.png");
    await evaluate(`[...document.querySelectorAll('.menu .mi')].find((b) => b.textContent.includes('Until work is done')).click()`);
    await waitFor(`(window.__fyrCommands ?? []).some(c => c.action === 'thread.snoozeWhenDone' && c.threadId === 't_mapperf')`, { what: "the snooze command" });
    // The header toggles, and the fold is remembered: open the section only when it is folded.
    await evaluate(`(() => { const s = document.querySelector('#sec-snoozed'); if (!s.querySelector('[data-id]')) s.querySelector('.sec').click(); })()`);
    await waitFor(`!!document.querySelector('#sec-snoozed [data-id=t_mapperf]')`, { what: "the snoozed row" });
    check((await evaluate(`document.querySelector('#sec-snoozed [data-id=t_mapperf]').textContent`)).includes("until work is done"), "V0.185 desktop: the row does not say until work is done");
    await navigate(`${origin}/?mock=rail&open=t_nix`, "!!document.querySelector('.ib [data-id=t_nix]')");
    await key("s");
    await waitFor(`!!document.querySelector('.menu .mi')`, { what: "the snooze menu" });
    const off = await evaluate(last(".menu .mi"));
    check(off?.off && off.text.includes("Nothing is working"), `V0.185 desktop: the choice for an idle thread: ${JSON.stringify(off)}`);
  } catch (e) {
    failures.push(`V0.185 desktop: ${e.message}`);
  }
  try {
    const sheet = async (id) => {
      await openScreen({ url: `?mock=rail&open=${id}` }, 390, 844);
      await tapCenter(".m-tr1 .b44:last-child", "!!document.querySelector('.m-sheet .m-mi')");
      await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.textContent.startsWith('Snooze'))?.click()`);
      await waitFor(`[...document.querySelectorAll('.m-sheet .m-mi')].some(b => b.textContent.startsWith('Until work is done'))`, { what: "the snooze sheet" });
      return evaluate(`(() => { const b = [...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.textContent.startsWith('Until work is done')); return { text: b.textContent, off: b.disabled }; })()`);
    };
    const off = await sheet("t_nix");
    check(off.off && off.text.includes("Nothing is working"), `V0.185 phone: the choice for an idle thread: ${JSON.stringify(off)}`);
    const on = await sheet("t_mapperf");
    check(!on.off && on.text.includes("at most 24 h"), `V0.185 phone: the choice for a working thread: ${JSON.stringify(on)}`);
    await settle();
    await png("snooze-done-phone.png");
  } catch (e) {
    failures.push(`V0.185 phone: ${e.message}`);
  }
});

// V0.189, V0.ux-inbox-vocabulary-queue: linear sections (g1–g6) where Finished merges unread + seen (unread
// sorted first with bold title + unread dot), Mark seen / Mark unseen toggle unread state, and Finished Settle all / ⇧E
// sweeps seen threads while keeping unread rows untouched.
section('V0.189', async (h) => {
  const { send, evaluate, waitFor, navigate, tapCenter, key, openScreen, settle, shot } = h;
  const TITLE = { t_triage: "Triage sprint issues" };
  const phoneRow = (sec, id) => `[...document.querySelectorAll('#m-sec-${sec} .m-swp')].find(r => r.textContent.includes(${JSON.stringify(TITLE[id])}))`;
  const inSec = (front, sec, id) => (front ? `!!${phoneRow(sec, id)}` : `!!document.querySelector('#sec-${sec} [data-id=${id}]')`);
  const isUnreadRow = (front, id) => (front ? `!!${phoneRow("seen", id)}?.querySelector('.one.dn .s-done')` : `!!document.querySelector('#sec-seen .one.dn[data-id=${id}] .s-done')`);
  const pressRow = async (sec, id, until) => {
    await evaluate(`(() => { document.querySelectorAll('[data-e2e-row]').forEach(e => e.removeAttribute('data-e2e-row')); const r = ${phoneRow(sec, id)}; r.scrollIntoView({ block: 'center' }); r.querySelector('.m-mv').setAttribute('data-e2e-row', ''); })()`);
    await settle();
    await tapCenter("[data-e2e-row]", until, { long: true });
  };
  const order = (front) => `[...document.querySelectorAll('[id^=${front}sec-]')].map(e => e.id.replace('${front}sec-', '')).filter(k => k !== 'pinned' && k !== 'slots')`;
  const WANT = '["needs","seen","working","snoozed","settled"]';
  try {
    await navigate(`${origin}/?mock=rail`, isUnreadRow("", "t_triage"));
    const d = await evaluate(`({ order: ${order("")}, inNeeds: ${inSec("", "needs", "t_triage")}, firstFinished: document.querySelector('#sec-seen [data-id]')?.dataset.id, keys: [...document.querySelectorAll('.rail .ri[data-sec]')].map(b => [b.dataset.sec, b.querySelector('.k')?.textContent ?? null]), noG6: !document.querySelector('.rail [data-sec=unread]') })`);
    check(JSON.stringify(d.order) === WANT, `V0.189 desktop: the populated section order (${JSON.stringify(d.order)})`);
    check(d.firstFinished === "t_triage" && !d.inNeeds && d.noG6, `V0.189 desktop: unread row sits first in Finished (${JSON.stringify(d)})`);
    check(JSON.stringify(d.keys) === JSON.stringify([["needs", null]]), `V0.189 desktop: slim rail section icon (${JSON.stringify(d.keys)})`);
    // The chip of an open change on a stopped thread says so, not "working".
    await navigate(`${origin}/?mock=1`, "!!document.querySelector('#sec-seen .sec')");
    await evaluate(`document.querySelector('#sec-seen .sec')?.click()`);
    await waitFor(inSec("", "seen", "t_ended"), { what: "t_ended in Finished" });
    await evaluate(`document.querySelector('#sec-seen').scrollIntoView({ block: 'start' })`);
    await settle();
    const chip = await evaluate(`document.querySelector('#sec-seen [data-id=t_ended] .chgchip')?.textContent ?? ''`);
    check(chip === "change open", `V0.189 desktop: the chip of a stopped thread's open change ("${chip}")`);
    await shot("unread-desktop.png");
    await navigate(`${origin}/?mock=rail`, isUnreadRow("", "t_triage"));
    await evaluate(`(() => { const h = document.querySelector('#sec-seen .sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
    await waitFor(`document.querySelector('#sec-seen .sec')?.getAttribute('aria-expanded') === 'true'`, { what: "Finished to unfold" });
    const menu = async (id, label) => {
      const r = await evaluate(`(() => { const e = document.querySelector('.list [data-id=${id}]'); e.scrollIntoView({ block: 'center' }); const b = e.getBoundingClientRect(); return { x: b.left + 40, y: b.top + b.height / 2 }; })()`);
      await send("Input.dispatchMouseEvent", { type: "mousePressed", x: r.x, y: r.y, button: "right", clickCount: 1 });
      await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: r.x, y: r.y, button: "right", clickCount: 1 });
      await waitFor(`!!document.querySelector('.ctxm-i')`, { what: "row context menu" });
      await evaluate(`[...document.querySelectorAll('.ctxm-i')].find(x => x.querySelector('.ell')?.textContent === 'More…')?.click()`);
      await waitFor(`[...document.querySelectorAll('.ctxm-i')].some(x => x.querySelector('.ell')?.textContent === ${JSON.stringify(label)})`, { what: `the row menu's ${label}` });
      await evaluate(`[...document.querySelectorAll('.ctxm-i')].find(x => x.querySelector('.ell')?.textContent === ${JSON.stringify(label)}).click()`);
    };
    await menu("t_triage", "Mark seen");
    await waitFor(`!${isUnreadRow("", "t_triage")} && ${inSec("", "seen", "t_triage")}`, { what: "Mark seen to clear unread state inside Finished" });
    await menu("t_triage", "Mark unseen");
    await waitFor(isUnreadRow("", "t_triage"), { what: "Mark unseen to restore unread state inside Finished" });
    // Folding Finished persists in localStorage at press time.
    const foldPress = `(() => { document.querySelector('#sec-seen .sec').click(); try { return JSON.parse(localStorage.getItem('fyr.sectionOpen') ?? '{}').seen; } catch { return 'unreadable'; } })()`;
    const folded = await evaluate(foldPress);
    check(folded === false, `V0.189 desktop: the fold of Finished was not stored in the press (${JSON.stringify(folded)})`);
    await waitFor(`!${inSec("", "seen", "t_triage")}`, { what: "Finished to fold" });
    const unfolded = await evaluate(foldPress);
    check(unfolded === true, `V0.189 desktop: the unfold of Finished was not stored in the press (${JSON.stringify(unfolded)})`);
    await waitFor(inSec("", "seen", "t_triage"), { what: "Finished to unfold" });
    // Finished's Settle all button settles seen rows and leaves unread rows untouched (V0.189 safety).
    await navigate(`${origin}/?mock=rail&open=t_nix`, "!!document.querySelector('#sec-seen .sec')");
    await evaluate(`(() => { const h = document.querySelector('#sec-seen .sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
    await waitFor(`!!document.querySelector('#sec-seen .sec [data-action=settle-all]')`, { what: "Finished Settle all button" });
    const beforeUnread = await evaluate(`[...document.querySelectorAll('#sec-seen .one.dn[data-id]')].map(e => e.dataset.id)`);
    check(beforeUnread.length > 0, "V0.189 desktop: the fixture has an unread thread in Finished");
    // The open thread settles too, so the app opens the next one, an unread thread, and soon marks it seen: the rows are
    // followed by id, not by how they look (V0.press-under-load).
    const beforeSeen = await evaluate(`[...document.querySelectorAll('#sec-seen [data-id]:not(.dn)')].map(e => e.dataset.id)`);
    const stillIn = (ids) => `${JSON.stringify(ids)}.filter(id => document.querySelector('#sec-seen [data-id="' + id + '"]'))`;
    await evaluate(`document.querySelector('#sec-seen .sec [data-action=settle-all]').click()`);
    await waitFor(`${stillIn(beforeSeen)}.length === 0`, { what: "Finished Settle all to settle seen rows" });
    const r = await evaluate(`({ left: ${stillIn(beforeUnread)}, sent: (window.__fyrCommands ?? []).filter(c => c.action === 'thread.settle').map(c => c.threadId) })`);
    check(JSON.stringify(r.left) === JSON.stringify(beforeUnread) && !beforeUnread.some((id) => r.sent.includes(id)), `V0.189 desktop: Finished Settle all touched unread rows (${JSON.stringify(r)})`);
    // From an unread row in Finished (after seen rows are swept), ⇧E sweeps nothing and says so; picking with x settles it.
    await navigate(`${origin}/?mock=rail&open=t_triage`, isUnreadRow("", "t_triage"));
    const sentFor = `(window.__fyrCommands ?? []).filter(c => c.action === 'thread.settle' && c.threadId === 't_triage').length`;
    await evaluate(`document.activeElement?.blur()`);
    await key("u", "KeyU");
    await key("E", "KeyE", 8);
    await waitFor(`/unread thread kept/.test(document.querySelector('.toast')?.textContent ?? '')`, { what: "the toast of a sweep that kept an unread thread" });
    check((await evaluate(sentFor)) === 0 && (await evaluate(isUnreadRow("", "t_triage"))), "V0.189 desktop: ⇧E settled the unread thread");
    await key("x", "KeyX");
    await key("E", "KeyE", 8);
    await waitFor(`${sentFor} === 1`, { what: "the picked unread thread to settle" });
  } catch (e) {
    failures.push(`V0.189 desktop: ${e.message}`);
  }
  try {
    await openScreen({ url: "?mock=rail" }, 390, 844);
    await waitFor(isUnreadRow("m-", "t_triage"), { what: "the phone's unread row in Finished" });
    await evaluate(`(() => { const h = document.querySelector('#m-sec-seen .m-sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
    await waitFor(`!!document.querySelector('#m-sec-seen .m-sec [data-action=settle-all]')`, { what: "Finished Settle all on phone" });
    const m = await evaluate(`(async () => ({ order: ${order("m-")}, lens: (await ${LENS_ITEMS(".m-lensb")}).map((x) => x.name), hasSettleAll: !!document.querySelector('#m-sec-seen .m-sec [data-action=settle-all]') }))()`);
    check(JSON.stringify(m.order) === WANT, `V0.189 phone: the populated section order (${JSON.stringify(m.order)})`);
    check(m.lens.includes("Finished") && !m.lens.includes("Finished, unread") && m.hasSettleAll, `V0.189 phone: the section lens and Finished Settle all (${JSON.stringify(m)})`);
    await openScreen({ url: "?mock=1" }, 390, 844);
    await evaluate(`(() => { const h = document.querySelector('#m-sec-seen .m-sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
    await waitFor(`[...document.querySelectorAll('#m-sec-seen .m-swp')].some(r => r.textContent.includes('Fyr: review'))`, { what: "the phone's unread row with a change" });
    await evaluate(`document.querySelector('#m-sec-seen').scrollIntoView({ block: 'start' })`);
    await settle();
    const mchip = await evaluate(`[...document.querySelectorAll('#m-sec-seen .m-swp')].find(r => r.textContent.includes('Fyr: review')).querySelector('.chgchip')?.textContent ?? ''`);
    check(mchip === "change open", `V0.189 phone: the chip of a stopped thread's open change ("${mchip}")`);
    await shot("unread-phone.png");
    await openScreen({ url: "?mock=rail" }, 390, 844);
    await waitFor(isUnreadRow("m-", "t_triage"), { what: "the phone's unread row again" });
    await evaluate(`(() => { const h = document.querySelector('#m-sec-seen .m-sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
    await waitFor(`document.querySelector('#m-sec-seen .m-sec')?.getAttribute('aria-expanded') === 'true'`, { what: "Finished open on phone" });
    const item = (label) => `[...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.querySelector('.ell')?.firstChild?.textContent === ${JSON.stringify(label)})`;
    await pressRow("seen", "t_triage", `!!${item("More…")}`);
    await evaluate(`${item("More…")}.click()`);
    await waitFor(`!!${item("Mark seen")}`, { what: "Mark seen inside More…" });
    await evaluate(`${item("Mark seen")}.click()`);
    await waitFor(`!${isUnreadRow("m-", "t_triage")} && ${inSec("m-", "seen", "t_triage")}`, { what: "the phone's Mark seen to clear unread state" });
    await waitFor(`!document.querySelector('.m-sheet')`, { what: "the sheet to close" });
    await pressRow("seen", "t_triage", `!!${item("More…")}`);
    await evaluate(`${item("More…")}.click()`);
    await waitFor(`!!${item("Mark unseen")}`, { what: "Mark unseen inside More…" });
    await evaluate(`${item("Mark unseen")}.click()`);
    await waitFor(isUnreadRow("m-", "t_triage"), { what: "the phone's Mark unseen to restore unread state" });
    // Select all leaves the unread row out and the toast says so; the row picked by hand settles.
    const menuItem = (label) => `${item(label)}.click()`;
    const sentFor = `(window.__fyrCommands ?? []).filter(c => c.action === 'thread.settle' && c.threadId === 't_triage').length`;
    await pressRow("seen", "t_triage", `!!${item("Select")}`);
    await evaluate(menuItem("Select"));
    await waitFor(`!!document.querySelector('.m-selbar') && !document.querySelector('.m-sheet')`, { what: "the selection" });
    await evaluate(`[...document.querySelectorAll('.m-tbtn')].find(b => b.textContent === 'Select all').click()`);
    await waitFor(`!${phoneRow("seen", "t_triage")}.classList.contains('picked') && document.querySelectorAll('.m-swp.picked').length > 0`, { what: "Select all to leave the unread row out" });
    await evaluate(`document.querySelector('.m-selbar .m-bt.p').click()`);
    await waitFor(`/1 unread thread kept/.test(document.querySelector('.m-toast')?.textContent ?? '')`, { what: "the toast of Select all" });
    check((await evaluate(sentFor)) === 0 && (await evaluate(isUnreadRow("m-", "t_triage"))), "V0.189 phone: Select all settled the unread thread");
    // The toast comes with the host's reply; the settled rows leave after it, and the list above and below closes up. The
    // next press waits for that, or it lands where the row was (V0.press-under-load).
    await waitFor(`(window.__fyrCommands ?? []).filter(c => c.action === 'thread.settle').every(c => !document.querySelector('#m-sec-seen [data-id="' + c.threadId + '"], #m-sec-needs [data-id="' + c.threadId + '"]'))`, { what: "the settled rows to leave the list" });
    await pressRow("seen", "t_triage", `!!${item("Select")}`);
    await evaluate(menuItem("Select"));
    await waitFor(`!!document.querySelector('.m-selbar') && !document.querySelector('.m-sheet')`, { what: "the selection of one row" });
    await evaluate(`document.querySelector('.m-selbar .m-bt.p').click()`);
    await waitFor(`${sentFor} === 1`, { what: "the picked unread thread to settle" });
  } catch (e) {
    failures.push(`V0.189 phone: ${e.message}`);
  }
});

// V0.162: a bulk settle skips a pinned thread: no settle command for it, the pin stays, and the toast names it. Desktop:
// ⇧E on the Seen section; phone: Select all, then Settle N. Both go through the same settleBulk.
section('V0.162', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
  const settledPinned = `(window.__fyrCommands ?? []).some(c => c.action === 'thread.settle' && c.threadId === 't_poly')`;
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&open=t_nix`, "!!document.querySelector('#sec-seen .sec')");
    await evaluate(`(() => { const h = document.querySelector('#sec-seen .sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
    await waitFor("!!document.querySelector('#sec-seen [data-id=t_poly]')", { what: "t_poly in Finished" });
    const row = await evaluate(`(() => { const r = document.querySelector('#sec-seen [data-id=t_poly]').getBoundingClientRect(); return { x: r.left + 40, y: r.top + r.height / 2 }; })()`);
    await send("Input.dispatchMouseEvent", { type: "mousePressed", x: row.x, y: row.y, button: "right", clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: row.x, y: row.y, button: "right", clickCount: 1 });
    await settle();
    await evaluate(`[...document.querySelectorAll('.ctxm-i')].find(x => x.querySelector('.ell')?.textContent === 'Pin')?.click()`);
    await waitFor(`!!document.querySelector('#sec-pinned [data-id=t_poly]')`, { soft: true });
    await evaluate(`document.activeElement?.blur()`);
    // The open thread settles too, so the app opens the next one, an unread thread, and marks it seen SEEN_DELAY_MS later:
    // "no seen row" holds only until then. The rows are followed by id (V0.passing-states, as V0.press-under-load).
    const seenIds = await evaluate(`[...document.querySelectorAll('#sec-seen [data-id]:not(.dn)')].map(e => e.dataset.id)`);
    check(seenIds.length > 0 && !seenIds.includes("t_poly"), `V0.162 desktop: the fixture has seen unpinned rows in Finished (${JSON.stringify(seenIds)})`);
    const left = `${JSON.stringify(seenIds)}.filter(id => document.querySelector('#sec-seen [data-id="' + id + '"]'))`;
    await key("E", "KeyE", 8);
    await waitFor(`/1 pinned/.test(document.querySelector('.toast')?.textContent ?? '')`, { soft: true });
    // V0.bulk-settle-seen-flake, V0.ux-inbox-vocabulary-queue: seen unpinned rows leave Finished while unread rows stay.
    await waitFor(`${left}.length === 0`, { soft: true });
    const r = await evaluate(`({ toast: document.querySelector('.toast')?.textContent ?? '', pinned: !!document.querySelector('#sec-pinned [data-id=t_poly] .hd .pin'), left: ${left}, sent: ${settledPinned} })`);
    check(/^Settled \d+ threads; 1 pinned (thread|and \d+ unread threads?) kept/.test(r.toast), `V0.162 desktop: the toast does not name the kept pinned thread ("${r.toast}")`);
    check(r.pinned && !r.sent, `V0.162 desktop: ⇧E settled or unpinned the pinned thread (${JSON.stringify(r)})`);
    check(r.left.length === 0, `V0.162 desktop: ⇧E left unpinned seen rows (${r.left.join(", ")})`);
    // The owner's own Settle on the pinned thread (the header button, as `e` and the row menu) still settles it and
    // removes the pin: it sends no `now`, so the host's bulk refusal does not apply.
    await evaluate(`document.querySelector('#sec-pinned [data-id=t_poly]')?.click()`);
    await waitFor(`/Lasso polygon perf/.test(document.querySelector('.thh .tt')?.textContent ?? '')`, { soft: true });
    await evaluate(`[...document.querySelectorAll('.thh .acts .btn')].find(b => b.textContent.startsWith('Settle'))?.click()`);
    await waitFor(`!document.querySelector('#sec-pinned')`, { soft: true });
    const o = await evaluate(`({ sends: (window.__fyrCommands ?? []).filter(c => c.action === 'thread.settle' && c.threadId === 't_poly').map(c => !!c.args?.now), pinned: !!document.querySelector('#sec-pinned') })`);
    check(JSON.stringify(o.sends) === "[false]" && !o.pinned, `V0.162 desktop: the owner's own Settle of a pinned thread did not settle it (${JSON.stringify(o)})`);
  } catch (e) {
    failures.push(`V0.162 desktop: ${e.message}`);
  }
  try {
    await openScreen({ url: "?mock=rail&open=t_poly" }, 390, 844);
    await tapCenter(".m-tr1 .b44:last-child", "!!document.querySelector('.m-sheet .m-mi')");
    await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.querySelector('.ell')?.firstChild?.textContent === 'Pin')?.click()`);
    await waitFor(`!document.querySelector('.m-sheet')`, { soft: true });
    await tapCenter('button[aria-label="Back to the inbox"]', "!!document.querySelector('#m-sec-pinned')");
    await tapCenter("#m-sec-pinned .m-mv", "!!document.querySelector('.m-sheet .m-mi')", { long: true });
    await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.querySelector('.ell')?.firstChild?.textContent === 'Select')?.click()`);
    await waitFor(`!!document.querySelector('.m-selbar')`, { soft: true });
    await evaluate(`[...document.querySelectorAll('.m-tbtn')].find(b => b.textContent === 'Select all')?.click()`);
    await settle();
    await evaluate(`document.querySelector('.m-selbar .m-bt.p')?.click()`);
    await waitFor(`/1 pinned/.test(document.querySelector('.m-toast')?.textContent ?? '')`, { soft: true }); // V0.189: Select all also holds unread threads, which it keeps
    const r = await evaluate(`({ toast: document.querySelector('.m-toast')?.textContent ?? '', pinned: document.querySelectorAll('#m-sec-pinned .pin').length, sent: ${settledPinned} })`);
    check(/^Settled \d+ threads; 1 pinned (thread|and \d+ unread threads?) kept/.test(r.toast), `V0.162 phone: the toast does not name the kept pinned thread ("${r.toast}")`);
    check(r.pinned === 1 && !r.sent, `V0.162 phone: Settle N settled or unpinned the pinned thread (${JSON.stringify(r)})`);
    // The owner's own Settle in the thread's sheet still settles the pinned thread and removes the pin.
    await evaluate(`document.querySelector('.m-selbar') && document.querySelector('button[aria-label="Cancel selection"]')?.click()`);
    await openScreen({ url: "?mock=rail&open=t_poly" }, 390, 844);
    await tapCenter(".m-tr1 .b44:last-child", "!!document.querySelector('.m-sheet .m-mi')");
    await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.querySelector('.ell')?.firstChild?.textContent === 'Pin')?.click()`);
    await waitFor(`!document.querySelector('.m-sheet')`, { what: "the sheet to close after Pin" });
    // The sheet sends Pin after it closes: the reopened sheet offers Unpin once the pin is in.
    const sheetItem = (re) => `[...document.querySelectorAll('.m-sheet .m-mi')].find(b => ${re}.test(b.querySelector('.ell')?.firstChild?.textContent ?? ''))`;
    await tapCenter(".m-tr1 .b44:last-child", `!!${sheetItem("/^Unpin$/")}`);
    await evaluate(`${sheetItem("/^Settle/")}?.click()`);
    // The settle leaves the open thread by itself (leaveOpenThread, after the host's answer); the check presses no Back,
    // because a Back pressed before that answer is a second history step, out of the page. It waits for the inbox
    // without a Pinned block, still on the page that sent the settle.
    await waitFor(`(window.__fyrCommands ?? []).some(c => c.action === 'thread.settle' && c.threadId === 't_poly') && !!document.querySelector('.m-list') && !document.querySelector('#m-sec-pinned')`, { what: "the inbox without a Pinned block after the owner's Settle", soft: true });
    const o = await evaluate(`({ sends: (window.__fyrCommands ?? []).filter(c => c.action === 'thread.settle' && c.threadId === 't_poly').map(c => !!c.args?.now), pinned: !!document.querySelector('#m-sec-pinned') })`);
    check(JSON.stringify(o.sends) === "[false]" && !o.pinned, `V0.162 phone: the owner's own Settle of a pinned thread did not settle it (${JSON.stringify(o)})`);
  } catch (e) {
    failures.push(`V0.162 phone: ${e.message}`);
  }
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
});

// V0.dialogs-review, round 2: what its review found by looking, kept from coming back. The Merge dialog's refusal is a
// line of its own, as wide as the dialog, on both fronts (it was one letter wide beside the buttons on the desktop);
// the line about a draft stands above the prompt and inside the form; why Snooze's date and time cannot be used is
// text in view under the field.
section('V0.dialogs-review round 2', async (h) => {
  const { send, evaluate, waitFor, settle, navigate, tapCenter, openScreen } = h;
  const errBox = `(() => { const d = document.querySelector('.m-scrim:not([data-ghost]) .m-sheet.m-merge, .dlg'), e = d?.querySelector('.err'), b = d?.querySelector('.m-bt.p, .df .btn.p'); if (!e || !d || !b) return null; const r = e.getBoundingClientRect(), dr = d.getBoundingClientRect(), br = b.getBoundingClientRect(); return { text: e.textContent, w: r.width, h: r.height, dw: dr.width, above: r.bottom <= br.top + 0.5, inside: r.left >= dr.left - 0.5 && r.right <= dr.right + 0.5 && r.bottom <= innerHeight + 0.5 }; })()`;
  const checkErr = (m, ctx) => {
    check(!!m, `${ctx}: the Merge dialog shows no error after the host refused`);
    if (!m) return;
    check(/^Not merged: /.test(m.text), `${ctx}: the refusal does not say what it is: ${JSON.stringify(m.text)}`);
    check(m.w >= m.dw * 0.6, `${ctx}: the refusal is ${m.w} px wide in a ${m.dw} px dialog`);
    check(m.h <= 60, `${ctx}: the refusal of ${m.text.length} letters is ${m.h} px tall`);
    check(m.above && m.inside, `${ctx}: the refusal is not on its own line above the buttons, inside the dialog ${JSON.stringify(m)}`);
  };
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=1&conn=offline&open=t_effect&tab=pr`, PR_MERGE_READY);
    await evaluate(`document.querySelector('.prv-merge').click()`);
    await waitFor(`!!document.querySelector('.dlg .df .btn.p')`, { what: "the Merge dialog" });
    await evaluate(`document.querySelector('.dlg .df .btn.p').click()`);
    await waitFor(`!!document.querySelector('.dlg .df .err')`, { what: "the Merge dialog's error", soft: true });
    checkErr(await evaluate(errBox), "round 2 merge error desktop");

    // The draft's line: above the prompt, inside the dialog's body. Round 3: its one control is × (hide the line);
    // Discard has one place, the foot, so it does not move when the line goes.
    await navigate(`${origin}/?mock=1&dialog=new`, "!!document.querySelector('.dlg textarea')");
    await evaluate(`(() => { const ta = document.querySelector('.dlg textarea'); Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(ta, 'a prompt worth keeping'); ta.dispatchEvent(new Event('input', { bubbles: true })); })()`);
    // V0.draft-close-sync: closed and opened again in one task, before a frame is painted (Esc, then c, on a busy
    // machine). The closed form writes its draft as it leaves the page, so the new one reads it.
    const reopened = await evaluate(`(async () => {
      document.querySelector('.dlg .dh .x').click();
      for (let i = 0; i < 5 && document.querySelector('.scrim:not([data-ghost]) .dlg'); i++) await Promise.resolve();
      const closed = !document.querySelector('.scrim:not([data-ghost]) .dlg');
      document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'c', bubbles: true, cancelable: true }));
      for (let i = 0; i < 5 && !document.querySelector('.scrim:not([data-ghost]) .dlg'); i++) await Promise.resolve();
      return { closed, open: !!document.querySelector('.scrim:not([data-ghost]) .dlg') };
    })()`);
    check(reopened.closed && reopened.open, `round 2 draft desktop: New thread did not close and open again within one task ${JSON.stringify(reopened)}`);
    await waitFor(`!!document.querySelector('.dlg .ntdraft')`, { what: "the draft's line", soft: true });
    const line = await evaluate(`(() => { const l = document.querySelector('.dlg .ntdraft'), ta = document.querySelector('.dlg textarea'), b = document.querySelector('.dlg .db'); if (!l || !ta || !b) return null; const r = l.getBoundingClientRect(), tr = ta.getBoundingClientRect(), br = b.getBoundingClientRect(); const named = (root) => [...root.querySelectorAll('button')].map((x) => x.textContent.trim() || x.getAttribute('aria-label')); return { text: l.textContent, above: r.bottom <= tr.top + 0.5, inside: r.left >= br.left - 0.5 && r.right <= br.right + 0.5, value: ta.value, lineButtons: named(l), discard: named(document.querySelector('.dlg .df')).includes('Discard') }; })()`);
    check(!!line, "round 2 draft desktop: a reopened New thread shows no line about its draft");
    if (line) {
      check(/^Draft from today \d\d:\d\d · /.test(line.text), `round 2 draft desktop: the line does not say what it is and when: ${JSON.stringify(line.text)}`);
      check(line.above && line.inside, `round 2 draft desktop: the line is not above the prompt ${JSON.stringify(line)}`);
      check(line.discard && JSON.stringify(line.lineButtons) === '["Hide this line"]', `round 3 draft desktop: Discard is not in the foot alone, with × as the line's one control ${JSON.stringify(line)}`);
      check(line.value === "a prompt worth keeping", `round 2 draft desktop: the prompt did not come back: ${JSON.stringify(line.value)}`);
    }

    // Snooze: a time before now says why its button is off, as text in view.
    await navigate(`${origin}/?mock=1&open=t_effect&dialog=snooze`, "!!document.querySelector('.menu .mi')");
    await evaluate(`[...document.querySelectorAll('.menu .mi')].at(-1).click()`);
    await waitFor(`!!document.querySelector('.snzc input')`, { what: "the snooze date and time" });
    await evaluate(`(() => { const i = document.querySelector('.snzc input'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(i, '2020-01-01T09:00'); i.dispatchEvent(new Event('input', { bubbles: true })); })()`);
    await settle();
    const why = await evaluate(`(() => { const y = document.querySelector('.snzy'), d = document.querySelector('.dlg'); if (!y || !d) return null; const r = y.getBoundingClientRect(), dr = d.getBoundingClientRect(); return { text: y.textContent, inside: r.top >= dr.top && r.bottom <= dr.bottom + 0.5 && r.bottom <= innerHeight, off: document.querySelector('.snzc .btn').disabled }; })()`);
    check(!!why && why.text === "Pick a time after now." && why.inside && why.off, `round 2 snooze desktop: a past time shows no reason in view ${JSON.stringify(why)}`);
  } catch (e) {
    failures.push(`round 2 desktop: ${e.message}`);
  }
  try {
    await openScreen({ url: `?mock=1&conn=offline&open=t_s2&tab=pr`, ready: PR_MERGE_READY }, 390, 844);
    await evaluate(`document.querySelector('.prv-merge')?.scrollIntoView({ block: 'center' })`);
    await tapCenter(".prv-merge", "!!document.querySelector('.m-sheet.m-merge .m-bt.p')");
    await settle();
    await tapCenter(".m-sheet.m-merge .m-bt.p", "!!document.querySelector('.m-sheet.m-merge .err')");
    await settle();
    checkErr(await evaluate(errBox), "round 2 merge error phone");
  } catch (e) {
    failures.push(`round 2 phone: ${e.message}`);
  }
});

// V0.decline-reason: a merge card's no is Not yet or Change… with one line, on the desktop card and the phone card
// alike; each sends thread.answer with its reason, and Change its text.
section('V0.decline-reason', async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen } = h;
  const last = `(() => { const c = (window.__fyrCommands || []).filter((x) => x.action === 'thread.answer'); return c.length ? c[c.length - 1].args : null; })()`;
  const line = "Split the migration into its own PR first";
  try {
    await navigate(`${origin}/?mock=1&open=t_effect`, "!!document.querySelector('.ask .decl-op')");
    const labels = await evaluate(`[...document.querySelectorAll('.ask .dec-op .a')].map((e) => e.textContent.trim())`);
    check(JSON.stringify(labels) === JSON.stringify(["Merge", "Not yet", "Change…"]), `V0.decline-reason desktop: the merge card's choices are ${JSON.stringify(labels)}`);
    check(!(await evaluate(`!!document.querySelector('.ask .decl-in')`)), "V0.decline-reason desktop: the line is open before Change… is pressed");
    await evaluate(`document.querySelector('.ask .decl-op').click()`);
    await waitFor(`document.activeElement === document.querySelector('.ask .decl-in')`, { what: "the Change… line, focused after the press" });
    await send("Input.insertText", { text: line });
    await send("Input.dispatchKeyEvent", { type: "keyDown", key: "Enter", code: "Enter", text: "\r", windowsVirtualKeyCode: 13 });
    await send("Input.dispatchKeyEvent", { type: "keyUp", key: "Enter", code: "Enter", windowsVirtualKeyCode: 13 });
    await waitFor(`!!${last}`, { what: "the desktop's Change answer", soft: true });
    const a = await evaluate(last);
    check(a && a.allow === false && a.reason === "change" && a.text === line, `V0.decline-reason desktop: Change… sent ${JSON.stringify(a)}`);
    await navigate(`${origin}/?mock=1&open=t_effect`, "!!document.querySelector('.ask .decl-op')");
    await evaluate(`[...document.querySelectorAll('.ask .dec-op')].find((b) => b.textContent.startsWith('Not yet')).click()`);
    await waitFor(`!!${last}`, { what: "the desktop's Not yet answer", soft: true });
    const b = await evaluate(last);
    check(b && b.allow === false && b.reason === "notyet" && !b.text, `V0.decline-reason desktop: Not yet sent ${JSON.stringify(b)}`);
  } catch (e) {
    failures.push(`V0.decline-reason desktop: ${e.message}`);
  }
  try {
    await openScreen({ url: `?mock=1&open=t_effect`, ready: "document.querySelectorAll('.m-ask .dec-op').length === 3" }, 390, 844);
    const labels = await evaluate(`[...document.querySelectorAll('.m-ask .dec-op .a')].map((e) => e.textContent.trim())`);
    check(JSON.stringify(labels) === JSON.stringify(["Merge", "Not yet", "Change…"]), `V0.decline-reason phone: the merge card's choices are ${JSON.stringify(labels)}`);
    await evaluate(`[...document.querySelectorAll('.m-ask .dec-op')].find((b) => b.textContent.startsWith('Change')).click()`);
    await waitFor(`document.activeElement === document.querySelector('.m-ask .decl-in')`, { what: "the phone's Change… line, focused after the press" });
    check(await evaluate(`document.querySelector('.m-ask .decl-send').disabled`), "V0.decline-reason phone: Send is on before the line has text");
    await send("Input.insertText", { text: line });
    await settle();
    const box = await evaluate(`(() => { const r = document.querySelector('.m-ask .decl-in').getBoundingClientRect(); return { h: r.height, right: r.right, vw: innerWidth }; })()`);
    check(box.h >= 43.5 && box.right <= box.vw + 0.5, `V0.decline-reason phone: the line is under 44 px or off the screen ${JSON.stringify(box)}`);
    await evaluate(`document.querySelector('.m-ask .decl-send').click()`);
    await waitFor(`!!${last}`, { what: "the phone's Change answer", soft: true });
    const a = await evaluate(last);
    check(a && a.allow === false && a.reason === "change" && a.text === line, `V0.decline-reason phone: Change… sent ${JSON.stringify(a)}`);
  } catch (e) {
    failures.push(`V0.decline-reason phone: ${e.message}`);
  }
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
});

// V0.one-decision: one decision component on both fronts. The merge card's default (Merge) is the one night primary and
// comes first; its head is one line with CI and review; the card never takes the focus by itself (U26), Enter does
// nothing until the owner puts the focus on the card, and then takes the default. The suggested option says so.
for (const [front, w, h] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.one-decision ${front}`, async ({ send, evaluate, navigate, openScreen, waitFor, settle }) => {
  const phone = front === "phone";
  const card = phone ? ".m-ask.dcard" : ".th .ask.dcard";
  const answers = `(window.__fyrCommands || []).filter((x) => x.action === 'thread.answer').map((x) => x.args)`;
  try {
    const url = "?mock=1&open=t_effect";
    const ready = `document.querySelectorAll('${card} .dec-op').length === 3`;
    if (phone) await openScreen({ url, ready }, w, h);
    else {
      await send("Emulation.setTouchEmulationEnabled", { enabled: false });
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, ready);
    }
    const r = await evaluate(`(() => {
      const c = document.querySelector('${card}');
      const bs = [...c.querySelectorAll('.dec-op')];
      return {
        head: c.querySelector('.dec-h')?.textContent ?? '',
        primary: bs.filter((b) => b.classList.contains('primary')).map((b) => b.querySelector('.a').textContent),
        first: bs[0]?.querySelector('.a').textContent, isDefault: bs[0]?.hasAttribute('data-default'),
        minH: Math.min(...bs.map((b) => b.getBoundingClientRect().height)),
        outside: bs.filter((b) => { const x = b.getBoundingClientRect(); return x.left < -0.5 || x.right > innerWidth + 0.5 || x.bottom > innerHeight + 0.5; }).length,
        oneRow: new Set(bs.map((b) => Math.round(b.getBoundingClientRect().top))).size === 1,
        wide: document.documentElement.scrollWidth > innerWidth,
        focusIn: c.contains(document.activeElement),
        title: c.querySelector('.q, .m-q')?.textContent ?? '',
      };
    })()`);
    check(r.primary.join("|") === "Merge" && r.first === "Merge" && r.isDefault, `V0.one-decision ${front}: the default is not the one primary, first ${JSON.stringify(r)}`);
    check(/^Merge #4170/.test(r.head) && !/asked by/.test(r.head) && !/^Merge pull request/.test(r.title), `V0.one-decision ${front}: the head and the title repeat each other ${JSON.stringify(r)}`);
    check(r.outside === 0 && r.oneRow && !r.wide, `V0.one-decision ${front}: the choices leave the screen or wrap ${JSON.stringify(r)}`);
    check(!r.focusIn, `V0.one-decision ${front}: the card took the focus by itself (U26)`);
    if (phone) check(r.minH >= 44, `V0.one-decision phone: a choice is ${r.minH} px tall, under 44`);
    if (!phone) {
      // Enter with the focus elsewhere is not the card's: nothing is answered.
      await send("Input.dispatchKeyEvent", { type: "keyDown", key: "Enter", code: "Enter", text: "\r", windowsVirtualKeyCode: 13 });
      await send("Input.dispatchKeyEvent", { type: "keyUp", key: "Enter", code: "Enter", windowsVirtualKeyCode: 13 });
      await settle();
      check((await evaluate(answers)).length === 0, `V0.one-decision desktop: Enter answered the card without its focus ${JSON.stringify(await evaluate(answers))}`);
      // The owner puts the focus on the card (a click on it); Enter takes the default.
      await evaluate(`(() => { const a = document.activeElement; if (a && a !== document.body) a.blur(); document.querySelector('${card}').focus(); })()`);
      check(await evaluate(`document.activeElement === document.querySelector('${card}')`), "V0.one-decision desktop: the card cannot take the focus");
      await send("Input.dispatchKeyEvent", { type: "keyDown", key: "Enter", code: "Enter", text: "\r", windowsVirtualKeyCode: 13 });
      await send("Input.dispatchKeyEvent", { type: "keyUp", key: "Enter", code: "Enter", windowsVirtualKeyCode: 13 });
      await waitFor(`${answers}.length > 0`, { what: "the answer Enter sent", soft: true });
      const a = await evaluate(answers);
      check(a.length === 1 && a[0].allow === true, `V0.one-decision desktop: Enter on the focused card sent ${JSON.stringify(a)}`);
    }
  } catch (e) {
    failures.push(`V0.one-decision ${front}: ${e.message}`);
  }
  try {
    const url = "?mock=rail&open=t_lasso";
    const ready = phone ? "!!document.querySelector('.m-ask .m-op')" : "!!document.querySelector('.th .ask .op')";
    if (phone) await openScreen({ url, ready }, w, h);
    else await navigate(`${origin}/${url}`, ready);
    const s = await evaluate(`[...document.querySelectorAll('${phone ? ".m-ask .m-op" : ".th .ask .op"}')].filter((b) => b.querySelector('.dec-sugg')).map((b) => b.querySelector('.a').firstChild.textContent)`);
    check(s.join("|") === "Swipe down", `V0.one-decision ${front}: the suggested option is marked on ${JSON.stringify(s)}`);
  } catch (e) {
    failures.push(`V0.one-decision ${front} (suggested): ${e.message}`);
  }
  if (phone) {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  }
});

// V0.merge-brief: the merge card splits what Fyr knows from what the agent says, the same on both fronts. A low risk is
// one line each; a high risk shows its before/after pairs side by side and the named hunk open. Nothing in it takes the
// focus (U26); a press on a picture opens it full screen. Nothing leaves the screen's width.
for (const [front, w, h] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.merge-brief ${front}`, async ({ send, evaluate, navigate, openScreen, waitFor, settle }) => {
  const phone = front === "phone";
  const card = phone ? ".m-ask.dcard" : ".th .ask.dcard";
  const go = async (level) => {
    const url = `?mock=1&open=t_effect&brief=${level}`;
    const ready = `!!document.querySelector('${card} .mb')`;
    if (phone) await openScreen({ url, ready }, w, h);
    else {
      await send("Emulation.setTouchEmulationEnabled", { enabled: false });
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, ready);
    }
  };
  const read = `(() => {
    const c = document.querySelector('${card}');
    const mb = c.querySelector('.mb');
    const row = (q) => { const e = mb.querySelector(q); return e ? { src: e.querySelector('.mb-src')?.textContent, text: e.querySelector('.mb-t')?.textContent ?? '' } : null; };
    const shots = [...mb.querySelectorAll('.mb-shot')].map((b) => b.getBoundingClientRect());
    return {
      depth: mb.dataset.depth,
      known: row('.mb-known'), says: row('.mb-says'), sens: row('.mb-sens'), ran: row('.mb-verified'),
      pairs: [...mb.querySelectorAll('.mb-pair')].map((p) => ({ name: p.querySelector('.mb-pn')?.textContent, n: p.querySelectorAll('.mb-shot').length, tops: new Set([...p.querySelectorAll('.mb-shot')].map((b) => Math.round(b.getBoundingClientRect().top))).size })),
      shotsOut: shots.filter((r) => r.left < -0.5 || r.right > innerWidth + 0.5).length,
      hunkOpen: [...mb.querySelectorAll('.mb-hunk')].map((d) => d.querySelector('.ui-disc-btn')?.getAttribute('aria-expanded') === 'true'),
      hunkLines: mb.querySelectorAll('.mb-diff .a').length,
      happensShown: !!c.querySelector('.eff > .eff-what'),
      wide: document.documentElement.scrollWidth > innerWidth,
      focusIn: c.contains(document.activeElement),
      minRow: Math.min(...[...mb.querySelectorAll('.mb-hunk .ui-disc-btn')].map((e) => e.getBoundingClientRect().height)),
    };
  })()`;
  try {
    await go("low");
    const r = await evaluate(read);
    check(r.depth === "line" && r.known?.src === "Fyr" && /6 files \+148 −31 · UI, tests, code/.test(r.known.text), `V0.merge-brief ${front} low: Fyr's line ${JSON.stringify(r)}`);
    check(r.says?.src === "Agent" && /Search field labels/.test(r.says.text) && /Low risk: strings only/.test(r.says.text) && /ran make test/.test(r.says.text), `V0.merge-brief ${front} low: the agent's one line ${JSON.stringify(r.says)}`);
    check(!r.ran && r.pairs.length === 0 && r.hunkOpen.length === 0 && !r.happensShown, `V0.merge-brief ${front} low: more than one line each ${JSON.stringify(r)}`);
    check(!r.wide && !r.focusIn, `V0.merge-brief ${front} low: wide page or the card took the focus ${JSON.stringify(r)}`);
  } catch (e) {
    failures.push(`V0.merge-brief ${front} low: ${e.message}`);
  }
  try {
    await go("high");
    const r = await evaluate(read);
    check(r.depth === "full" && r.sens?.text.includes("web/src/auth-session.ts"), `V0.merge-brief ${front} high: no sensitive line ${JSON.stringify(r)}`);
    check(JSON.stringify(r.pairs) === JSON.stringify([{ name: "desktop", n: 2, tops: 1 }, { name: "phone", n: 2, tops: 1 }]), `V0.merge-brief ${front} high: before and after are not side by side ${JSON.stringify(r.pairs)}`);
    check(r.shotsOut === 0 && !r.wide, `V0.merge-brief ${front} high: a picture leaves the screen ${JSON.stringify(r)}`);
    check(r.hunkOpen.join() === "true" && r.hunkLines === 3, `V0.merge-brief ${front} high: the named hunk is not open ${JSON.stringify(r)}`);
    check(/High risk/.test(r.says?.text ?? "") && /make test/.test(r.ran?.text ?? ""), `V0.merge-brief ${front} high: risk or what ran ${JSON.stringify(r)}`);
    check(!r.focusIn, `V0.merge-brief ${front} high: the card took the focus by itself (U26)`);
    if (phone) check(r.minRow >= 43.5, `V0.merge-brief phone: a hunk's row is ${r.minRow} px, under 44`);
    // A press on a picture opens the viewer; nothing opened before it.
    check(!(await evaluate(`!!document.querySelector('.pv-full')`)), `V0.merge-brief ${front}: a viewer was open before the press`);
    await evaluate(`document.querySelector('${card} .mb-shot').click()`);
    await waitFor(`!!document.querySelector('.pv-full')`, { what: "the full-screen viewer after a press on a picture", soft: true });
    check(await evaluate(`!!document.querySelector('.pv-full')`), `V0.merge-brief ${front}: a press on a picture did not open it full screen`);
    // V0.merge-brief-compare: a picture of a whole pair opens the compare viewer: five modes, the pairs' tabs, a swipe
    // line by default, a blink that shows the other picture on a press, and a diff that finds the mock's two areas.
    const cmp = await evaluate(`(() => {
      const f = document.querySelector('.cmp-full');
      const modes = [...(f?.querySelectorAll('.cmp-mode') ?? [])];
      return {
        open: !!f, mode: f?.dataset.mode, modes: modes.map((b) => b.textContent).join('|'),
        minH: Math.min(...modes.map((b) => b.getBoundingClientRect().height), ...[...(f?.querySelectorAll('.cmp-pair') ?? [])].map((b) => b.getBoundingClientRect().height)),
        pairs: [...(f?.querySelectorAll('.cmp-pair') ?? [])].map((b) => b.textContent).join('|'),
        handle: !!f?.querySelector('.cmp-handle'),
        wide: document.documentElement.scrollWidth > innerWidth || [...(f?.querySelectorAll('.cmp-tools > *, .vw-bar > *') ?? [])].some((e) => e.getBoundingClientRect().right > innerWidth + 0.5),
      };
    })()`);
    check(cmp.open && cmp.modes === "Side|Swipe|Fade|Blink|Diff" && cmp.pairs === "desktop|phone", `V0.merge-brief-compare ${front}: the compare viewer did not open with its modes and pairs ${JSON.stringify(cmp)}`);
    check(cmp.mode === "swipe" && cmp.handle, `V0.merge-brief-compare ${front}: not the swipe line by default ${JSON.stringify(cmp)}`);
    check(!cmp.wide, `V0.merge-brief-compare ${front}: the viewer's tools leave the screen ${JSON.stringify(cmp)}`);
    if (phone) check(cmp.minH >= 43.5, `V0.merge-brief-compare phone: a mode or pair button is ${cmp.minH} px, under 44`);
    await evaluate(`document.querySelectorAll('.cmp-mode')[3].click()`);
    await settle();
    await evaluate(`document.querySelector('.cmp-auto[aria-pressed=true]')?.click()`);
    await settle();
    const tag0 = await evaluate(`document.querySelector('.cmp-tag.c')?.textContent`);
    await evaluate(`document.querySelector('.cmp-which').click()`);
    await settle();
    const tag1 = await evaluate(`document.querySelector('.cmp-tag.c')?.textContent`);
    check(tag0 && tag1 && tag0 !== tag1, `V0.merge-brief-compare ${front}: a press on the blink did not show the other picture (${tag0} → ${tag1})`);
    await evaluate(`document.querySelectorAll('.cmp-mode')[4].click()`);
    await waitFor(`/changed · 2 areas/.test(document.querySelector('.cmp-sum')?.textContent ?? '')`, { what: "the diff's summary", soft: true });
    const sum = await evaluate(`document.querySelector('.cmp-sum')?.textContent`);
    check(/changed · 2 areas/.test(sum ?? ""), `V0.merge-brief-compare ${front}: the diff did not find the two changed areas: ${sum}`);
    await evaluate(`document.querySelector('[aria-label="Next change"]').click()`);
    await settle();
    const z = await evaluate(`({ scale: Number(document.querySelector('.cmp-stage').dataset.scale), at: document.querySelector('.cmp-at')?.textContent })`);
    check(z.scale > 1 && z.at === "1 / 2", `V0.merge-brief-compare ${front}: Next change did not zoom to the first area ${JSON.stringify(z)}`);
    await evaluate(`document.querySelectorAll('.cmp-mode')[1].click()`); // leave the owner's stored mode as the default
    await settle();
    await send("Input.dispatchKeyEvent", { type: "keyDown", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27 });
    await send("Input.dispatchKeyEvent", { type: "keyUp", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27 });
    await settle();
  } catch (e) {
    failures.push(`V0.merge-brief ${front} high: ${e.message}`);
  }
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
});

// V0.github-merge-recheck: a missingScope merge card on desktop, phone, and the change card's need strip shows Merge on
// GitHub and Check now; clicking Merge on GitHub arms a bounded change.refresh on return (focus / visibilitychange)
// without taking focus (U26), and Check now fires change.refresh immediately without closing or declining the ask.
for (const [front, w, h] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.github-merge-recheck ${front}`, async ({ send, evaluate, navigate, openScreen, waitFor }) => {
  const phone = front === "phone";
  const card = phone ? ".m-ask.dcard" : ".th .ask.dcard";
  const refreshes = `(window.__fyrCommands || []).filter((c) => c.action === 'change.refresh' && c.args?.change === 'c_effect').length`;
  try {
    const url = "?mock=1&open=t_effect&scope=workflow";
    const ready = `!!document.querySelector('${card} .dec-gh') && !!document.querySelector('${card} .dec-check')`;
    if (phone) await openScreen({ url, ready }, w, h);
    else {
      await send("Emulation.setTouchEmulationEnabled", { enabled: false });
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, ready);
    }
    const r = await evaluate(`(() => {
      const c = document.querySelector('${card}');
      const gh = c.querySelector('.dec-gh');
      const chk = c.querySelector('.dec-check');
      const notes = [...c.querySelectorAll('.dec-note')].map((n) => n.textContent || '').join(' ');
      return {
        ghText: gh?.textContent?.trim(),
        chkText: chk?.textContent?.trim(),
        ghH: gh?.getBoundingClientRect().height ?? 0,
        chkH: chk?.getBoundingClientRect().height ?? 0,
        wide: document.documentElement.scrollWidth > innerWidth,
        focusIn: c.contains(document.activeElement),
        notes,
      };
    })()`);
    check(r.ghText === "Merge on GitHub" && r.chkText === "Check now", `V0.github-merge-recheck ${front}: buttons ${JSON.stringify(r)}`);
    check(!r.wide && !r.focusIn, `V0.github-merge-recheck ${front}: overflow or stole focus ${JSON.stringify(r)}`);
    if (phone) {
      check(r.ghH >= 43.5 && r.chkH >= 43.5, `V0.github-merge-recheck phone: touch targets under 44px ${JSON.stringify(r)}`);
      check(/Check now:/.test(r.notes), `V0.github-merge-recheck phone: Check now missing from note ${JSON.stringify(r.notes)}`);
    }
    // Returning before clicking Merge on GitHub does not refresh.
    await evaluate(`window.dispatchEvent(new Event('blur')); window.dispatchEvent(new Event('focus'));`);
    check((await evaluate(refreshes)) === 0, `V0.github-merge-recheck ${front}: refreshed before Merge on GitHub was clicked`);
    // Clicking Merge on GitHub (preventing navigation in test) arms refresh on return without taking focus (U26).
    await evaluate(`(() => {
      const a = document.querySelector('${card} .dec-gh');
      a.addEventListener('click', (e) => e.preventDefault(), { once: true });
      a.click();
      const comp = document.getElementById('composer');
      if (comp) comp.focus();
      window.dispatchEvent(new Event('blur'));
      window.dispatchEvent(new Event('focus'));
      window.dispatchEvent(new Event('focus'));
    })()`);
    await waitFor(`${refreshes} === 1`, { what: "return refresh after Merge on GitHub" });
    if (!phone) {
      check(await evaluate(`document.activeElement === document.getElementById('composer')`), `V0.github-merge-recheck desktop: return refresh stole focus from composer (U26)`);
    }
    // A stray focus after returning without leaving again does not fire another refresh.
    await evaluate(`window.dispatchEvent(new Event('focus'));`);
    check((await evaluate(refreshes)) === 1, `V0.github-merge-recheck ${front}: stray focus without leave double-fired`);
    // Once checkedAt updates, Check now clears its busy state and can be pressed directly.
    await waitFor(`!document.querySelector('${card} .dec-check')?.disabled`, { what: "Check now ready after refresh" });
    await evaluate(`document.querySelector('${card} .dec-check').click()`);
    await waitFor(`${refreshes} === 2`, { what: "Check now refresh" });
    check(await evaluate(`!!document.querySelector('${card} .dec-gh')`), `V0.github-merge-recheck ${front}: Check now closed the ask`);
    // Change card need strip (&tab=changes) shows Merge on GitHub and Check now and dispatches change.refresh.
    const chUrl = "?mock=1&open=t_effect&scope=workflow&tab=changes";
    const chReady = `!!document.querySelector('.chneed .ghm') && !!document.querySelector('.chneed .ghchk')`;
    if (phone) {
      await openScreen({ url: chUrl, ready: `!!document.querySelector('.m-ah')` }, w, h);
      await evaluate(`document.querySelector('.m-ah').click()`);
      await waitFor(chReady, { what: "phone change card need strip" });
    } else {
      await navigate(`${origin}/${chUrl}`, chReady);
    }
    const cr = await evaluate(`(() => {
      const m = document.querySelector('.chneed .ghm');
      const k = document.querySelector('.chneed .ghchk');
      return { m: m?.textContent?.trim(), k: k?.textContent?.trim(), mH: m?.getBoundingClientRect().height ?? 0, kH: k?.getBoundingClientRect().height ?? 0, wide: document.documentElement.scrollWidth > innerWidth };
    })()`);
    check(cr.m === "Merge on GitHub" && cr.k === "Check now" && !cr.wide, `V0.github-merge-recheck ${front} need strip: ${JSON.stringify(cr)}`);
    if (phone) check(cr.mH >= 43.5 && cr.kH >= 43.5, `V0.github-merge-recheck phone need strip: touch targets under 44px ${JSON.stringify(cr)}`);
    await evaluate(`document.querySelector('.chneed .ghchk').click()`);
    await waitFor(`${refreshes} === 1`, { what: "need strip Check now refresh" });
  } catch (e) {
    failures.push(`V0.github-merge-recheck ${front}: ${e.message}`);
  }
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
});

// V0.merged-card-goes: the PR of a merge card merges on GitHub. Coming back reads it, once; the card says that it no
// longer waits, in its place and without its Merge, takes no focus, and goes with Close; a press that came too late ends
// the same way with no error; the Round's card says why.
for (const [front, w, h] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.merged-card-goes ${front}`, async ({ send, evaluate, navigate, openScreen, waitFor }) => {
  const phone = front === "phone";
  const card = phone ? ".m-ask.dcard" : ".th .ask.dcard";
  const refreshes = `(window.__fyrCommands || []).filter((c) => c.action === 'change.refresh' && c.args?.change === 'c_effect').length`;
  const open = async (url, ready) => {
    if (phone) return openScreen({ url, ready }, w, h);
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/${url}`, ready);
  };
  const merge = `[...document.querySelectorAll('${card} button')].find((b) => /^Merge/.test(b.textContent.trim()))`;
  const back = async () => {
    await evaluate(`window.dispatchEvent(new Event('blur'))`);
    await new Promise((r) => setTimeout(r, 1700)); // the least time away that counts (AWAY_MIN_MS)
    await evaluate(`window.dispatchEvent(new Event('focus')); document.dispatchEvent(new Event('visibilitychange'));`);
  };
  try {
    for (const [how, says] of [["merged", "#4170 is already merged on GitHub."], ["closed", "#4170 was closed on GitHub. There is nothing to merge."]]) {
      await open(`?mock=1&open=t_effect&elsewhere=${how}`, `!!${merge}`);
      check((await evaluate(refreshes)) === 0, `V0.merged-card-goes ${front}: read a PR the host just read`);
      await evaluate(`document.getElementById('composer')?.focus()`);
      const had = await evaluate(`document.activeElement?.id ?? ''`);
      await back();
      await waitFor(`!!document.querySelector('.gonecard')`, { what: "the card that no longer waits" });
      const r = await evaluate(`(() => { const c = document.querySelector('.gonecard'); return { text: c.textContent, merge: !!${merge}, focus: document.activeElement?.id ?? '', n: ${refreshes}, wide: document.documentElement.scrollWidth > innerWidth }; })()`);
      check(r.text.includes(says) && r.text.includes("no longer waits") && !r.merge && !r.wide, `V0.merged-card-goes ${front} ${how}: ${JSON.stringify(r)}`);
      check(r.focus === had, `V0.merged-card-goes ${front}: the card took the focus ${JSON.stringify(r)}`);
      check(r.n === 1, `V0.merged-card-goes ${front}: ${r.n} reads for one return`);
      await evaluate(`[...document.querySelectorAll('.gonecard button')].find((b) => b.textContent.trim() === 'Close').click()`);
      await waitFor(`!document.querySelector('.gonecard')`, { what: "Close" });
    }
    // A merge card that comes on screen with an old read is read at once, with no return.
    await open("?mock=1&open=t_effect&elsewhere=seen", "!!document.querySelector('.gonecard')");
    await open(`?mock=1&open=t_effect&elsewhere=press`, `!!${merge}`);
    await evaluate(`${merge}.click()`);
    await waitFor(`!!document.querySelector('.gonecard') && document.body.textContent.includes('#4170 is already merged on GitHub.')`, { what: "a late press" });
    check(!(await evaluate(`document.body.textContent.includes('Nothing to answer')`)), `V0.merged-card-goes ${front}: a late press showed the host's refusal`);
    await open(`?mock=1&calm=1&merges=1&elsewhere=merged&round`, `!!document.querySelector('.rd-in .dcard')`);
    await back();
    await waitFor(`/#4170 is already merged on GitHub/.test(document.querySelector('.rd-gone')?.textContent ?? '')`, { what: "the Round's reason" });
  } catch (e) {
    failures.push(`V0.merged-card-goes ${front}: ${e.message}`);
  }
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
});

// V0.dialogs-review, round 3: what its review found by running, kept from coming back. A held Enter that opened the
// Merge dialog does not merge (real key events: the repeat is the browser's); a phone page reloaded over a layer has
// no history entry that a Back spends on nothing; the New project step's own buttons are in view above the phone's
// bottom bar; Hand over to an offline host says why once.
section('V0.dialogs-review round 3', async (h) => {
  const { send, evaluate, waitFor, settle, navigate, tapCenter, openScreen } = h;
  const merges = `(window.__fyrCommands || []).filter((c) => c.action === 'pr.merge').length`;
  const enterDown = (autoRepeat) => send("Input.dispatchKeyEvent", { type: "keyDown", key: "Enter", code: "Enter", text: "\r", windowsVirtualKeyCode: 13, autoRepeat });
  try {
    await navigate(`${origin}/?mock=1&open=t_effect&tab=pr`, PR_MERGE_READY);
    await evaluate(`document.querySelector('.prv-merge').focus()`);
    await enterDown(false);
    await waitFor(`!!document.querySelector('.dlg .df .btn.p')`, { what: "the Merge dialog after Enter on Merge…" });
    await settle();
    check(await evaluate(`document.activeElement === document.querySelector('.dlg .df .btn.p')`), "round 3 held Enter: the plain Merge dialog does not start on its primary button");
    for (let i = 0; i < 3; i++) await enterDown(true); // the key is still down: the browser repeats it
    await settle();
    const held = await evaluate(`({ merges: ${merges}, open: !!document.querySelector('.dlg .df .btn.p') })`);
    check(held.merges === 0 && held.open, `round 3 held Enter: the Enter that opened the Merge dialog merged, or closed it ${JSON.stringify(held)}`);
    await send("Input.dispatchKeyEvent", { type: "keyUp", key: "Enter", code: "Enter", windowsVirtualKeyCode: 13 });
    // A new press is an answer.
    await enterDown(false);
    await send("Input.dispatchKeyEvent", { type: "keyUp", key: "Enter", code: "Enter", windowsVirtualKeyCode: 13 });
    await waitFor(`${merges} > 0`, { what: "the merge after a new Enter", soft: true });
    check((await evaluate(merges)) === 1, `round 3 held Enter: a new Enter in the Merge dialog sent ${await evaluate(merges)} merges, not one`);
  } catch (e) {
    failures.push(`round 3 desktop: ${e.message}`);
  }
  try {
    // New thread with its project picker BottomSheet open is on the sheet's history entry; a reload there must leave
    // one Back to the inbox, not one that changes nothing first.
    await openScreen({ url: `?mock=1&new`, ready: "!!document.querySelector('.m-new .m-ppick')" }, 390, 844);
    await tapCenter(".m-new .m-ppick", "!!document.querySelector('.m-psheet .plist') && history.state?.backLayer === 1");
    await evaluate(`window.__beforeReload = true`);
    await send("Page.reload", {});
    await waitFor(`!window.__beforeReload && document.readyState === 'complete' && !!document.querySelector('.m-new .m-ppick') && !document.querySelector('.m-psheet')`, { what: "New thread after the reload, its list closed" });
    await waitFor(`!history.state?.backLayer`, { what: "the reloaded page off the layer's entry" });
    await settle();
    await evaluate(`history.back()`);
    await waitFor(`!document.querySelector('.m-new')`, { what: "the inbox after one Back", soft: true, timeout: 3000 });
    const after = await evaluate(`({ newThread: !!document.querySelector('.m-new'), search: location.search })`);
    check(!after.newThread && !/[?&]new\b/.test(after.search), `round 3 reload over a layer: the first Back did not leave New thread ${JSON.stringify(after)}`);

    // Decision 0049 (Pillar 5.2): New project step opens inside the BottomSheet with Back and Create project (no competing submit button).
    await openScreen({ url: `?mock=1&hosts=2&new`, ready: "!!document.querySelector('.m-new .m-ppick')" }, 390, 844);
    await tapCenter(".m-new .m-ppick", "!!document.querySelector('.m-psheet .pli.new')");
    await tapCenter(".m-psheet .pli.new", "!!document.querySelector('.m-psheet .pform input')");
    await settle();
    const step = await evaluate(`(() => { const sh = document.querySelector('.m-psheet').getBoundingClientRect(); return [...document.querySelectorAll('.m-psheet .pform button')].filter((b) => /^(Back|Create project)$/.test(b.textContent.trim())).map((b) => { const r = b.getBoundingClientRect(); return { text: b.textContent.trim(), top: Math.round(r.top), bottom: Math.round(r.bottom), seen: r.top >= sh.top - 0.5 && r.bottom <= Math.min(innerHeight, sh.bottom) + 0.5 }; }); })()`);
    check(step.length === 2 && step.every((b) => b.seen), `round 3 New project step phone: its own buttons are not whole in the sheet ${JSON.stringify(step)}`);

    // A move to an offline host: the reason once (under Host), and the buttons as wide as the sheet.
    await openScreen({ url: `?mock=1&hosts=2&open=t_effect`, sheet: "handover" }, 390, 844);
    await evaluate(`[...document.querySelectorAll('.m-sheet .hostf .htab')].find((b) => /host-b/.test(b.textContent)).click()`);
    await waitFor(`/offline/.test(document.querySelector('.m-sheet .ho-b')?.textContent ?? '')`, { what: "the offline host's note" });
    await settle();
    const ho = await evaluate(`(() => { const sh = document.querySelector('.m-sheet'), df = sh.querySelector('.df'); const r = df.getBoundingClientRect(); return { times: sh.textContent.split('is offline').length - 1, foot: [...df.children].map((x) => x.textContent.trim()), off: df.querySelector('.btn.p').disabled, inView: r.bottom <= innerHeight + 0.5 }; })()`);
    check(ho.times === 1 && JSON.stringify(ho.foot) === '["Cancel","Move"]' && ho.off && ho.inView, `round 3 Hand over phone: an offline host's reason does not stand once above two buttons ${JSON.stringify(ho)}`);
  } catch (e) {
    failures.push(`round 3 phone: ${e.message}`);
  }
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
});

// V0.108: Regenerate title is in the thread's ⋯ menu on the desktop and in the thread's ⋯ sheet on the phone, the same
// control on both; a press names the thread from its conversation (the mock answers at once).
section('V0.108', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
const REGEN = "Title written from the conversation";
let regenId = "";
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('#sec-working .sec')");
  await evaluate(`document.querySelector('#sec-working .sec')?.click()`);
  await waitFor("!!document.querySelector('#sec-working [data-id]')", { what: "Moving rows" });
  regenId = await evaluate(`document.querySelector('#sec-working [data-id]').dataset.id`);
  await navigate(`${origin}/?mock=rail&open=${regenId}`, "!!document.querySelector('.th .tmenu-b')");
  await evaluate(`document.querySelector('.th .tmenu-b').click()`);
  await waitFor(`!!document.querySelector('.tmenu-l [role=menuitem]')`);
  await evaluate(`[...document.querySelectorAll('.tmenu-l [role=menuitem]')].find(b => b.querySelector('.ell')?.textContent === 'More…')?.click()`);
  await waitFor(`[...document.querySelectorAll('.tmenu-l [role=menuitem] .ell')].some(x => x.textContent === 'Regenerate title')`, { what: "Regenerate title in More…" });
  const has = await evaluate(`[...document.querySelectorAll('.tmenu-l [role=menuitem] .ell')].some(x => x.textContent === 'Regenerate title')`);
  check(has, "V0.108 title: the thread's ⋯ menu has no Regenerate title");
  if (process.env.FYR_SHOTS) writeFileSync(join(process.env.FYR_SHOTS, "regen-desktop.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
  await evaluate(`[...document.querySelectorAll('.tmenu-l [role=menuitem]')].find(b => b.querySelector('.ell')?.textContent === 'Regenerate title')?.click()`);
  await waitFor(`document.querySelector('.th .tt')?.textContent === ${JSON.stringify(REGEN)}`, { soft: true });
  check(await evaluate(`document.querySelector('.th .tt')?.textContent === ${JSON.stringify(REGEN)}`), "V0.108 title: the desktop press did not rename the thread");
} catch (e) {
  failures.push(`V0.108 title desktop: ${e.message}`);
}
try {
  await openScreen({ url: `?mock=rail&open=${regenId}` }, 390, 844);
  await tapCenter(".m-tr1 .b44:last-child", "!!document.querySelector('.m-sheet .m-mi')");
  await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.querySelector('.ell')?.firstChild?.textContent === 'More…')?.click()`);
  await waitFor(`[...document.querySelectorAll('.m-sheet .m-mi')].some(b => b.querySelector('.ell')?.firstChild?.textContent === 'Regenerate title')`, { what: "Regenerate title in phone More…" });
  const has = await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi')].some(b => b.querySelector('.ell')?.firstChild?.textContent === 'Regenerate title')`);
  check(has, "V0.108 title phone: the thread sheet has no Regenerate title");
  if (process.env.FYR_SHOTS) writeFileSync(join(process.env.FYR_SHOTS, "regen-phone.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
  await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi')].find(b => b.querySelector('.ell')?.firstChild?.textContent === 'Regenerate title')?.click()`);
  await waitFor(`document.querySelector('.m-tt')?.textContent === ${JSON.stringify(REGEN)}`, { soft: true });
  check(await evaluate(`document.querySelector('.m-tt')?.textContent === ${JSON.stringify(REGEN)}`), "V0.108 title phone: the press did not rename the thread");
} catch (e) {
  failures.push(`V0.108 title phone: ${e.message}`);
}
});

// SPEC 0.5 V0.30, V0.55: from the keyboard, the project chip opens the picker; ArrowDown reaches New project from this
// thread, Enter opens the one step prefilled with the thread's folder, Enter makes the project and files the thread; p
// and the arrows then unfile it with No project.
section('V0.30, V0.55', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  // V0.quiet-header: the project is a row of the details the header's line opens; both are reached from the keyboard
  await navigate(`${origin}/?mock=1&open=t_s4`, "!!document.querySelector('.thh .tdc')");
  check(!(await evaluate(`!!document.querySelector('.thh .chip.mkp')`)), "V0.55 desktop: the Make project chip still shows");
  await evaluate(`document.querySelector('.thh .tdc')?.focus()`);
  await key("Enter");
  await waitFor(`!!document.querySelector('.lcpop .tdpj .tdlink')`, { what: "the details" });
  await evaluate(`document.querySelector('.lcpop .tdpj .tdlink')?.focus()`);
  await key("Enter");
  await waitFor(`!!document.querySelector('.dlg .plist')`, { soft: true });
  await key("ArrowDown");
  const a = await evaluate(`({ dlg: !!document.querySelector('.dlg .plist'), focused: document.activeElement?.classList.contains('new') ? document.activeElement.textContent : '' })`);
  check(a.dlg && /New project from this thread/.test(a.focused), `V0.30 desktop: the project chip does not open the picker with New project from this thread first ("${a.focused}")`);
  await key("Enter");
  const b = await evaluate(`({ name: document.activeElement?.value ?? '', folder: document.querySelector('.dlg .pform .pfolder .ell')?.textContent ?? '', button: document.querySelector('.dlg .pform .btn.p')?.textContent ?? '' })`);
  check(b.name === "lasso-app" && b.folder === "~/src/lasso-app" && /Create and file this thread/.test(b.button), `V0.30 desktop: the step is not prefilled and focused (${JSON.stringify(b)})`);
  await key("Enter");
  await waitFor(`!document.querySelector('.dlg') && /lasso-app/.test(document.querySelector('.thh .tdc')?.textContent ?? '')`, { soft: true });
  const c = await evaluate(`({ dlg: !!document.querySelector('.dlg'), chip: document.querySelector('.thh .tdc')?.textContent ?? '' })`);
  check(!c.dlg && /lasso-app/.test(c.chip), `V0.30 desktop: Enter does not make the project and file the thread (${JSON.stringify(c)})`);
  await evaluate(`document.activeElement?.blur()`);
  await send("Input.dispatchKeyEvent", { type: "keyDown", key: "p", code: "KeyP", text: "p", windowsVirtualKeyCode: 80 });
  await send("Input.dispatchKeyEvent", { type: "keyUp", key: "p", code: "KeyP" });
  await waitFor(`!!document.querySelector('.dlg .plist')`, { soft: true });
  await settle();
  await key("ArrowDown");
  await key("ArrowDown");
  const f = await evaluate(`document.activeElement?.textContent ?? ''`);
  check(/^No project/.test(f), `V0.30 desktop: the second row is not No project ("${f}")`);
  await key("Enter");
  await waitFor(`!document.querySelector('.dlg')`, { soft: true });
  await evaluate(`document.querySelector('.thh .tdc')?.click()`);
  // The dialog closes on the command's reply; the thread with its new project comes after it, on the stream.
  await waitFor(`document.querySelector('.lcpop .tdpj .tdlink > span')?.textContent === 'No project'`, { soft: true });
  const u = await evaluate(`({ dlg: !!document.querySelector('.dlg'), chip: document.querySelector('.lcpop .tdpj .tdlink > span')?.textContent ?? '' })`);
  check(!u.dlg && u.chip === "No project", `V0.30 desktop: No project does not unfile the thread (${JSON.stringify(u)})`);
} catch (e) {
  failures.push(`V0.30 desktop: ${e.message}`);
}
});

// SPEC 0.5 V0.37: on the desktop, a press in the live view posts a message from the view, shown as a chip.
// The view's sandboxed frame runs out of process, so the click goes through its own CDP session.
section('V0.37', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Target.setAutoAttach", { autoAttach: true, waitForDebuggerOnStart: false, flatten: true });
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  attached.length = 0;
  await navigate(`${origin}/?mock=1&open=t_view`, "!!document.querySelector('.th .lv-f')");
  await waitFor(`(document.querySelector('.th .lv-f')?.getBoundingClientRect().height ?? 0) > 120`, { soft: true });
  const v = await evaluate(`(() => { const f = document.querySelector('.th .lv-f'); return f ? { h: f.getBoundingClientRect().height, stamp: document.querySelector('.th .lv-s')?.textContent ?? '' } : null; })()`);
  check(!!v && v.h > 120 && /updated 12 min ago/.test(v.stamp), `V0.37 desktop: the live view is missing, not sized by its page, or has no stamp (${JSON.stringify(v)})`);
  const frame = await poll(() => attached.filter((a) => a.targetInfo.type === "iframe").pop(), { soft: true });
  check(!!frame, "V0.37 desktop: no frame target for the live view");
  if (frame) {
    await waitIn(frame.sessionId, `!!document.querySelector('[data-send="Open the PR"]')`, { soft: true });
    const r = await send("Runtime.evaluate", { expression: `(() => { const b = document.querySelector('[data-send="Open the PR"]'); if (!b) return false; b.click(); return true; })()`, returnByValue: true }, frame.sessionId);
    check(r.result?.result?.value === true, `V0.37 desktop: no "Open the PR" button in the view (${JSON.stringify(r.result ?? r.error)})`);
    // V0.37: the pressed button says what happened, inside the view (for 1.8 s).
    const fb = await waitIn(frame.sessionId, `document.querySelector('[data-send="Open the PR"]')?.getAttribute('data-fyr') === 'sent' ? 'sent' : ''`, { soft: true });
    check(fb === "sent", `V0.37 desktop: the pressed button gives no Sent feedback (${JSON.stringify(fb)})`);
    // The message chip is in the Conversation tab; the thread opened on View.
    await evaluate(`[...document.querySelectorAll('.th [role=tab]')].find((x) => x.textContent.trim() === 'Conversation')?.click()`);
    await waitFor(`[...document.querySelectorAll('.th .vchip')].some((c) => /Open the PR/.test(c.textContent))`, { soft: true });
    const chips = await evaluate(`[...document.querySelectorAll('.th .vchip')].map((c) => c.textContent)`);
    check(chips.some((c) => /Open the PR/.test(c)), `V0.37 desktop: the press did not post a message from the view (chips ${JSON.stringify(chips)})`);
  }
  // A message from another window is ignored: the top page posts a press as if it were the view. Nothing
  // changes when it is ignored, so this waits as long as a real press takes to show: the mock posts it after
  // 20 ms, the press above showed its chip within a settle.
  await evaluate(`window.postMessage({ jsonrpc: "2.0", id: 1, method: "ui/message", params: { role: "user", content: [{ type: "text", text: "forged" }] } }, "*")`);
  await sleep(400); // a fixed wait on purpose: nothing changes when the message is ignored, so it gives a wrongly accepted one time to show
  await settle();
  const forged = await evaluate(`[...document.querySelectorAll('.th .vchip')].some((c) => /forged/.test(c.textContent))`);
  check(!forged, "V0.37 desktop: a message from outside the view's frame was sent");
  await send("Target.setAutoAttach", { autoAttach: false, waitForDebuggerOnStart: false, flatten: true });
} catch (e) {
  failures.push(`V0.37 desktop: ${e.message}`);
}
});

// SPEC 0.5 V0.47: previews run real pages. A WebGL canvas draws inside the sandboxed frame, and a folder preview
// loads its own script, module, JSON and image by relative URL while the rest of the host stays closed to it.
section('V0.47', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Target.setAutoAttach", { autoAttach: true, waitForDebuggerOnStart: false, flatten: true });
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  attached.length = 0;
  await navigate(`${origin}/?mock=1&open=t_w3`, "!!document.querySelector('.th .pv.html')");
  await evaluate(`(() => { const f = [...document.querySelectorAll('.th .pv.html')].pop(); f?.scrollIntoView({ block: "end" }); return !!f; })()`);
  const CARDS = `[...document.querySelectorAll('.th .pv.html')].map((f) => { const i = f.querySelector('iframe'); return { t: f.querySelector('.pv-t')?.textContent ?? '', w: Math.round(i.getBoundingClientRect().width), h: Math.round(i.getBoundingClientRect().height), allow: i.getAttribute('allow') ?? '', fs: !!f.querySelector('.pv-fs') }; })`;
  // The folder preview reports its height once its page has loaded.
  await waitFor(`${CARDS}.some((c) => c.t === "Folder preview" && c.h === 300)`, { soft: true });
  await settle();
  const cards = await evaluate(CARDS);
  const glCard = cards.find((c) => c.t === "WebGL triangle");
  const siteCard = cards.find((c) => c.t === "Folder preview");
  check(!!glCard && Math.abs(glCard.h - Math.round((glCard.w * 10) / 16)) <= 1, `V0.47 desktop: the WebGL card is not 16:10 of its width (${JSON.stringify(glCard)})`);
  check(!!siteCard && siteCard.h === 300, `V0.47 desktop: the folder preview is not as tall as its page reported (${JSON.stringify(siteCard)})`);
  check(cards.every((c) => /fullscreen/.test(c.allow) && /xr-spatial-tracking/.test(c.allow) && c.fs), `V0.47 desktop: a frame lacks allow="fullscreen; xr-spatial-tracking" or the Full screen button (${JSON.stringify(cards)})`);
  // A frame target is attached before it navigates; its URL comes from the current target list.
  let live = [];
  const urlOf = (a) => live.find((x) => x.targetId === a.targetInfo.targetId)?.url ?? a.targetInfo.url;
  const frameOf = (re) => attached.filter((a) => a.targetInfo.type === "iframe" && re.test(urlOf(a))).pop();
  const previewFrames = async () => {
    live = (await send("Target.getTargets")).result?.targetInfos ?? [];
    const gl = frameOf(/^data:text\/html.*webgl/), st = frameOf(/\/api\/previews\/pv_site\//);
    return gl && st ? { gl, st } : null;
  };
  const found = (await poll(previewFrames, { soft: true })) ?? {};
  const { gl, st } = found;
  check(!!gl && !!st, `V0.47 desktop: no frame target for the WebGL or the folder preview (${attached.map((a) => urlOf(a).slice(0, 40)).join(" | ")})`);
  if (gl) {
    const v = await waitIn(gl.sessionId, `document.body.dataset.gl ?? ''`, { soft: true });
    check(v === "ok", `V0.47 desktop: the WebGL triangle did not draw in the sandbox (${v})`);
  }
  if (st) {
    // The page sets each data attribute when its load or its blocked request has finished.
    const SITE = `({ js: document.body.dataset.js, fetch: document.body.dataset.fetch, api: document.body.dataset.api, img: document.getElementById('dot')?.naturalWidth ?? 0, blocked: document.body.dataset.blocked ?? '', origin: String(self.origin) })`;
    await waitIn(st.sessionId, `(() => { const v = ${SITE}; return v.js && v.fetch && v.api && v.img > 0 && v.blocked; })()`, { soft: true });
    const v = await waitIn(st.sessionId, SITE);
    check(v?.js === "1" && v?.fetch === "ok" && v?.img > 0, `V0.47 desktop: the folder preview did not load its own files (${JSON.stringify(v)})`);
    check(v?.api === "closed" && /\/api\/state/.test(v?.blocked ?? "") && v?.origin === "null", `V0.47 desktop: the folder preview reached the host outside its folder or has an origin (${JSON.stringify(v)})`);
  }
  await send("Target.setAutoAttach", { autoAttach: false, waitForDebuggerOnStart: false, flatten: true });
} catch (e) {
  failures.push(`V0.50 desktop: ${e.message}`);
}
});

// V0.38: never block the main thread. While a burst of 300 thread updates and 300 messages streams in (3 s), the page
// does its work in few, small units, and the last message shows. V0.longtask-work: this is measured as work, not as
// wall time. A long-task budget also measures how busy the machine is (a descheduled thread makes any task long), so
// it failed under load on plain main. The two guards below count units and do not move with the load:
//  (1) store flushes: stream messages are applied together once per frame, so the flushes never outnumber the
//      animation frames drawn in the same window (an unbatched client flushes once per message: 600, over 180 frames);
//  (2) markdown parses: a message's markdown renders once, so the parses stay within 1.25 times the flushes plus 2
//      (a client that parses again on each render doubles them).
// The long tasks seen are printed for the log and are not a verdict.
section('V0.38', async (h) => {
  const { send, evaluate, navigate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail&open=t_mapperf`, "!!document.querySelector('.th .md') && typeof window.__fyrBurst === 'function'");
  await send("Emulation.setCPUThrottlingRate", { rate: 4 });
  const burst = await evaluate(`new Promise((done) => {
    const long = [];
    const po = new PerformanceObserver((l) => { for (const e of l.getEntries()) long.push(Math.round(e.duration)); });
    po.observe({ type: "longtask", buffered: false });
    const w0 = { ...(window.__fyrWork ?? {}) };
    let frames = 0, running = true;
    const tick = () => { if (running) { frames++; requestAnimationFrame(tick); } };
    requestAnimationFrame(tick);
    window.__fyrBurst("t_mapperf", 300);
    const t0 = performance.now();
    const end = (shown) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(() => {
      running = false;
      for (const e of po.takeRecords()) long.push(Math.round(e.duration));
      po.disconnect();
      const w = window.__fyrWork ?? {};
      done({ long, shown, frames, flushes: (w.flushes ?? 0) - (w0.flushes ?? 0), parses: (w.mdParses ?? 0) - (w0.mdParses ?? 0) });
    }, 0)));
    const poll = () => {
      const all = document.querySelectorAll('.th .md');
      if (/Burst message 300/.test(all[all.length - 1]?.textContent ?? '')) end(true);
      else if (performance.now() - t0 > 60000) end(false);
      else setTimeout(poll, 100);
    };
    setTimeout(poll, 100);
  })`);
  await send("Emulation.setCPUThrottlingRate", { rate: 1 });
  const last = (await evaluate(`[...document.querySelectorAll('.th .md')].map((x) => x.textContent).filter((t) => /Burst message/.test(t)).pop() ?? ''`)) ?? "";
  console.log(`V0.38: ${burst.flushes} flushes in ${burst.frames} frames, ${burst.parses} markdown parses; ${burst.long.length} long tasks (${burst.long.slice(0, 8).join(", ")} ms), informational`);
  check(burst.flushes > 0, `V0.38 work: no store flush was counted (${burst.flushes}); the counter is not wired`);
  check(burst.flushes <= burst.frames + 1, `V0.38 work: ${burst.flushes} store flushes in ${burst.frames} animation frames; messages must be applied together, once per frame`);
  // Each message is parsed at most once. Since V0.runs-fold the run's earlier messages fold, so only the newest of each
  // flush is drawn; without the memo, or with every message drawn on every flush, the count is a multiple of 300.
  // The slack is a quarter of the flushes and 2, for the newest message parsed again as it turns from outcome to step.
  const parseMax = 300 + Math.ceil(burst.flushes * 0.25) + 2;
  check(burst.parses <= parseMax, `V0.38 work: ${burst.parses} markdown parses over ${burst.flushes} flushes (at most ${parseMax}); a message's markdown must render once`);
  check(/Burst message 300/.test(last), `V0.38 main thread: the last burst message is not shown ("${last.slice(0, 60)}")`);
} catch (e) {
  await send("Emulation.setCPUThrottlingRate", { rate: 1 });
  failures.push(`V0.38 main thread: ${e.message}`);
}
});

// V0.40: in a narrow desktop window the thread list starts hidden; \\ shows it, and the thread keeps its room.
section('V0.40', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 900, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail&open=t_triage`, "!!document.querySelector('.th')");
  const a = await evaluate(`({ list: !!document.querySelector('.ib') && getComputedStyle(document.querySelector('.ib')).display !== 'none', th: Math.round(document.querySelector('.th')?.getBoundingClientRect().width ?? 0) })`);
  check(!a.list && a.th > 700, `V0.40 list: a narrow window does not start with the list hidden (list ${a.list}, thread ${a.th} px)`);
  await evaluate(`document.activeElement?.blur(); true`);
  await send("Input.dispatchKeyEvent", { type: "keyDown", key: "\\", code: "Backslash", text: "\\" });
  await send("Input.dispatchKeyEvent", { type: "keyUp", key: "\\", code: "Backslash" });
  const b = await waitFor(`!!document.querySelector('.ib') && getComputedStyle(document.querySelector('.ib')).display !== 'none'`, { soft: true });
  check(b, "V0.40 list: the \\ key does not show the list");
  await evaluate(`try { localStorage.removeItem("fyr.list") } catch {} true`);
} catch (e) {
  failures.push(`V0.40 list: ${e.message}`);
}
});

// V0.32: a screen change on the phone is quick, transition included (found live: open and Back
// took 4 s each, because the transition's update waited for a frame that a transition never draws).
// Budget on a quiet machine: 800 ms each, scaled by the calibration factor (#50).
section('V0.32', { timed: true }, async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 3, mobile: true });
  await send("Emulation.setTouchEmulationEnabled", { enabled: true });
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.m-app .m-mv')");
  const inVT = `(() => { try { return document.documentElement.matches(':active-view-transition'); } catch { return false; } })()`;
  const tapAndWait = async (sel, cond) => {
    const c = await evaluate(`(() => { const r = document.querySelector(${JSON.stringify(sel)})?.getBoundingClientRect(); return r ? { x: r.left + r.width / 2, y: r.top + r.height / 2 } : null; })()`);
    if (!c) return -1;
    const t0 = Date.now();
    await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: c.x, y: c.y }] });
    await send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    await evaluate(`new Promise((ok) => { const t0 = performance.now(); const tick = () => { if ((${cond}) && !${inVT}) ok(); else if (performance.now() - t0 > 6000) ok(); else requestAnimationFrame(tick); }; requestAnimationFrame(tick); })`);
    return Date.now() - t0;
  };
  let miss = [];
  for (let attempt = 1; attempt <= (TIMING ? TIMED_ATTEMPTS : 1); attempt++) {
    const before = TIMING ? await calibrate(1) : [];
    const open = await tapAndWait(".m-app .m-mv", "!!document.querySelector('.m-tth')");
    await settle();
    const back = await tapAndWait(".m-tth .b44", "!document.querySelector('.m-tth')");
    if (!TIMING) break;
    await settle();
    const f = speedFactor(1, `V0.32 attempt ${attempt}`, [...before, ...(await calibrate(1))]);
    const maxNav = Math.round(800 * f);
    miss = [];
    if (!(open >= 0 && open < maxNav)) miss.push(`V0.32 phone: opening a thread took ${open} ms, over the budget of ${maxNav} ms (factor ${f.toFixed(2)}), ${attempt} of ${TIMED_ATTEMPTS} attempts`);
    if (!(back >= 0 && back < maxNav)) miss.push(`V0.32 phone: Back to the list took ${back} ms, over the budget of ${maxNav} ms (factor ${f.toFixed(2)}), ${attempt} of ${TIMED_ATTEMPTS} attempts`);
    console.log(`V0.32 attempt ${attempt}: open ${open} ms, Back ${back} ms; budget ${maxNav} ms each (800 ms × ${f.toFixed(2)}): ${miss.length ? "over" : "within"}`);
    if (!miss.length) break;
  }
  timed(!miss[0], miss[0]);
  timed(!miss[1], miss[1]);
} catch (e) {
  failures.push(`V0.32 phone navigation: ${e.message}`);
}
});

// U15: the desktop question card always shows a button that says how to finish.
section('U15', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=1&open=t_ask`, "!!document.querySelector('.th .ask .askf .btn')");
  const BTN = `(() => { const b = document.querySelector('.th .ask .askf .btn'); return b ? { text: b.textContent.replace('↵', '').trim(), disabled: b.disabled } : null; })()`;
  const btn = () => evaluate(BTN);
  const a = await btn();
  check(!!a && a.text === "Pick an answer" && a.disabled, `U15 desktop: the card does not start with a disabled "Pick an answer" (${JSON.stringify(a)})`);
  await evaluate(`document.querySelectorAll('.th .ask .grid4 .op')[0]?.click()`);
  await settle();
  await evaluate(`document.querySelectorAll('.th .ask .grid4 .op')[0]?.click()`);
  await waitFor(`/^Send 2 answers$/.test(${BTN}?.text ?? '')`, { soft: true });
  const b = await btn();
  check(!!b && /^Send 2 answers$/.test(b.text) && !b.disabled, `U15 desktop: after both answers the button is not "Send 2 answers" (${JSON.stringify(b)})`);
  await evaluate(`document.querySelector('.th .ask .askf .btn')?.click()`);
  const gone = await waitFor(`!document.querySelector('.th .ask .askf')`, { soft: true });
  check(gone, "U15 desktop: the card stays after Send");
} catch (e) {
  failures.push(`U15 desktop: ${e.message}`);
}
});

// V0.ask-option-hover: an option of the desktop's question card keeps its hover with the mouse on its bottom edge in a
// skin that lifts it, and resting on an option whose text is cut shows the whole text as a card; a whole one shows none.
section('V0.ask-option-hover', async (h) => {
  const { send, evaluate, waitFor, settle, navigate, shot } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=1&open=t_ask`, "!!document.querySelector('.th .ask .grid4 .op')");
  // the harness reduces motion, which takes the lift away; this section needs it
  await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "no-preference" }] });
  await evaluate(`document.documentElement.setAttribute('data-skin', 'ceramic')`);
  const box = (i) => evaluate(`(() => { const r = document.querySelectorAll('.th .ask .grid4 .op')[${i}].getBoundingClientRect(); return { x: r.left + r.width / 2, top: r.top, bottom: r.bottom }; })()`);
  const lift = await evaluate(`getComputedStyle(document.querySelector('.th .ask .op')).getPropertyValue('--ui-hover-y').trim()`);
  check(lift === "-1.5px", `V0.ask-option-hover: the test skin does not lift the options (${lift})`);
  // the mouse on the last half pixel of the first option, under where the lifted option ends
  const b0 = await box(0);
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: b0.x, y: b0.bottom - 0.5 });
  await settle();
  const seen = [];
  // a hand never rests still: the mouse moves along the edge, and each move makes the browser test the hover again
  for (let k = 0; k < 8; k++) {
    await new Promise((r) => setTimeout(r, 60)); // samples across the lift's 180 ms transition, on purpose
    await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: b0.x + k + 1, y: b0.bottom - 0.5 });
    seen.push(await evaluate(`document.querySelectorAll('.th .ask .grid4 .op')[0].matches(':hover')`));
  }
  check(seen.every(Boolean), `V0.ask-option-hover: the option lost its hover at its bottom edge (${JSON.stringify(seen)})`);
  // the long option (the mock's third) is cut: its card shows the whole label and description
  const cut = await evaluate(`[...document.querySelectorAll('.th .ask .grid4 .op')].findIndex((b) => /^Keep both gestures/.test(b.querySelector('.a').textContent))`);
  const b2 = await box(cut);
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: b2.x, y: (b2.top + b2.bottom) / 2 });
  await waitFor(`!!document.querySelector('.lcpop')`, { what: "the option's hover card" });
  const card = await evaluate(`document.querySelector('.lcpop').innerText`);
  await shot("ask-option-hover-desktop.png");
  check(/small phones/.test(card) && /width breakpoint to keep in sync with the CSS/.test(card), `V0.ask-option-hover: the card does not hold the whole option (${JSON.stringify(card)})`);
  check(await evaluate(`!document.querySelector('.lcpop').contains(document.activeElement)`), "V0.ask-option-hover: the card took the focus (U26)");
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: 5, y: 5 });
  await waitFor(`!document.querySelector('.lcpop')`, { what: "the option's card to close" });
  // a whole option: no card
  const whole = await evaluate(`[...document.querySelectorAll('.th .ask .grid4 .op')].findIndex((b) => { const d = b.querySelector('.d'), a = b.querySelector('.a'); return d.scrollHeight <= d.clientHeight + 1 && a.scrollWidth <= a.clientWidth + 1; })`);
  if (whole >= 0) {
    const bw = await box(whole);
    await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: bw.x, y: (bw.top + bw.bottom) / 2 });
    await new Promise((r) => setTimeout(r, 400)); // past the 180 ms hover delay, on purpose: nothing may open
    check(await evaluate(`!document.querySelector('.lcpop')`), "V0.ask-option-hover: a whole option opened a card");
  }
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: 5, y: 5 });
} catch (e) {
  failures.push(`V0.ask-option-hover: ${e.message}`);
} finally {
  await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
  await evaluate(`document.documentElement.removeAttribute('data-skin')`);
}
});

// V0.ask-cancel: the question card steps back to a question, skips one, and closes without an answer, on both
// fronts. The mock's t_ask card has two questions.
for (const [front, w, hh] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.ask-cancel ${front}`, async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen } = h;
  const ctx = `V0.ask-cancel ${front}`;
  const phone = front === "phone";
try {
  if (phone) await openScreen({ url: "?mock=1&open=t_ask", ready: "!!document.querySelector('.m-ask')" }, w, hh);
  else {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=1&open=t_ask`, "!!document.querySelector('.th .ask .askf')");
  }
  const head = phone ? ".m-ask" : ".th .ask";
  // What the card shows: its question, its progress, its quiet controls, and (phone) the step dots.
  const CARD = `(() => { const a = document.querySelector('${head}'); if (!a) return null;
    const t = (s) => (a.querySelector(s)?.textContent ?? '').replace('↵', '').trim();
    return { n: t('.ah .qn') || t('.m-ah b'), progress: t('.askf .askp') || t('.m-abar .m-bt'),
      nav: [...a.querySelectorAll('.askf .askb, .m-navb')].map((b) => (b.textContent ?? '').trim()),
      done: a.querySelectorAll('.m-dots i.done').length }; })()`;
  const backBtn = phone ? ".m-ask .m-navb:first-child" : `.th .ask .askf .askb`;
  const skipBtn = phone ? ".m-ask .m-navb:last-child" : `.th .ask .askf .askb`;
  const a = await evaluate(CARD);
  check(!!a && /Question 1 of 2/.test(a.n), `${ctx}: the card does not open on the first of two questions (${JSON.stringify(a)})`);
  check(!!a && a.nav.some((x) => /Skip/.test(x)) && !a.nav.some((x) => /Back/.test(x)), `${ctx}: the first question offers no Skip, or a Back with nothing before it (${JSON.stringify(a?.nav)})`);
  // Skip the first question: the card moves on, and the question it passed is marked.
  // Skip sits under the options, past the fold of a long question, so it is scrolled to before the press.
  if (phone) await evaluate(`(() => { const b = document.querySelector('${skipBtn}'); b?.scrollIntoView({ block: 'center' }); b?.click(); })()`);
  else await evaluate(`[...document.querySelectorAll('${skipBtn}')].find((b) => /Skip/.test(b.textContent))?.click()`);
  const moved = await waitFor(`(() => { const a = document.querySelector('${head}'); if (!a) return false;
    const passedInProgress = /1 skipped/.test(a.querySelector('.askf .askp')?.textContent ?? '');
    return /Question 2 of 2/.test(a.textContent) && (${phone} ? a.querySelectorAll('.m-dots i.done').length === 1 : passedInProgress); })()`, { soft: true });
  check(moved, `${ctx}: Skip does not move to the next question and mark the one it passed (${JSON.stringify(await evaluate(CARD))})`);
  // Back to the skipped question, which now offers to take the skip back.
  if (phone) await evaluate(`(() => { const b = document.querySelector('${backBtn}'); b?.scrollIntoView({ block: 'center' }); b?.click(); })()`);
  else await evaluate(`document.querySelector('${backBtn}')?.click()`);
  const back = await waitFor(`(() => { const a = document.querySelector('${head}'); if (!a) return false;
    return /Question 1 of 2/.test(a.textContent) && [...a.querySelectorAll('.askf .askb, .m-navb')].some((b) => /Unskip/.test(b.textContent)); })()`, { soft: true });
  check(back, `${ctx}: Back does not return to the skipped question with a way to take the skip back (${JSON.stringify(await evaluate(CARD))})`);
  // Cancel: the card closes without an answer, and the log says so.
  if (phone) await evaluate(`document.querySelector(".m-ask .m-ahx")?.click()`);
  else await evaluate(`document.querySelector('.th .ask .ah .ahx')?.click()`);
  const gone = await waitFor(`!document.querySelector('${head}')`, { soft: true });
  check(gone, `${ctx}: the card stays after Cancel`);
  await settle();
  const logged = await waitFor(`[...document.querySelectorAll('.ql')].some((x) => /Question cancelled/.test(x.textContent))`, { soft: true });
  check(logged, `${ctx}: the log does not say the question was cancelled`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// V0.48, V0.ux-inbox-vocabulary-queue: opening Settled from its header or jumping from the Rail behaves identically
// (no 10 s auto-hide timer or clock).
section('V0.48', async (h) => {
  const { send, evaluate, waitFor, navigate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail`, "[...document.querySelectorAll('.sec.tog')].some((x) => /Settled/.test(x.textContent))");
  const SETTLED = `({ clock: !!document.querySelector('#sec-settled .ahc'), rows: document.querySelectorAll('#sec-settled [data-id]').length })`;
  await evaluate(`[...document.querySelectorAll('.sec.tog')].find((x) => /Settled/.test(x.textContent))?.click()`);
  await waitFor(`${SETTLED}.rows > 0`, { soft: true });
  const a = await evaluate(SETTLED);
  check(!a.clock && a.rows > 0, `V0.48 settled: opened from its header should have no auto-hide clock (${JSON.stringify(a)})`);
  await evaluate(`[...document.querySelectorAll('.rail .ri')].find((x) => /Settled/.test(x.textContent))?.click()`);
  await waitFor(`${SETTLED}.rows > 0`, { soft: true });
  const b = await evaluate(SETTLED);
  check(!b.clock && b.rows > 0, `V0.48 settled: chosen in the rail stays open without a clock (${JSON.stringify(b)})`);
} catch (e) {
  failures.push(`V0.48 settled: ${e.message}`);
}
});

// V0.section-heads: a header shows its icon and, when it has rows, a chevron that follows the fold, on both fronts.
for (const phone of [false, true]) section(`V0.section-heads ${phone ? "phone" : "desktop"}`, async (h) => {
  const { send, evaluate, waitFor, navigate, openScreen, shot } = h;
  const ctx = `V0.section-heads ${phone ? "phone" : "desktop"}`;
  const head = phone ? ".m-sec" : ".sec";
  const settled = `#${phone ? "m-sec" : "sec"}-settled ${head}`;
  const load = async (url) => {
    if (phone) return openScreen({ url }, 390, 844);
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/${url}`, `!!document.querySelector(${JSON.stringify(settled)})`);
  };
try {
  await load("?mock=rail");
  const fold = `(() => { const c = document.querySelector(${JSON.stringify(`${settled} .stc`)}); return { chevron: !!c?.querySelector('svg'), open: !!c?.classList.contains('open'), expanded: document.querySelector(${JSON.stringify(settled)}).getAttribute('aria-expanded') }; })()`;
  const a = await evaluate(fold);
  check(a.chevron && !a.open && a.expanded === "false", `${ctx}: a folded section's chevron points right (${JSON.stringify(a)})`);
  await evaluate(`document.querySelector(${JSON.stringify(settled)}).click()`);
  await waitFor(`${fold}.open`, { soft: true });
  const b = await evaluate(fold);
  check(b.chevron && b.open && b.expanded === "true", `${ctx}: an open section's chevron points down (${JSON.stringify(b)})`);
  const lefts = await evaluate(`[...new Set([...document.querySelectorAll('${head} .sticon')].map((e) => Math.round(e.getBoundingClientRect().left)))]`);
  check(lefts.length === 1, `${ctx}: the headers' icons line up (${JSON.stringify(lefts)})`);
  // V0.warm-polish (amends V0.section-bands, V0.empty-section-bands): no header is a band; the title and its count set it
  // apart, closer to its rows than to the rows before it
  const band = `(() => { const bg = (e, pe) => getComputedStyle(e, pe).backgroundColor, clear = (c) => c === 'rgba(0, 0, 0, 0)' || c === 'transparent';
    const fill = (e) => !clear(bg(e)) ? bg(e) : !clear(bg(e, '::before')) ? bg(e, '::before') : null;
    const heads = [...document.querySelectorAll('${head}')].map((e) => ({ e, none: !!e.querySelector('.sti.none'), fill: fill(e) }));
    const rows = [...document.querySelectorAll(${JSON.stringify(phone ? "#m-sec-settled [data-id]" : "#sec-settled [data-id]")})];
    const h = document.querySelector(${JSON.stringify(settled)}), prev = h.parentElement.previousElementSibling;
    const top = h.getBoundingClientRect().top + parseFloat(getComputedStyle(h).paddingTop);
    return { total: heads.length, banded: heads.filter((x) => !!x.fill).length,
      rowBg: rows.filter((r) => !clear(bg(r)) && !r.matches('.sel,.sel *')).length, rows: rows.length,
      above: prev ? Math.round(top - prev.getBoundingClientRect().bottom) : -1, below: rows[0] ? Math.round(rows[0].getBoundingClientRect().top - h.getBoundingClientRect().bottom) : -1 }; })()`;
  const bd = await evaluate(band);
  check(bd.total > 0 && bd.banded === 0, `${ctx}: no section header is a band (${JSON.stringify(bd)})`);
  check(bd.rows > 0 && bd.above > bd.below, `${ctx}: a header has more air above it than below it (${JSON.stringify(bd)})`);
  await shot(`section-heads-${phone ? "phone" : "desktop"}.png`);
  await load("?mock=2");
  const none = await evaluate(`(() => {
    const e = [...document.querySelectorAll('${head} .sti.none')];
    const lefts = [...new Set([...document.querySelectorAll('${head} .sticon')].map((x) => Math.round(x.getBoundingClientRect().left)))];
    return { n: e.length, total: document.querySelectorAll('${head}').length, lefts };
  })()`);
  // V0.calm-5x: empty sections are omitted from the inbox list so they take no vertical space.
  check(none.n === 0 && none.total > 0, `${ctx}: empty sections should be omitted (${JSON.stringify(none)})`);
  check(none.lefts.length === 1, `${ctx}: populated headers' icons line up (${JSON.stringify(none.lefts)})`);
  await shot(`section-heads-empty-${phone ? "phone" : "desktop"}.png`);
} catch (e) {
  check(false, `${ctx}: ${e.message}`);
}
});

// V0.ux-inbox-vocabulary-queue: Snoozed and Settled open and close consistently on both fronts without a 10 s auto-hide clock.
for (const phone of [false, true]) section(`V0.196 auto-close ${phone ? "phone" : "desktop"}`, async (h) => {
  const { send, evaluate, waitFor, navigate, openScreen } = h;
  const ctx = `V0.196 fold-consistency ${phone ? "phone" : "desktop"}`;
try {
  const head = (k) => (phone ? `#m-sec-${k} .m-sec` : `#sec-${k} .sec`);
  if (phone) await openScreen({ url: "?mock=rail" }, 390, 844);
  else {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail`, `!!document.querySelector(${JSON.stringify(head("settled"))})`);
  }
  const STATE = (k) => `({ expanded: document.querySelector(${JSON.stringify(head(k))})?.getAttribute('aria-expanded'), clock: !!document.querySelector(${JSON.stringify(`${head(k)} .ahc`)}) })`;
  await evaluate(`(() => { for (const s of ${JSON.stringify([head("snoozed"), head("settled")])}) document.querySelector(s).click(); })()`);
  for (const k of ["snoozed", "settled"]) {
    await waitFor(`${STATE(k)}.expanded === 'true'`, { soft: true });
    const a = await evaluate(STATE(k));
    check(a.expanded === "true" && !a.clock, `${ctx}: ${k} opened with a stale auto-hide clock (${JSON.stringify(a)})`);
  }
  await evaluate(`(() => { for (const s of ${JSON.stringify([head("snoozed"), head("settled")])}) document.querySelector(s).click(); })()`);
  for (const k of ["snoozed", "settled"]) {
    await waitFor(`${STATE(k)}.expanded === 'false'`, { soft: true });
    const a = await evaluate(STATE(k));
    check(a.expanded === "false" && !a.clock, `${ctx}: ${k} did not fold back on toggle (${JSON.stringify(a)})`);
  }
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// #56: a Needs you row whose state word and change word are longer than the rail. No cell passes the row's content
// box or covers another cell, the clipped texts end in an ellipsis, and the list's scrollbar does not cover the row.
section('line 2074', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 400, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.list .rw .m b')");
  const r = await evaluate(`(() => {
    const row = document.querySelector('.list .rw'), list = row.closest('.list');
    row.querySelector('.m b').textContent = "You've hit your weekly limit · resets Mon";
    const pr = row.querySelector('.pr'); pr.className = 'pr chgchip'; pr.textContent = 'nodependabotconfig · landed +1';
    const box = row.getBoundingClientRect(), cs = getComputedStyle(row);
    const inner = { left: box.left + parseFloat(cs.paddingLeft), right: box.right - parseFloat(cs.paddingRight) };
    const cells = [...row.children].map((e) => ({ c: e.className, ...JSON.parse(JSON.stringify(e.getBoundingClientRect())) }));
    const out = cells.filter((c) => c.width > 0 && (c.right > inner.right + 0.5 || c.left < inner.left - 0.5)).map((c) => c.c);
    const hit = [];
    for (let i = 0; i < cells.length; i++) for (let j = i + 1; j < cells.length; j++) {
      const a = cells[i], b = cells[j];
      if (a.width && b.width && a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5) hit.push(a.c + ' × ' + b.c + ' ' + JSON.stringify([a.left, a.top, a.right, a.bottom, b.left, b.top, b.right, b.bottom].map(Math.round)));
    }
    const cut = (e) => getComputedStyle(e).textOverflow === 'ellipsis' && e.scrollWidth > e.clientWidth;
    const m = row.querySelector('.m');
    const sb = list.offsetWidth - list.clientWidth; // a classic scrollbar takes width; an overlay one takes none
    const gutter = getComputedStyle(list).scrollbarGutter;
    return { out, hit, mCut: cut(m), prCut: cut(pr) || pr.scrollWidth <= pr.clientWidth, // V0.91: on its own line the chip may fit whole
       prRight: pr.getBoundingClientRect().right, listInner: list.getBoundingClientRect().right - sb, gutter };
  })()`);
  check(r.out.length === 0, `#56 desktop: a row cell passes the row (${JSON.stringify(r)})`);
  check(r.hit.length === 0, `#56 desktop: two row cells overlap (${JSON.stringify(r)})`);
  check(r.mCut && r.prCut, `#56 desktop: a clipped row text has no ellipsis (${JSON.stringify(r)})`);
  check(r.gutter.includes("stable"), `#56 desktop: the list does not reserve its scrollbar's width (${JSON.stringify(r)})`);
} catch (e) {
  failures.push(`#56 desktop: ${e.message}`);
}
});

// SPEC 0.5 V0.91: every inbox row starts with its project tag, then the title, on one line; every chip (PR, change,
// subagents) sits inside the row, below the title (V0.compact-row-title-room, SPEC U16); no row says "0 sub".
section('V0.91', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 900, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.list .rw .hd .rpi') && !!document.querySelector('.list .one .hd .rpi')");
  await evaluate(`for (const k of ['seen', 'working']) { const h = document.querySelector('#sec-' + k + ' .sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); }`);
  await waitFor(`document.querySelectorAll('.list .rw, .list .one').length >= 8`, { what: "expanded inbox rows" });
  const r = await evaluate(`(() => {
    const bad = [];
    ${RENDER_ROWS}
    const rows = [...document.querySelectorAll('.list .rw, .list .one')];
    for (const row of rows) {
      const id = row.dataset.id, box = row.getBoundingClientRect();
      const tag = row.querySelector('.hd .rpi'), title = row.querySelector('.hd .t'); // V0.135: the project is its icon
      if (!tag || !title) { bad.push(id + ': no project or title'); continue; }
      const a = tag.getBoundingClientRect(), b = title.getBoundingClientRect();
      if (a.left > b.left + 2) bad.push(id + ': project not at the title start');
      if (Math.abs(a.top - b.top) > 4) bad.push(id + ': project and title not on one line');
      for (const c of row.querySelectorAll('.pr:not(.none), .sb')) {
        const cr = c.getBoundingClientRect();
        if (cr.top < b.bottom - 0.5) bad.push(id + ': chip ' + c.textContent + ' beside the title');
        if (cr.bottom > box.bottom + 0.5 || cr.right > box.right + 0.5) bad.push(id + ': chip ' + c.textContent + ' outside the row');
        if (c.textContent.trim() === '0 sub') bad.push(id + ': shows 0 sub');
      }
    }
    return { n: rows.length, bad };
  })()`);
  check(r.n >= 8 && r.bad.length === 0, `V0.91 desktop: inbox rows (${JSON.stringify(r)})`);
} catch (e) {
  failures.push(`V0.91 desktop: ${e.message}`);
}
});

// SPEC 0.5 V0.135: the title gets the room. At the desktop list and at 390 px on the phone, a row that needs you has a
// title box of at least 60 % of the row, clamped at two lines; the project is its icon before the title (the name
// only on the second line, muted, and only without an image icon); a thread started by another shows a quiet ↳ (UI
// font, not link blue), never "from <parent title>". V0.compact-row-title-room (SPEC U16, amends V0.rows-quiet): every
// other row gives the title at least 60 % of the row on line 1 (clamped at one line) and never names its project in
// words; rows without metadata stay one line (32 px desktop / 48 px phone), while rows with metadata place `.m` on a
// compact second line underneath.
for (const [front, w, h, list] of [["desktop", 1280, 900, ".list"], ["phone", 390, 844, ".m-list"]]) section(`V0.135 ${front}`, async ({ send, evaluate, navigate, openScreen, waitFor }) => {
try {
  if (front === "desktop") {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.list .one .hd .t')");
  } else await openScreen({ url: "?mock=rail", ready: "!!document.querySelector('.m-list .hd .t')" }, w, h);
  const pfx = front === "phone" ? "#m-sec-" : "#sec-";
  const hd = front === "phone" ? ".m-sec" : ".sec";
  await evaluate(`for (const k of ['seen', 'working']) { const h = document.querySelector(${JSON.stringify(pfx)} + k + ' ${hd}'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); }`);
  await waitFor(`document.querySelectorAll('${list} .rw, ${list} .one').length >= 8`, { what: "expanded inbox rows" });
  // V0.row-placeholder-height: a desktop row Chrome has not rendered yet (content-visibility: auto) holds a placeholder
  // height, and it is the row's real one: else the list moves under the pointer as rows render. A row just put in the
  // page is not rendered before the next frame, so a clone measured at once shows the placeholder.
  // V0.row-text-line-height: also when the metadata line is text alone. Heavy work may wrap to more lines, so such a row
  // may grow when it renders, but it does not shrink.
  const ph = await evaluate(`(() => [...document.querySelectorAll('${list} .one')].map((row) => {
    const c = row.cloneNode(true);
    row.after(c);
    const held = c.getBoundingClientRect().height;
    c.style.contentVisibility = 'visible';
    const real = c.getBoundingClientRect().height;
    c.remove();
    return { id: row.dataset.id, lead: row.matches('.has-lead'), meta: !row.matches('.no-meta'), held, real };
  }))()`);
  const off = ph.filter((x) => x.held - x.real > 0.5 || (!x.lead && x.real - x.held > 0.5));
  check(ph.some((x) => x.meta) && ph.some((x) => !x.meta) && off.length === 0, `V0.row-placeholder-height ${front}: rows not rendered yet have another height (${JSON.stringify(off)} of ${JSON.stringify(ph)})`);
  const r = await evaluate(`(() => {
    const bad = [], rows = [...document.querySelectorAll('${list} .rw, ${list} .one')];
    ${RENDER_ROWS}
    let marks = 0, named = 0, clamped = 0, seenRows = 0;
    for (const row of rows) {
      const id = row.dataset.id || row.textContent.slice(0, 24), box = row.getBoundingClientRect();
      const t = row.querySelector('.hd .t'), icon = row.querySelector('.hd .rpi');
      if (!t || !icon) { bad.push(id + ': no title or project icon'); continue; }
      const tb = t.getBoundingClientRect(), ib = icon.getBoundingClientRect(), cs = getComputedStyle(t), lh = parseFloat(cs.lineHeight);
      const one = row.matches('.one'), tl = Math.round(tb.height / lh);
      if (one) {
        const mb = row.querySelector(':scope > .m')?.getBoundingClientRect();
        if (tb.width < box.width * 0.6) bad.push(id + ': compact title has ' + Math.round(tb.width) + ' of ' + Math.round(box.width) + ' px');
        if (tl !== 1) bad.push(id + ': a compact row with a title of ' + tl + ' lines');
        if (cs.webkitLineClamp !== '1') bad.push(id + ': a compact title not clamped at 1 line (' + cs.webkitLineClamp + ')');
        if (row.querySelector('.rpn')) bad.push(id + ': a compact row names its project in words');
        // V0.compact-row-title-room: rows without metadata stay one line; rows with metadata put .m on a compact row 2
        const lead = !!row.querySelector(':scope > .m > .lead');
        if (mb && mb.width) {
          if (mb.top < tb.bottom - 0.5) bad.push(id + ': metadata line is not below the title');
          if (mb.right > box.right + 0.5 || mb.bottom > box.bottom + 0.5) bad.push(id + ': metadata line passes the row');
          if (!lead && box.height > ${front === "desktop" ? 50.5 : 56.5}) bad.push(id + ': compact two-line row of ' + box.height + ' px');
        } else if (box.height > ${front === "desktop" ? 32.5 : 48.5}) {
          bad.push(id + ': a no-meta compact row of ' + box.height + ' px');
        }
        // SPEC U18: seen has no icon; its square shows only on hover, on the marked row and while picking
        const seen = row.querySelector(':scope > .ic.s-seen');
        if (seen) { seenRows++; if (!row.matches('.sel, .picked, :hover') && getComputedStyle(seen).opacity !== '0') bad.push(id + ': a seen row shows its square'); }
      } else {
        if (tb.width < box.width * 0.6) bad.push(id + ': title ' + Math.round(tb.width) + ' of ' + Math.round(box.width) + ' px');
        // V0.row-calm: the title takes the lines it needs, one or two; only an untitled row keeps two.
        if ((tl !== 1 && tl !== 2) || Math.abs(tb.height - tl * lh) > 1) bad.push(id + ': title box ' + tb.height + ' px, not 1 or 2 lines of ' + lh);
        if (t.closest('.hd.untitled') && tl !== 2) bad.push(id + ': an untitled row without two lines of room');
        if (cs.webkitLineClamp !== '2') bad.push(id + ': title not clamped at 2 lines (' + cs.webkitLineClamp + ')');
      }
      if (ib.left > tb.left + 2 || Math.abs(ib.top - tb.top) > 6) bad.push(id + ': project icon not at the title start');
      if (row.querySelector('.hd .ptn')) bad.push(id + ': project name on the title line');
      if (t.scrollHeight > t.clientHeight + 1) clamped++;
      if (row.querySelector('.m .rpn')) named++;
      // V0.rows-quiet: one leading icon; a host's mark sits by the age
      if (row.querySelector('.hd .rhm')) bad.push(id + ': a host mark before the title');
      if (/from /.test(row.querySelector('.m')?.textContent ?? '')) bad.push(id + ': repeats "from <parent>"');
      for (const f of row.querySelectorAll('.from')) {
        marks++;
        const fs = getComputedStyle(f);
        if (f.textContent.trim() !== '↳' || !(f.getAttribute('title') || '').startsWith('from ')) bad.push(id + ': parent mark is ' + f.textContent);
        if (/mono/i.test(fs.fontFamily)) bad.push(id + ': parent mark in monospace');
        if (fs.color === getComputedStyle(document.documentElement).getPropertyValue('--harbour').trim() || fs.textDecorationLine === 'underline') bad.push(id + ': parent mark looks like a link');
      }
    }
    return { n: rows.length, marks, named, clamped, seenRows, bad: bad.slice(0, 12) };
  })()`);
  // V0.rows-quiet: the mock's rows that need you all have image icons, so no row names its project in words here;
  // rows.test.ts covers when a row that needs you does.
  check(r.n >= 8 && r.marks >= 1 && r.seenRows >= 1 && r.bad.length === 0, `V0.135 ${front}: inbox rows (${JSON.stringify(r)})`);
  if (process.env.FYR_SHOTS) writeFileSync(join(process.env.FYR_SHOTS, `rows-${front}.png`), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
} catch (e) {
  failures.push(`V0.135 ${front}: ${e.message}`);
}
});

// SPEC V0.137, V0.queue-in-moving: a thread that waits for a slot is a row in Moving without you, at its own place (no
// queue section, no rail item). "Reorder queue" on Moving's header draws the queue in its order, numbered by the real
// place (Fyr's own tests first, not movable), Alt+↑ on a place moves it and sends the order, "Done" puts every row back
// where it was. One part per host. The phone has the same button, ↑ and ↓ of 44 px, and nothing wider than the screen.
section('V0.137', async (h) => {
  const { send, evaluate, waitFor, navigate, tapCenter, key, openScreen } = h;
  const rows = (root) => `[...document.querySelectorAll('${root} .sqh > .sqp, ${root} .sqh > [data-id]')].map(r => (r.dataset.owner ?? r.dataset.id) + ' ' + (r.querySelector('.sqn')?.textContent ?? ''))`;
  const moving = (root) => `[...document.querySelectorAll('${root} [data-id]')].map(r => r.dataset.id).filter((x, i, a) => a.indexOf(x) === i)`;
  const shot = async (name) => {
    if (process.env.FYR_SHOTS) writeFileSync(join(process.env.FYR_SHOTS, name), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
  };
try {
  await navigate(`${origin}/?mock=rail&slots=queue`, "!!document.querySelector('#sec-working .sec')");
  await evaluate(`document.querySelector('#sec-working .sec')?.click()`);
  await waitFor("!!document.querySelector('#sec-working [data-mk=reorder-queue]')", { what: "Reorder queue in Moving" });
  const d = await evaluate(`({
    slots: !!document.querySelector('#sec-slots, .rail [data-sec=slots]'),
    moving: ${moving("#sec-working")},
    order: !!document.querySelector('#sec-working .sq') })`);
  check(!d.slots && ["t_search", "t_pw", "t_nix"].every((x) => d.moving.includes(x)) && !d.order, `V0.queue-in-moving desktop: the queued threads are rows in Moving (${JSON.stringify(d)})`);
  await shot("slots-desktop-moving.png");
  await evaluate(`document.querySelector('#sec-working [data-mk=reorder-queue]').click()`);
  await waitFor("!!document.querySelector('#sec-working .sq .one')");
  check(JSON.stringify(await evaluate(rows("#sec-working"))) === JSON.stringify(["self-deploy #1", "t_search #2", "t_pw #3", "t_nix #4"]), `V0.137 desktop: the queue's rows and places (${JSON.stringify(await evaluate(rows("#sec-working")))})`);
  check(!(await evaluate(`!!document.querySelector('#sec-working .sqp .grip')`)), "V0.137 desktop: the deploy's place is movable");
  await evaluate(`document.querySelector('#sec-working .sq .one[data-id=t_nix] .sqn.grip').focus()`);
  await key("ArrowUp", "ArrowUp", 1);
  await waitFor(`${COMMANDS("host.slotOrder")}.length === 1`, { soft: true });
  await evaluate(`document.querySelector('#sec-working .sq .one[data-id=t_nix] .sqn.grip').focus()`);
  await key("ArrowUp", "ArrowUp", 1);
  await waitFor(`${COMMANDS("host.slotOrder")}.length === 2`, { soft: true });
  const mv = await evaluate(`({ sent: ${COMMANDS("host.slotOrder")}.map(c => c.args), rows: ${rows("#sec-working")} })`);
  check(JSON.stringify(mv.sent.at(-1)) === JSON.stringify({ owners: ["t_nix", "t_search", "t_pw"] }) && JSON.stringify(mv.rows) === JSON.stringify(["self-deploy #1", "t_nix #2", "t_search #3", "t_pw #4"]),
    `V0.137 desktop: Alt+↑ twice on t_nix's place (${JSON.stringify(mv)})`);
  await shot("slots-desktop.png");
  await evaluate(`document.querySelector('#sec-working [data-mk=reorder-queue]').click()`);
  await waitFor("!document.querySelector('#sec-working .sq')");
  const back = await evaluate(moving("#sec-working"));
  check(JSON.stringify(back) === JSON.stringify(d.moving), `V0.queue-in-moving desktop: a new queue order moves no row in Moving (${JSON.stringify({ before: d.moving, after: back })})`);
  // Live: t_nix gets its slot, t_pw's run ends; t_pw goes back to Seen, and one queued thread has no order to change.
  await evaluate(`(() => { const h = document.querySelector('#sec-seen .sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
  await evaluate(`(window.__fyrSlot('t_nix', true), window.__fyrSlot('t_pw', false))`);
  const live = await waitFor(`!!document.querySelector('#sec-seen [data-id=t_pw]') && !document.querySelector('#sec-working [data-mk=reorder-queue]')`, { soft: true, timeout: 12_000 });
  check(live !== false, `V0.137 desktop: a released thread leaves Moving, and Reorder queue goes with the order (${JSON.stringify(await evaluate(moving("#sec-working")))})`);
  // No queue: no button.
  await navigate(`${origin}/?mock=rail&slots=none`, "!!document.querySelector('#sec-working .sec')");
  await evaluate(`(() => { const h = document.querySelector('#sec-working .sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
  await waitFor("!!document.querySelector('#sec-working [data-id=t_search]')", { what: "t_search in Moving" });
  check(await evaluate(`!document.querySelector('#sec-slots') && !document.querySelector('[data-mk=reorder-queue]') && !!document.querySelector('#sec-working [data-id=t_search]')`), "V0.137 desktop: a reorder button without a queue");
  // Two hosts with a queue: one part each, under its name.
  await navigate(`${origin}/?mock=rail&slots=two`, "!!document.querySelector('#sec-working .sec')");
  await evaluate(`(() => { const h = document.querySelector('#sec-working .sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
  await waitFor("!!document.querySelector('#sec-working [data-mk=reorder-queue]')", { what: "Reorder queue with two hosts" });
  await evaluate(`document.querySelector('#sec-working [data-mk=reorder-queue]').click()`);
  await waitFor("!!document.querySelector('#sec-working .sqhn')");
  const two = await evaluate(`[...document.querySelectorAll('#sec-working .sqh')].map(p => [p.querySelector('.sqhn')?.textContent, [...p.querySelectorAll('.sqp, .one')].map(r => r.dataset.id ?? r.dataset.owner)])`);
  check(JSON.stringify(two) === JSON.stringify([["laptop", ["self-deploy", "t_search", "t_pw", "t_nix"]], ["lab", ["t_poly"]]]), `V0.137 desktop: one part per host (${JSON.stringify(two)})`);

  // Phone.
  await openScreen({ url: "?mock=rail&slots=queue", ready: "!!document.querySelector('#m-sec-working .m-sec')" }, 390, 844);
  await evaluate(`(() => { const h = document.querySelector('#m-sec-working .m-sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
  await waitFor("!!document.querySelector('#m-sec-working [data-mk=reorder-queue]')", { what: "Reorder queue on phone" });
  // V0.lens-quiet, V0.queue-in-moving, V0.ux-inbox-vocabulary-queue: the section lens lists the five sections, on one row.
  const p = await evaluate(`(async () => ({
    lens: (await ${LENS_ITEMS(".m-lensb")}).map((x) => x.name),
    row: Math.round(document.querySelector('.m-lens').getBoundingClientRect().height),
    moving: ${moving("#m-sec-working")},
    wide: document.documentElement.scrollWidth > innerWidth }))()`);
  check(p.row <= 48 && p.lens.length === 6 && !p.lens.includes("Waiting to run") && ["t_search", "t_pw", "t_nix"].every((x) => p.moving.includes(x)) && !p.wide, `V0.queue-in-moving phone: the strip and the rows (${JSON.stringify(p)})`);
  await evaluate(`document.getElementById('m-sec-working').scrollIntoView()`);
  await tapCenter("#m-sec-working [data-mk=reorder-queue]", "!!document.querySelector('#m-sec-working .sqmv .mv')");
  const r = await evaluate(`({ rows: ${rows("#m-sec-working")}, mv: [...document.querySelectorAll('#m-sec-working .sqmv .mv .xb')].map(b => Math.round(Math.min(b.getBoundingClientRect().width, b.getBoundingClientRect().height))), wide: [...document.querySelectorAll('#m-sec-working .sqmv, #m-sec-working .sqmv .xb, #m-sec-working .m-sec, #m-sec-working .m-sbtn')].some(e => e.getBoundingClientRect().right > innerWidth + 0.5) })`);
  check(JSON.stringify(r.rows) === JSON.stringify(["self-deploy #1", "t_search #2", "t_pw #3", "t_nix #4"]) && r.mv.length === 6 && r.mv.every((x) => x >= 44) && !r.wide, `V0.137 phone: the Reorder mode (${JSON.stringify(r)})`);
  await shot("slots-phone.png");
  await tapCenter(`#m-sec-working .sqmv[data-id=t_search] .mv .xb[aria-label$="down"]`, `${COMMANDS("host.slotOrder")}.length === 1`);
  const ps = await evaluate(`({ sent: ${COMMANDS("host.slotOrder")}.map(c => c.args), rows: ${rows("#m-sec-working")} })`);
  check(JSON.stringify(ps.sent[0]) === JSON.stringify({ owners: ["t_pw", "t_search", "t_nix"] }) && JSON.stringify(ps.rows) === JSON.stringify(["self-deploy #1", "t_pw #2", "t_search #3", "t_nix #4"]), `V0.137 phone: ↓ on t_search (${JSON.stringify(ps)})`);
} catch (e) {
  failures.push(`V0.137: ${e.message}`);
}
});

// SPEC V0.reorder-one: every list the owner orders moves the same way. Desktop: a real mouse drag on a row's grip
// lifts the row (it follows the pointer, the next rows slide out of its way), and letting go below the third row sends
// the new order once and draws it; Esc during a drag puts the row back and sends nothing; the press that ended a drag
// opens nothing. Lists: Settings → Projects, Hosts, a provider's Models. Phone: Reorder on Projects shows ↑, ↓ and a
// handle of 44 px on each row; a touch drag on the first row's handle moves it two places down.
section('V0.reorder-one', async (h) => {
  const { send, evaluate, waitFor, navigate, settle, key } = h;
  const mouse = (type, x, y, extra = {}) => send("Input.dispatchMouseEvent", { type, x, y, button: "left", ...extra });
  const LISTS = [
    { name: "projects", url: "?mock=rail&dialog=settings&page=projects", row: ".setpane .pli.g", id: "b => b.querySelector('.plb').dataset.sub", cmd: "front.projectOrder", sent: "c => c.args.ids", page: "projects" },
    { name: "hosts", url: "?mock=rail&hosts=2&dialog=settings&page=hosts", row: ".setpane .hreo.g", id: "b => b.querySelector('.sr.host').dataset.host", cmd: "front.hostOrder", sent: null, page: "hosts" },
    { name: "models", url: "?mock=rail&dialog=settings&page=providers/claude", row: ".setpane .model", id: "b => b.dataset.model", cmd: "provider.update", sent: "c => c.args.models", page: "providers/claude" },
  ];
  for (const L of LISTS) {
  try {
    await navigate(`${origin}/${L.url}`, `document.querySelectorAll('${L.row} .grip').length >= 3`);
    await settle();
    const ids = await evaluate(`[...document.querySelectorAll('${L.row}')].map(${L.id})`);
    const at = await evaluate(`(() => { const rs = [...document.querySelectorAll('${L.row}')]; const g = rs[0].querySelector('.grip').getBoundingClientRect(); const t = rs[2].getBoundingClientRect(); return { x: g.x + g.width / 2, y: g.y + g.height / 2, to: t.bottom - 4, h: rs[0].getBoundingClientRect().height }; })()`);
    // Esc first: lift, move, Esc, let go. Nothing is sent and the rows stand where they were.
    await mouse("mouseMoved", at.x, at.y);
    await mouse("mousePressed", at.x, at.y, { buttons: 1, clickCount: 1 });
    for (let n = 1; n <= 6; n++) await mouse("mouseMoved", at.x, at.y + ((at.to - at.y) * n) / 6, { buttons: 1 });
    const mid = await evaluate(`(() => { const rs = [...document.querySelectorAll('${L.row}')]; return { lift: rs[0].classList.contains('ro-lift'), held: rs[0].style.transform, slid: rs[1].style.transform }; })()`);
    check(mid.lift && /translateY\(\d/.test(mid.held) && /translateY\(-\d/.test(mid.slid), `V0.reorder-one ${L.name}: the held row does not follow the pointer, or the next row does not slide (${JSON.stringify(mid)})`);
    await key("Escape");
    await mouse("mouseReleased", at.x, at.to, { buttons: 0, clickCount: 1 });
    await waitFor(`!document.querySelector('.ro-lift, .ro-shift, .ro-settle')`, { soft: true });
    await settle();
    const esc = await evaluate(`({ n: ${COMMANDS(L.cmd)}.length, ids: [...document.querySelectorAll('${L.row}')].map(${L.id}), page: document.querySelector('.setpane .stp')?.dataset.page ?? '', dlg: !!document.querySelector('.setpane'), left: document.querySelectorAll('.ro-lift, .ro-shift').length })`);
    check(esc.n === 0 && JSON.stringify(esc.ids) === JSON.stringify(ids) && esc.dlg && esc.left === 0, `V0.reorder-one ${L.name}: Esc during a drag (${JSON.stringify({ ...esc, ids })})`);
    // The drag: below the third row's middle, let go. One command with the new order, drawn; still on the list.
    await mouse("mouseMoved", at.x, at.y);
    await mouse("mousePressed", at.x, at.y, { buttons: 1, clickCount: 1 });
    for (let n = 1; n <= 8; n++) await mouse("mouseMoved", at.x, at.y + ((at.to - at.y) * n) / 8, { buttons: 1 });
    await mouse("mouseReleased", at.x, at.to, { buttons: 0, clickCount: 1 });
    const want = [ids[1], ids[2], ids[0], ...ids.slice(3)];
    await waitFor(`${COMMANDS(L.cmd)}.length === 1 && JSON.stringify([...document.querySelectorAll('${L.row}')].map(${L.id})) === ${JSON.stringify(JSON.stringify(want))}`, { soft: true });
    await settle();
    const d = await evaluate(`({ n: ${COMMANDS(L.cmd)}.length, sent: ${L.sent ? `${COMMANDS(L.cmd)}.map(${L.sent})[0]` : "null"}, ids: [...document.querySelectorAll('${L.row}')].map(${L.id}), page: document.querySelector('.setpane .stp')?.dataset.page ?? '', sub: !!document.querySelector('.setpane .crumb'), left: document.querySelectorAll('.ro-lift, .ro-shift, .ro-settle').length, moved: [...document.querySelectorAll('${L.row}')].filter(r => r.style.transform).length })`);
    check(d.n === 1 && JSON.stringify(d.ids) === JSON.stringify(want) && (!L.sent || JSON.stringify(d.sent) === JSON.stringify(want)) && d.page === L.page && d.left === 0 && d.moved === 0,
      `V0.reorder-one ${L.name}: a mouse drag of the first row below the third (${JSON.stringify({ ...d, want })})`);
    if (L.name !== "models") check(!d.sub, `V0.reorder-one ${L.name}: the press that ended the drag opened a row`);
  } catch (e) {
    failures.push(`V0.reorder-one ${L.name}: ${e.message}`);
  }
  }
  // Phone: the handle drags in the Reorder mode.
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
    await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
    await navigate(`${origin}/?mock=rail&settings=projects`, "document.querySelectorAll('.m-settings .pli').length > 3");
    const ids = await evaluate(`[...document.querySelectorAll('.m-settings .pli')].map(b => b.dataset.sub)`);
    await evaluate(`document.querySelector('.m-settings .btn.reo').click()`);
    await waitFor(`!!document.querySelector('.m-settings .pli.mvrow .mv .mvh')`, { soft: true });
    await settle();
    const m = await evaluate(`(() => { const rs = [...document.querySelectorAll('.m-settings .pli.mvrow')]; const hs = rs.map(r => r.querySelector('.mvh').getBoundingClientRect()); const t = rs[2].getBoundingClientRect(); return { x: hs[0].x + hs[0].width / 2, y: hs[0].y + hs[0].height / 2, to: t.bottom - 4, sizes: hs.map(b => Math.round(Math.min(b.width, b.height))), wide: document.documentElement.scrollWidth > innerWidth, done: document.querySelector('.m-settings .btn.p.reo')?.textContent ?? '' }; })()`);
    check(m.sizes.length === ids.length && m.sizes.every((x) => x >= 44) && !m.wide && m.done === "Done", `V0.reorder-one phone: the Reorder mode's handles (${JSON.stringify(m)})`);
    await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: m.x, y: m.y }] });
    for (let n = 1; n <= 8; n++) await send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: m.x, y: m.y + ((m.to - m.y) * n) / 8 }] });
    const held = await evaluate(`document.querySelector('.m-settings .pli.mvrow').classList.contains('ro-lift')`);
    await send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    const want = [ids[1], ids[2], ids[0], ...ids.slice(3)];
    await waitFor(`${COMMANDS("front.projectOrder")}.length === 1`, { soft: true });
    await settle();
    const p = await evaluate(`({ sent: ${COMMANDS("front.projectOrder")}.map(c => c.args.ids), ids: [...document.querySelectorAll('.m-settings .pli')].map(b => b.dataset.sub) })`);
    check(held && p.sent.length === 1 && JSON.stringify(p.sent[0]) === JSON.stringify(want) && JSON.stringify(p.ids) === JSON.stringify(want), `V0.reorder-one phone: a touch drag on the first handle (${JSON.stringify({ held, ...p, want })})`);
  } catch (e) {
    failures.push(`V0.reorder-one phone: ${e.message}`);
  } finally {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  }
});

// SPEC 0.5 V0.92, V0.93: the rail's top is the rendered logo (loaded, 32 px, inside the rail), not the text "Fyr".
section('V0.92, V0.93', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.rail .brand img') && document.querySelector('.rail .brand img').complete");
  const r = await evaluate(`(() => {
    const img = document.querySelector('.rail .brand img'), b = img.getBoundingClientRect(), rail = document.querySelector('.rail').getBoundingClientRect();
    return { w: b.width, h: b.height, loaded: img.naturalWidth > 0, alt: img.alt, src: img.getAttribute("src"), alt: img.getAttribute("alt"), text: document.querySelector(".rail .brand").textContent.trim(), inside: b.left >= rail.left && b.right <= rail.right };
  })()`);
  check(r.src === "/logo.png" && r.w === 32 && r.h === 32 && r.loaded && r.alt === "Fyr" && r.text === "" && r.inside, `V0.92 desktop: the rail's mark (${JSON.stringify(r)})`);
} catch (e) {
  failures.push(`V0.92 desktop: ${e.message}`);
}
});

// SPEC 0.5 V0.116: a project's image icon. Desktop: Settings → Projects draws Fyr's image (28 px, loaded) and a
// project whose image does not load (no fixture) its glyph, never a broken image; Fyr's project screen marks the
// agent's values "Set by agent" and offers Replace… and Remove (V0.119: the Image tab) and Run setup or Run again. Phone: the
// project screen shows the image at 44 px and its buttons are 44 px high.
section('V0.116', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.rail .rgear')");
  await evaluate(`document.querySelector('.rail .rgear').click()`);
  await waitFor(`!!document.querySelector('.setpane .stn-i[data-page=projects]')`);
  await evaluate(`document.querySelector('.setpane .stn-i[data-page=projects]').click()`); // V0.119: Projects is its own page
  await waitFor(`[...document.querySelectorAll('.setpane .pli')].some((b) => b.textContent.includes('Fyr') && b.querySelector('.pi.img img')?.complete)`);
  // V0.project-icons-flake: every icon has settled: one that loaded stays an image, one that failed is replaced by its glyph. An image that is
  // still loading, or one that failed and whose error event has not run yet (complete with naturalWidth 0 comes a task
  // before it), is not settled, so the count below never reads one mid-way; a failed image that never turns into its
  // glyph keeps this from passing and is counted as broken.
  await waitFor(`[...document.querySelectorAll('.setpane .pli .pi.img img')].every((i) => i.complete && i.naturalWidth > 0)`, { soft: true });
  const r = await evaluate(`(() => {
    const rows = [...document.querySelectorAll('.setpane .pli')];
    const fyr = rows.find((b) => b.textContent.includes('Fyr')), img = fyr.querySelector('.pi.img img'), b = img.getBoundingClientRect();
    const broken = [...document.querySelectorAll('.setpane .pli .pi.img img')].filter((i) => !(i.complete && i.naturalWidth > 0)).length;
    const glyphs = rows.filter((x) => x.querySelector('.pi:not(.img)')).length;
    return { w: b.width, h: b.height, loaded: img.naturalWidth > 0, broken, glyphs };
  })()`);
  check(r.loaded && r.w === 28 && r.h === 28 && r.broken === 0 && r.glyphs > 0, `V0.116 desktop: the project image icons in Settings (${JSON.stringify(r)})`);
  if (process.env.FYR_SHOTS) {
    await evaluate(`document.querySelector('.setpane section[aria-label="Projects"]')?.scrollIntoView({ block: 'start' })`);
    await settle();
    writeFileSync(join(process.env.FYR_SHOTS, "project-icons-settings-desktop.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
  }
  await evaluate(`[...document.querySelectorAll('.setpane .pli')].find((b) => b.textContent.includes('Fyr')).click()`);
  await waitFor(`!!document.querySelector('.pedit .pimg')`);
  await settle();
  const e = await evaluate(`(() => {
    const ed = document.querySelector('.pedit');
    return { setby: [...ed.querySelectorAll('.sr-t')].filter((s) => s.querySelector('.setby')).map((s) => s.firstChild.textContent.trim()), buttons: [...ed.querySelectorAll('.pimg button, .psetup button')].map((b) => b.textContent.trim()), head: ed.querySelector('.phead .pi.img img')?.naturalWidth > 0 };
  })()`);
  check(e.head && e.setby.join("|") === "Name|Colour|Icon" && /^Replace…\|Remove\|Run (setup|again)$/.test(e.buttons.join("|")), `V0.116 desktop: Fyr's project screen (${JSON.stringify(e)})`);
  if (process.env.FYR_SHOTS) writeFileSync(join(process.env.FYR_SHOTS, "project-screen-desktop.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));

  await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
  await navigate(`${origin}/?mock=rail&project=p_fyr`, "!!document.querySelector('.pedit .phead .pi.img img') && document.querySelector('.pedit .phead .pi.img img').complete");
  await evaluate(unfold("Identity")); // V0.project-settings-summary: the section opens on a press
  await settle();
  const m = await evaluate(`(() => {
    const img = document.querySelector('.pedit .phead .pi.img img'), b = img.getBoundingClientRect();
    return { w: b.width, loaded: img.naturalWidth > 0, heights: [...document.querySelectorAll('.pedit .pimg button, .pedit .psetup button')].map((x) => x.getBoundingClientRect().height), setby: document.querySelectorAll('.pedit .setby').length };
  })()`);
  check(m.loaded && m.w === 44 && m.heights.length === 3 && m.heights.every((x) => x >= 44) && m.setby === 3, `V0.116 phone: Fyr's project screen (${JSON.stringify(m)})`);
  if (process.env.FYR_SHOTS) {
    writeFileSync(join(process.env.FYR_SHOTS, "project-screen-phone.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
    await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.m-ih')");
    await settle();
    writeFileSync(join(process.env.FYR_SHOTS, "inbox-phone.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
  }
} catch (e) {
  failures.push(`V0.116: ${e.message}`);
}
});

// SPEC 0.5 V0.103, V0.113: the phone's inbox header shows the same logo (28 px, loaded, inside the header) and no
// visible name; the image's alt is the accessible name "Fyr".
section('V0.103, V0.113', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.m-ih .m-brand img') && document.querySelector('.m-ih .m-brand img').complete");
  const r = await evaluate(`(() => {
    const img = document.querySelector('.m-ih .m-brand img'), b = img.getBoundingClientRect(), h = document.querySelector('.m-ih').getBoundingClientRect();
    return { w: b.width, h: b.height, loaded: img.naturalWidth > 0, src: img.getAttribute("src"), alt: img.getAttribute("alt"), text: document.querySelector(".m-ih .m-brand").textContent.trim(), inside: b.left >= h.left && b.right <= h.right && b.top >= h.top && b.bottom <= h.bottom };
  })()`);
  check(r.src === "/logo.png" && r.w === 28 && r.h === 28 && r.loaded && r.alt === "Fyr" && !r.text.includes("Fyr") && r.inside, `V0.103 phone: the inbox header's logo (${JSON.stringify(r)})`);
} catch (e) {
  failures.push(`V0.103 phone: ${e.message}`);
}
});

// #64: the thread header's blocks (title, chips, tabs) sit 12 px apart, and the conversation starts where the header
// ends: a thread without previews has no band between the tabs and the conversation. V0.next-step-chips: the thread's
// actions are no longer in the header.
section('line 2218', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1400, height: 575, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=1&open=t_done`, "!!document.querySelector('.th .nstep') && !!document.querySelector('.th .convo')");
  await settle();
  const g = await evaluate(`(() => {
    const r = (s) => document.querySelector('.th ' + s)?.getBoundingClientRect();
    const tr = r('.thh .tr'), chips = r('.thh .chips'), tabs = r('.thh .tabs'), thh = r('.thh'), convo = r('.convo');
    return { trChips: chips.top - tr.bottom, chipsTabs: tabs.top - chips.bottom, headerButtons: document.querySelectorAll('.th .thh .offb .btn').length, headConvo: convo.top - thh.bottom, strip: !!document.querySelector('.th .cv-strip:not(:empty)') };
  })()`);
  const near = (v) => Math.abs(v - 12) <= 0.5;
  check(near(g.trChips) && near(g.chipsTabs) && g.headerButtons === 0, `#64 desktop: the header's gaps are not 12 px, or it still has action buttons (${JSON.stringify(g)})`);
  check(Math.abs(g.headConvo) <= 0.5, `#64 desktop: a band between the header and the conversation (${JSON.stringify(g)})`);
} catch (e) {
  failures.push(`#64 desktop: ${e.message}`);
}
});

// #72: without git the Changes tab has no Refresh and no empty diff section; the change cards keep the tab's height.
section('line 2236', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail&open=t_deploy&tab=changes`, "!!document.querySelector('.th .chtab .chg .chg-empty')");
  const n = await evaluate(`(() => {
    const tab = document.querySelector('.th .chtab'), chg = tab.querySelector('.chg'), chl = tab.querySelector('.chl');
    return { refresh: !!tab.querySelector('.chg-ref'), chgH: chg.getBoundingClientRect().height, cap: chl ? getComputedStyle(chl).maxHeight : 'none', text: chg.textContent };
  })()`);
  check(!n.refresh && n.chgH <= 48 && n.cap === "none", `#72 desktop: the non-git Changes tab still draws its diff section (${JSON.stringify(n)})`);
} catch (e) {
  failures.push(`#72 desktop: ${e.message}`);
}
});

// V0.118 (amends #81): the busy status is one short line already, so it has no fold; a press on it shows the whole
// sentence and a second press makes it one line again, on the desktop and the phone (44 px there).
section('V0.118 (amends #81)', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
for (const [w, h, mobile] of [[1280, 800, false], [390, 844, true]]) {
  const ctx = `V0.118 press ${mobile ? "phone" : "desktop"}`;
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: mobile });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: mobile ? 3 : 1, mobile });
    await navigate(`${origin}/?mock=rail&deploy=drain`, "!!document.querySelector('.dbn .dbn-x')");
    const one = await evaluate(`(() => { const e = document.querySelector('.dbn .dbn-x'), r = e.getBoundingClientRect(); return { h: r.height, fold: !!document.querySelector('.dbn [aria-label=Fold], .dbn-chip'), lines: Math.round(document.querySelector('.dbn .dbn-t').getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight)) }; })()`);
    check(!one.fold && one.lines === 1 && one.h >= (mobile ? 44 : 28), `${ctx}: the busy status is not one line without a fold (${JSON.stringify(one)})`);
    await evaluate(`document.querySelector('.dbn .dbn-x').click()`);
    await waitFor(`!!document.querySelector('.dbn.open')`, { soft: true });
    const open = await evaluate(`({ open: document.querySelector('.dbn .dbn-x').getAttribute('aria-expanded'), wraps: getComputedStyle(document.querySelector('.dbn .dbn-t')).whiteSpace })`);
    check(open.open === "true" && open.wraps === "normal", `${ctx}: a press does not show the whole sentence (${JSON.stringify(open)})`);
    await evaluate(`document.querySelector('.dbn .dbn-x').click()`);
    await waitFor(`!document.querySelector('.dbn.open')`, { soft: true });
    check(await evaluate(`!document.querySelector('.dbn.open')`), `${ctx}: a second press does not close it`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
}
});

// V0.83: while the update waits for running threads the banner has Restart now inside the screen (44 px on the
// phone); a press opens Fyr's confirmation with a red Restart now, and Cancel sends nothing.
section('V0.83', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
for (const [w, h, mobile] of [[1280, 800, false], [390, 844, true]]) {
  const ctx = `V0.83 ${mobile ? "phone" : "desktop"}`;
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: mobile });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: mobile ? 3 : 1, mobile });
    await navigate(`${origin}/?mock=rail&deploy=drain`, "!!document.querySelector('.dbn')");
    const b = await evaluate(`(() => { const e = document.querySelector('.dbn .dbn-now'); if (!e) return null; const r = e.getBoundingClientRect(); return { text: e.textContent.trim(), w: r.width, h: r.height, in: r.left >= 0 && r.right <= innerWidth && r.top >= 0 && r.bottom <= innerHeight }; })()`);
    check(!!b && b.text === "Restart now" && b.in, `${ctx}: no Restart now inside the screen (${JSON.stringify(b)})`);
    if (mobile) check(!!b && b.h >= 44 && b.w >= 44, `${ctx}: Restart now is smaller than 44 px (${JSON.stringify(b)})`);
    await evaluate(`document.querySelector('.dbn .dbn-now')?.click()`);
    const sel = mobile ? ".m-sheet.cfm" : ".dlg.cfm";
    const prim = mobile ? ".cfm-f .m-bt.p" : ".df .btn.p";
    await waitFor(`!!document.querySelector('${sel}')`, { soft: true });
    const c = await evaluate(`(() => { const d = document.querySelector('${sel}'); if (!d) return null; const p = d.querySelector('${prim}'); return { title: d.querySelector('.cfm-t')?.textContent ?? '', text: d.querySelector('.cfm-text')?.textContent ?? '', primary: p?.textContent.replace('⏎', '').trim(), danger: !!p?.classList.contains('danger') }; })()`);
    check(!!c && c.title === "Restart Fyr now?" && c.primary === "Restart now" && c.danger && /continue/.test(c.text), `${ctx}: pressing Restart now does not open its confirmation (${JSON.stringify(c)})`);
    await evaluate(`document.querySelector('${sel} ${mobile ? ".cfm-f .m-bt:not(.p)" : ".df .btn:not(.p)"}')?.click()`);
    await waitFor(`!document.querySelector('${sel}')`, { soft: true });
    check(await evaluate(`!document.querySelector('${sel}') && /waiting for/.test(document.querySelector('.dbn')?.textContent ?? '')`), `${ctx}: Cancel does not close the confirmation or the banner changed`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
}
});

// #85: a dismissed update result stays dismissed after a reload (the mock stamps the report with a new time on every
// load, as a restarted host may). V0.update-off-top: a success is a mark that goes by itself, so the result the owner
// dismisses with × is a failure.
section('line 2298', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail&deploy=failed`, "!!document.querySelector('.dbn.fail [aria-label=Dismiss]')");
  await evaluate(`document.querySelector('.dbn.fail [aria-label=Dismiss]').click()`);
  await waitFor(`!document.querySelector('.dbn')`, { soft: true });
  await navigate(`${origin}/?mock=rail&deploy=failed`, "!!document.querySelector('.rail')");
  await settle();
  check(await evaluate(`!document.querySelector('.dbn, .umk')`), "#85 desktop: a dismissed update result shows again after a reload");
} catch (e) {
  failures.push(`#85 desktop: ${e.message}`);
}
});

// V0.73 (2): on the desktop, the Changes tab of six cards over an empty diff, in a tall and a short window.
section('V0.73 (2)', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
for (const [w, h] of [[1280, 800], [1024, 600]]) {
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=1&open=t_ended&tab=changes`, "!!document.querySelector('.th .chtab .chg-empty')");
    checkFlow(await evaluate(FLOW), `ended changes desktop ${w}x${h}`);
  } catch (e) {
    failures.push(`ended changes desktop ${w}x${h}: ${e.message}`);
  }
}
});

// SPEC 0.5 V0.68: on the desktop the confirmation is a dialog that fits the window, with focus on its primary
// button; Escape closes it without a press, Enter presses. A click outside does not close it.
section('V0.68', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  // V0.next-step-chips: the action is a chip under the newest message; a script from before asks first, as its button did.
  await navigate(`${origin}/?mock=1&open=t_done`, "[...document.querySelectorAll('.th .nstep')].some((b) => b.textContent.includes('Set the Acme token'))");
  const press = () => evaluate(`[...document.querySelectorAll('.th .nstep')].find((b) => b.textContent.includes('Set the Acme token'))?.click()`);
  const dlg = () => evaluate(`(() => { const d = document.querySelector('.dlg.cfm'); if (!d) return null; const r = d.getBoundingClientRect(); const p = d.querySelector('.df .btn.p'); return { top: r.top, bottom: r.bottom, left: r.left, right: r.right, title: d.querySelector('.cfm-t')?.textContent ?? '', primary: p?.textContent.replace('⏎', '').trim(), focused: document.activeElement === p, hover: d.querySelector('.cfm-code')?.title ?? '', runs: document.querySelectorAll('.th .offrun').length }; })()`);
  // The presses the page sent: a chip has no result of its own; the agent hears it.
  const runs = () => evaluate(`(window.__fyrCommands || []).filter((c) => c.action === 'action.run').map((c) => c.args.action).join('|')`);
  const opened = `document.activeElement === document.querySelector('.dlg.cfm .df .btn.p')`;
  await press();
  await waitFor(opened, { soft: true });
  await settle();
  const a = await dlg();
  check(!!a && a.top >= 0 && a.bottom <= 800 && a.left >= 0 && a.right <= 1280, `V0.68 desktop: the dialog does not fit the window (${JSON.stringify(a)})`);
  check(!!a && a.title === "Set the Acme token" && a.primary === "Run" && a.focused, `V0.68 desktop: title, primary or focus wrong (${JSON.stringify(a)})`);
  check(!!a && a.hover.includes("/home/owner/.local/share/fyr/scratch/20261115-130828-find-the-acme-claude-long-term-token/set-acme-token.sh"), `V0.68 desktop: no full command on hover ("${a?.hover}")`);
  if (process.env.FYR_SHOTS) writeFileSync(join(process.env.FYR_SHOTS, "confirm-desktop.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
  await evaluate(`document.querySelector('.cfm-scrim')?.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))`);
  await settle();
  check(!!(await dlg()), "V0.68 desktop: a click outside closes the dialog");
  const before = await runs();
  await key("Escape");
  check(!(await dlg()) && (await runs()) === before, "V0.68 desktop: Escape does not close the dialog without a press");
  await press();
  await waitFor(opened, { soft: true });
  await key("Enter");
  await waitFor(`!document.querySelector('.dlg.cfm') && (window.__fyrCommands || []).some((c) => c.action === 'action.run' && c.args.action === 'token')`, { soft: true });
  const after = await runs();
  check(!(await dlg()) && /token/.test(after), `V0.68 desktop: Enter does not run the action (runs "${after}")`);
  if (process.env.FYR_SHOTS) {
    // V0.101: the desktop inbox next to the thread's Changes tab, with the causes inline.
    await navigate(`${origin}/?mock=1&open=t_done&tab=changes`, "!!document.querySelector('.chtab')");
    await settle();
    writeFileSync(join(process.env.FYR_SHOTS, "changes-desktop.png"), Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
  }
} catch (e) {
  failures.push(`V0.68 desktop: ${e.message}`);
}
});

// V0.composer-focus-reach (2): a dialog keeps the focus: Tab and ⇧Tab walk only its own controls, never into the inbox behind,
// and closing it gives the focus back to what opened it.
section('V0.composer-focus-reach dialog focus', async (h) => {
  const { evaluate, waitFor, navigate, key } = h;
try {
  await navigate(`${origin}/?mock=1&open=t_done`, "[...document.querySelectorAll('.th .nstep')].some((b) => b.textContent.includes('Set the Acme token'))");
  await evaluate(`(() => { const b = [...document.querySelectorAll('.th .nstep')].find((b) => b.textContent.includes('Set the Acme token')); b.focus(); b.click(); })()`);
  await waitFor(`!!document.querySelector('.dlg.cfm')`);
  const inside = `!!document.activeElement?.closest('.dlg.cfm')`;
  const n = await evaluate(`document.querySelectorAll('.dlg.cfm button, .dlg.cfm input').length`);
  let out = 0;
  for (let i = 0; i < n + 2; i++) {
    await key("Tab");
    if (!(await evaluate(inside))) out++;
  }
  for (let i = 0; i < n + 2; i++) {
    await key("Tab", "Tab", 8);
    if (!(await evaluate(inside))) out++;
  }
  check(out === 0, `V0.composer-focus-reach (2) desktop: Tab left the dialog ${out} times`);
  await key("Escape");
  await waitFor(`!document.querySelector('.dlg.cfm')`);
  const back = await evaluate(`document.activeElement?.textContent ?? ''`);
  check(back.includes("Set the Acme token"), `V0.composer-focus-reach (2) desktop: closing the dialog left the focus on "${back}", not on the chip that opened it`);
} catch (e) {
  failures.push(`V0.composer-focus-reach (2) desktop: ${e.message}`);
}
});

// V0.composer-focus-reach (3): on the desktop the thread's tabs are buttons that say which one is chosen, the question's options
// a radio group, and the change chip a button, as on the phone: each is reached with Tab and pressed with Enter.
section('V0.composer-focus-reach keyboard reach', async (h) => {
  const { evaluate, waitFor, navigate, key } = h;
try {
  await navigate(`${origin}/?mock=1&open=t_ask`, "!!document.querySelector('.th .tabs [role=tab]') && !!document.querySelector('.ask .grid4')");
  const r = await evaluate(`(() => {
    const tabs = [...document.querySelectorAll('.th .tabs [role=tab]')];
    const opts = [...document.querySelectorAll('.ask .grid4 > button')];
    return { tabs: tabs.map((t) => t.tagName + ':' + t.getAttribute('aria-selected')), group: document.querySelector('.ask .grid4')?.getAttribute('role'),
      opts: opts.map((o) => o.getAttribute('role') + ':' + o.getAttribute('aria-checked')) };
  })()`);
  check(r.tabs.length > 1 && r.tabs.every((t) => t.startsWith("BUTTON:")) && r.tabs.filter((t) => t.endsWith(":true")).length === 1, `V0.composer-focus-reach (3) desktop: the tabs are not buttons with one selected ${JSON.stringify(r.tabs)}`);
  check(/^(radiogroup|group)$/.test(r.group ?? "") && r.opts.length > 1 && r.opts.every((o) => /^(radio|checkbox):(true|false)$/.test(o)), `V0.composer-focus-reach (3) desktop: the options are not a radio group ${JSON.stringify(r)}`);
  // Enter on a focused tab that is not chosen chooses it.
  const name = await evaluate(`(() => { const t = document.querySelector('.th .tabs [role=tab][aria-selected=false]'); t.focus(); return t.textContent; })()`);
  await key("Enter");
  await waitFor(`document.querySelector('.th .tabs [role=tab][aria-selected=true]')?.textContent === ${JSON.stringify(name)}`, { soft: true });
  const on = await evaluate(`document.querySelector('.th .tabs [role=tab][aria-selected=true]')?.textContent ?? ''`);
  check(on === name, `V0.composer-focus-reach (3) desktop: Enter on the tab "${name}" chose "${on}"`);
} catch (e) {
  failures.push(`V0.composer-focus-reach (3) desktop: ${e.message}`);
}
});

// V0.109: the marked row in the thread list is the open thread, whatever path opened it, and the row is in view:
// a link from another thread, ?open= of a thread in a folded section (Settled, V0.186: its header), and k in the list.
section('V0.109', async (h) => {
  const { send, evaluate, poll, waitIn, waitFor, frames, settle, navigate, tapCenter, key, viewportApplied, openScreen, attached, shot, calibrate } = h;
try {
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 400, deviceScaleFactor: 1, mobile: false });
  const MARK = `(() => {
    const rows = [...document.querySelectorAll('.list [aria-selected="true"]')];
    const list = document.querySelector('.list').getBoundingClientRect(), r = rows[0]?.getBoundingClientRect();
    return { ids: rows.map((x) => x.dataset.id), title: rows[0]?.querySelector('.hd .t')?.textContent ?? null, pane: document.querySelector('.th .tt')?.getAttribute('title') ?? null,
      inView: !!r && r.top >= list.top - 0.5 && r.bottom <= list.bottom + 0.5 };
  })()`;
  const ok = (m) => m.ids.length === 1 && m.title === m.pane && m.inView;
  await navigate(`${origin}/?mock=rail&open=t_babysit`, "!!document.querySelector('.th .fth')");
  // V0.owner-words: the line opens the message; the way to its thread stands under it.
  await evaluate(`document.querySelector('.th .fth').click()`);
  await waitFor("!!document.querySelector('.th .fto')", { what: "the opened message" });
  await evaluate(`document.querySelector('.th .fto').click()`);
  await waitFor(`${MARK}.pane === 'Map perf'`, { soft: true });
  await settle();
  const a = await evaluate(MARK);
  check(ok(a) && a.ids[0] === "t_mapperf", `V0.109 desktop: after a "From thread" link the marked row is not the open thread in view (${JSON.stringify(a)})`);
  await navigate(`${origin}/?mock=rail&open=t_set7`, "!!document.querySelector('.th .tt')");
  await settle();
  // V0.192: Settled stays folded and draws that one row, marked (the section V0.192 below checks it).
  await waitFor(`!!document.querySelector('#sec-settled [data-id="t_set7"][aria-selected="true"]')`, { soft: true });
  check(await evaluate(`document.querySelectorAll('#sec-settled [data-id]').length === 1 && document.querySelector('#sec-settled .sec').getAttribute('aria-expanded') === 'false'`), `V0.109 desktop: a thread opened in the folded Settled section did not show alone`);
  await evaluate(`document.querySelector('.list').dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))`);
  await key("k", "KeyK");
  const c = await evaluate(MARK);
  check(ok(c) && c.ids[0] !== "t_set7", `V0.109 desktop: k in the list marks a row that is not the open thread (${JSON.stringify(c)})`);
} catch (e) {
  failures.push(`V0.109 desktop: ${e.message}`);
}
});

// V0.145: one history entry per thread the owner opens on the desktop. Open A, B and C from the list (B on another
// tab), then the mouse's Back button (button 3) and history.back() go to B and A, history.forward() to B on the tab it
// had. Waiting adds no entry (the stream, the view refreshing).
section('V0.145 desktop', async (h) => {
  const { send, evaluate, waitFor, settle, navigate } = h;
try {
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  // V0.status-home: the desktop starts on the status screen; the first click opens the first thread in the page's entry.
  await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.ib .list [data-id]') && !!document.querySelector('.th .home')");
  const AT = `(() => ({ marked: document.querySelector('.ib .list [aria-selected="true"]')?.dataset.id ?? null, pane: document.querySelector('.th .tt')?.getAttribute('title') ?? null,
    tab: document.querySelector('.th [role=tab].on')?.textContent ?? null, open: new URLSearchParams(location.search).get('open'), n: history.length }))()`;
  const ids = await evaluate(`[...document.querySelectorAll('.ib .list [data-id]')].map((r) => r.dataset.id)`);
  const first = ids[0];
  const [A, B, C] = ids.filter((x) => x !== first);
  const titleOf = (id) => evaluate(`document.querySelector('.ib .list [data-id=${JSON.stringify(id)}] .hd .t')?.textContent ?? null`);
  const titles = { [A]: await titleOf(A), [B]: await titleOf(B), [C]: await titleOf(C) };
  // Real clicks, as the owner's: Chrome marks an entry pushed without user activation (a scripted el.click()) as
  // skippable, and its own Back (the side buttons, Alt+Left) jumps over such entries; history.back() does not. With
  // scripted clicks the press's own mousedown usually activated the page just in time, but not under load, and then
  // Back had nothing to go to (the flake after #205: "the mouse's Back button from C does not show B").
  const realClick = async (sel) => {
    const p = await evaluate(`(() => { const r = document.querySelector(${JSON.stringify(sel)}).getBoundingClientRect(); return [r.left + Math.min(r.width / 2, 40), r.top + r.height / 2]; })()`);
    await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: p[0], y: p[1] });
    await send("Input.dispatchMouseEvent", { type: "mousePressed", x: p[0], y: p[1], button: "left", buttons: 1, clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: p[0], y: p[1], button: "left", buttons: 0, clickCount: 1 });
  };
  const open = async (id) => {
    await evaluate(`document.querySelector('.ib .list [data-id=${JSON.stringify(id)}]').scrollIntoView({ block: 'center' })`);
    await realClick(`.ib .list [data-id=${JSON.stringify(id)}] .hd .t`);
    await waitFor(`${AT}.marked === ${JSON.stringify(id)}`, { soft: true });
    await settle();
  };
  await open(first);
  const n0 = (await evaluate(AT)).n;
  await open(A);
  await open(B);
  // B on a tab that is not its first, when it has one.
  const bTab = await evaluate(`(() => { const t = [...document.querySelectorAll('.th [role=tab]')].find((x) => !x.classList.contains('on')); if (t) t.dataset.pick = '1'; return t?.textContent ?? null; })()`);
  if (bTab) {
    await realClick(`.th [role=tab][data-pick]`);
    await waitFor(`document.querySelector('.th [role=tab].on')?.textContent === ${JSON.stringify(bTab)}`, { soft: true });
  }
  await settle();
  await open(C);
  const atC = await evaluate(AT);
  check(await evaluate(`navigator.userActivation.hasBeenActive`), `V0.145 desktop: the page has no user activation, so Chrome's Back would skip its entries`);
  check(atC.n === n0 + 3 && atC.open === C, `V0.145 desktop: opening three threads does not add three entries (${JSON.stringify({ n0, atC })})`);
  // Waiting adds no entry: the stream brings an update of the open thread and of one in the list (the mock's hook, as a
  // host sends them); once both show, the history has not grown.
  const D = ids.find((x) => ![first, A, B, C].includes(x));
  titles[C] = `${titles[C]} (renamed)`;
  await evaluate(`window.__fyrThread(${JSON.stringify(C)}, { title: ${JSON.stringify(titles[C])} }); ${D ? `window.__fyrThread(${JSON.stringify(D)}, { title: "Renamed by the stream" })` : ""}`);
  const D_SHOWN = D ? `document.querySelector('.ib .list [data-id=${JSON.stringify(D)}] .hd .t')?.textContent === "Renamed by the stream"` : "true";
  check(await waitFor(`${AT}.pane === ${JSON.stringify(titles[C])} && ${D_SHOWN}`, { soft: true }), `V0.145 desktop: the stream's updates do not show (${JSON.stringify(await evaluate(AT))})`);
  await settle();
  check((await evaluate(AT)).n === atC.n, `V0.145 desktop: an entry added while nobody opened a thread`);
  const want = async (id, what) => {
    await waitFor(`${AT}.marked === ${JSON.stringify(id)}`, { soft: true });
    await settle();
    const s = await evaluate(AT);
    check(s.marked === id && s.pane === titles[id] && s.open === id, `V0.145 desktop: ${what} does not show ${id} (${JSON.stringify(s)})`);
    return s;
  };
  // The mouse's Back button.
  const c = await evaluate(`(() => { const r = document.querySelector('.th').getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; })()`);
  await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: c[0], y: c[1] });
  await send("Input.dispatchMouseEvent", { type: "mousePressed", x: c[0], y: c[1], button: "back", buttons: 8, clickCount: 1 });
  await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: c[0], y: c[1], button: "back", buttons: 0, clickCount: 1 });
  await want(B, "the mouse's Back button from C");
  await evaluate(`history.back()`);
  await want(A, "Back twice from C");
  await evaluate(`history.forward()`);
  const atB = await want(B, "Forward from A");
  if (bTab) check(atB.tab === bTab, `V0.145 desktop: Forward to B shows the tab ${atB.tab}, not the one it had (${bTab})`);
  // The mouse's Forward button.
  await send("Input.dispatchMouseEvent", { type: "mousePressed", x: c[0], y: c[1], button: "forward", buttons: 16, clickCount: 1 });
  await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: c[0], y: c[1], button: "forward", buttons: 0, clickCount: 1 });
  await want(C, "the mouse's Forward button from B");
} catch (e) {
  failures.push(`V0.145 desktop: ${e.message}`);
}
});

// V0.status-home: with no thread open the desktop's thread pane is the status screen. It is where the page starts; Esc in
// the list (after the first Esc brought the focus there) and a click on the list's empty space close the open thread;
// then no row is marked and the URL names no thread.
section('V0.status-home desktop', async (h) => {
  const { send, evaluate, waitFor, navigate, key } = h;
  const ctx = "V0.status-home desktop";
  const HOME = `(() => ({ home: !!document.querySelector('.th .home .st-day'), marked: document.querySelector('.ib .list [aria-selected="true"]')?.dataset.id ?? null, open: new URLSearchParams(location.search).get('open') }))()`;
  const openRow = async (id) => {
    await evaluate(`document.querySelector('.ib .list [data-id=${JSON.stringify(id)}]').click()`);
    await waitFor(`!!document.querySelector('.th .tt') && !document.querySelector('.th .home')`, { what: "the thread" });
  };
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.ib .list [data-id]') && !!document.querySelector('.th .home .st-day')");
    const s0 = await evaluate(HOME);
    check(s0.home && !s0.marked && !s0.open, `${ctx}: the page does not start on the status screen (${JSON.stringify(s0)})`);
    check(await evaluate(`!!document.querySelector('.th .home .st-sys')`), `${ctx}: the status screen has no hosts and quotas at its foot`);
    const id = await evaluate(`document.querySelector('.ib .list [data-id]').dataset.id`);
    await openRow(id);
    // The focus to the list (as the first Esc does), then Esc closes.
    await evaluate(`document.activeElement?.blur(); document.querySelector('.ib').dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))`);
    await key("Escape");
    await waitFor(`${HOME}.home`, { soft: true });
    const s1 = await evaluate(HOME);
    check(s1.home && !s1.marked && !s1.open, `${ctx}: Esc in the list does not close the thread (${JSON.stringify(s1)})`);
    await openRow(id);
    await evaluate(`document.querySelector('.ib .list').dispatchEvent(new MouseEvent('click', { bubbles: true }))`);
    await waitFor(`${HOME}.home`, { soft: true });
    const s2 = await evaluate(HOME);
    check(s2.home && !s2.marked && !s2.open, `${ctx}: a click on the list's empty space does not close the thread (${JSON.stringify(s2)})`);
    // A click on a row still opens it, and the URL names it again.
    await openRow(id);
    check((await evaluate(HOME)).open === id, `${ctx}: the thread opened again is not in the URL`);
    // V0.settle-leaves: the thread pane's Settle lets go of the thread: the next row opens, not the settled one.
    const seen = await evaluate(`document.querySelector('#sec-seen [data-id]').dataset.id`);
    await openRow(seen);
    await evaluate(`[...document.querySelectorAll('.th button')].find((b) => b.textContent.trim().startsWith('Settle') && !b.disabled).click()`);
    await waitFor(`${HOME}.open !== ${JSON.stringify(seen)}`, { soft: true });
    const s3 = await evaluate(HOME);
    check(s3.open && s3.open !== seen && s3.marked === s3.open && !s3.home, `${ctx}: Settle in the thread pane does not move on to the next row (${JSON.stringify({ seen, s3 })})`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// V0.round (decision 0050): Your move one card at a time, on both fronts. It shows one card and takes no focus; a digit
// answers only a card that has stood for a moment; Not now puts the card last and tells the host nothing; the thread and
// back returns to the same card; news from the host (a new ask, an answer given elsewhere) never moves the card in view;
// the second click of a double click never lands on the next card; the end says what is left.
const ROUND = `(() => { const c = document.querySelector('.rd-in'); return {
  at: c?.dataset.card ?? null, cards: document.querySelectorAll('.rd-in').length, left: document.querySelector('.rd-left')?.textContent?.trim() ?? '', gone: !!c?.classList.contains('gone'),
  segs: document.querySelectorAll('.rd-prog i').length, end: document.querySelector('.rd-end .st-ch')?.textContent ?? null, open: new URLSearchParams(location.search).get('open'),
  // V0.merged-card-goes: a merge card on screen has its PR read (change.refresh), which the page asks and not the owner
  sent: (window.__fyrCommands ?? []).filter((x) => x.action !== 'change.refresh' && /answer|settle|park|action|retry/.test(JSON.stringify(x))).length,
  focus: ['INPUT', 'TEXTAREA'].includes(document.activeElement?.tagName), wide: document.documentElement.scrollWidth - innerWidth,
  small: [...document.querySelectorAll('.m-round button')].filter((b) => b.offsetParent && b.getBoundingClientRect().height < 43.5).map((b) => b.className + ': ' + b.textContent) }; })()`;
const ROUND_GRACE = 1100; // a fixed wait on purpose: it measures the pause before a new card takes a key
for (const phone of [false, true]) section(`V0.round ${phone ? "phone" : "desktop"}`, async (h) => {
  const { evaluate, navigate, openScreen, tapCenter, key, waitFor, settle, send } = h;
  const ctx = `V0.round ${phone ? "phone" : "desktop"}`;
  const at = (x) => waitFor(`document.querySelector('.rd-in')?.dataset.card.startsWith(${JSON.stringify(x)})`, { what: `${ctx}: the card ${x}` });
  const letter = (k) => key(k, /\d/.test(k) ? "Digit" + k : "Key" + k.toUpperCase());
  const later = (next) => (phone ? tapCenter(".rd-later", next) : letter("s"));
  try {
    if (phone) {
      await openScreen({ url: "?mock=1", ready: "!!document.querySelector('[data-mk=start-round]')" }, 390, 844);
      await tapCenter("[data-mk=start-round]", "!!document.querySelector('.m-round .rd-in')");
    } else {
      await navigate(`${origin}/?mock=1`, "!!document.querySelector('[data-mk=start-round]')");
      await letter("a");
    }
    await at("decision:t_ask");
    await waitFor(`document.querySelectorAll('.rd-qctx .pv.image').length === 2 && !!document.querySelector('.rd-qctx .rd-qmsg')`, { what: `${ctx}: V0.round-question-context previews and message` });
    const first = await evaluate(ROUND);
    check(first.cards === 1 && first.left === "7 left" && first.segs === 7 && first.sent === 0, `${ctx}: the round does not open on one card of seven (${JSON.stringify(first)})`);
    check(!first.focus && first.wide <= 0 && !first.small.length, `${ctx}: a card takes the focus, runs wide or has a target under 44 px (${JSON.stringify(first)})`);
    const qctx = await evaluate(`(() => {
      const card = document.querySelector('.rd-in .ui-card');
      const ctx = document.querySelector('.rd-in .rd-qctx');
      const abar = document.querySelector('.rd-in .m-abar');
      const imgs = [...document.querySelectorAll('.rd-qctx .pv.image')].map((p) => p.getBoundingClientRect());
      return {
        below: !!(card && ctx && (card.compareDocumentPosition(ctx) & Node.DOCUMENT_POSITION_FOLLOWING)),
        aboveBar: !abar || !!(ctx && (ctx.compareDocumentPosition(abar) & Node.DOCUMENT_POSITION_FOLLOWING)),
        sideBySide: imgs.length === 2 && Math.abs(imgs[0].top - imgs[1].top) < 4,
        stacked: imgs.length === 2 && imgs[1].top >= imgs[0].bottom - 2,
      };
    })()`);
    check(qctx.below && qctx.aboveBar && (phone ? qctx.stacked : qctx.sideBySide), `${ctx}: V0.round-question-context placement (${JSON.stringify(qctx)})`);
    // Tapping a screenshot in the Round opens the full-screen viewer, and Escape returns to the Round (not closing it).
    await evaluate(`document.querySelector('.rd-qctx .pv-img')?.click()`);
    await waitFor(`!!document.querySelector('.pv-full .pv-stage img')`, { what: `${ctx}: V0.round-question-context viewer opens` });
    await key("Escape");
    await waitFor(`!document.querySelector('.pv-full')`, { what: `${ctx}: V0.round-question-context viewer closes` });
    check((await evaluate(ROUND)).at === "decision:t_ask:d_ask", `${ctx}: closing the screenshot viewer left the round`);

    if (phone) await sleep(600); // the tap that opened the round is not a tap on its first card
    await later("document.querySelector('.rd-in')?.dataset.card.startsWith('decision:t_effect')");
    await at("decision:t_effect");
    if (!phone) {
      // A key pressed for the card before never answers the one that just appeared, and the list's keys do nothing.
      await letter("1");
      for (const k of ["e", "z", "j", "Enter"]) await (k === "Enter" ? key(k) : letter(k));
      const early = await evaluate(ROUND);
      check(early.at === "decision:t_effect:d_eff" && early.sent === 0 && !early.open && early.left === "7 left", `${ctx}: a key acted on a card that just appeared, or on the list (${JSON.stringify(early)})`);
    }
    // News while the card is in view: a thread that starts to wait goes last, and the card stays.
    await evaluate(`window.__fyrThread('t_w3', { attention: { state: 'blocked', section: 'needs', reason: 'Waiting on you', since: new Date().toISOString() } })`);
    await waitFor(`document.querySelector('.rd-left')?.textContent.trim() === '8 left'`, { what: `${ctx}: the arrival is counted` });
    const news = await evaluate(ROUND);
    check(news.at === "decision:t_effect:d_eff" && news.segs === 8 && !news.focus, `${ctx}: an arrival moved the card in view (${JSON.stringify(news)})`);

    // The thread behind the card, and back to the same card.
    if (phone) await sleep(600);
    const opened = "new URLSearchParams(location.search).get('open') === 't_effect' && !document.querySelector('.rd')";
    if (phone) await tapCenter(".rd-open", opened);
    else {
      await letter("t");
      await waitFor(opened, { what: `${ctx}: t opens the thread` });
    }
    if (phone) await tapCenter("[aria-label=\"Back to your round\"]", "!!document.querySelector('.rd-in')");
    else await key("Escape");
    await at("decision:t_effect");
    const back = await evaluate(ROUND);
    check(back.left === "8 left" && back.sent === 0, `${ctx}: coming back from the thread changed the round (${JSON.stringify(back)})`);

    // Not yet answers the merge with the thread's own command and goes on.
    await sleep(ROUND_GRACE);
    if (phone) await tapCenter('.rd [data-key="2"]', "document.querySelector('.rd-left')?.textContent.trim() === '7 left'");
    else await letter("2");
    await at("failed:t_fail");
    const answered = await evaluate(ROUND);
    check(answered.left === "7 left" && answered.sent === 1, `${ctx}: Not yet did not answer one card (${JSON.stringify(answered)})`);

    // A double click on Retry retries once; its second click does not press the next card.
    await sleep(ROUND_GRACE);
    const c = await evaluate(`(() => { const r = document.querySelector('.rd [data-key="1"]').getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; })()`);
    if (phone) await tapCenter('.rd [data-key="1"]', "!document.querySelector('.rd-in')?.dataset.card.startsWith('failed:')");
    else
      for (const n of [1, 2])
        for (const type of ["mousePressed", "mouseReleased"]) await send("Input.dispatchMouseEvent", { type, x: c[0], y: c[1], button: "left", clickCount: n });
    await at("blocked:t_block");
    await settle();
    const twice = await evaluate(ROUND);
    check(twice.sent === 2 && !twice.open && twice.left === "6 left", `${ctx}: a double click went through to the next card (${JSON.stringify(twice)})`);

    // Answered somewhere else: the card stays and says so, and Next goes on.
    await evaluate(`window.__fyrThread('t_block', { attention: { state: 'working', section: 'moving' } })`);
    await waitFor(`!!document.querySelector('.rd-in.gone .rd-gone')`, { what: `${ctx}: the card says it was answered elsewhere` });
    check((await evaluate(ROUND)).at.startsWith("blocked:t_block"), `${ctx}: an answer given elsewhere moved the card in view`);
    await sleep(ROUND_GRACE);
    await later("!document.querySelector('.rd-in')?.dataset.card.startsWith('blocked:t_block')");
    await at("decision:t_update");

    // Put off to the end: it says how many are left and Go on starts with them. The host heard of none of it.
    for (let i = 0; i < 16 && !(await evaluate(`!!document.querySelector('.rd-end')`)); i++) {
      await sleep(600);
      await later("true");
    }
    const end = await evaluate(ROUND);
    check(/^\d+ left for later$/.test(end.end ?? "") && end.sent === 2, `${ctx}: putting every card off does not end on what is left (${JSON.stringify(end)})`);
    if (!phone) {
      await key("Escape");
      await waitFor("!document.querySelector('.rd')", { what: `${ctx}: Esc closes the round` });
    }
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// V0.round-merges: the low-risk merges of one project on one card. One press answers each on its own thread; what the
// host refuses and what the owner left out come back alone; one that joins Your move meanwhile never joins the card.
for (const phone of [false, true]) section(`V0.round-merges ${phone ? "phone" : "desktop"}`, async (h) => {
  const { evaluate, navigate, openScreen, tapCenter, key, waitFor } = h;
  const ctx = `V0.round-merges ${phone ? "phone" : "desktop"}`;
  const url = "?mock=1&calm=1&merges=4&refuse=t_effect2&round";
  const ready = "document.querySelectorAll('.rd-m').length === 4";
  const answers = `(window.__fyrCommands ?? []).map((x) => JSON.stringify(x)).filter((x) => /thread\\.answer/.test(x))`;
  try {
    if (phone) await openScreen({ url, ready }, 390, 844);
    else await navigate(`${origin}/${url}`, ready);
    const s = await evaluate(ROUND);
    check(s.left === "4 left" && s.segs === 4 && !s.focus && s.wide <= 0 && !s.small.length, `${ctx}: the shared card (${JSON.stringify(s)})`);
    await evaluate(`window.__fyrThread('t_w3', { attention: { state: 'blocked', section: 'needs', reason: 'Waiting on you', since: new Date().toISOString() } })`);
    await waitFor(`document.querySelector('.rd-left')?.textContent.trim() === '5 left'`, { what: `${ctx}: the arrival is counted` });
    check((await evaluate("document.querySelectorAll('.rd-m').length")) === 4, `${ctx}: an arrival joined the card`);

    // A merge's own thread, and back; what was left out stays left out.
    await evaluate(`document.querySelector('.rd-m[data-id=t_effect4] input').click()`);
    await sleep(600);
    const opened = "new URLSearchParams(location.search).get('open') === 't_effect3' && !document.querySelector('.rd')";
    if (phone) await evaluate(`document.querySelector('.rd-m[data-id=t_effect3] .rd-open').scrollIntoView({ block: 'center' })`);
    if (phone) await tapCenter(".rd-m[data-id=t_effect3] .rd-open", opened);
    else {
      await evaluate(`document.querySelector('.rd-m[data-id=t_effect3] .rd-open').click()`);
      await waitFor(opened, { what: `${ctx}: the merge's thread` });
    }
    if (phone) await tapCenter('[aria-label="Back to your round"]', ready);
    else {
      await key("Escape");
      await waitFor(ready, { what: `${ctx}: back on the shared card` });
    }
    const btn = await evaluate(`document.querySelector('.rd [data-key="1"]').textContent`);
    check(btn.startsWith("Merge 3") && (await evaluate(`${answers}.length`)) === 0, `${ctx}: the merge left out came back in (${btn})`);

    // One press: an answer on each thread. The refused one is next, alone, then the one left out.
    await sleep(ROUND_GRACE);
    if (phone) await tapCenter('.rd [data-key="1"]', "document.querySelector('.rd-in')?.dataset.card.startsWith('decision:t_effect2')");
    else await key("1", "Digit1");
    await waitFor(`document.querySelector('.rd-in')?.dataset.card.startsWith('decision:t_effect2')`, { what: `${ctx}: the refused merge alone` });
    const sent = await evaluate(answers);
    const end = await evaluate(ROUND);
    check(sent.length === 3 && ["t_effect", "t_effect2", "t_effect3"].every((id) => sent.some((x) => x.includes(`"${id}"`))) && end.left === "3 left", `${ctx}: one press did not answer three merges and keep two (${JSON.stringify({ sent, end })})`);
    await sleep(600);
    if (phone) await tapCenter(".rd-later", "document.querySelector('.rd-in')?.dataset.card.startsWith('decision:t_effect4')");
    else await key("s", "KeyS");
    await waitFor(`document.querySelector('.rd-in')?.dataset.card.startsWith('decision:t_effect4')`, { what: `${ctx}: the merge left out alone` });
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// V0.home-next-decision: the status screen leads with one of three states, on both fronts. Your move: the first thread
// of Your move as a card with its one button (and Enter on the desktop, which opens it), at most two lines under it, and
// Today folded. All clear: "Nothing needs you", a still strip with a segment per moving thread and no card. Host
// unreachable: its own heading in signal ink and neither card nor all clear. Nothing on the screen takes the focus.
for (const [w, hh, phone] of [[1280, 800, false], [390, 844, true]]) section(`V0.home-next-decision ${phone ? "phone" : "desktop"}`, async (h) => {
  const { send, evaluate, navigate, openScreen, key, waitFor } = h;
  const ctx = `V0.home-next-decision ${phone ? "phone" : "desktop"}`;
  const ready = "!!document.querySelector('.home[data-mode]')";
  const go = async (q) => {
    if (phone) await openScreen({ url: `?mock=rail${q}&status`, ready }, w, hh);
    else {
      await send("Emulation.setTouchEmulationEnabled", { enabled: false });
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/?mock=rail${q}`, ready);
    }
  };
  const STATE = `(() => {
    const home = document.querySelector('.home[data-mode]');
    const r = (e) => e && e.getBoundingClientRect();
    const go = document.querySelector('.home .st-card .st-go');
    const fold = document.querySelector('.home .st-fold');
    return {
      mode: home.dataset.mode,
      card: document.querySelector('.home .st-card')?.dataset.id ?? null,
      goH: go ? r(go).height : 0, goText: go?.textContent ?? '',
      lines: [...document.querySelectorAll('.home .st-nl')].map((b) => r(b).height),
      foldOpen: !!fold?.open, nums: !!document.querySelector('.home .st-nums'),
      clear: document.querySelector('.home .st-clear .st-ch')?.textContent ?? null,
      segs: [...document.querySelectorAll('.home .st-seg')].map((e) => ({ h: r(e).height, barH: parseFloat(getComputedStyle(e, '::before').height) || r(e).height, anim: getComputedStyle(e).animationName })),
      off: document.querySelector('.home .st-off .st-ch')?.textContent?.trim() ?? null,
      offColor: document.querySelector('.home .st-off .st-ch') ? getComputedStyle(document.querySelector('.home .st-off .st-ch')).color : null,
      clearColor: null,
      focus: document.activeElement === document.body || !document.activeElement,
      overflow: document.querySelector('.home .st-body').scrollWidth > document.querySelector('.home .st-body').clientWidth + 1,
    };
  })()`;
  try {
    // Your move: on phone, leads with the NextDecision card; on desktop with inbox list open, HomeScreen de-duplicates
    // redundant NextDecision and HostMeters/Quotas (showing calm status), and reveals NextDecision when the list is hidden (\).
    await go("");
    const n = await evaluate(STATE);
    if (phone) {
      const first = await evaluate(`document.querySelector('.home .st-card')?.dataset.id`);
      check(n.mode === "next" && n.card && n.card === first, `${ctx}: Your move does not lead with the first needs row as a card (${JSON.stringify({ n, first })})`);
      check(n.lines.length <= 2, `${ctx}: more than two lines under the card (${n.lines.length})`);
      check(!n.foldOpen && !n.nums, `${ctx}: Today is not folded (${JSON.stringify(n)})`);
      check(n.focus && !n.overflow, `${ctx}: the status screen took focus or scrolls sideways`);
      check(n.goH >= 44 && n.lines.every((x) => x >= 44), `${ctx}: a target is under 44 px (${JSON.stringify(n)})`);
      check(!/Enter/.test(n.goText), `${ctx}: the phone names a key (${n.goText})`);
    } else {
      const dedup = await evaluate(`({ hosts: !!document.querySelector('.home .st-hosts'), qs: !!document.querySelector('.home .st-qs'), keys: !!document.querySelector('.home .st-keys') })`);
      check(n.mode === "next" && !n.card && /\d+ in Your move/.test(n.clear ?? "") && !dedup.hosts && !dedup.qs && dedup.keys, `${ctx}: Desktop HomeScreen with inbox open should de-duplicate NextDecision and meters (${JSON.stringify({ n, dedup })})`);
      check(!n.foldOpen && !n.nums && n.focus && !n.overflow, `${ctx}: calm desktop HomeScreen layout (${JSON.stringify(n)})`);
      // Hide the inbox list (\): NextDecision and HostMeters/Quotas appear, and Enter opens the card's thread.
      const first = await evaluate(`document.querySelector('#sec-needs [data-id]')?.dataset.id`);
      await send("Input.dispatchKeyEvent", { type: "keyDown", key: "\\", code: "Backslash", text: "\\" });
      await send("Input.dispatchKeyEvent", { type: "keyUp", key: "\\", code: "Backslash" });
      await waitFor(`!!document.querySelector('.home .st-card')`, { what: "NextDecision when inbox list is hidden" });
      const nh = await evaluate(STATE);
      check(nh.mode === "next" && nh.card === first && /Enter/.test(nh.goText) && nh.lines.length <= 2, `${ctx}: hiding inbox list does not show NextDecision (${JSON.stringify({ nh, first })})`);
      await key("Enter");
      await waitFor(`new URLSearchParams(location.search).get('open') === ${JSON.stringify(nh.card)}`, { soft: true });
      check((await evaluate(`new URLSearchParams(location.search).get('open')`)) === nh.card, `${ctx}: Enter does not open the card's thread`);
      // Restore list preference so subsequent desktop sections see the list open.
      await evaluate(`localStorage.removeItem('fyr.list')`);
    }
    // All clear.
    await go("&calm=1");
    const c = await evaluate(STATE);
    const moving = Number((await evaluate(`document.querySelector('.home .st-cl')?.textContent ?? ''`)).match(/^(\d+) agents? moving/)?.[1] ?? 0);
    check(c.mode === "clear" && c.clear === "Nothing needs you" && !c.card && c.off === null, `${ctx}: all clear is not the screen's news (${JSON.stringify(c)})`);
    check(c.segs.length > 0 && c.segs.length === moving, `${ctx}: the strip has ${c.segs.length} segments for the line's ${moving} moving`);
    check(c.segs.every((x) => x.anim === "none" && (phone ? x.h >= 44 && x.barH <= 6 : x.h <= 6)), `${ctx}: the strip moves, is not thin, or lacks 44 px phone touch height (${JSON.stringify(c.segs)})`);
    check(c.focus && !c.overflow, `${ctx}: all clear took the focus or scrolls sideways (${JSON.stringify(c)})`);
    // Host unreachable: never the all-clear screen, not even with the last copy's asks.
    await go("&conn=offline");
    const o = await evaluate(STATE);
    check(o.mode === "off" && o.off === "Host unreachable" && o.clear === null && !o.card, `${ctx}: unreachable can pass for another state (${JSON.stringify(o)})`);
    const signal = await evaluate(`getComputedStyle(document.documentElement).getPropertyValue('--signal-ink').trim()`);
    check(!!o.offColor && o.offColor !== (await evaluate(`getComputedStyle(document.querySelector('.home .st-day')).color`)), `${ctx}: unreachable's heading is not in signal ink (${o.offColor} vs ${signal})`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// V0.status-today-first: today's numbers show without a press, on the first screen when nothing needs the owner; the page
// is one scroll with the hosts and quotas after the content; nothing overlaps or is cut with long names and six quotas.
for (const [w, hh, phone] of [[390, 844, true], [360, 640, true], [1280, 800, false]]) section(`V0.status-today-first ${w}x${hh}`, async (h) => {
  const { send, evaluate, navigate, openScreen, waitFor } = h;
  for (const fleet of [1, 3]) for (const [state, q] of [["clear", "&calm=1"], ["next", ""], ["off", "&conn=offline"]]) {
    const ctx = `V0.status-today-first ${w}x${hh} ${fleet} host(s) ${state}`;
    try {
      const url = `?mock=rail&fleet=${fleet}${q}`;
      const ready = "!!document.querySelector('.home[data-mode] .st-sum')";
      if (phone) await openScreen({ url: `${url}&status`, ready }, w, hh);
      else {
        await send("Emulation.setTouchEmulationEnabled", { enabled: false });
        await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
        // The list hidden: the desktop then shows the hosts and quotas here too.
        await navigate(`${origin}/${url}`, ready, { "fyr.list": "0" });
      }
      // V0.calm-5x: calm hosts and full quotas fold under Hosts and quotas in .st-sys; open that disclosure to verify every host and quota cell.
      await waitFor(`document.querySelector('.home').dataset.mode === '${state}' && !!document.querySelector('.home .st-sys') && !document.querySelector('.home .st-sum .skel')`, { what: "the state, system strip and tokens" });
      await evaluate(`document.querySelectorAll('.home .st-sys .st-fold').forEach((d) => { d.open = true; })`);
      await waitFor(`document.querySelectorAll('.home .st-q').length === 6`, { what: "six quotas inside Hosts and quotas" });
      const s = await evaluate(`(() => {
        const home = document.querySelector('.home'), all = (q) => [...home.querySelectorAll(q)], box = (e) => e.getBoundingClientRect();
        const sum = box(home.querySelector('.st-sum')), lead = home.querySelector('.st-next,.st-clear,.st-off'), down = home.querySelector('.st-down');
        const inner = all('*').filter((e) => /auto|scroll/.test(getComputedStyle(e).overflowY) && e.scrollHeight > e.clientHeight + 1).map((e) => e.className);
        all('.st-vers').forEach((e) => { e.open = true; }); // one host in the mock says no version
        const parts = all('.st-host,.st-q,.st-ver,.st-num,.st-keys').map((e) => ({ c: e.className, t: e.textContent.slice(0, 40), ...box(e).toJSON() }));
        const over = [];
        parts.forEach((a, i) => parts.slice(i + 1).forEach((b) => { if (a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1) over.push([a.t, b.t]); }));
        const cut = all('.st-host *,.st-q *,.st-ver,.st-num *').filter((e) => !e.closest('.hmb,.hmark') && e.clientWidth && (e.scrollWidth > e.clientWidth + 1 || (getComputedStyle(e).overflowY === 'hidden' && e.scrollHeight > e.clientHeight + 1))).map((e) => e.className + ': ' + e.textContent.slice(0, 40));
        return {
          mode: home.dataset.mode, nums: all('.st-sum b').map((b) => b.textContent), sumBottom: sum.bottom, vh: innerHeight,
          order: box(lead).bottom <= sum.top && (!down || (box(lead).bottom <= box(down).top && box(down).bottom <= sum.top)) && sum.bottom <= box(home.querySelector('.st-sys')).top,
          pinned: Math.round(box(home.querySelector('.st-sys')).top - box(home.querySelector('.st-body')).bottom), inner, over, cut,
          sideways: home.scrollWidth - home.clientWidth, keys: all('.hmk').map((e) => e.textContent), qH: Math.min(...all('.st-q button').map((b) => box(b).height)),
          hosts: all('.st-host').length, foldOpen: home.querySelector('.st-body .st-fold').open, focus: document.activeElement === document.body || !document.activeElement,
        };
      })()`);
      const say = JSON.stringify(s);
      check(s.mode === state, `${ctx}: the wrong state (${say})`);
      check(s.nums.length === 3 && s.nums.every((x) => /\d|–/.test(x)) && !s.foldOpen, `${ctx}: today's three numbers do not show, or the chart is not folded (${say})`);
      if (state === "clear") check(s.sumBottom <= s.vh, `${ctx}: today's numbers are below the first screen (${say})`);
      check(s.order && s.pinned >= -1 && s.inner.length === 0, `${ctx}: the order is wrong, the foot covers the content, or a part scrolls by itself (${say})`);
      check(s.over.length === 0 && s.cut.length === 0 && s.sideways <= 1, `${ctx}: something overlaps, is cut or scrolls sideways (${say})`);
      check(!s.keys.some((k) => /^(ld|job)$/.test(k)) && s.hosts === fleet, `${ctx}: code words, or not every host (${say})`);
      check(s.focus && (!phone || s.qH >= 44), `${ctx}: the page took the focus or a quota is under 44 px (${say})`);
      const end = await evaluate(`(() => { const home = document.querySelector('.home'); home.scrollTop = 1e6; return document.querySelector('.home .st-sys').getBoundingClientRect().bottom - home.getBoundingClientRect().bottom; })()`);
      check(end <= 1, `${ctx}: the end of the page cannot be reached (${end})`);
    } catch (e) {
      failures.push(`${ctx}: ${e.message}`);
    }
  }
  if (!phone) await evaluate(`localStorage.removeItem('fyr.list')`);
});

// V0.menu-portal: the desktop project menu reaches past the inbox's edge, over the open thread's header; the header
// (its own stacking context) must not draw over the menu's entries.
section("V0.menu-portal desktop", async (h) => {
  const { send, evaluate, navigate, settle } = h;
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/?mock=rail&open=t_mapperf`, "!!document.querySelector('.th .thh') && !!document.querySelector('.ib .pfb')");
  await settle();
  const m = await evaluate(`(async () => { const xs = await ${LENS_ITEMS(".ib .pfb")}; const b = document.querySelector('.ib .pfb').getBoundingClientRect(), ib = document.querySelector('.ib').getBoundingClientRect(); return { xs, reach: b.left + 200 > ib.right }; })()`);
  check(m.xs.length > 1 && m.reach, `V0.menu-portal: the menu does not reach past the inbox, so the check proves nothing (${JSON.stringify(m)})`);
  check(m.xs.every((x) => x.top), `V0.menu-portal: something draws over the project menu (${JSON.stringify(m.xs)})`);
});

// SPEC 0.5 V0.134, V0.169: the filter rows, the same on the desktop and the phone. 1 one host: no host row; every project
// chip has a thread in view, and folding the sections takes their projects' chips away. 2 two hosts: row 1 is a switch,
// one segment per host in the owner's order, all on, with its dot and count, above row 2. 3 turning host-b off hides its
// threads, drops the projects only it has from row 2, is remembered, and leaves desk as the last host on, which cannot
// be turned off. 4 a host turned off stays when its threads are folded away; the empty state names it; Clear filter
// turns every host on. 5 V0.134's one-host filter is dropped.
for (const [w, hh, phone] of [[1280, 800, false], [390, 844, true]]) section(`V0.169 ${phone ? "phone" : "desktop"}`, async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen, shot } = h;
  const ctx = `V0.169 ${phone ? "phone" : "desktop"}`;
try {
  const root = phone ? ".m-screen " : ".ib ";
  const go = async (url, storage) => {
    if (phone) await openScreen({ url, storage, ready: "!!document.querySelector('.m-list')" }, w, hh);
    else {
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, "!!document.querySelector('.ib .list')", storage);
    }
  };
  const click = async (sel, until) => {
    await evaluate(`document.querySelector(${JSON.stringify(sel)}).click()`);
    await waitFor(until, { soft: true });
    await settle();
  };
  const seg = (name) => `${root}.hfrow .hft[aria-label^="${name},"]`;
  const secHead = (k) => (phone ? `#m-sec-${k} .m-sec` : `#sec-${k} .sec`);
  const STATE = `(async () => {
    const box = (e) => e?.getBoundingClientRect();
    const rows = [...document.querySelectorAll(${JSON.stringify(phone ? ".m-list .m-mv" : ".ib .list [data-id]")})];
    return {
      hosts: [...document.querySelectorAll('${root}.hfrow .hft')].map((b) => ({ name: b.getAttribute('aria-label').split(',')[0], on: b.getAttribute('aria-pressed') === 'true', words: !!b.querySelector('.nm'), w: Math.round(box(b).width), n: b.querySelector('.hn')?.textContent ?? '', struck: getComputedStyle(b.querySelector('.hn')).textDecorationLine, dot: (() => { const m = b.querySelector('.hmark'); return m ? m.className + ':' + m.dataset.glyph : null; })(), h: Math.round(box(b).height) })),
      projects: await ${LENS_PROJECTS(root)},
      // V0.lens-quiet: the project filter is beside the search field (desktop) or in the lens row (phone), above the hosts.
      order: (() => { const a = box(document.querySelector('${root}.hfrow')), b = box(document.querySelector('${root}.pfb')); return a && b ? b.bottom <= a.top + 0.5 : null; })(),
      fits: [...document.querySelectorAll('${root}.hfrow, ${root}.pfb')].every((e) => box(e).right <= innerWidth + 0.5),
      // The phone rows carry their host's mark (V0.170); the desktop rows too, but there the ids say it.
      // V0.rows-quiet: a row without a mark is the default host's (desk, the first).
      rowHosts: [...new Set(rows.map((r) => (${JSON.stringify(phone)} ? r.querySelector('.rhm .hmark')?.dataset.host ?? 'desk' : r.dataset.id) ?? ''))],
      rows: rows.filter((r) => !r.matches('.guest') && !r.querySelector('.guest')).length, // V0.192: the open thread's row is not the filter's
      empty: document.querySelector(${JSON.stringify(phone ? ".m-fempty" : ".fempty")})?.innerText ?? null,
      stored: localStorage.getItem('fyr.hostsOff'),
      old: localStorage.getItem('fyr.hostFilter'),
    };
  })()`;
  // 1. One host: no host row; folded sections are not considered.
  await go("?mock=rail");
  const one = await evaluate(STATE);
  check(one.hosts.length === 0 && !(await evaluate(`!!document.querySelector('${root}.hfrow')`)), `${ctx}: one host shows a host row (${JSON.stringify(one.hosts)})`);
  check(one.projects.length > 1 && one.projects.every((c) => c.n >= 1), `${ctx}: a project chip without a thread in view (${JSON.stringify(one.projects)})`);
  // Fold Needs, Working and Seen (V0.calm-5x: Working starts folded and Seen starts peeking unread, so click Needs once,
  // and click Seen twice to expand then explicitly fold it): only the pinned threads' projects keep a chip.
  await click(secHead("needs"), "true");
  await click(secHead("seen"), "true");
  await click(secHead("seen"), "true");
  const foldedAll = await evaluate(`(async () => ({ s: await ${STATE}, pinned: document.querySelectorAll(${JSON.stringify(phone ? "#m-sec-pinned .m-mv" : "#sec-pinned [data-id]")}).length }))()`);
  check(foldedAll.s.projects.length <= one.projects.length, `${ctx}: folding the sections (${JSON.stringify({ before: one.projects.map((c) => c.name), after: foldedAll.s.projects, pinned: foldedAll.pinned })})`);
  await evaluate(`localStorage.removeItem('fyr.sectionOpen')`); // V0.186: the folds outlive a reload; the rest starts unfolded
  // 2. Two hosts: the switch, all on, in the owner's order, above the projects. 5: V0.134's old key filters nothing
  //    (V0.old-routes-end: it is no longer removed; nothing reads it).
  await go("?mock=rail&hosts=2&hostOrder=host-b,desk", { "fyr.hostFilter": "desk" });
  const two = await evaluate(STATE);
  check(JSON.stringify(two.hosts.map((c) => c.name)) === JSON.stringify(["host-b", "desk"]) && two.hosts.every((c) => c.on && Number(c.n) >= 1), `${ctx}: the host switch (${JSON.stringify(two.hosts)})`);
  // V0.204: a pill is its mark and its count, whatever the host is called.
  check(two.hosts.every((c) => !c.words && c.w <= 72), `${ctx}: a host pill is too wide or carries the name (${JSON.stringify(two.hosts)})`);
  // V0.170: the segments carry the host's mark (an offline host's with its ring).
  check(two.hosts[0]?.dot === "hmark off:server" && two.hosts[1]?.dot === "hmark:laptop", `${ctx}: the hosts' marks (${JSON.stringify(two.hosts.map((c) => c.dot))})`);
  check(two.order === true && two.fits, `${ctx}: the project filter is not above the host row, or one runs past the edge (${JSON.stringify({ order: two.order, fits: two.fits })})`);
  check(two.stored === null && two.rows > 2, `${ctx}: V0.134's one-host filter still applies (${JSON.stringify({ old: two.old, stored: two.stored, rows: two.rows })})`);
  if (phone) check(two.hosts.every((c) => c.h >= 36) && two.projects.every((c) => c.h >= 32), `${ctx}: a host segment under 36 px or a project entry under 32 px on the phone`);
  await shot(`host-rows-${phone ? "phone" : "desktop"}.png`);
  // 3. host-b off: its threads go, its projects fall out of row 2, remembered; desk is the last one on.
  await click(seg("host-b"), `localStorage.getItem('fyr.hostsOff') === '["M3RS-QX7P-5LKA-2WNE"]'`);
  const off = await evaluate(STATE);
  check(off.hosts[0]?.on === false && off.hosts[0]?.n === two.hosts[0]?.n && off.hosts[0]?.struck === "line-through" && off.hosts[1]?.on && off.hosts[1]?.struck === "none", `${ctx}: host-b off (${JSON.stringify(off.hosts)})`);
  check(off.rows >= 1 && off.rows < two.rows && off.rowHosts.every((x) => (phone ? x === "desk" : !["t_lasso", "t_triage"].includes(x))), `${ctx}: a host-b thread with host-b off (${JSON.stringify({ rowHosts: off.rowHosts, rows: off.rows, before: two.rows })})`);
  const gone = two.projects.map((c) => c.name).filter((n) => !off.projects.some((c) => c.name === n));
  check(gone.includes("acme/ops") && off.projects.every((c) => c.n >= 1 && two.projects.some((d) => d.name === c.name)), `${ctx}: host-b's projects do not fall out of row 2 (${JSON.stringify({ before: two.projects.map((c) => c.name), after: off.projects })})`);
  await shot(`host-rows-off-${phone ? "phone" : "desktop"}.png`);
  await go("?mock=rail&hosts=2&hostOrder=host-b,desk");
  const again = await evaluate(STATE);
  check(again.hosts[0]?.on === false && again.rows === off.rows, `${ctx}: the hosts turned off are not remembered on this device (${JSON.stringify(again.hosts)})`);
  await click(seg("host-b"), `!localStorage.getItem('fyr.hostsOff')`);
  check((await evaluate(STATE)).hosts.every((c) => c.on), `${ctx}: host-b back on`);
  // V0.204: a click on the only host on ends the host filter.
  await click(seg("host-b"), `localStorage.getItem('fyr.hostsOff') === '["M3RS-QX7P-5LKA-2WNE"]'`);
  await click(seg("desk"), `!localStorage.getItem('fyr.hostsOff')`);
  const ended = await evaluate(STATE);
  check(ended.stored === null && ended.hosts.every((c) => c.on) && ended.rows === two.rows, `${ctx}: the only host on did not end the host filter (${JSON.stringify({ stored: ended.stored, hosts: ended.hosts, rows: ended.rows })})`);
  // 4. desk off, then fold Needs and Finished (host-b's threads are there): desk stays off; the empty state; Clear filter.
  await click(seg("desk"), `localStorage.getItem('fyr.hostsOff') === '["F7QK-2M9X-AB34-CD56"]'`);
  await click(secHead("needs"), "true");
  // V0.calm-5x: Finished starts peeking unread (undefined), so click once to expand and once to fold it closed.
  await click(secHead("seen"), "true");
  await click(secHead("seen"), `!!document.querySelector(${JSON.stringify(phone ? ".m-fempty" : ".fempty")})`);
  const folded = await evaluate(STATE);
  check(folded.hosts.some((c) => c.name === "desk" && !c.on), `${ctx}: the host turned off after the other host's threads were folded away (${JSON.stringify(folded.hosts)})`);
  check(/^No threads in view with desk hidden\.\s*\d+ more in folded sections?\.\s*Clear filter$/.test(folded.empty ?? ""), `${ctx}: the empty state "${folded.empty}"`);
  await shot(`host-rows-empty-${phone ? "phone" : "desktop"}.png`);
  await click(`${phone ? ".m-fempty" : ".fempty"} .fe3`, `!localStorage.getItem('fyr.hostsOff')`);
  const cleared = await evaluate(STATE);
  check(cleared.empty === null && cleared.stored === null, `${ctx}: Clear filter (${JSON.stringify(cleared)})`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// SPEC V0.207: Settings → This device hides a host or a project on this device, on the desktop and the phone: it leaves
// the inbox and the filters, Settings keeps it, and the last host shown cannot be turned off.
for (const [w, hh, phone] of [[1280, 800, false], [390, 844, true]]) section(`V0.207 ${phone ? "phone" : "desktop"}`, async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen, shot } = h;
  const ctx = `V0.207 ${phone ? "phone" : "desktop"}`;
try {
  const root = phone ? ".m-screen " : ".ib ";
  const go = async (url, ready, storage) => {
    if (phone) await openScreen({ url, storage, ready }, w, hh);
    else {
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, ready, storage);
    }
  };
  const LIST = phone ? "!!document.querySelector('.m-list')" : "!!document.querySelector('.ib .list')";
  const SETTINGS = phone ? "?mock=rail&hosts=2&settings=device" : "?mock=rail&hosts=2&dialog=settings&page=device";
  const sw = (label) => `button[aria-label=${JSON.stringify(label)}]`;
  const INBOX = `(async () => ({
    hostRow: !!document.querySelector('${root}.hfrow'),
    projects: (await ${LENS_PROJECTS(root)}).map((x) => x.name),
    stored: localStorage.getItem('fyr.hidden'),
  }))()`;
  await go("?mock=rail&hosts=2", LIST, { "fyr.hidden": null, "fyr.hostsOff": null, "fyr.projectFilter": null });
  const before = await evaluate(INBOX);
  check(before.hostRow && before.projects.includes("acme/ops"), `${ctx}: the start (${JSON.stringify(before)})`);
  // 1. The host's switch in Settings.
  // V0.settings-ia: the list is a folded overview while everything shows ("Everything shows"); the owner opens it.
  // (It opens by itself while something is hidden, and the device remembers the press.)
  await go(SETTINGS, `!!document.querySelector('section[aria-label="Shown on this device"] .sg-fb')`, { "fyr.settingsFold": null });
  const fold = await evaluate(`({ shut: document.querySelector('section[aria-label="Shown on this device"] .sg-fb')?.getAttribute('aria-expanded'), sum: document.querySelector('section[aria-label="Shown on this device"] .sg-sum')?.textContent ?? '' })`);
  check(fold.shut === "false" && fold.sum === "Everything shows", `${ctx}: the list of what this device shows is not folded with its state (${JSON.stringify(fold)})`);
  await evaluate(unfold("Shown on this device"));
  await waitFor(`!!document.querySelector(${JSON.stringify(sw("Show host host-b"))})`);
  await evaluate(`document.querySelector(${JSON.stringify(sw("Show host host-b"))}).click()`);
  await waitFor(`!!localStorage.getItem('fyr.hidden')`, { soft: true });
  await settle();
  // The mock has more hosts: hide them too, so desk is the last one shown.
  const others = await evaluate(`[...document.querySelectorAll('button[aria-label^="Show host "][aria-checked="true"]')].map((b) => b.getAttribute('aria-label')).filter((l) => l !== "Show host desk")`);
  for (const l of others) {
    await evaluate(`document.querySelector(${JSON.stringify(sw(l))}).click()`);
    await waitFor(`document.querySelector(${JSON.stringify(sw(l))}).getAttribute('aria-checked') === 'false'`, { soft: true });
  }
  await settle();
  const page = await evaluate(`({ last: document.querySelector(${JSON.stringify(sw("Show host desk"))})?.disabled, kept: !!document.querySelector(${JSON.stringify(sw("Show host host-b"))}), fits: document.documentElement.scrollWidth <= innerWidth })`);
  check(page.last === true && page.kept && page.fits, `${ctx}: Settings after hiding a host (${JSON.stringify(page)})`);
  await shot(`hidden-settings-${phone ? "phone" : "desktop"}.png`);
  // 2. The host is gone from the inbox, with its projects, and stays gone.
  await go("?mock=rail&hosts=2", LIST);
  const gone = await evaluate(INBOX);
  check(!gone.hostRow && !gone.projects.includes("acme/ops") && !!gone.stored, `${ctx}: a hidden host still shows (${JSON.stringify(gone)})`);
  // 3. A hidden project: gone from the row, the others stay.
  const pick = before.projects.find((n) => n !== "acme/ops");
  await go(SETTINGS, `!!document.querySelector(${JSON.stringify(sw("Show host host-b"))})`, { "fyr.hidden": null, "fyr.settingsFold": JSON.stringify({ "device:shown": true }) });
  await evaluate(`document.querySelector(${JSON.stringify(sw(`Show project ${pick}`))}).click()`);
  await waitFor(`!!localStorage.getItem('fyr.hidden')`, { soft: true });
  await go("?mock=rail&hosts=2", LIST);
  const noProject = await evaluate(INBOX);
  check(noProject.hostRow && !noProject.projects.includes(pick) && noProject.projects.includes("acme/ops"), `${ctx}: a hidden project still shows (${JSON.stringify({ pick, noProject })})`);
  await evaluate(`localStorage.removeItem('fyr.hidden')`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// SPEC 0.5 V0.170: each host's mark (a circle with its machine's glyph in its colour), the same everywhere, on the
// desktop and the phone. 1 one host: no mark on rows. 2 two hosts: every row has its host's mark before the project's
// icon, named by its tooltip, without overlap, and the title keeps its two lines; the phone rows no longer say the host
// in words (an offline one still does); the host switch's segments use the mark. 3 the thread header, Settings → Hosts
// (a laptop, a server, a desktop, each its own colour), the load meters and the Host field.
for (const [w, hh, phone] of [[1280, 800, false], [390, 844, true]]) section(`V0.170 ${phone ? "phone" : "desktop"}`, async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen, shot } = h;
  const ctx = `V0.170 ${phone ? "phone" : "desktop"}`;
try {
  const go = async (url, ready) => {
    if (phone) await openScreen({ url, ready }, w, hh);
    else {
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, ready);
    }
    await settle();
  };
  const listReady = phone ? "!!document.querySelector('.m-list .hd')" : "!!document.querySelector('.ib .list .hd')";
  // V0.rows-quiet: a row carries its host's mark only off the default host (desk) or when its host is offline, by its
  // age, never as a second icon before the title.
  const ROWS = `[...document.querySelectorAll(${JSON.stringify(phone ? ".m-list .hd" : ".ib .list .hd")})].map((hd) => {
    const row = hd.parentElement, m = row.querySelector('.rhm .hmark'), t = hd.querySelector('.t'), age = row.querySelector(':scope > .age');
    const mb = m?.getBoundingClientRect(), tb = t.getBoundingClientRect(), lh = parseFloat(getComputedStyle(t).lineHeight);
    return { host: m?.dataset.host ?? null, title: m?.getAttribute('title') ?? null, label: m?.getAttribute('aria-label') ?? null, lead: !!hd.querySelector('.rhm'), byAge: !!m && !!age?.contains(m) && mb.left >= tb.right - 0.5, icons: hd.querySelectorAll('.rpi, .rhm').length, lines: Math.round(tb.height / lh), words: !!hd.closest('.m-mv')?.querySelector('.m-hostn') };
  })`;
  // 1. One host: no marks on rows.
  await go("?mock=rail", listReady);
  const one = await evaluate(ROWS);
  check(one.length > 3 && one.every((r) => r.host === null), `${ctx}: one host shows host marks on rows (${JSON.stringify(one.slice(0, 2))})`);
  // 2. Two hosts.
  await go("?mock=rail&hosts=2", listReady);
  const rows = await evaluate(ROWS);
  const marked = rows.filter((r) => r.host);
  check(rows.length > 3 && rows.every((r) => !r.lead && r.icons === 1 && (r.lines === 1 || r.lines === 2)), `${ctx}: a row with two icons before its title, or a title not one or two lines (${JSON.stringify(rows.filter((r) => !(!r.lead && r.icons === 1 && (r.lines === 1 || r.lines === 2))).slice(0, 3))})`);
  check(marked.length >= 1 && marked.every((r) => r.title?.startsWith(r.host) && r.label?.startsWith("Host ") && r.byAge), `${ctx}: a host's mark not by the age (${JSON.stringify(marked.filter((r) => !r.byAge).slice(0, 3))})`);
  check(marked.some((r) => r.host === "host-b" && r.title === "host-b · offline") && rows.every((r) => r.host !== "desk") && rows.some((r) => !r.host), `${ctx}: the rows' hosts: only host-b marked, desk (the default) not (${JSON.stringify([...new Set(rows.map((r) => r.title))])})`);
  if (phone) {
    check(rows.every((r) => !r.words), `${ctx}: a phone row still names its host in words`);
    check(await evaluate(`[...document.querySelectorAll('.m-list .m-off')].some((e) => e.textContent === 'host-b offline')`), `${ctx}: an offline host's row no longer says so`);
  }
  const segs = await evaluate(`[...document.querySelectorAll('${phone ? ".m-screen" : ".ib"} .hfrow .hft')].map((b) => ({ mark: b.querySelector('.hmark')?.dataset.host ?? null, dot: !!b.querySelector('.hdot') }))`);
  check(segs.length === 2 && segs.every((s) => s.mark && !s.dot), `${ctx}: the host switch's segments (${JSON.stringify(segs)})`);
  await shot(`host-marks-${phone ? "phone" : "desktop"}.png`);
  // 3. The thread header.
  // V0.quiet-header: the host, with its mark, is in the details the header's line opens
  const dl = phone ? ".m-chipsd" : ".thh .tdc";
  await go("?mock=rail&hosts=2&open=t_mapperf", `!!document.querySelector('${dl}')`);
  await evaluate(`document.querySelector('${dl}').click()`);
  await waitFor(`!!document.querySelector('.tdhost .hmark')`, { what: "the details' host" });
  const hc = await evaluate(`(() => { const c = document.querySelector('.tdhost'); return { mark: c?.querySelector('.hmark')?.dataset.host ?? null, text: c?.textContent ?? '' }; })()`);
  check(hc.mark === "desk" && hc.text === "desk", `${ctx}: the details' host (${JSON.stringify(hc)})`);
  // Settings → Hosts: a laptop, a server, a desktop, each its own colour.
  await go(phone ? "?mock=rail&hosts=2&settings=hosts" : "?mock=rail&hosts=2&dialog=settings&page=hosts", `document.querySelectorAll('.sr.host .hmark').length === 4`);
  const sh = await evaluate(`[...document.querySelectorAll('.sr.host .hmark')].map((m) => ({ host: m.dataset.host, glyph: m.dataset.glyph, color: getComputedStyle(m).color }))`);
  const g = Object.fromEntries(sh.map((x) => [x.host, x.glyph]));
  check(g.desk === "laptop" && g["host-b"] === "server" && g.lab === "monitor" && g["old-nuc"] === "server", `${ctx}: Settings → Hosts glyphs (${JSON.stringify(g)})`);
  check(new Set(sh.map((x) => x.color)).size === sh.length, `${ctx}: two hosts share a colour (${JSON.stringify(sh)})`);
  await shot(`host-marks-settings-${phone ? "phone" : "desktop"}.png`);
  // The load meters (the desktop rail; the phone's strip in the inbox header) name each host with its mark.
  await go("?mock=rail&hosts=2", listReady);
  const lm = await evaluate(`[...document.querySelectorAll('.hmn')].map((n) => n.querySelector('.hmark')?.dataset.host ?? null)`);
  check(lm.length >= 2 && lm.every(Boolean), `${ctx}: a load meter's host without its mark (${JSON.stringify(lm)})`);
  // The Host field (New project): the picked host's mark beside the list.
  const root = phone ? ".m-app" : ".setpane";
  await go(phone ? "?mock=rail&hosts=2&settings=projects" : "?mock=rail&hosts=2&dialog=settings&page=projects", `document.querySelectorAll('${root} .pli').length > 3`);
  await evaluate(`[...document.querySelectorAll('${root} button')].find((x) => x.textContent.trim().startsWith('New project'))?.click()`);
  // V0.host-tabs: each tab carries its host's mark, and the picked one is desk's.
  await waitFor(`!!document.querySelector('${root} .hostf .htab .hmark')`, { soft: true });
  const hf = await evaluate(`({ marks: [...document.querySelectorAll('${root} .hostf .htab .hmark')].map((m) => m.dataset.host), pick: document.querySelector('${root} .hostf .htab[aria-selected=true]')?.dataset.host ?? null })`);
  check(hf.marks.length === 3 && hf.marks.join("|") === "desk|host-b|lab" && hf.pick === "desk", `${ctx}: the Host field's marks ${JSON.stringify(hf)}`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// SPEC 0.5 V0.171: the owner sets a host's icon and colour on its Settings page, by its install id, the same on the
// desktop and the phone. 1 the Mark group shows the automatic mark (a server for host-b). 2 a glyph, a colour, an emoji
// and Automatic each send front.hostMark with host-b's id, and the mark follows. 3 the owner's mark shows on the rows
// and in the host switch; no other host takes its colour. 4 a host without an install id cannot be set.
for (const [w, hh, phone] of [[1280, 800, false], [390, 844, true]]) section(`V0.171 ${phone ? "phone" : "desktop"}`, async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen, shot } = h;
  const ctx = `V0.171 ${phone ? "phone" : "desktop"}`;
  const ID = "M3RS-QX7P-5LKA-2WNE";
try {
  const go = async (url, ready) => {
    if (phone) await openScreen({ url, ready }, w, hh);
    else {
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, ready);
    }
    await settle();
  };
  const page = (sub) => (phone ? `?mock=rail&hosts=2&settings=hosts/${sub}` : `?mock=rail&hosts=2&dialog=settings&page=hosts/${sub}`);
  const PREV = `(() => { const m = document.querySelector('.hmprev .hmark'); return m ? { glyph: m.dataset.glyph, text: m.textContent, color: getComputedStyle(m).color, desc: m.closest('.sr')?.querySelector('.sr-d')?.textContent ?? '' } : null; })()`;
  const sent = () => evaluate(`${COMMANDS("front.hostMark")}.map((c) => c.args)`);
  // 1. Automatic (Decision 0049 Pillar 5.1: Mark lives on the host's About tab).
  await go(page("host-b/about"), "!!document.querySelector('.hmprev .hmark')");
  const a = await evaluate(PREV);
  check(a?.glyph === "server" && /^Automatic: a server/.test(a.desc) && (await evaluate(`document.querySelector('.hmicon .ig.auto')?.getAttribute('aria-checked')`)) === "true", `${ctx}: the automatic mark (${JSON.stringify(a)})`);
  if (phone) check(await evaluate(`[...document.querySelectorAll('.hmicon .ig, .swatches .sw')].every((b) => b.getBoundingClientRect().height >= 44)`), `${ctx}: a mark control under 44 px on the phone`);
  // 2. A glyph, a colour, an emoji, Automatic.
  await evaluate(`document.querySelector('.hmicon .ig[aria-label="house"]').click()`);
  await waitFor(`${PREV}?.glyph === 'house'`, { soft: true });
  await evaluate(`document.querySelector('.swatches .sw[aria-label="teal"]').click()`);
  await waitFor(`${COMMANDS("front.hostMark")}.length === 2`, { soft: true });
  await settle();
  const teal = await evaluate(`getComputedStyle(document.querySelector('.swatches .sw[aria-label="teal"]')).backgroundColor`);
  const b = await evaluate(PREV);
  check(b?.glyph === "house" && b.color === teal && b.desc === "Set by you.", `${ctx}: the mark after house and teal (${JSON.stringify({ b, teal })})`);
  await shot(`host-mark-set-${phone ? "phone" : "desktop"}.png`);
  await evaluate(`(() => { const i = document.querySelector('.pemoji input'); i.value = '🍓'; i.dispatchEvent(new Event('input', { bubbles: true })); })()`);
  await settle();
  await evaluate(`document.querySelector('.pemoji .btn').click()`);
  await waitFor(`${PREV}?.glyph === 'emoji'`, { soft: true });
  const c = await evaluate(PREV);
  check(c?.glyph === "emoji" && c.text === "🍓", `${ctx}: the emoji (${JSON.stringify(c)})`);
  await evaluate(`document.querySelector('.hmicon .ig.auto').click()`);
  await waitFor(`${PREV}?.glyph === 'server'`, { soft: true });
  const args = await sent();
  check(JSON.stringify(args) === JSON.stringify([
    { id: ID, icon: "house", color: "" }, { id: ID, icon: "house", color: "teal" }, { id: ID, icon: "🍓", color: "teal" }, { id: ID, icon: "", color: "teal" },
  ]), `${ctx}: the commands (${JSON.stringify(args)})`);
  // 3. The owner's mark on the rows and in the switch; nobody else teal.
  const seeded = encodeURIComponent(JSON.stringify({ [ID]: { icon: "🍓", color: "teal" } }));
  await go(`?mock=rail&hosts=2&hostMarks=${seeded}`, phone ? "!!document.querySelector('.m-list .rhm')" : "!!document.querySelector('.ib .list .rhm')");
  const rows = await evaluate(`[...document.querySelectorAll('.rhm .hmark, .hfrow .hmark')].map((m) => ({ host: m.dataset.host, glyph: m.dataset.glyph, text: m.textContent, color: getComputedStyle(m).color }))`);
  const hb = rows.filter((r) => r.host === "host-b"), others = rows.filter((r) => r.host !== "host-b");
  check(hb.length >= 2 && hb.every((r) => r.glyph === "emoji" && r.text === "🍓" && r.color === teal) && others.length && others.every((r) => r.color !== teal), `${ctx}: the owner's mark on rows and in the switch (${JSON.stringify({ hb: hb.slice(0, 2), others: others.slice(0, 2) })})`);
  await shot(`host-mark-rows-${phone ? "phone" : "desktop"}.png`);
  // V0.208: what an agent set shows "Set by agent" on that field until the owner changes it; a run starts from the page.
  const byAgent = encodeURIComponent(JSON.stringify({ [ID]: { icon: "cloud", color: "rose", by: { icon: "agent", color: "agent" } } }));
  // V0.settings-ia: a mark that is set folds its group; the header shows the mark and who set it, and the owner opens it.
  await go(`${page("host-b/about")}&hostMarks=${byAgent}`, `!!document.querySelector('section[aria-label="Mark"] .sg-fb')`);
  const folded = await evaluate(`({ shut: document.querySelector('section[aria-label="Mark"] .sg-fb')?.getAttribute('aria-expanded'), sum: document.querySelector('section[aria-label="Mark"] .sg-sum')?.textContent.trim() ?? '', mark: !!document.querySelector('section[aria-label="Mark"] .sg-sum .hmark') })`);
  check(folded.shut === "false" && folded.sum === "Set by an agent" && folded.mark, `${ctx}: a set mark's group is not folded with the mark and who set it (${JSON.stringify(folded)})`);
  await evaluate(unfold("Mark"));
  await waitFor("!!document.querySelector('.hmprev .hmark')");
  const TAGS = `[...document.querySelectorAll('.setby')].map((e) => e.parentElement.textContent)`;
  const d = await evaluate(PREV);
  check(d?.glyph === "cloud" && d.desc === "Set by an agent." && JSON.stringify(await evaluate(TAGS)) === JSON.stringify(["IconSet by agent", "ColourSet by agent"]), `${ctx}: the agent's mark (${JSON.stringify({ d, tags: await evaluate(TAGS) })})`);
  await evaluate(`document.querySelector('.swatches .sw[aria-label="teal"]').click()`);
  await waitFor(`${TAGS}.length === 1`, { soft: true });
  check(JSON.stringify(await evaluate(TAGS)) === JSON.stringify(["IconSet by agent"]) && (await evaluate(PREV))?.desc === "Set by you.", `${ctx}: the owner's colour is the owner's, the agent's icon stays the agent's (${JSON.stringify(await evaluate(TAGS))})`);
  // host-b is offline: its run cannot start. lab is online.
  const offRow = await evaluate(`({ off: document.querySelector('.psetup .btn')?.disabled, row: document.querySelector('.psetup')?.textContent })`);
  check(offRow.off === true && offRow.row.includes("Needs the host online."), `${ctx}: no run on an offline host (${JSON.stringify(offRow)})`);
  await shot(`host-mark-agent-${phone ? "phone" : "desktop"}.png`);
  await go(page("lab/about"), "!!document.querySelector('.psetup .btn')");
  await evaluate(`document.querySelector('.psetup .btn').click()`);
  await waitFor(`document.querySelector('.psetup .btn')?.textContent === 'Run again'`, { soft: true });
  const run = await evaluate(`({ sent: ${COMMANDS("host.setupRun")}.length, button: document.querySelector('.psetup .btn')?.textContent, row: document.querySelector('.psetup')?.textContent })`);
  check(run.sent === 1 && run.button === "Run again" && run.row.includes("an agent filled in what you had not set"), `${ctx}: Set up automatically (${JSON.stringify(run)})`);
  if (phone) check(await evaluate(`document.querySelector('.psetup .btn').getBoundingClientRect().height >= 44`), `${ctx}: the setup button under 44 px on the phone`);
  // 4. old-nuc has no install id.
  await go(page("old-nuc/about"), "!!document.querySelector('.hmprev, .sr .hmark')");
  const n = await evaluate(`({ grid: !!document.querySelector('.hmicon'), text: [...document.querySelectorAll('.sr-d')].map((e) => e.textContent).find((t) => t.includes('has no ID')) ?? '' })`);
  check(!n.grid && /cannot be set until its next update/.test(n.text), `${ctx}: a host without an id (${JSON.stringify(n)})`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// V0.186, V0.192: a section folds and unfolds only by the owner's hand. Opening a thread in a folded section, a thread
// moving into one, j/k and a reload leave the folds alone; the folded section draws the current thread's row alone.
for (const phone of [false, true]) section(`V0.192 folded ${phone ? "phone" : "desktop"}`, async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen, key, shot } = h;
  const ctx = `V0.192 folded ${phone ? "phone" : "desktop"}`;
try {
  const head = (k) => (phone ? `#m-sec-${k} .m-sec` : `#sec-${k} .sec`);
  const rowsOf = (k) => (phone ? `#m-sec-${k} .m-mv` : `#sec-${k} [data-id]`);
  const FOLD = (k) => `(() => {
    const rows = [...document.querySelectorAll(${JSON.stringify(rowsOf(k))})], g = document.querySelector(${JSON.stringify(`#${phone ? "m-" : ""}sec-${k} .guest`)});
    return { expanded: document.querySelector(${JSON.stringify(head(k))})?.getAttribute('aria-expanded') ?? null, rows: rows.length, id: g?.dataset.id ?? null, tag: g?.querySelector('.gst')?.textContent ?? null, dashed: g ? getComputedStyle(g).outlineStyle : '', fits: !g || g.scrollWidth <= g.clientWidth + 1 };
  })()`;
  const fine = (m) => m.expanded === "false" && m.rows === 1 && m.tag === "In folded section" && m.dashed === "dashed" && m.fits;
  if (!phone) {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 400, deviceScaleFactor: 1, mobile: false });
    // 1. A deep link into folded Settled: it stays folded, and the one row is drawn, marked and scrolled to.
    await navigate(`${origin}/?mock=rail&open=t_set7`, "!!document.querySelector('.th .tt')");
    await waitFor(`${FOLD("settled")}.rows === 1`, { soft: true });
    await settle();
    const a = await evaluate(FOLD("settled"));
    check(fine(a) && a.id === "t_set7", `${ctx}: the folded section does not show the row (${JSON.stringify(a)})`);
    const seen = await evaluate(`(() => { const r = document.querySelector('.list [aria-selected="true"]').getBoundingClientRect(), l = document.querySelector('.ib .list').getBoundingClientRect(); return { n: document.querySelectorAll('.list [aria-selected="true"]').length, inView: r.top >= l.top - 0.5 && r.bottom <= l.bottom + 0.5 }; })()`);
    check(seen.n === 1 && seen.inView, `${ctx}: the row is not the one mark, in view (${JSON.stringify(seen)})`);
    // V0.184's narrowest list: the row keeps inside it.
    await evaluate(`document.querySelector('.app').style.setProperty('--list-w', '280px')`);
    await settle();
    check(fine(await evaluate(FOLD("settled"))), `${ctx}: the row at the list's minimum width`);
    await evaluate(`document.querySelector('.app').style.removeProperty('--list-w')`);
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await settle();
    await shot("folded-group-desktop.png");
    // 2. The header only toggles: unfolded, the row is a plain row; folded again, the guest.
    await evaluate(`document.querySelector(${JSON.stringify(head("settled"))}).click()`);
    await waitFor(`${FOLD("settled")}.rows > 1`, { soft: true });
    const b = await evaluate(FOLD("settled"));
    check(b.expanded === "true" && b.id === null && b.tag === null, `${ctx}: unfolded, the row is still tagged (${JSON.stringify(b)})`);
    await evaluate(`document.querySelector(${JSON.stringify(head("settled"))}).click()`);
    await waitFor(`${FOLD("settled")}.rows === 1`, { soft: true });
    check(fine(await evaluate(FOLD("settled"))), `${ctx}: folding it again lost the row`);
    // 3. k leaves for a drawn row: the guest goes, and nothing unfolds.
    await evaluate(`document.querySelector('.list').dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))`);
    await key("k", "KeyK");
    await waitFor(`${FOLD("settled")}.rows === 0`, { soft: true });
    const c = await evaluate(`({ h: ${FOLD("settled")}, snoozed: ${FOLD("snoozed")}, marked: document.querySelectorAll('.list [aria-selected="true"]').length })`);
    check(c.h.rows === 0 && c.snoozed.rows === 0 && c.marked === 1, `${ctx}: k from a folded section (${JSON.stringify(c)})`);
    // 4. The open thread moves into a folded section: the row follows, the section stays folded. The host settles it
    // (an agent's settle_when, say): the owner's own settle lets go of the thread (V0.settle-leaves).
    await navigate(`${origin}/?mock=rail`, "!!document.querySelector('#sec-seen [data-id]') && typeof window.__fyrThread === 'function'");
    const moved = await evaluate(`(() => { const r = document.querySelector('#sec-seen [data-id]'); r.click(); return r.dataset.id; })()`);
    await waitFor(`!!document.querySelector('.th .tt')`, { soft: true });
    await settle();
    await evaluate(`window.__fyrThread(${JSON.stringify(moved)}, { running: false, attention: { state: "settled", section: "settled", reason: "" } })`);
    await waitFor(`${FOLD("settled")}.id === ${JSON.stringify(moved)}`, { soft: true });
    await settle();
    const d = await evaluate(FOLD("settled"));
    check(d.id === moved && fine(d), `${ctx}: a thread moving into folded Settled (${JSON.stringify({ moved, d })})`);
  } else {
    // 1. Back from a thread in folded Settled: the section stayed folded and draws no row. V0.phone-no-guest: the phone
    // marks no row (V0.109 (5)), so nothing punches through a fold there. 390 px is the phone's minimum.
    await openScreen({ url: "?mock=rail&open=t_set7", ready: "!!document.querySelector('.m-thread')" }, 390, 844);
    await evaluate(`history.back()`);
    await waitFor(`!!document.querySelector('.m-list')`, { soft: true });
    await evaluate(`document.querySelector(${JSON.stringify(head("settled"))})?.scrollIntoView({ block: 'center' })`);
    await settle();
    const a = await evaluate(FOLD("settled"));
    check(a.expanded === "false" && a.rows === 0 && a.tag === null, `${ctx}: the folded section shows the row (${JSON.stringify(a)})`);
    await shot("folded-group-phone.png");
    // 2. A tap only toggles: it unfolds, and its rows are plain rows.
    await evaluate(`document.querySelector(${JSON.stringify(head("settled"))}).click()`);
    await waitFor(`${FOLD("settled")}.rows > 1`, { soft: true });
    const b = await evaluate(FOLD("settled"));
    check(b.expanded === "true" && b.tag === null, `${ctx}: unfolded, a row is tagged (${JSON.stringify(b)})`);
  }
  // Last on both: the owner's unfold and fold survive a reload (V0.calm-5x: Moving starts folded by default).
  const url = `${origin}/?mock=rail`;
  if (phone) await navigate(url, `!!document.querySelector(${JSON.stringify(head("working"))})`);
  await evaluate(`document.querySelector(${JSON.stringify(head("working"))}).click()`);
  await waitFor(`${FOLD("working")}.rows > 0`, { soft: true });
  await settle();
  await navigate(url, `!!document.querySelector(${JSON.stringify(head("working"))})`);
  await settle();
  const opened = await evaluate(`({ rows: ${FOLD("working")}.rows, stored: localStorage.getItem('fyr.sectionOpen') })`);
  check(opened.rows > 0 && JSON.parse(opened.stored ?? "{}").working === true, `${ctx}: an unfolded section came back folded after a reload (${JSON.stringify(opened)})`);
  await evaluate(`document.querySelector(${JSON.stringify(head("working"))}).click()`);
  await waitFor(`${FOLD("working")}.rows === 0`, { soft: true });
  await settle();
  await navigate(url, `!!document.querySelector(${JSON.stringify(head("working"))})`);
  await settle();
  const e = await evaluate(`({ rows: ${FOLD("working")}.rows, stored: localStorage.getItem('fyr.sectionOpen') })`);
  check(e.rows === 0 && JSON.parse(e.stored ?? "{}").working === false, `${ctx}: a folded section came back open after a reload (${JSON.stringify(e)})`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// SPEC 0.5 V0.192: the current thread punches through the filters: they stay as they are, its one row is in the list,
// tagged, in its section, and it leaves with the next thread. A locked quiet thread stays out, behind its gate.
// V0.207, V0.open-row-only: rows move at once, also with the owner's hand on the list; the row under the hand stays at
// its height. V0.open-row-glides: the open row moves at once too, and j steps from the place it had.
for (const phone of [false, true]) section(`V0.207 still list ${phone ? "phone" : "desktop"}`, async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen, key } = h;
  const ctx = `V0.207 still list ${phone ? "phone" : "desktop"}`;
try {
  const L = phone ? ".m-list" : ".ib .list", S = (k) => `#${phone ? "m-" : ""}sec-${k}`;
  const ROWS = `[...new Set([...document.querySelectorAll('${L} [data-id]')].map((r) => r.dataset.id))]`;
  const IN = (k) => `[...document.querySelectorAll('${S(k)} [data-id]')].map((r) => r.dataset.id)`;
  const patch = (id, state, section) => evaluate(`window.__fyrThread(${JSON.stringify(id)}, { running: false, activityAt: new Date().toISOString(), attention: { state: ${JSON.stringify(state)}, section: ${JSON.stringify(section)}, reason: "" } })`);
  const ready = `!!document.querySelector('${S("seen")} [data-id]') && typeof window.__fyrThread === 'function'`;
  if (phone) await openScreen({ url: "?mock=rail", storage: {}, ready }, 390, 500);
  else {
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 500, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail`, ready);
  }
  const hd = phone ? ".m-sec" : ".sec";
  await evaluate(`for (const k of ['seen', 'working']) { const h = document.querySelector(${JSON.stringify(S(""))} + k + ' ${hd}'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); }`);
  await waitFor(`${IN("seen")}.length >= 3 && ${IN("working")}.length >= 1`, { what: "expanded Finished and Moving rows" });
  await settle();
  // The hand goes on a row in Seen, with the list scrolled so that rows above it can matter.
  const seen = await evaluate(IN("seen"));
  check(seen.length >= 3, `${ctx}: the scenario has too few seen rows (${seen.length})`);
  const [hand, mover, flag, open] = ["t_poly", "t_copy", "t_pw", "t_snap"];
  await evaluate(`document.querySelector('${L} [data-id="${hand}"]').scrollIntoView({ block: "center" })`);
  await settle();
  const TOP = `document.querySelector('${L} [data-id="${hand}"]').getBoundingClientRect().top`;
  const box = await evaluate(`(() => { const r = document.querySelector('${L} [data-id="${hand}"]').getBoundingClientRect(); return { x: r.left + 40, y: r.top + r.height / 2 }; })()`);
  if (phone) await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [box] });
  else await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: box.x, y: box.y });
  await settle();
  const before = await evaluate(ROWS), top = await evaluate(TOP);
  // 1. V0.open-row-only: a row that starts working moves at once, with the hand on the list.
  await evaluate(`window.__fyrThread(${JSON.stringify(mover)}, { running: true, runStartedAt: new Date().toISOString(), attention: { state: "working", section: "working", reason: "" } })`);
  await waitFor(`${IN("working")}.includes(${JSON.stringify(mover)})`, { soft: true });
  check((await evaluate(IN("working"))).includes(mover), `${ctx}: the row waited for the hand to leave`);
  check(before.includes(mover) && !(await evaluate(IN("seen"))).includes(mover), `${ctx}: the row that started working stayed in Seen`);
  // 2. A new Needs-you row comes in at once, and the row under the hand stays at its height.
  await patch(flag, "asking", "needs");
  await waitFor(`${IN("needs")}.includes(${JSON.stringify(flag)})`, { soft: true });
  await settle();
  check((await evaluate(IN("needs"))).includes(flag), `${ctx}: the new Needs-you row waited`);
  check(await evaluate(`[...document.querySelectorAll('.ngh')].some((x) => x.textContent === 'Answer')`), `${ctx}: Your move has no Answer group`);
  const moved = Math.abs((await evaluate(TOP)) - top);
  check(moved <= 1, `${ctx}: the row under the hand moved ${moved} px`);
  check(!(await evaluate(`!!document.querySelector('.heldup')`)), `${ctx}: the list still offers waiting updates`);
  if (phone) await send("Input.dispatchTouchEvent", { type: "touchCancel", touchPoints: [] });
  else await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: 900, y: 200 });
  // 4. V0.open-row-glides: the open row leaves Unread at once when it is read, and j opens the row that took its place.
  await patch(open, "done", "seen");
  await waitFor(`${IN("unread")}.includes(${JSON.stringify(open)})`, { soft: true });
  const unread = await evaluate(IN("unread"));
  const below = unread[unread.indexOf(open) + 1] ?? null;
  await evaluate(`document.querySelector('${L} [data-id="${open}"]').click()`);
  await waitFor(phone ? "!!document.querySelector('.m-thread')" : "!!document.querySelector('.th .tt')", { soft: true });
  await patch(open, "seen", "seen");
  await settle();
  // V0.phone-row-moves: on the phone, back on the list, the row is where the live list has it: in Seen.
  if (phone) {
    await evaluate("history.back()");
    await waitFor(`${IN("seen")}.includes(${JSON.stringify(open)})`, { soft: true });
    await settle();
  }
  const where = async () => JSON.stringify({ open, unread: await evaluate(IN("unread")), seen: await evaluate(IN("seen")) });
  check((await evaluate(IN("seen"))).includes(open) && !(await evaluate(IN("unread"))).includes(open), `${ctx}: the read open row kept its Unread place (${await where()})`);
  if (!phone && below) {
    await key("j", "KeyJ");
    const SEL = `document.querySelector('${L} [aria-selected="true"]')?.dataset.id ?? null`;
    await waitFor(`${SEL} === ${JSON.stringify(below)}`, { soft: true });
    check((await evaluate(SEL)) === below, `${ctx}: j did not step from the open row's old place to ${below} (${await evaluate(SEL)})`);
  }
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

for (const phone of [false, true]) section(`V0.192 filter ${phone ? "phone" : "desktop"}`, async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen, key, shot } = h;
  const ctx = `V0.192 filter ${phone ? "phone" : "desktop"}`;
try {
  const open = async (url, storage, ready) => {
    if (phone) await openScreen({ url, storage: Object.fromEntries(Object.entries(storage).filter(([, v]) => v !== null)), ready }, 390, 844);
    else {
      await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, "!!document.querySelector('.ib .list')");
      await evaluate(`(() => { const s = ${JSON.stringify(storage)}; for (const k in s) s[k] === null ? localStorage.removeItem(k) : localStorage.setItem(k, s[k]); return true; })()`);
      await navigate(`${origin}/${url}`, ready);
    }
    await settle();
  };
  const F = `({ off: localStorage.getItem('fyr.hostsOff'), project: localStorage.getItem('fyr.projectFilter') })`;
  const G = `(() => { const g = [...document.querySelectorAll('${phone ? ".m-list" : ".ib .list"} .guest')]; return { n: g.length, text: g[0]?.textContent ?? '', tag: g[0]?.querySelector('.gst')?.textContent ?? null, sel: g[0]?.getAttribute('aria-selected') ?? null, section: g[0]?.closest('[id^="sec-"],[id^="m-sec-"]')?.id ?? null, id: g[0]?.dataset.id ?? null }; })()`;
  const threadReady = phone ? "!!document.querySelector('.m-thread, .qgate')" : "!!document.querySelector('.th .tt, .qgate')";
  const project = "F7QK-2M9X-AB34-CD56/p_web";
  // V0.client-refs: the host turned off is kept by its install id (V0.old-routes-end: a name is no longer migrated).
  await open("?mock=rail&hosts=2&open=t_lasso", { "fyr.hostsOff": '["M3RS-QX7P-5LKA-2WNE"]', "fyr.projectFilter": project }, threadReady);
  if (phone) {
    await evaluate(`history.back()`);
    await waitFor("!!document.querySelector('.m-list')", { soft: true });
  } else await waitFor(`${G}.n === 1`, { soft: true });
  await settle();
  const a = await evaluate(`({ g: ${G}, f: ${F} })`);
  check(a.f.off === '["M3RS-QX7P-5LKA-2WNE"]' && a.f.project === project, `${ctx}: opening the thread changed the filters (${JSON.stringify(a.f)})`);
  // V0.212: the phone never shows the list beside the thread, so the filter holds there.
  if (phone) check(a.g.n === 0 && !(await evaluate(`[...document.querySelectorAll('.m-list [data-id]')].some((r) => r.textContent.includes('Fix map lasso'))`)), `${ctx}: the filtered thread is in the list (${JSON.stringify(a.g)})`);
  else check(a.g.n === 1 && a.g.tag === "Outside filter" && a.g.text.includes("Fix map lasso") && !!a.g.section, `${ctx}: the row does not punch through (${JSON.stringify(a.g)})`);
  await shot(`filter-guest-${phone ? "phone" : "desktop"}.png`);
  if (!phone) {
    check(a.g.sel === "true", `${ctx}: the row is not marked (${JSON.stringify(a.g)})`);
    // The host's own threads stay hidden, and the chip's count does not take this one in.
    check(await evaluate(`[...document.querySelectorAll('.list [data-id]')].filter((r) => r.dataset.id.startsWith('M3RS-')).length === 1`), `${ctx}: more than the one thread of the hidden host shows`);
    // Leaving for a row in the filter: the guest goes.
    await evaluate(`document.querySelector('.list').dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))`);
    await key("j", "KeyJ");
    await waitFor(`${G}.n === 0`, { soft: true });
    check((await evaluate(G)).n === 0, `${ctx}: the row stayed after the next thread opened`);
  }
  // A quiet thread: the gate, no row, and the filter stays.
  await open("?mock=rail&hosts=2&quiet=p_home&open=t_dish", { "fyr.hostsOff": '["F7QK-2M9X-AB34-CD56"]', "fyr.projectFilter": null }, "true");
  await settle();
  const c = await evaluate(`({ f: ${F}, g: ${G} })`);
  check(c.f.off === '["F7QK-2M9X-AB34-CD56"]' && c.g.n === 0, `${ctx}: a link to a quiet thread before the hold (${JSON.stringify(c)})`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// Decision 0031 test 8, V0.forget-front: the client does not know which front it is connected through. 1 two hosts with
// one thread id (t_lasso on host-b and on desk) are two rows, each with its own host, and each opens by its ref; 2 the
// pickers, the Hosts rows and the per-host groups never say "this install"; 3 the rail's foot and the phone's header say
// how the browser is connected, not the front's name; 4 with one host no host is shown on the rows; Settings → This
// device names the front. The same on the desktop and the phone.
for (const [w, hh, phone] of [[1280, 800, false], [390, 844, true]]) section(`0031 test 8 ${phone ? "phone" : "desktop"}`, async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen } = h;
  const ctx = `0031 test 8 ${phone ? "phone" : "desktop"}`;
try {
  const go = async (url, ready) => {
    if (phone) await openScreen({ url, ready }, w, hh);
    else {
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, ready);
    }
    await settle();
  };
  const L = phone ? ".m-list" : ".ib .list";
  const DESK = "F7QK-2M9X-AB34-CD56", B = "M3RS-QX7P-5LKA-2WNE";
  const ROWS = `[...new Set([...document.querySelectorAll('${L} [data-id]')].map((r) => r.dataset.id))].filter((id) => id.endsWith('/t_lasso'))`;
  const MARK = (id) => `document.querySelector('${L} [data-id="' + ${JSON.stringify(id)} + '"] .hmark')?.dataset.host ?? null`;
  // 1. One id on two hosts.
  await go("?mock=rail&hosts=2&sameid=1", `${ROWS}.length === 2`);
  const rows = (await evaluate(ROWS)).sort();
  check(JSON.stringify(rows) === JSON.stringify([`${DESK}/t_lasso`, `${B}/t_lasso`].sort()), `${ctx}: the two threads with one id (${JSON.stringify(rows)})`);
  const marks = [await evaluate(MARK(`${DESK}/t_lasso`)), await evaluate(MARK(`${B}/t_lasso`))];
  // V0.rows-quiet: desk is the default host, so its row carries no mark; host-b's row does.
  check(marks[0] === null && marks[1] === "host-b", `${ctx}: each row's host (${JSON.stringify(marks)})`);
  const TITLE = phone ? "document.querySelector('.m-thread .m-tt')?.textContent ?? ''" : "document.querySelector('.th .tt')?.textContent ?? ''";
  for (const [id, title] of [[`${DESK}/t_lasso`, "Same id on desk"], [`${B}/t_lasso`, "Fix map lasso"]]) {
    await go(`?mock=rail&hosts=2&sameid=1&open=${id}`, `(${TITLE}).length > 0`);
    const got = await evaluate(TITLE);
    check(got.startsWith(title), `${ctx}: ?open=${id} opened "${got}"`);
  }
  // 2. No "this install" in the pickers, the Hosts rows or the per-host groups.
  const THIS = /this install/i;
  await go(phone ? "?mock=rail&hosts=2&new" : "?mock=rail&hosts=2&dialog=new", "!!document.querySelector('.hostf .htabs')");
  // V0.host-tabs: the Host field's tabs name their hosts (and never "this install").
  const opts = await evaluate(`[...document.querySelectorAll('.hostf .htab')].map((b) => ({ host: b.dataset.host, text: b.textContent }))`);
  check(opts.length > 1 && !opts.some((o) => THIS.test(o.text)), `${ctx}: New thread's hosts (${JSON.stringify(opts)})`);
  await go(phone ? "?mock=rail&hosts=2&settings=hosts" : "?mock=rail&hosts=2&dialog=settings&page=hosts", "document.querySelectorAll('.sr.host').length === 4");
  const hostRows = await evaluate(`[...document.querySelectorAll('.sr.host')].map((r) => r.textContent)`);
  check(!hostRows.some((t) => THIS.test(t)), `${ctx}: a Hosts row says this install (${JSON.stringify(hostRows)})`);
  // V0.host-tabs: one tab per host, one host's panel under them; neither says "this install".
  await go(phone ? "?mock=rail&hosts=2&settings=providers" : "?mock=rail&hosts=2&dialog=settings&page=providers", "document.querySelectorAll('.htabs .htab').length === 4 && document.querySelectorAll('.hpart').length === 1");
  const lines = await evaluate(`[...document.querySelectorAll('.htabs .htab, .hpart-h')].map((e) => e.textContent)`);
  check(!lines.some((t) => THIS.test(t)), `${ctx}: a host tab or group says this install (${JSON.stringify(lines)})`);
  // 3, 4. One host: the connection in words, no host on the rows, This device names the front.
  await go("?mock=rail", `!!document.querySelector('${L} [data-id]')`);
  const one = await evaluate(`({ conn: document.querySelector(${JSON.stringify(phone ? ".m-conn .ell" : ".rail .foot .hn")})?.textContent ?? null, marks: document.querySelectorAll('${L} [data-id] .hmark').length })`);
  // V0.calm-chrome, V0.calm-5x: both fronts hide the connection text while it is live (normal is not news)
  check(one.conn === null && one.marks === 0, `${ctx}: one host (${JSON.stringify(one)})`);
  await go(phone ? "?mock=rail&settings=device" : "?mock=rail&dialog=settings&page=device", "!!document.querySelector('.sr.front')"); // Decision 0049 (Pillar 5.1): on This device
  const front = await evaluate(`document.querySelector('.sr.front')?.textContent ?? ''`);
  check(/Connected through\s*desk/.test(front), `${ctx}: This device (${JSON.stringify(front)})`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// SPEC 0.5 V0.165: previews are usable at any size, the app around them is static. On desktop and phone: every
// preview opens full screen (the Fullscreen API where the browser has it, else an in-app layer) and leaves it by
// Escape, the Close button and Back (the phone's back gesture is a Back); an image zooms by pinch, wheel and double
// tap while the page's own scale stays 1; an HTML page and the live view fill the screen in place (the same frame,
// so the live view's bridge keeps working) with zoom steps; the chrome around them does not zoom, and an input's
// focus does not zoom it on a phone.
// The page's real scale, from the browser: the harness's window.visualViewport is scripted and always says 1.
const pageScale = async (send) => {
  const m = (await send("Page.getLayoutMetrics")).result;
  return Math.round((m.cssVisualViewport ?? m.visualViewport).scale * 1000) / 1000;
};
for (const [front, w, hh] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.165 fullscreen ${front}`, async ({ send, evaluate, poll, waitFor, settle, navigate, openScreen, key, shot }) => {
  const ctx = `V0.165 fullscreen ${front}`;
  const phone = front === "phone";
  // A real press (a user gesture, so the Fullscreen API may run): a tap on the phone, a mouse click on the desktop.
  // The point is taken once it holds still for two frames: entries under content-visibility: auto take their real
  // height as they draw, so the card can move just after a layer closes. It must also hit the button itself
  // (elementFromPoint), not a layer that is still closing above it: a press there missed (V0.fix-flakes).
  // V0.fullscreen-press-routing: elementFromPoint is the page's own answer, but the browser routes input by the last
  // frame it drew. Just after an HTML preview leaves full screen, that frame still has the preview's sandboxed iframe
  // (a process of its own) over the button, and the press went into the iframe; a slow machine drew the next frame up
  // to 2 s later. So the pointer moves to the button
  // first, and the press follows once a move has arrived there; touch waits for it too. A move presses nothing: the
  // one press still has to work.
  const pointOf = async (sel) => {
    const c = await evaluate(`new Promise((done) => { let last = '', n = 0, f = 0; const step = () => { const el = document.querySelector(${JSON.stringify(sel)}); if (!el) return done(null); el.scrollIntoView({ block: 'center' }); const r = el.getBoundingClientRect(); const p = [r.left + r.width / 2, r.top + r.height / 2]; const hit = document.elementFromPoint(p[0], p[1]); const k = p.join(',') + (hit && el.contains(hit) ? '' : ' covered'); if ((k === last && !k.endsWith('covered') && ++n >= 2) || ++f > 120) return done(p); if (k !== last) n = 0; last = k; requestAnimationFrame(step); }; step(); })`);
    if (!c) throw new Error(`no element ${sel}`);
    return c;
  };
  const press = async (sel) => {
    await evaluate(`(() => { window.__moveAt ??= (addEventListener('mousemove', (e) => { if (e.isTrusted) window.__moveAt.el = e.target; }, true), {}); return true; })()`);
    let c;
    let round = 0;
    await poll(async () => {
      c = await pointOf(sel);
      await evaluate(`(window.__moveAt.el = null, true)`);
      await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: c[0] + (round++ % 2), y: c[1] }); // a new point each round: a move to the same one may be dropped
      return evaluate(`!!document.querySelector(${JSON.stringify(sel)})?.contains(window.__moveAt.el)`);
    }, { what: `the pointer to reach ${sel}` });
    if (phone) {
      await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: c[0], y: c[1] }] });
      await sleep(40);
      await send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    } else {
      for (const type of ["mousePressed", "mouseReleased"]) await send("Input.dispatchMouseEvent", { type, x: c[0], y: c[1], button: "left", clickCount: 1 });
    }
  };
  const COVERS = (sel) => `(() => { const el = document.querySelector(${JSON.stringify(sel)}); if (!el) return false; const r = el.getBoundingClientRect(); return r.left <= 0.5 && r.top <= 0.5 && Math.abs(r.width - innerWidth) <= 1 && Math.abs(r.height - innerHeight) <= 1; })()`;
  const LOG = async () => JSON.stringify(await evaluate(`window.__fsLog ?? null`));
  const STATE = `({ url: location.search, fs: !!document.fullscreenElement, viewer: !!document.querySelector('.pv-full'), card: !!document.querySelector('.pv.isfs'), lv: !!document.querySelector('.lv.isfs') })`;
  const leave = async (how, closeSel) => {
    if (how === "Escape") await key("Escape");
    else if (how === "Close") await press(closeSel);
    else await evaluate(`history.back()`);
  };
try {
  const url = "?mock=1&open=t_w3";
  const ready = phone ? "!!document.querySelector('.m-app .pv.image')" : "!!document.querySelector('.th .pv.image')";
  if (phone) await openScreen({ url, ready }, w, hh);
  else {
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/${url}`, ready);
  }
  await shot(`v0165-thread-${front}.png`);
  // V0.fs-flake-log: the section's events, in order, for a failure that could not be made again (fullscreenchange,
  // popstate, pushState, keys, presses and their targets). A failed check below quotes them.
  await evaluate(`(() => { const L = window.__fsLog = []; const t0 = performance.now(); const log = (s) => L.push(Math.round(performance.now() - t0) + ' ' + s); document.addEventListener('fullscreenchange', () => log('fsc ' + (document.fullscreenElement?.className ?? 'null')), true); document.addEventListener('fullscreenerror', () => log('fserr'), true); addEventListener('popstate', () => log('pop ' + JSON.stringify(history.state?.fs ?? null)), true); addEventListener('keydown', (e) => log('key ' + e.key), true); addEventListener('click', (e) => log('click ' + (e.target.className ?? '')), true); addEventListener('mousedown', (e) => log('down ' + e.clientX + ',' + e.clientY + ' ' + (e.target.className ?? '')), true); const ps = history.pushState; history.pushState = function (st, ...a) { log('push ' + JSON.stringify(st?.fs ?? null)); return ps.call(this, st, ...a); }; addEventListener('resize', () => log('resize ' + innerWidth + 'x' + innerHeight), true); return true; })()`);
  const cards = await evaluate(`[...document.querySelectorAll('.pv')].map((c) => ({ kind: c.classList.contains('html') ? 'html' : 'image', fs: !!c.querySelector('.pv-fs') }))`);
  check(cards.length > 0 && cards.every((c) => c.fs), `${ctx}: a preview card has no Full screen button (${JSON.stringify(cards)})`);
  // V0.download-assets: an image's card has Download beside Full screen, the same size; an HTML page has none.
  const dls = await evaluate(`[...document.querySelectorAll('.pv')].map((c) => { const a = c.querySelector('.pv-h a.pv-dl'); const r = a?.getBoundingClientRect(); const f = c.querySelector('.pv-h button.pv-fs')?.getBoundingClientRect(); return { kind: c.classList.contains('html') ? 'html' : 'image', dl: !!a, href: a?.getAttribute('href') ?? '', attr: a?.hasAttribute('download') ?? false, w: Math.round(r?.width ?? 0), h: Math.round(r?.height ?? 0), fw: Math.round(f?.width ?? 0), fh: Math.round(f?.height ?? 0) }; })`);
  check(dls.every((c) => (c.kind === "html" ? !c.dl : c.dl && c.href && c.attr && c.w === c.fw && c.h === c.fh && c.w >= (phone ? 44 : 28))), `${ctx}: an image card's Download is missing or not the size of Full screen (${JSON.stringify(dls.map((c) => ({ ...c, href: c.href.slice(0, 24) })))})`);
  // 1. An image: the viewer covers the screen; each way out leaves the thread where it was.
  for (const how of ["Escape", "Close", "Back"]) {
    await press(".pv.image .pv-fs");
    await waitFor(COVERS(".pv-full"), { soft: true });
    const inn = await evaluate(`({ covers: ${COVERS(".pv-full")}, ...${STATE} })`);
    check(inn.covers, `${ctx}: the image viewer does not cover the screen (${JSON.stringify(inn)}) (events ${await LOG()})`);
    if (!phone) check(inn.fs, `${ctx}: the image viewer did not use the Fullscreen API on the desktop (${JSON.stringify(inn)})`);
    if (how === "Escape") {
      await shot(`v0165-image-full-${front}.png`);
      const vd = await evaluate(`(() => { const a = document.querySelector('.pv-full .pv-fh a.pv-dl'); const r = a?.getBoundingClientRect(); return { dl: !!a, href: (a?.getAttribute('href') ?? '').slice(0, 24), attr: a?.hasAttribute('download') ?? false, w: Math.round(r?.width ?? 0), h: Math.round(r?.height ?? 0) }; })()`);
      check(vd.dl && vd.href && vd.attr && vd.w >= 44 && vd.h >= 44, `${ctx}: the image viewer has no Download (${JSON.stringify(vd)})`);
    }
    await leave(how, ".pv-full button.pv-x");
    await waitFor(`!document.querySelector('.pv-full') && !document.fullscreenElement`, { soft: true });
    await settle();
    const out = await evaluate(STATE);
    check(!out.viewer && !out.fs && /open=t_w3/.test(out.url), `${ctx}: ${how} did not leave the image viewer for the thread (${JSON.stringify(out)}) (events ${await LOG()})`);
  }
  // 2. An HTML preview fills the screen in place, with zoom steps that scale its page, and leaves by each way.
  for (const how of ["Escape", "Close", "Back"]) {
    await press(".pv.html .pv-fs");
    await waitFor(COVERS(".pv.isfs"), { soft: true });
    const inn = await evaluate(`({ covers: ${COVERS(".pv.isfs")}, frame: Math.round(document.querySelector('.pv.isfs iframe')?.getBoundingClientRect().height ?? 0), ...${STATE} })`);
    check(inn.covers && inn.frame > hh * 0.6, `${ctx}: the HTML preview does not fill the screen (${JSON.stringify(inn)}) (events ${await LOG()})`);
    if (how === "Escape") {
      if (phone) await evaluate(`document.querySelector('.pv.isfs .fz-in')?.click()`); // V0.viewer-zoom: the phone's bar has no −/+ (the fingers pinch)
      else await press(".pv.isfs .fz-in");
      await waitFor(`/scale\\(1\\.25\\)/.test(document.querySelector('.pv.isfs iframe')?.style.transform ?? '')`, { soft: true });
      // V0.viewer-zoom: the page keeps its layout: the frame stays the stage's width and is scaled.
      const z = { ...(await evaluate(`({ t: document.querySelector('.pv.isfs iframe')?.style.transform ?? '', label: document.querySelector('.pv.isfs .fz-reset')?.textContent ?? '', fw: document.querySelector('.pv.isfs iframe')?.offsetWidth ?? 0, sw: document.querySelector('.pv.isfs .fzw')?.clientWidth ?? -1 })`)), vv: await pageScale(send) };
      check(/scale\(1\.25\)/.test(z.t) && /125/.test(z.label) && z.vv === 1 && z.fw === z.sw, `${ctx}: zoom in does not scale the HTML page alone, with its layout as it is (${JSON.stringify(z)})`);
      await shot(`v0165-html-full-${front}.png`);
    }
    // V0.fullscreen-press-routing: back in its card, the frame takes no pointer for a moment and then takes it again.
    await evaluate(`(() => { const f = document.querySelector('.pv.isfs iframe'); window.__rest = false; if (f) new MutationObserver(() => { if (f.style.pointerEvents === 'none') window.__rest = true; }).observe(f, { attributes: true, attributeFilter: ['style'] }); return true; })()`);
    await leave(how, ".pv.isfs .fz-x");
    await waitFor(`!document.querySelector('.pv.isfs') && !document.fullscreenElement`, { soft: true });
    await settle();
    const out = await evaluate(STATE);
    await waitFor(`window.__rest && document.querySelector('.pv.html iframe')?.style.pointerEvents === ''`, { soft: true });
    const rest = await evaluate(`({ rested: window.__rest, now: document.querySelector('.pv.html iframe')?.style.pointerEvents ?? null })`);
    check(rest.rested && rest.now === "", `${ctx}: after ${how} the HTML preview's frame did not give its input area to the browser again (${JSON.stringify(rest)})`);
    check(!out.card && !out.fs && /open=t_w3/.test(out.url), `${ctx}: ${how} did not leave the HTML preview's full screen (${JSON.stringify(out)}) (events ${await LOG()})`);
  }
  // V0.fullscreen-holds-layout: full screen widens a narrow window past the phone breakpoint (or a phone turned on its
  // side). The front must hold while full screen: a switch rebuilt the app, dropped the full-screen card, and left the
  // whole Fyr window full screen. The viewport is widened by hand here, as full screen widens it.
  if (phone) {
    await press(".pv.html .pv-fs");
    await waitFor(`!!document.querySelector('.pv.isfs') && !!document.fullscreenElement`, { soft: true });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: true });
    await waitFor(`innerWidth === 1280`, { soft: true });
    await settle();
    const held = await evaluate(`({ app: !!document.querySelector('.m-app'), el: document.fullscreenElement?.matches('.pv.html.isfs') ?? false, ...${STATE} })`);
    check(held.app && held.el && held.card, `${ctx}: widening the viewport while full screen switched the front or dropped the card's full screen (${JSON.stringify(held)})`);
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: true });
    await waitFor(`innerWidth === ${w}`, { soft: true });
    await leave("Close", ".pv.isfs .fz-x");
    await waitFor(`!document.querySelector('.pv.isfs') && !document.fullscreenElement`, { soft: true });
    await settle();
    const after = await evaluate(`({ app: !!document.querySelector('.m-app'), ...${STATE} })`);
    check(after.app && !after.card && !after.fs, `${ctx}: leaving full screen did not return to the phone's thread (${JSON.stringify(after)})`);
    // V0.fullscreen-pending-holds-layout: the browser may widen the window before it sets the full-screen element. A
    // request held back here stands for that order: the viewport widens while the request is on its way, and the
    // viewer that opened on the press (Compare, an image) must still be there once full screen comes.
    await evaluate(`(() => { const orig = Element.prototype.requestFullscreen; window.__fsOrig = orig; Element.prototype.requestFullscreen = function (o) { const el = this; return new Promise((ok, no) => setTimeout(() => orig.call(el, o).then(ok, no), 400)); }; return true; })()`);
    await press(".pv.image .pv-fs");
    await waitFor(`!!document.querySelector('.pv-full')`, { soft: true });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: true });
    await waitFor(`innerWidth === 1280 && !!document.fullscreenElement`, { soft: true });
    await settle();
    const pend = await evaluate(`({ app: !!document.querySelector('.m-app'), ...${STATE} })`);
    check(pend.app && pend.viewer && pend.fs, `${ctx}: the window widened before full screen was set, and the front switched under the viewer (${JSON.stringify(pend)}) (events ${await LOG()})`);
    await evaluate(`(Element.prototype.requestFullscreen = window.__fsOrig, true)`);
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: true });
    await waitFor(`innerWidth === ${w}`, { soft: true });
    await leave("Close", ".pv-full button.pv-x");
    await waitFor(`!document.querySelector('.pv-full') && !document.fullscreenElement`, { soft: true });
    await settle();
  }
  // 3. Without the Fullscreen API (iPhone Safari, the iOS PWA): the in-app layer still covers the screen.
  await evaluate(`Object.defineProperty(Document.prototype, 'fullscreenEnabled', { configurable: true, get: () => false }); true`);
  await press(".pv.html .pv-fs");
  await waitFor(COVERS(".pv.isfs"), { soft: true });
  const noApi = await evaluate(`({ covers: ${COVERS(".pv.isfs")}, ...${STATE} })`);
  check(noApi.covers && !noApi.fs, `${ctx}: without the Fullscreen API the HTML preview does not cover the screen (${JSON.stringify(noApi)}) (events ${await LOG()})`);
  await evaluate(`history.back()`);
  await waitFor(`!document.querySelector('.pv.isfs')`, { soft: true });
  // As after every other leave above: the card returns to its place in the thread and the layout moves for a few
  // frames, so the next press waits for it to settle; a press taken mid-move missed the image's button (V0.fix-flakes).
  await settle();
  await press(".pv.image .pv-fs");
  await waitFor(COVERS(".pv-full"), { soft: true });
  const noApiImg = await evaluate(`({ covers: ${COVERS(".pv-full")}, r: (() => { const r = document.querySelector('.pv-full')?.getBoundingClientRect(); return r ? [r.left, r.top, r.width, r.height] : null; })(), ...${STATE} })`);
  check(noApiImg.covers, `${ctx}: without the Fullscreen API the image viewer does not cover the screen (${JSON.stringify(noApiImg)})`);
  await key("Escape");
  await waitFor(`!document.querySelector('.pv-full')`, { soft: true });
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

for (const [front, w, hh] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.165 image zoom ${front}`, async ({ send, evaluate, waitFor, settle, navigate, openScreen, key, tapCenter, shot }) => {
  const ctx = `V0.165 image zoom ${front}`;
  const phone = front === "phone";
  const SCALE = `Number(document.querySelector('.pv-stage')?.dataset.scale ?? 0)`;
  const IMG = `(() => { const s = document.querySelector('.pv-stage')?.getBoundingClientRect(); const i = document.querySelector('.pv-stage img')?.getBoundingClientRect(); return s && i ? { s: [s.left, s.top, s.right, s.bottom].map(Math.round), i: [i.left, i.top, i.right, i.bottom].map(Math.round), title: document.querySelector('.pv-ft')?.textContent ?? '', n: document.querySelector('.pv-fn')?.textContent ?? '' } : null; })()`;
  const center = async () => evaluate(`(() => { const r = document.querySelector('.pv-stage').getBoundingClientRect(); return [Math.round(r.left + r.width / 2), Math.round(r.top + r.height / 2)]; })()`);
try {
  const url = "?mock=1&open=t_w3";
  const ready = phone ? "!!document.querySelector('.m-app .pv.image')" : "!!document.querySelector('.th .pv.image')";
  if (phone) await openScreen({ url, ready }, w, hh);
  else {
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/${url}`, ready);
  }
  // The tall full-page image (390 × 2600) opens fitted: all of it inside the stage.
  await evaluate(`[...document.querySelectorAll('.pv.image')].find((c) => (c.querySelector('img')?.getAttribute('height') ?? '') === '2600')?.querySelector('.pv-img')?.click()`);
  await waitFor(`${SCALE} === 1 && (document.querySelector('.pv-stage img')?.complete ?? false)`, { soft: true });
  await settle();
  const fit = await evaluate(IMG);
  check(!!fit && fit.i[0] >= fit.s[0] && fit.i[1] >= fit.s[1] && fit.i[2] <= fit.s[2] && fit.i[3] <= fit.s[3], `${ctx}: the tall image is cut off at fit (${JSON.stringify(fit)})`);
  // Arrow keys and swipes move between the thread's images.
  await key("ArrowLeft");
  await waitFor(`${IMG}?.title !== ${JSON.stringify(fit?.title ?? "")}`, { soft: true });
  const prev = await evaluate(IMG);
  check(!!prev && prev.title !== fit?.title, `${ctx}: ArrowLeft did not move to the previous image (${JSON.stringify([fit?.n, prev?.n])})`);
  const [cx, cy] = await center();
  if (phone) {
    await send("Input.synthesizePinchGesture", { x: cx, y: cy, scaleFactor: 2.2, relativeSpeed: 600, gestureSourceType: "touch" });
    await waitFor(`${SCALE} > 1.3`, { soft: true });
    const r = { scale: await evaluate(SCALE), page: await pageScale(send) };
    check(r.scale > 1.3 && r.page === 1, `${ctx}: a pinch on the image did not zoom it alone (${JSON.stringify(r)})`);
    // A double tap: two taps within 300 ms of the page's clock. The four touch events go out together, so a busy
    // machine cannot stretch the gap between the taps as separate awaited calls did (V0.zoom-double-tap-flake). The
    // page records each tap's time, so a failure says what gap it saw.
    await evaluate(`(() => { window.__taps = []; document.querySelector('.pv-stage').addEventListener('pointerup', (e) => __taps.push(e.timeStamp)); return true; })()`);
    const touch = (type) => send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchStart" ? [{ x: cx, y: cy }] : [] });
    const doubleTapUntil = async (until) => {
      await evaluate(`(__taps.length = 0, true)`);
      await Promise.all([touch("touchStart"), touch("touchEnd"), touch("touchStart"), touch("touchEnd")]);
      if (await waitFor(until, { soft: true })) return { ok: true };
      return { ok: false, gap: await evaluate(`__taps.length === 2 ? Math.round(__taps[1] - __taps[0]) : -1`) };
    };
    const back = await doubleTapUntil(`${SCALE} === 1`);
    check(back.ok, `${ctx}: a double tap on a zoomed image does not go back to fit (${JSON.stringify(back)})`);
    // ...and a double tap at fit zooms in.
    const zin = await doubleTapUntil(`${SCALE} > 1`);
    const dt = { ...zin, scale: await evaluate(SCALE), page: await pageScale(send) };
    check(dt.ok && dt.scale > 1 && dt.page === 1, `${ctx}: a double tap at fit does not zoom the image (${JSON.stringify(dt)})`);
    await shot(`v0165-image-zoomed-${front}.png`);
  } else {
    await send("Input.dispatchMouseEvent", { type: "mouseWheel", x: cx, y: cy, deltaX: 0, deltaY: -400 });
    await waitFor(`${SCALE} > 1.3`, { soft: true });
    const a = { scale: await evaluate(SCALE), page: await pageScale(send), t: await evaluate(`document.querySelector('.pv-stage img')?.style.transform`) };
    check(a.scale > 1.3 && a.page === 1, `${ctx}: the wheel did not zoom the image (${JSON.stringify(a)})`);
    // A drag pans the zoomed image.
    const before = await evaluate(IMG);
    await send("Input.dispatchMouseEvent", { type: "mousePressed", x: cx, y: cy, button: "left", buttons: 1, clickCount: 1 });
    for (let i = 1; i <= 5; i++) await send("Input.dispatchMouseEvent", { type: "mouseMoved", x: cx + i * 20, y: cy, button: "left", buttons: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: cx + 100, y: cy, button: "left", buttons: 0, clickCount: 1 });
    await settle();
    const after = await evaluate(IMG);
    check(after.i[0] > before.i[0], `${ctx}: a drag does not pan the zoomed image (${JSON.stringify([before.i, after.i])})`);
    // A double click goes back to fit, and again to 100 %.
    for (const n of [1, 2]) await send("Input.dispatchMouseEvent", { type: "mousePressed", x: cx, y: cy, button: "left", clickCount: n }), await send("Input.dispatchMouseEvent", { type: "mouseReleased", x: cx, y: cy, button: "left", clickCount: n });
    await waitFor(`${SCALE} === 1`, { soft: true });
    check((await evaluate(SCALE)) === 1, `${ctx}: a double click on a zoomed image does not go back to fit`);
    await send("Input.dispatchMouseEvent", { type: "mouseWheel", x: cx, y: cy, deltaX: 0, deltaY: -200, modifiers: 2 });
    await waitFor(`${SCALE} > 1`, { soft: true });
    check((await evaluate(SCALE)) > 1, `${ctx}: a trackpad pinch (ctrl+wheel) does not zoom the image`);
    await shot(`v0165-image-zoomed-${front}.png`);
  }
  await key("Escape");
  await waitFor(`!document.querySelector('.pv-full')`, { soft: true });
  // An attachment the owner sent opens in the same viewer (fx_img in t_ask).
  // On the phone the thread opens on its question; Read all shows the conversation under it.
  if (phone) {
    await openScreen({ url: "?mock=1&open=t_ask", ready: "!!document.querySelector('.m-app')" }, w, hh);
    await evaluate(`document.querySelector('.m-ah [aria-label="Show the conversation"]')?.click()`);
    await evaluate(`document.querySelector('.att-sent')?.scrollIntoView({ block: 'center' })`);
    await waitFor(`!!document.querySelector('.att-img')`, { what: "the sent image on the phone" });
  } else await navigate(`${origin}/?mock=1&open=t_ask`, "!!document.querySelector('.att-img')");
  await evaluate(`document.querySelector('.att-img')?.click()`);
  await waitFor(`!!document.querySelector('.pv-full .pv-stage img')`, { soft: true });
  check(await evaluate(`!!document.querySelector('.pv-full .pv-stage img')`), `${ctx}: a sent image does not open in the zooming viewer`);
  const pdf = await evaluate(`[...document.querySelectorAll('.att-file')].map((a) => ({ n: a.textContent, href: a.getAttribute('href') ?? '', t: a.getAttribute('target') }))`);
  check(pdf.some((p) => /spec\.pdf/.test(p.n) && p.href && p.t === "_blank"), `${ctx}: a sent PDF has no Open link (${JSON.stringify(pdf)})`);
  const fdl = await evaluate(`[...document.querySelectorAll('.att-fw')].map((f) => { const a = f.querySelector('a.att-dl'); const r = a?.getBoundingClientRect(); return { dl: !!a, attr: a?.getAttribute('download') ?? '', w: Math.round(r?.width ?? 0), h: Math.round(r?.height ?? 0) }; })`);
  check(fdl.length > 0 && fdl.every((f) => f.dl && f.w >= 44 && f.h >= 44) && fdl.some((f) => f.attr === "spec.pdf"), `${ctx}: a sent file has no Download beside it (${JSON.stringify(fdl)})`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// V0.viewer-zoom: a full-screen HTML page zooms the way a browser zooms a page: a pinch (phone) or ctrl+wheel and the
// zoom keys (desktop) on the page scale its frame, which keeps the stage's width (the layout stays), while the app's own
// scale stays 1; the bar's zoom button goes back to fit. The phone's bar has no −/+ and shows the zoom only while
// zoomed. A text file zooms by pinch, ctrl+wheel and the bar's buttons.
for (const [front, w, hh] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.viewer-zoom ${front}`, async ({ send, evaluate, waitFor, settle, navigate, openScreen, key, shot }) => {
  const ctx = `V0.viewer-zoom ${front}`;
  const phone = front === "phone";
  const FSCALE = `(() => { const m = /scale\\(([\\d.]+)\\)/.exec(document.querySelector('.pv.isfs iframe')?.style.transform ?? ''); return m ? Number(m[1]) : 0; })()`;
  const SHOWN = (sel) => `(() => { const el = document.querySelector(${JSON.stringify(sel)}); return !!el && el.getClientRects().length > 0; })()`;
  const go = async (url, ready) => {
    if (phone) await openScreen({ url, ready }, w, hh);
    else {
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, ready);
    }
  };
try {
  await go("?mock=1&open=t_w3", phone ? "!!document.querySelector('.m-app .pv.html iframe')" : "!!document.querySelector('.th .pv.html iframe')");
  await evaluate(`document.querySelector('.pv.html .pv-fs')?.click()`);
  await waitFor(`${FSCALE} === 1`, { what: "the HTML preview full screen" });
  // the page (a lazy frame) has loaded, its zoom script has the viewer's word that it zooms, and it has painted and
  // committed a frame at its full-screen size (V0.viewer-zoom-ack, V0.viewer-zoom-commit): before that, input can
  // hit the parent <iframe> or be dropped against the old inline surface.
  await waitFor(`document.querySelector('.pv.isfs iframe')?.dataset.zoom === 'on'`, { what: "the page's zoom script, on" });
  await settle();
  const bar = await evaluate(`({ plus: ${SHOWN(".pv.isfs .fz-in")}, minus: ${SHOWN(".pv.isfs .fz-out")}, reset: ${SHOWN(".pv.isfs .fz-reset")}, close: ${SHOWN(".pv.isfs .fz-x")} })`);
  check(bar.close && (phone ? !bar.plus && !bar.minus && !bar.reset : bar.plus && bar.minus && bar.reset), `${ctx}: the bar's zoom at fit (${JSON.stringify(bar)})`);
  const [cx, cy] = await evaluate(`(() => { const r = document.querySelector('.pv.isfs .fzw').getBoundingClientRect(); return [Math.round(r.left + r.width / 2), Math.round(r.top + r.height / 2)]; })()`);
  const LAYOUT = `({ fw: document.querySelector('.pv.isfs iframe')?.offsetWidth ?? 0, sw: document.querySelector('.pv.isfs .fzw')?.clientWidth ?? -1 })`;
  if (phone) {
    // The pinch lands in the sandboxed page; its zoom script tells the viewer.
    // the page's messages, so a failure says how far the pinch got
    await evaluate(`(window.__zm = [], addEventListener('message', (e) => e.data?.fyrZoom && __zm.push(e.data.t + (e.data.start ? '!' : ''))), true)`);
    await send("Input.synthesizePinchGesture", { x: cx, y: cy, scaleFactor: 2.2, relativeSpeed: 600, gestureSourceType: "touch" });
    await waitFor(`${FSCALE} > 1.3`, { soft: true });
    const r = { scale: await evaluate(FSCALE), page: await pageScale(send), ...(await evaluate(LAYOUT)), reset: await evaluate(SHOWN(".pv.isfs .fz-reset")), zm: await evaluate(`__zm.slice(0, 12).join(',') + ' n=' + __zm.length`) };
    check(r.scale > 1.3 && r.page === 1 && r.fw === r.sw && r.reset, `${ctx}: a pinch on the HTML page did not zoom its frame alone, with its layout, and show the way back (${JSON.stringify(r)})`);
    await shot(`viewer-zoom-html-${front}.png`);
    await evaluate(`document.querySelector('.pv.isfs .fz-reset')?.click()`);
  } else {
    // record the page's messages and any wheel that fell back to the parent so a failure says where the wheel went
    await evaluate(`(window.__zm = [], window.__pw = 0, addEventListener('message', (e) => e.data?.fyrZoom && __zm.push(e.data.t)), addEventListener('wheel', () => __pw++, true), true)`);
    await send("Input.dispatchMouseEvent", { type: "mouseWheel", x: cx, y: cy, deltaX: 0, deltaY: -200, modifiers: 2 });
    await waitFor(`${FSCALE} > 1`, { soft: true });
    const r = { scale: await evaluate(FSCALE), page: await pageScale(send), ...(await evaluate(LAYOUT)), zm: await evaluate(`__zm.slice(0, 12).join(',') + ' n=' + __zm.length`), pw: await evaluate(`__pw`) };
    check(r.scale > 1 && r.page === 1 && r.fw === r.sw, `${ctx}: ctrl+wheel (a trackpad pinch) on the HTML page did not zoom its frame alone, with its layout (${JSON.stringify(r)})`);
    await shot(`viewer-zoom-html-${front}.png`);
    await key("0", "Digit0");
    await waitFor(`${FSCALE} === 1`, { soft: true });
    check((await evaluate(FSCALE)) === 1, `${ctx}: 0 did not go back to fit`);
    await key("=", "Equal");
    await waitFor(`${FSCALE} === 1.25`, { soft: true });
    check((await evaluate(FSCALE)) === 1.25, `${ctx}: + did not zoom in a step (${await evaluate(FSCALE)})`);
    await evaluate(`document.querySelector('.pv.isfs .fz-reset')?.click()`);
  }
  await waitFor(`${FSCALE} === 1`, { soft: true });
  check((await evaluate(FSCALE)) === 1, `${ctx}: the bar's zoom button did not go back to fit`);
  await key("Escape");
  await waitFor(`!document.querySelector('.pv.isfs')`, { soft: true });

  // A text file.
  await go("?mock=rail&open=t_mapperf&files", "!!document.querySelector('.md-path')");
  await waitFor(`!!document.querySelector('.md-path.on[data-line]')`, { soft: true });
  await evaluate(`document.querySelector('.md-path.on[data-line]').click()`);
  await waitFor(`!!document.querySelector('.fv .fv-hit')`, { soft: true });
  const TZ = `Number(document.querySelector('.fv .fv-text')?.style.zoom || 1)`;
  const [tx, ty] = await evaluate(`(() => { const r = document.querySelector('.fv .fv-body').getBoundingClientRect(); return [Math.round(r.left + r.width / 2), Math.round(r.top + r.height / 2)]; })()`);
  if (phone) {
    await send("Input.synthesizePinchGesture", { x: tx, y: ty, scaleFactor: 2, relativeSpeed: 600, gestureSourceType: "touch" });
    await waitFor(`${TZ} > 1.3`, { soft: true });
    const r = { zoom: await evaluate(TZ), page: await pageScale(send), reset: await evaluate(SHOWN(".fv .fz-reset")) };
    check(r.zoom > 1.3 && r.page === 1 && r.reset, `${ctx}: a pinch on the text did not zoom it alone (${JSON.stringify(r)})`);
  } else {
    await evaluate(`document.querySelector('.fv .fz-in')?.click()`);
    await waitFor(`${TZ} === 1.1`, { soft: true });
    check((await evaluate(TZ)) === 1.1, `${ctx}: the text's zoom in did not step (${await evaluate(TZ)})`);
    await send("Input.dispatchMouseEvent", { type: "mouseWheel", x: tx, y: ty, deltaX: 0, deltaY: -200, modifiers: 2 });
    await waitFor(`${TZ} > 1.3`, { soft: true });
    check((await evaluate(TZ)) > 1.3 && (await pageScale(send)) === 1, `${ctx}: ctrl+wheel on the text did not zoom it alone (${await evaluate(TZ)})`);
  }
  await shot(`viewer-zoom-text-${front}.png`);
  await evaluate(`document.querySelector('.fv .fz-reset')?.click()`);
  await waitFor(`${TZ} === 1`, { soft: true });
  check((await evaluate(TZ)) === 1, `${ctx}: the text's zoom button did not go back to its normal size`);
  await evaluate(`history.back()`);
  await waitFor(`!document.querySelector('.fv')`, { soft: true });
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

for (const [front, w, hh] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.165 live view ${front}`, async ({ send, evaluate, waitFor, settle, navigate, openScreen, key, shot }) => {
  const ctx = `V0.165 live view ${front}`;
  const phone = front === "phone";
  const COVERS = `(() => { const el = document.querySelector('.lv.isfs'); if (!el) return false; const r = el.getBoundingClientRect(); return r.left <= 0.5 && r.top <= 0.5 && Math.abs(r.width - innerWidth) <= 1 && Math.abs(r.height - innerHeight) <= 1; })()`;
try {
  const url = "?mock=1&open=t_view";
  if (phone) await openScreen({ url, ready: "!!document.querySelector('.lv-f')" }, w, hh);
  else {
    await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/${url}`, "!!document.querySelector('.lv-f')");
  }
  await evaluate(`window.__lvf = document.querySelector('.lv-f'); true`);
  await evaluate(`document.querySelector('.lv .pv-fs')?.click()`);
  await waitFor(COVERS, { soft: true });
  const r = await evaluate(`({ covers: ${COVERS}, same: document.querySelector('.lv.isfs .lv-f') === window.__lvf, h: Math.round(document.querySelector('.lv.isfs .lv-f')?.getBoundingClientRect().height ?? 0) })`);
  check(r.covers && r.same && r.h > hh * 0.6, `${ctx}: the live view does not fill the screen with its own frame (${JSON.stringify(r)})`);
  await shot(`v0165-live-full-${front}.png`);
  await key("Escape");
  await waitFor(`!document.querySelector('.lv.isfs')`, { soft: true });
  const out = await evaluate(`({ fs: !!document.querySelector('.lv.isfs'), same: document.querySelector('.lv-f') === window.__lvf, url: location.search })`);
  check(!out.fs && out.same && /open=t_view/.test(out.url), `${ctx}: Escape did not bring the live view back in place (${JSON.stringify(out)})`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// The app's chrome is static on a phone: a pinch or a double tap on it does not zoom the page, and focusing an
// input does not either (every field is at least 16 px, iOS's threshold).
section(`V0.165 static chrome phone`, async ({ send, evaluate, waitFor, settle, openScreen }) => {
  const ctx = `V0.165 static chrome phone`;
try {
  await openScreen({ url: "?mock=1&open=t_w3", ready: "!!document.querySelector('.m-app textarea')" }, 390, 844);
  const meta = await evaluate(`document.querySelector('meta[name=viewport]')?.content ?? ''`);
  check(/maximum-scale=1/.test(meta) && /user-scalable=no/.test(meta), `${ctx}: the viewport lets the page zoom (${meta})`);
  // A touch pinch over the chrome does not zoom headless Chrome's page even without the fix; a mouse-source pinch
  // (the browser's own pinch-zoom path) does, so both are tried.
  for (const src of ["touch", "mouse"]) {
    await send("Input.synthesizePinchGesture", { x: 195, y: 300, scaleFactor: 2, relativeSpeed: 600, gestureSourceType: src });
    await settle();
    check((await pageScale(send)) === 1, `${ctx}: a ${src} pinch on the conversation zoomed the page`);
  }
  for (let i = 0; i < 2; i++) {
    await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: 195, y: 300 }] });
    await sleep(30);
    await send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    await sleep(60);
  }
  await settle();
  check((await pageScale(send)) === 1, `${ctx}: a double tap on the conversation zoomed the page`);
  const small = (sel) => evaluate(`[...document.querySelectorAll(${JSON.stringify(sel)})].filter((e) => e.getClientRects().length && !['checkbox', 'radio', 'range', 'file', 'hidden', 'color'].includes(e.type)).map((e) => ({ c: e.className || e.tagName, px: parseFloat(getComputedStyle(e).fontSize) })).filter((e) => e.px < 16)`);
  const s1 = await small("input, textarea, select");
  check(s1.length === 0, `${ctx}: fields under 16 px in a thread (iOS zooms on their focus) ${JSON.stringify(s1)}`);
  await evaluate(`document.querySelector('.m-app textarea')?.focus()`);
  await settle();
  check((await pageScale(send)) === 1, `${ctx}: focusing the composer zoomed the page`);
  // The confirmation sheet's reason field was 15 px.
  await openScreen({ url: "?mock=rail&open=t_triage", ready: "!!document.querySelector('.m-app')" }, 390, 844);
  const s2 = await small("input, textarea, select");
  check(s2.length === 0, `${ctx}: fields under 16 px ${JSON.stringify(s2)}`);
  const css = await evaluate(`(() => {
    const hasCoarse = (rules) => {
      for (const r of rules) {
        if (r.media && /coarse/.test(r.media.mediaText) && /font-size/.test(r.cssText) && /input/.test(r.cssText)) return true;
        if (r.cssRules && hasCoarse(r.cssRules)) return true;
      }
      return false;
    };
    for (const sh of document.styleSheets) { try { if (hasCoarse(sh.cssRules)) return true; } catch {} }
    return false;
  })()`);
  check(css, `${ctx}: no rule keeps every field at 16 px or more on a touch screen`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// SPEC V0.184: the thread list's width. The handle on its edge drags (mouse and touch), takes the keyboard, resets on
// a double press; the width is this browser's, and the window limits what is applied.
const LRZ = ".ib .lrz";
// V0.refresh-2026: the main pane is a panel 8 px in from the list and from the window's right edge.
const PANE_MARGINS = 16;
const lrzState = `(() => { const h = document.querySelector(${JSON.stringify(LRZ)}), ib = document.querySelector('.ib').getBoundingClientRect(), th = document.querySelector('.th').getBoundingClientRect();
  return { w: Math.round(ib.width), th: Math.round(th.width), now: Number(h?.getAttribute('aria-valuenow')), min: Number(h?.getAttribute('aria-valuemin')), max: Number(h?.getAttribute('aria-valuemax')), stored: localStorage.getItem('fyr.listWidth') }; })()`;
const lrzCenter = (evaluate, y) => evaluate(`(() => { const r = document.querySelector(${JSON.stringify(LRZ)}).getBoundingClientRect(); return [r.left + r.width / 2, ${y ?? "r.top + r.height / 2"}]; })()`);
section("V0.184 desktop", async ({ send, evaluate, waitFor, settle, navigate, key, shot }) => {
  const ctx = "V0.184 desktop";
  const size = async (width, height = 800) => {
    await send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: false });
    await waitFor(`innerWidth === ${width} && innerHeight === ${height}`, { what: `a ${width} x ${height} window` });
    await settle();
  };
  const mouse = (type, x, y, extra = {}) => send("Input.dispatchMouseEvent", { type, x, y, ...extra });
  const press = (x, y, clickCount = 1) => mouse("mousePressed", x, y, { button: "left", buttons: 1, clickCount });
  const release = (x, y, clickCount = 1) => mouse("mouseReleased", x, y, { button: "left", buttons: 0, clickCount });
  const drag = (x, y) => mouse("mouseMoved", x, y, { button: "left", buttons: 1 });
  const click = async (clickCount = 1) => {
    const [x, y] = await lrzCenter(evaluate);
    await mouse("mouseMoved", x, y);
    await press(x, y, clickCount);
    await release(x, y, clickCount);
  };
  // The handle counts two presses within 400 ms: the events go out together, so a busy machine cannot stretch the gap.
  const dblclick = async () => {
    const [x, y] = await lrzCenter(evaluate);
    await mouse("mouseMoved", x, y);
    await Promise.all([press(x, y, 1), release(x, y, 1), press(x, y, 2), release(x, y, 2)]);
  };
  const widthIs = (w) => waitFor(`Math.round(document.querySelector('.ib').getBoundingClientRect().width) === ${w}`, { soft: true, timeout: 2000 });
  const focusHandle = () => evaluate(`document.querySelector(${JSON.stringify(LRZ)}).focus()`);
  try {
    // 1. The default, and what the handle says it is.
    await navigate(`${origin}/?mock=1&open=t_w3`, "!!document.querySelector('.th .pv.html iframe') && !!document.querySelector('.ib')");
    const a = await evaluate(`(() => { const h = document.querySelector(${JSON.stringify(LRZ)}); return h && { role: h.getAttribute('role'), o: h.getAttribute('aria-orientation'), tab: h.tabIndex, label: h.getAttribute('aria-label') }; })()`);
    check(a?.role === "separator" && a.o === "vertical" && a.tab === 0 && !!a.label, `${ctx}: the handle is not a focusable vertical separator (${JSON.stringify(a)})`);
    const s0 = await evaluate(lrzState);
    check(s0.w === 372 && s0.now === 372 && s0.min === 280 && s0.max === 640 && s0.stored === null, `${ctx}: the default is wrong (${JSON.stringify(s0)})`);

    // 2. A drag is live, past the iframe that previews are, with nothing selected; the width is kept at the release.
    await waitFor(`[...document.querySelectorAll('.th img')].every((i) => i.complete)`, { soft: true });
    await evaluate(`document.querySelector('.th .pv.html iframe').scrollIntoView({ block: 'center' })`);
    await settle();
    const fy = await evaluate(`(() => { const r = document.querySelector('.th .pv.html iframe').getBoundingClientRect(); return Math.round(r.top + r.height / 2); })()`);
    const [hx, hy] = await lrzCenter(evaluate, fy);
    await mouse("mouseMoved", hx, hy);
    await press(hx, hy);
    await drag(hx + 100, hy);
    check(await widthIs(472), `${ctx}: the list does not follow the drag (${JSON.stringify(await evaluate(lrzState))})`);
    check((await evaluate(lrzState)).now === 472, `${ctx}: aria-valuenow does not follow the drag`);
    await drag(1100, hy); // past the maximum: the pointer is now over the preview
    check(await widthIs(640), `${ctx}: a drag past the maximum is not stopped there (${JSON.stringify(await evaluate(lrzState))})`);
    const ovY = await evaluate(`(() => { const f = document.querySelector('.th .pv.html iframe'); f.scrollIntoView({ block: 'center' }); const r = f.getBoundingClientRect(); return Math.round(r.top + r.height / 2); })()`);
    await drag(1100, ovY);
    const over = await evaluate(`(() => { const f = document.querySelector('.th .pv.html iframe'), r = f.getBoundingClientRect(), cs = getComputedStyle(document.body);
      return { inside: r.left <= 1100 && r.right >= 1100 && r.top <= ${ovY} && r.bottom >= ${ovY}, hit: document.elementFromPoint(1100, ${ovY})?.tagName, pe: getComputedStyle(f).pointerEvents, select: cs.userSelect, cursor: cs.cursor, text: String(getSelection()) }; })()`);
    check(over.inside && over.hit !== "IFRAME" && over.pe === "none", `${ctx}: an iframe can take the pointer during a drag (${JSON.stringify(over)})`);
    check(over.select === "none" && over.text === "" && over.cursor === "col-resize", `${ctx}: a drag can select text or loses its cursor (${JSON.stringify(over)})`);
    await drag(hx + 100, hy);
    check(await widthIs(472), `${ctx}: the drag was lost over the iframe (${JSON.stringify(await evaluate(lrzState))})`);
    await release(hx + 100, hy);
    await settle();
    const s1 = await evaluate(lrzState);
    check(s1.w === 472 && s1.stored === "472" && s1.th === 1280 - 76 - 472 - PANE_MARGINS, `${ctx}: the released width is not kept (${JSON.stringify(s1)})`);
    const after = await evaluate(`({ pe: getComputedStyle(document.querySelector('.th .pv.html iframe')).pointerEvents, select: getComputedStyle(document.body).userSelect, cls: document.documentElement.classList.contains('list-resizing') })`);
    check(after.pe !== "none" && after.select !== "none" && !after.cls, `${ctx}: the page stays in drag mode after the release (${JSON.stringify(after)})`);

    // 3. A reload keeps it.
    await navigate(`${origin}/?mock=1&open=t_w3`, "!!document.querySelector('.ib .lrz')");
    check((await evaluate(lrzState)).w === 472, `${ctx}: a reload loses the width (${JSON.stringify(await evaluate(lrzState))})`);

    // 4. The window limits what is applied; the stored width is not changed by it. The list is asked for (fyr.list):
    // a window under 1100 px starts without it (V0.40).
    await evaluate(`localStorage.setItem('fyr.listWidth', '600'); localStorage.setItem('fyr.list', '1')`);
    await navigate(`${origin}/?mock=1`, "!!document.querySelector('.ib .lrz') && !!document.querySelector('.th')");
    check((await evaluate(lrzState)).w === 600, `${ctx}: the stored 600 is not applied`);
    await size(1000);
    const s2 = await evaluate(lrzState);
    check(s2.w === 428 && s2.now === 428 && s2.max === 428 && s2.th === 480 && s2.stored === "600", `${ctx}: a 1000 px window does not clamp the width (${JSON.stringify(s2)})`);
    await click(); // a press that does not move stores nothing
    await settle();
    check((await evaluate(lrzState)).stored === "600", `${ctx}: a press without a drag changed the stored width`);
    await size(800);
    const s3 = await evaluate(lrzState);
    check(s3.w === 280 && s3.max === 280 && s3.th === 800 - 76 - 280 - PANE_MARGINS, `${ctx}: at 800 px the list is not at its minimum (${JSON.stringify(s3)})`);
    await size(1280);
    check(await widthIs(600), `${ctx}: a wider window does not bring the stored width back`);
    await evaluate(`localStorage.setItem('fyr.listWidth', 'wide')`);
    await navigate(`${origin}/?mock=1`, "!!document.querySelector('.ib .lrz')");
    check((await evaluate(lrzState)).w === 372, `${ctx}: a broken stored width is applied`);

    // 5. Keys. They stay the handle's: the app's own shortcuts do not see them.
    await focusHandle();
    await key("ArrowRight", "ArrowRight");
    check((await evaluate(lrzState)).w === 388, `${ctx}: ArrowRight does not widen by 16`);
    await key("ArrowLeft", "ArrowLeft", 8);
    check((await evaluate(lrzState)).w === 324, `${ctx}: Shift+ArrowLeft does not narrow by 64`);
    await key("End", "End");
    check((await evaluate(lrzState)).w === 640, `${ctx}: End does not go to the maximum`);
    await key("Home", "Home");
    const s4 = await evaluate(lrzState);
    check(s4.w === 280 && s4.now === 280 && s4.stored === "280", `${ctx}: Home does not go to the minimum and stay (${JSON.stringify(s4)})`);
    check(await evaluate(`document.activeElement === document.querySelector(${JSON.stringify(LRZ)})`), `${ctx}: the handle lost the focus`);
    await key("Enter", "Enter");
    const s5 = await evaluate(lrzState);
    check(s5.w === 372 && s5.stored === null, `${ctx}: Enter does not reset (${JSON.stringify(s5)})`);

    // 6. A double click resets, and leaves nothing stored.
    await evaluate(`localStorage.setItem('fyr.listWidth', '520')`);
    await navigate(`${origin}/?mock=1`, "!!document.querySelector('.ib .lrz')");
    await dblclick();
    check(await widthIs(372), `${ctx}: a double click does not reset (${JSON.stringify(await evaluate(lrzState))})`);
    check((await evaluate(lrzState)).stored === null, `${ctx}: a reset leaves a stored width`);

    // 7. The list and the rail hold at both limits, in a tall and a short window, with two hosts (the most they carry).
    await navigate(`${origin}/?mock=rail&hosts=2`, "!!document.querySelector('.ib .lrz') && !!document.querySelector('.ib .hfrow') && !!document.querySelector('.ib .list .hd')");
    await shot("list-resize-default.png");
    for (const [k, want] of [["Home", 280], ["End", 640]]) for (const h of [800, 600]) {
      const at = `${ctx} at ${want} px, ${h} px high`;
      await size(1280, h);
      await focusHandle();
      await key(k, k);
      const m = await evaluate(`(() => { const box = (e) => e.getBoundingClientRect(), ib = box(document.querySelector('.ib')), de = document.documentElement, app = document.querySelector('.app'), rail = document.querySelector('.rail'), r = box(rail);
        const inside = (e) => { const b = box(e); return b.left >= ib.left - 0.5 && b.right <= ib.right + 0.5; };
        const list = document.querySelector('.ib .list'), hf = document.querySelector('.ib .hfrow'), pf = document.querySelector('.ib .pfb');
        const rows = [...document.querySelectorAll('.ib .list [data-id]')];
        return { w: Math.round(ib.width), list: list.scrollWidth - list.clientWidth, hf: hf.scrollWidth - hf.clientWidth, pf: pf.scrollWidth - pf.clientWidth,
          top: [...document.querySelectorAll('.ib .top > *')].filter((e) => e.getClientRects().length && !inside(e)).length, chips: [...document.querySelectorAll('.ib .pfb, .ib .hft')].filter((e) => !inside(e)).length,
          rows: rows.length, wideRows: rows.filter((e) => !inside(e)).length, titles: [...document.querySelectorAll('.ib .list .hd .t')].filter((e) => box(e).right > box(e.closest('[data-id]')).right + 0.5 || getComputedStyle(e).overflow !== 'hidden').length,
          ages: rows.filter((e) => { const a = e.querySelector('.age'); return a && box(a).right > box(e).right + 0.5; }).length,
          pageX: de.scrollWidth - innerWidth, pageY: de.scrollHeight - innerHeight, sx: scrollX, sy: scrollY, appX: app.scrollWidth - app.clientWidth, appY: app.scrollHeight - app.clientHeight,
          railW: Math.round(r.width), railTop: Math.round(r.top), railBottom: Math.round(r.bottom), railX: rail.scrollWidth - rail.clientWidth, th: Math.round(box(document.querySelector('.th')).width) }; })()`);
      check(m.w === want, `${at}: the list is ${m.w} px`);
      check(m.list <= 0 && m.top === 0 && m.rows > 0 && m.wideRows === 0 && m.titles === 0 && m.ages === 0, `${at}: the list's rows do not fit (${JSON.stringify(m)})`);
      check(m.hf <= 0 && m.pf <= 0 && m.chips === 0, `${at}: a filter is cut or must be scrolled sideways (${JSON.stringify(m)})`);
      // The left-menu glitch of V0.141: the rail ran past the window and the whole page scrolled.
      check(m.pageX <= 0 && m.pageY <= 0 && m.sx === 0 && m.sy === 0 && m.appX <= 0 && m.appY <= 0, `${at}: the page overflows (${JSON.stringify(m)})`);
      check(m.railW === 76 && m.railTop === 0 && m.railBottom === h && m.railX <= 0, `${at}: the rail does not fit (${JSON.stringify(m)})`);
      check(m.th === 1280 - 76 - want - PANE_MARGINS, `${at}: the conversation is ${m.th} px`);
      const out = await evaluate(OUTSIDE);
      check(out.length === 0, `${at}: text outside its box ${JSON.stringify(out)}`);
      if (want === 280 && h === 800) await shot("list-resize-min.png");
    }

    // 8. A hidden list has no handle to reach.
    await size(1280);
    await evaluate(`localStorage.setItem('fyr.list', '0')`);
    await navigate(`${origin}/?mock=rail&open=t_triage`, "!!document.querySelector('.app.nolist')");
    check(await evaluate(`(() => { const h = document.querySelector(${JSON.stringify(LRZ)}); return !h || !h.getClientRects().length; })()`), `${ctx}: a hidden list leaves its handle on screen`);
    await evaluate(`localStorage.removeItem('fyr.list'); localStorage.removeItem('fyr.listWidth')`);

    // 9. A touch screen at desktop width: the same handle, by finger, with a larger target.
    await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
    await navigate(`${origin}/?mock=1`, "!!document.querySelector('.ib .lrz')");
    const [tx, ty] = await lrzCenter(evaluate);
    await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: tx, y: ty }] });
    await send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: tx + 40, y: ty }] });
    await send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: tx + 60, y: ty }] });
    check(await widthIs(432), `${ctx}: a finger does not drag the handle (${JSON.stringify(await evaluate(lrzState))})`);
    await send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    await waitFor(`localStorage.getItem('fyr.listWidth') === '432'`, { soft: true, timeout: 2000 });
    check((await evaluate(lrzState)).stored === "432", `${ctx}: a finger's drag is not kept`);
    const [t2x, t2y] = await lrzCenter(evaluate);
    const tap = [{ type: "touchStart", touchPoints: [{ x: t2x, y: t2y }] }, { type: "touchEnd", touchPoints: [] }];
    await Promise.all([...tap, ...tap].map((ev) => send("Input.dispatchTouchEvent", ev))); // together, as the double click
    check(await widthIs(372), `${ctx}: a double tap does not reset (${JSON.stringify(await evaluate(lrzState))})`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});
// The phone shows the list full screen, beside nothing: no handle, and a stored width changes nothing there.
section("V0.184 phone", async ({ evaluate, openScreen }) => {
  const ctx = "V0.184 phone";
  try {
    await openScreen({ url: "?mock=rail", ready: "!!document.querySelector('.m-list .hd')", storage: { "fyr.listWidth": "600" } }, 390, 844);
    const r = await evaluate(`({ handle: document.querySelectorAll('.lrz, [role=separator]').length, wide: document.documentElement.scrollWidth - innerWidth, list: Math.round(document.querySelector('.m-list').getBoundingClientRect().width) })`);
    check(r.handle === 0 && r.wide <= 0 && r.list === 390, `${ctx}: the phone's list changed (${JSON.stringify(r)})`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// V0.filmstrip-fold (#61): the filmstrip is one "N previews" line on both fronts (28 px on the desktop, 44 on the
// phone) until a press opens it; its × hides it for the thread on this device, through a reload; the "N previews"
// chip in the thread's details (V0.quiet-header: the header's quiet line opens them) brings it back open. Nothing runs
// past the right edge.
for (const [front, w, hh] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.filmstrip-fold ${front}`, async ({ send, evaluate, waitFor, settle, navigate, openScreen, shot }) => {
  const ctx = `V0.filmstrip-fold ${front}`;
  const phone = front === "phone";
  const url = "?mock=1&open=t_w3";
  const ready = phone ? "!!document.querySelector('.m-app .fs')" : "!!document.querySelector('.th .fs')";
  const chipSel = phone ? ".m-sheet .m-pvbtn" : ".lcpop .chip.pvc";
  const details = phone ? ".m-chipsd" : ".thh .tdc";
  const open = async (r = ready) => {
    if (phone) await openScreen({ url, ready: r }, w, hh);
    else {
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: hh, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, r);
    }
  };
  // A real press: a tap on the phone, a mouse click on the desktop, at the element's centre once it is in view.
  const press = async (sel, until) => {
    const c = await evaluate(`(() => { const el = document.querySelector(${JSON.stringify(sel)}); if (!el) return null; el.scrollIntoView({ block: 'nearest', inline: 'nearest' }); const r = el.getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; })()`);
    if (!c) throw new Error(`no element ${sel}`);
    if (phone) {
      await send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: c[0], y: c[1] }] });
      await sleep(40);
      await send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    } else {
      for (const type of ["mousePressed", "mouseReleased"]) await send("Input.dispatchMouseEvent", { type, x: c[0], y: c[1], button: "left", clickCount: 1 });
    }
    await waitFor(until, { what: `${until} after a press on ${sel}` });
    await settle();
  };
  const STATE = `(() => { const fs = document.querySelector('.fs'); const sum = fs?.querySelector('.fs-sum')?.getBoundingClientRect(); const x = fs?.querySelector('.fs-x')?.getBoundingClientRect(); const chip = document.querySelector(${JSON.stringify(chipSel)}); const cr = chip?.getBoundingClientRect(); const key = Object.keys(localStorage).find((k) => k.startsWith('fyr.filmstrip.')) ?? ''; return { fs: !!fs, open: !!fs?.classList.contains('open'), row: fs?.querySelectorAll('.fs-row .fs-item').length ?? 0, label: fs?.querySelector('.fs-sum')?.textContent ?? '', expanded: fs?.querySelector('.fs-sum')?.getAttribute('aria-expanded') ?? '', sumH: Math.round(sum?.height ?? 0), xW: Math.round(x?.width ?? 0), xH: Math.round(x?.height ?? 0), chip: !!chip, chipText: chip?.textContent ?? '', chipH: Math.round(cr?.height ?? 0), inDetails: !!chip?.closest('.tdk, .m-kvs'), key, value: key ? localStorage.getItem(key) : null, cards: document.querySelectorAll('.pv').length, wide: document.documentElement.scrollWidth - innerWidth, fsRight: Math.round(fs?.getBoundingClientRect().right ?? 0) - innerWidth }; })()`;
  const size = phone ? 44 : 28;
try {
  await open();
  // 1. Folded by default: one line, its count, and the ×.
  const folded = await evaluate(STATE);
  check(folded.fs && !folded.open && folded.row === 0 && folded.expanded === "false" && /^\d+ previews?/.test(folded.label) && folded.sumH === size && folded.xW === size && folded.xH === size && !folded.chip, `${ctx}: the filmstrip is not one folded ${size} px line with its × (${JSON.stringify(folded)})`);
  check(folded.wide <= 0 && folded.fsRight <= 0, `${ctx}: the folded filmstrip runs past the right edge (${JSON.stringify(folded)})`);
  const n = Number(folded.label.match(/\d+/)?.[0] ?? 0);
  // for the shots only: the strip and the chip in view (the conversation opens at its end, the phone's chip row scrolls)
  await evaluate(`document.querySelector('.fs')?.scrollIntoView({ block: 'nearest' })`);
  await waitFor(`(() => { const r = document.querySelector('.fs')?.getBoundingClientRect(); return !!r && r.top >= 0 && r.bottom <= innerHeight && r.left >= 0 && r.right <= innerWidth; })()`, { soft: true, timeout: 2000 });
  await shot(`filmstrip-folded-${front}.png`);
  // 2. A press opens it: a thumbnail per preview.
  await press(".fs .fs-sum", "!!document.querySelector('.fs.open .fs-row')");
  const opened = await evaluate(STATE);
  check(opened.open && opened.row === n && n > 0 && opened.expanded === "true" && opened.wide <= 0 && opened.fsRight <= 0, `${ctx}: a press did not open the strip with its ${n} previews (${JSON.stringify(opened)})`);
  await shot(`filmstrip-open-${front}.png`);
  // 3. The × hides it for this thread, kept under the thread's ref; the header chip shows the count.
  await press(".fs .fs-x", `!document.querySelector('.fs')`);
  await press(details, `!!document.querySelector(${JSON.stringify(chipSel)})`);
  const hidden = await evaluate(STATE);
  check(!hidden.fs && hidden.chip && hidden.chipText.includes(folded.label.replace(/[▸▾]/g, "").trim()) && hidden.inDetails && /^fyr\.filmstrip\.(.+\/)?t_w3$/.test(hidden.key) && hidden.value === "hidden" && hidden.cards > 0 && hidden.wide <= 0, `${ctx}: × did not hide the strip behind a "${n} previews" chip in the details (${JSON.stringify(hidden)})`);
  if (phone) check(hidden.chipH >= 44, `${ctx}: the previews chip is not a 44 px tap target (${JSON.stringify(hidden)})`);
  await evaluate(`document.querySelector(${JSON.stringify(chipSel)})?.scrollIntoView({ block: 'nearest', inline: 'nearest' })`);
  await waitFor(`(() => { const r = document.querySelector(${JSON.stringify(chipSel)})?.getBoundingClientRect(); return !!r && r.top >= 0 && r.bottom <= innerHeight && r.left >= 0 && r.right <= innerWidth; })()`, { soft: true, timeout: 2000 });
  await shot(`filmstrip-hidden-${front}.png`);
  // 4. Kept on this device: a reload still hides it.
  await open(`!!document.querySelector(${JSON.stringify(details)}) && !!document.querySelector('.pv')`);
  await press(details, `!!document.querySelector(${JSON.stringify(chipSel)})`);
  const reloaded = await evaluate(STATE);
  check(!reloaded.fs && reloaded.chip, `${ctx}: the hide did not last a reload (${JSON.stringify(reloaded)})`);
  // 5. The chip brings it back, open, and forgets the hide.
  await press(chipSel, `!!document.querySelector('.fs.open') && !document.querySelector(${JSON.stringify(chipSel)})`);
  const back = await evaluate(STATE);
  check(back.fs && back.open && back.row === n && !back.chip && back.key === "" && back.wide <= 0 && back.fsRight <= 0, `${ctx}: the chip did not bring the strip back open (${JSON.stringify(back)})`);
} catch (e) {
  failures.push(`${ctx}: ${e.message}`);
}
});

// The phone screens after the sections: one job per screen runs all requested sizes in place (1 load instead of 3).
for (const s of SCREENS) {
  const label = SIZES.length === 1 ? `${s.name} ${SIZES[0][0]}x${SIZES[0][1]}` : `${s.name} (${SIZES.map(([w, hh]) => `${w}x${hh}`).join(",")})`;
  jobs.push({ name: label, run: (t) => phonePassSizes(t, s, SIZES) });
}
// Long values (&long=, src/mock/mock-long.ts): every screen with very long names, paths and messages, on both fronts. word
// is one unbroken run, at the narrowest width where it hurts most; words is a long sentence, which wraps and grows.
const LONG_DESK = [
  "?mock=rail", "?mock=1", "?mock=rail&hosts=2", "?mock=rail&open=t_mapperf", "?mock=rail&open=t_lasso", "?mock=rail&open=t_triage",
  "?mock=1&open=t_approval", "?mock=1&open=t_approval&approval=offer", "?mock=1&open=t_update", "?mock=1&open=t_effect", "?mock=1&open=t_view", "?mock=1&open=t_w3",
  "?mock=1&open=t_block&tab=pr", "?mock=1&open=t_s2&tab=pr", "?mock=1&open=t_stack&tab=pr", "?mock=1&open=t_done&tab=changes", "?mock=rail&open=t_mapperf&tab=changes", "?mock=1&open=t_ended&tab=changes",
  "?mock=rail&project=p_web", "?mock=rail&project=p_fyr", "?mock=rail&project=p_home&quiet=p_home", "?mock=rail&new", "?mock=rail&dialog=new", "?mock=1&changes",
  "?mock=rail&deploy=drain", "?mock=rail&leftovers=1", "?mock=rail&slots=queue", "?mock=rail&guard=1&undeclared=paused",
  ...["providers", "automation", "projects", "device", "devices", "hosts"].map((p) => `?mock=rail&hosts=2&dialog=settings&page=${p}`),
];
const LONG_PHONE_EVAL = `({ m: ${MEASURE}, outside: ${OUTSIDE}, fit: ${LONG_FIT} })`;
const LONG_DESK_EVAL = `({ outside: ${OUTSIDE}, fit: ${LONG_FIT} })`;
async function longPhone(t, s, mode, w, h) {
  const { evaluate, openScreen } = harness(t);
  const ctx = `long ${mode}: ${s.name} ${w}x${h}`;
  // A screen's ready test may count or name fixture rows; the same rows are there, so only the app must have drawn.
  await openScreen({ ...s, url: `${s.url}&long=${mode}`, ready: s.prTab || s.sheet === "merge" ? s.ready : undefined }, w, h);
  const res = await evaluate(LONG_PHONE_EVAL);
  assertLayout(res.m, `${ctx} at rest`);
  check(res.outside.length === 0, `${ctx}: text outside its parent (${JSON.stringify(res.outside)})`);
  check(res.fit.length === 0, `${ctx}: does not fit (${JSON.stringify(res.fit)})`);
}
async function longDesk(t, url, mode, w, h) {
  const { send, evaluate, navigate } = harness(t);
  const ctx = `long ${mode}: desktop ${url} ${w}x${h}`;
  await send("Emulation.setTouchEmulationEnabled", { enabled: false });
  await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile: false });
  await navigate(`${origin}/${url}&long=${mode}`, url.includes("tab=pr") ? PR_LOADED : undefined);
  const res = await evaluate(LONG_DESK_EVAL);
  check(res.outside.length === 0, `${ctx}: text outside its parent (${JSON.stringify(res.outside)})`);
  check(res.fit.length === 0, `${ctx}: does not fit (${JSON.stringify(res.fit)})`);
}
for (const s of SCREENS) {
  jobs.push({ name: `long word: ${s.name}`, run: (t) => longPhone(t, s, "word", 360, 640) });
  jobs.push({ name: `long words: ${s.name}`, run: (t) => longPhone(t, s, "words", 390, 844) });
}
for (const url of LONG_DESK) {
  jobs.push({ name: `long word: desktop ${url}`, run: (t) => longDesk(t, url, "word", 1024, 700) });
  jobs.push({ name: `long words: desktop ${url}`, run: (t) => longDesk(t, url, "words", 1280, 800) });
}
// V0.quota-in-thread, V0.quiet-header: the quota of the provider a thread runs on is in the thread's details on both
// fronts (the header's quiet line opens them), and the rail holds none: every window, its share and its reset time,
// the age of the reading. The header shows a quota only when a window is nearly spent. The end of a turn names no cost.
for (const [front, w, ht] of [["desktop", 1280, 800], ["phone", 390, 844], ["phone", 360, 640]]) section(`V0.quota-in-thread ${front} ${w}`, async ({ send, evaluate, navigate, openScreen, waitFor, tapCenter, shot }) => {
  const ctx = `V0.quota-in-thread ${front} ${w}x${ht}`;
  const phone = front === "phone";
  const details = phone ? ".m-chipsd" : ".thh .tdc";
  try {
    const url = "?mock=rail&hosts=2&open=t_mapperf";
    if (phone) await openScreen({ url, ready: `!!document.querySelector('${details}')` }, w, ht);
    else {
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: ht, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, `!!document.querySelector('${details}')`);
    }
    const r = await evaluate(`({ header: !!document.querySelector('.thh .qchip, .m-tth .qfig, .tdc .tdhot'), rail: !!document.querySelector('.rail .rq, .rail .rqr'),
      money: [...document.querySelectorAll('.convo .runmark, .convo .sys')].map((x) => x.textContent + ' ' + (x.querySelector('button')?.title ?? '')).filter((x) => x.includes('$')) })`);
    check(!r.header, `${ctx}: the header shows a quota that is not nearly spent`);
    check(!r.rail, `${ctx}: the rail still shows a quota`);
    check(r.money.length === 0, `${ctx}: the end of a turn names a cost (${JSON.stringify(r.money)})`);
    const row = phone ? ".m-sheet .m-qrow" : ".lcpop .tdq";
    if (phone) await tapCenter(details, `!!document.querySelector('${row}')`);
    else {
      await evaluate(`document.querySelector('${details}').click()`);
      await waitFor(`!!document.querySelector('${row}')`, { what: "the details' quota" });
    }
    // V0.hover-cards: the quota card, as text in the details
    const d = await evaluate(`(() => { const c = document.querySelector('${row} .lcard'); return c ? { verdict: c.querySelector('.lcl')?.textContent ?? '', rows: [...c.querySelectorAll('dt')].map((x) => x.textContent + ': ' + x.nextElementSibling.textContent), age: c.querySelector('.lcsrc')?.textContent ?? '', right: c.getBoundingClientRect().right <= innerWidth + 0.5 } : null; })()`);
    check(!!d && /^5 hours: \d+ % used/.test(d.rows[0]) && /resets /.test(d.rows[0]) && /^7 days: /.test(d.rows[1]) && /(Read|From the last run,) .* ago/.test(d.age) && d.right, `${ctx}: the details do not list the windows, their resets and the age (${JSON.stringify(d)})`);
    await shot(`quota-in-thread-${front}-${w}.png`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});
// V0.phone-chips-scroll, V0.quiet-header: the phone's chip row scrolls as one rail and holds the details line, not the
// agent pill; Details stacks the provider band above full-width 48 px model and effort pickers so long names never
// squeeze; New thread fills its row.
for (const [w, ht] of [[390, 844], [360, 640]]) section(`V0.phone-chips-scroll phone ${w}`, async ({ evaluate, openScreen, tapCenter }) => {
  const ctx = `V0.phone-chips-scroll phone ${w}x${ht}`;
  try {
    await openScreen({ url: "?mock=rail&hosts=2&open=t_mapperf", ready: "!!document.querySelector('.m-chips .m-chipsd')" }, w, ht);
    const hdr = await evaluate(`(() => { const bar = document.querySelector('.m-chips'), d = document.querySelector('.m-chipsd');
      return { barScroll: getComputedStyle(bar).overflowX, pill: !!bar.querySelector('.agp'), inside: d.getBoundingClientRect().right <= innerWidth + 0.5, h: Math.round(d.getBoundingClientRect().height) }; })()`);
    check(hdr.barScroll === "auto" && !hdr.pill && hdr.inside && hdr.h >= 44, `${ctx}: header chips wrong (${JSON.stringify(hdr)})`);
    await tapCenter(".m-chipsd", "!!document.querySelector('.m-sheet .agp')");
    const det = await evaluate(`(() => {
      const agp = document.querySelector('.m-sheet .agp'), ar = agp.getBoundingClientRect();
      const seg = (s) => { const e = agp.querySelector(s), r = e.getBoundingClientRect(), t = e.querySelector('.agt'); return { top: r.top, bottom: r.bottom, w: r.width, h: r.height, cut: t.scrollWidth > t.clientWidth + 1 }; };
      return { arW: ar.width, kvsW: document.querySelector('.m-sheet .m-kvs').clientWidth - 40, v: seg('.ags.agv'), m: seg('.ags.agm'), e: seg('.ags.age') };
    })()`);
    check(det.arW >= det.kvsW - 2 && det.m.top >= det.v.bottom - 0.5 && det.m.h >= 44 && det.e.h >= 44 && !det.v.cut && !det.m.cut && !det.e.cut, `${ctx}: Details agent pill cramped (${JSON.stringify(det)})`);
    await openScreen({ url: "?mock=rail&hosts=2&new", ready: "!!document.querySelector('.m-new .agp')" }, w, ht);
    const nw = await evaluate(`(() => {
      const agp = document.querySelector('.m-new .agp'), ar = agp.getBoundingClientRect();
      const sum = [...agp.children].reduce((a, c) => a + c.getBoundingClientRect().width, 0);
      return { gap: Math.round(ar.width - sum) };
    })()`);
    check(nw.gap <= 4, `${ctx}: New thread agent pill leaves ${nw.gap} px dead space`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});
// V0.folder-chip, V0.quiet-header: the folder is in the thread's details on both fronts (the header's quiet line opens
// them): the path short with ~ and whole on hover, Copy path, the branch, and for a worktree Fyr made its repo and the
// thread's own folder; a scratch folder without git has no branch. Inside the window, no horizontal page scroll.
const FOLDER_WT = "/home/owner/src/acme/web/.claude/worktrees/fix-map-snapshot";
const FOLDER_ROWS = (root) => `(() => {
  const k = document.querySelector('${root} .tdk, ${root} .m-kvs'); if (!k) return null;
  const b = k.getBoundingClientRect(), cp = k.querySelector('.fldcopy');
  return { rows: Object.fromEntries([...k.children].map((r) => [r.querySelector('.k')?.textContent ?? '', r.querySelector('.v')?.textContent ?? ''])), path: k.querySelector('.tdfold .tdmono')?.title ?? '',
    copy: cp?.textContent ?? '', copyH: Math.round(cp?.getBoundingClientRect().height ?? 0), inside: b.left >= 0 && b.right <= innerWidth + 0.5, wide: document.documentElement.scrollWidth > innerWidth };
})()`;
for (const front of ["desktop", "phone"]) section(`V0.folder-chip ${front}`, async ({ send, evaluate, navigate, openScreen, waitFor, tapCenter, key, shot }) => {
  const ctx = `V0.folder-chip ${front}`;
  const phone = front === "phone";
  const details = phone ? ".m-chipsd" : ".thh .tdc";
  const root = phone ? ".m-sheet" : ".lcpop";
  const open = async (url) => {
    if (phone) await openScreen({ url, ready: `!!document.querySelector('${details}')` }, 390, 844);
    else {
      await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, `!!document.querySelector('${details}')`);
    }
    if (phone) await tapCenter(details, `!!document.querySelector('${root} .tdfold')`);
    else {
      await evaluate(`document.querySelector('${details}').click()`);
      await waitFor(`!!document.querySelector('${root} .tdfold')`, { what: "the details" });
    }
  };
  try {
    await open("?mock=rail&open=t_snap");
    const p = await evaluate(FOLDER_ROWS(root));
    check(p.path === FOLDER_WT && p.rows.Folder?.startsWith("~/src/acme/web/.claude/worktrees/fix-map-snapshot") && p.rows.Branch === "fix-map-snapshot" && /github\.com\/acme\/web/.test(p.rows.Worktree ?? "") && /acme\/web/.test(p.rows["Started in"] ?? "") && p.copy === "Copy path" && p.inside && !p.wide && (!phone || p.copyH >= 44), `${ctx}: the worktree's folder rows (${JSON.stringify(p)})`);
    await evaluate(`document.querySelector('${root} .fldcopy').click()`);
    await waitFor(`document.querySelector('${root} .fldcopy')?.textContent === 'Copied' || !!document.querySelector('${root} .fldfail')`, { what: "Copy path answers" });
    await shot(`folder-details-${front}.png`);
    if (!phone) {
      await key("Escape");
      await waitFor(`!document.querySelector('.lcpop .tdk')`, { what: "Escape closes the details" });
    }
    // a scratch folder without git: no branch
    await open("?mock=rail&open=t_dish");
    const s = await evaluate(FOLDER_ROWS(root));
    check(/2026-11-14-dishwasher$/.test(s.rows.Folder?.replace(/Copy path$/, "") ?? "") && !("Branch" in s.rows) && !s.wide, `${ctx}: the scratch folder's rows (${JSON.stringify(s)})`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});
// V0.quota-wait, V0.quota-handover-buttons: a run the provider's quota stopped is a wait, not a failure: the row sits
// in Working with its reason, the open thread says the wait once, on its status line in Fyr's words (V0.error-voice), and neither offers Retry. Above
// the composer, Hand over… and Hand over all N… never clip or cramp the status text (on the phone they drop under the
// status line at 44 px touch size). The same on both fronts.
const quotaStatusExpr = `(() => {
  const s = document.querySelector('[data-quota-out]');
  if (!s) return { missing: true };
  const ell = s.querySelector('.ell'), er = ell?.getBoundingClientRect();
  const bs = [...s.querySelectorAll('button.btn')].map((b) => {
    const r = b.getBoundingClientRect();
    return { text: b.textContent.trim(), left: r.left, right: r.right, top: r.top, bottom: r.bottom, w: r.width, h: r.height, sw: b.scrollWidth, cw: b.clientWidth };
  });
  return {
    msg: er ? { text: ell.textContent, left: er.left, right: er.right, top: er.top, bottom: er.bottom, w: er.width, sw: ell.scrollWidth, cw: ell.clientWidth } : null,
    btns: bs, vw: innerWidth, vh: innerHeight,
  };
})()`;
// V0.error-voice: the status line of a provider wait, its Details, and the run ends left in the conversation.
const QUOTA_MSG = "Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 35m47s.";
const OVERLOAD_RAW = "API Error: 529 Overloaded. This is a server-side issue, usually temporary — try again in a moment.";
const waitLineExpr = `(() => {
  const s = document.querySelector('[data-wait]');
  if (!s) return { missing: true };
  const d = s.querySelector('.fdt'), x = s.querySelector('.fdx pre'), dr = d?.getBoundingClientRect(), xr = x?.getBoundingClientRect();
  const ell = s.querySelector('.ell');
  return {
    line: ell?.textContent ?? '', clipped: ell ? ell.scrollWidth > ell.clientWidth + 1 : true,
    details: d ? { text: d.textContent, h: dr.height, left: dr.left, right: dr.right, open: d.getAttribute('aria-expanded') } : null,
    raw: x ? { text: x.textContent, select: getComputedStyle(x).userSelect, left: xr.left, right: xr.right, bottom: xr.bottom, sw: x.scrollWidth, cw: x.clientWidth } : null,
    copy: !!s.querySelector('.fdx .cpy'), red: s.classList.contains('stuck') || s.classList.contains('fail'),
    ends: [...document.querySelectorAll('.convo .runmark, .convo .sys')].map((e) => e.textContent),
    vw: innerWidth, vh: innerHeight,
  };
})()`;
const checkWaitLine = async (evaluate, waitFor, ctx, want, raw, phone) => {
  const w = await evaluate(waitLineExpr);
  check(!w.missing && want.test(w.line) && !w.clipped && !w.red, `${ctx}: the status line is not one line in Fyr's voice (${JSON.stringify(w)})`);
  check(w.ends.every((e) => !e.includes(raw.slice(0, 20))), `${ctx}: the provider's words are in the conversation (${JSON.stringify(w.ends)})`);
  check(w.details?.text === "Details" && w.details.open === "false" && !w.raw && w.details.right <= w.vw + 0.5 && (!phone || w.details.h >= 44), `${ctx}: no closed Details beside the line, or it is under 44 px on the phone (${JSON.stringify(w.details)})`);
  await evaluate(`document.querySelector('[data-wait] .fdt').click()`);
  await waitFor(`!!document.querySelector('[data-wait] .fdx pre')`, { what: "the Details text" });
  const o = await evaluate(waitLineExpr);
  check(o.raw?.text === raw && o.raw.select !== "none" && o.copy && o.raw.left >= 0 && o.raw.right <= o.vw + 0.5 && o.raw.sw <= o.raw.cw + 1, `${ctx}: Details does not show the provider's text whole, selectable, with Copy (${JSON.stringify(o.raw)})`);
  return o;
};
const runMarkExpr = `(() => {
  const e = document.querySelector('.convo .runmark, .convo .sys');
  if (!e) return { missing: true };
  const btn = e.querySelector('.rm') ?? e;
  const span = btn.querySelector('.prose') ?? btn;
  const cv = e.closest('.cv') ?? e;
  const br = btn.getBoundingClientRect();
  const sr = span.getBoundingClientRect();
  const cr = cv.getBoundingClientRect();
  return {
    text: e.textContent,
    fail: e.classList.contains('fail'),
    btn: { h: br.height, w: br.width, top: br.top, bottom: br.bottom, sh: btn.scrollHeight, ch: btn.clientHeight, sw: btn.scrollWidth, cw: btn.clientWidth },
    span: { h: sr.height, top: sr.top, bottom: sr.bottom },
    cv: { h: cr.height, top: cr.top, bottom: cr.bottom },
  };
})()`;
const checkRunMarkFits = (run, ctx) => {
  check(
    !run.missing &&
      run.span.top >= run.btn.top - 0.5 &&
      run.span.bottom <= run.btn.bottom + 0.5 &&
      run.span.top >= run.cv.top - 0.5 &&
      run.span.bottom <= run.cv.bottom + 0.5 &&
      run.btn.sh <= run.btn.ch + 1 &&
      run.btn.sw <= run.btn.cw + 1,
    `${ctx}: runmark text clips inside its box (${JSON.stringify(run)})`,
  );
};
section("V0.quota-wait desktop", async ({ send, evaluate, waitFor, navigate, shot }) => {
  const ctx = "V0.quota-wait desktop";
  try {
    await navigate(`${origin}/?mock=rail&quotaw=1`, "!!document.querySelector('#sec-working .sec')");
    await evaluate(`document.querySelector('#sec-working .sec')?.click()`);
    await waitFor(`[...document.querySelectorAll('.rw, .one')].some((x) => /Migrate the billing tables/.test(x.textContent))`, { what: "quota-wait row in Moving" });
    const row = await evaluate(`(() => {
      const rs = [...document.querySelectorAll('.rw, .one')].filter((x) => /Migrate the billing tables/.test(x.textContent));
      const r = rs[0]; if (!r) return { missing: true };
      const line = r.innerText;
      return { line, needs: !!r.closest('#sec-needs'), working: !!r.closest('#sec-working') };
    })()`);
    check(!row.missing && /Out of quota until \d\d:\d\d · nothing to do/.test(row.line), `${ctx}: the row does not read as a quota wait (${JSON.stringify(row)})`);
    check(row.working && !row.needs, `${ctx}: the row is in Needs you, not Working (${JSON.stringify(row)})`);
    await navigate(`${origin}/?mock=rail&quotaw=1&open=t_quotaw`, "!!document.querySelector('[data-wait]')");
    // V0.error-voice: one line in Fyr's voice; the provider's "Please upgrade…" only behind Details.
    await checkWaitLine(evaluate, waitFor, ctx, /^Out of quota until \d\d:\d\d · nothing to do$/, QUOTA_MSG, false);
    const qs = await evaluate(quotaStatusExpr);
    check(!qs.missing && qs.btns.length === 2 && qs.btns[0].text === "Hand over…" && qs.btns[1].text === "Hand over all 3…", `${ctx}: missing quota Hand over buttons (${JSON.stringify(qs)})`);
    for (const b of qs.btns ?? []) {
      check(b.sw <= b.cw + 1 && b.left >= 0 && b.right <= qs.vw + 0.5 && b.bottom <= qs.vh + 0.5, `${ctx}: button "${b.text}" clips or leaves the screen (${JSON.stringify(b)})`);
    }
    check(qs.btns.length === 2 && (qs.btns[0].right <= qs.btns[1].left + 0.5 || qs.btns[0].bottom <= qs.btns[1].top + 0.5), `${ctx}: Hand over buttons overlap (${JSON.stringify(qs.btns)})`);
    check(!!qs.msg && qs.msg.sw <= qs.msg.cw + 1, `${ctx}: status text is truncated on desktop (${JSON.stringify(qs.msg)})`);
    await shot("quota-wait-desktop.png");
    // V0.runmark-wrap-height: in a narrower pane (1120 px with the list open) the open Details wraps under the line and grows; nothing clips.
    await send("Emulation.setDeviceMetricsOverride", { width: 1120, height: 800, deviceScaleFactor: 1, mobile: false });
    const narrow = await evaluate(waitLineExpr);
    check(!!narrow.raw && narrow.raw.sw <= narrow.raw.cw + 1 && narrow.raw.right <= narrow.vw + 0.5 && !narrow.clipped, `${ctx} narrow: the open Details clips (${JSON.stringify(narrow)})`);
    await shot("quota-wait-desktop-narrow.png");
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});
for (const [w, ht] of [[390, 844], [360, 640]]) section(`V0.quota-wait phone ${w}`, async ({ evaluate, waitFor, openScreen, shot }) => {
  const ctx = `V0.quota-wait phone ${w}x${ht}`;
  try {
    await openScreen({ url: "?mock=rail&quotaw=1", ready: "!!document.querySelector('#m-sec-working .m-sec')" }, w, ht);
    await evaluate(`document.querySelector('#m-sec-working .m-sec')?.click()`);
    await waitFor(`[...document.querySelectorAll('.rw, .one')].some((x) => /Migrate the billing tables/.test(x.textContent))`, { what: "quota-wait row in Moving on phone" });
    const row = await evaluate(`(() => {
      const r = [...document.querySelectorAll('.rw, .one')].find((x) => /Migrate the billing tables/.test(x.textContent));
      return r ? { line: r.innerText, needs: !!r.closest('#m-sec-needs'), working: !!r.closest('#m-sec-working') } : { missing: true };
    })()`);
    check(!row.missing && /Out of quota until \d\d:\d\d · nothing to do/.test(row.line) && row.working && !row.needs, `${ctx}: the row does not read as a quota wait (${JSON.stringify(row)})`);
    await openScreen({ url: "?mock=rail&quotaw=1&open=t_quotaw", ready: "!!document.querySelector('[data-wait]')" }, w, ht);
    const qs = await evaluate(quotaStatusExpr);
    check(!qs.missing && qs.btns.length === 2 && qs.btns[0].text === "Hand over…" && qs.btns[1].text === "Hand over all 3…", `${ctx}: missing quota Hand over buttons (${JSON.stringify(qs)})`);
    for (const b of qs.btns ?? []) {
      check(b.h >= 44 && b.sw <= b.cw + 1 && b.left >= 0 && b.right <= qs.vw + 0.5 && b.bottom <= qs.vh + 0.5, `${ctx}: button "${b.text}" clips, leaves screen, or is under 44 px (${JSON.stringify(b)})`);
      check(!!qs.msg && b.top >= qs.msg.bottom - 1, `${ctx}: button "${b.text}" is cramped beside the status text instead of below it (${JSON.stringify({ msg: qs.msg, b })})`);
    }
    check(qs.btns.length === 2 && (qs.btns[0].right <= qs.btns[1].left + 0.5 || qs.btns[0].bottom <= qs.btns[1].top + 0.5), `${ctx}: Hand over buttons overlap (${JSON.stringify(qs.btns)})`);
    check(!!qs.msg && qs.msg.sw <= qs.msg.cw + 1, `${ctx}: status text is clipped on phone (${JSON.stringify(qs.msg)})`);
    await checkWaitLine(evaluate, waitFor, ctx, /^Out of quota until \d\d:\d\d · nothing to do$/, QUOTA_MSG, true);
    await shot(`quota-wait-phone-${w}.png`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});
// V0.overload-retry: a run a passing provider failure stopped (529 Overloaded) is a wait Fyr retries, not a failure:
// the row sits in Working with the retry time. V0.error-voice: the thread says it once, in the status line, in Fyr's
// words, with the provider's text behind Details; the earlier stop Fyr retried reads as history. The same on both fronts.
for (const [name, w, ht] of [["desktop", 1280, 800], ["phone", 390, 844]]) section(`V0.overload-retry ${name}`, async ({ evaluate, waitFor, openScreen, shot }) => {
  const ctx = `V0.overload-retry ${name}`;
  const sec = name === "phone" ? "m-sec" : "sec";
  try {
    const hd = name === "phone" ? ".m-sec" : ".sec";
    await openScreen({ url: "?mock=rail&overloadw=1", ready: `!!document.querySelector('#${sec}-working ${hd}')` }, w, ht);
    await evaluate(`document.querySelector('#${sec}-working ${hd}')?.click()`);
    await waitFor(`[...document.querySelectorAll('.rw, .one')].some((x) => /Rename the invoice fields/.test(x.textContent))`, { what: "overload-retry row in Moving" });
    const row = await evaluate(`(() => {
      const r = [...document.querySelectorAll('.rw, .one')].find((x) => /Rename the invoice fields/.test(x.textContent));
      return r ? { line: r.innerText, needs: !!r.closest('#${sec}-needs'), working: !!r.closest('#${sec}-working') } : { missing: true };
    })()`);
    check(!row.missing && /The provider is overloaded · retrying at \d\d:\d\d \(2 of 7\)/.test(row.line) && row.working && !row.needs, `${ctx}: the row does not read as a retry wait (${JSON.stringify(row)})`);
    await openScreen({ url: "?mock=rail&overloadw=1&open=t_overloadw", ready: "!!document.querySelector('[data-wait]') && !!document.querySelector('.convo .runmark, .convo .sys')" }, w, ht);
    const run = await evaluate(runMarkExpr);
    check(/^The provider is overloaded · the run stoppedDetails$/.test(run.text) && !run.fail, `${ctx}: the earlier stop does not read as history in Fyr's words (${JSON.stringify(run)})`);
    checkRunMarkFits(run, ctx);
    const ends = await evaluate(`document.querySelectorAll('.convo .runmark, .convo .sys').length`);
    check(ends === 1, `${ctx}: the live wait is said twice, in the conversation and the status line (${ends} run ends)`);
    if (name === "phone") check(run.btn.h >= 44, `${ctx}: phone runmark touch target under 44 px (${JSON.stringify(run)})`);
    await checkWaitLine(evaluate, waitFor, ctx, /^The provider is overloaded · retrying at \d\d:\d\d \(2 of 7\)$/, OVERLOAD_RAW, name === "phone");
    await shot(`overload-retry-${name}.png`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});
// V0.load-invariants, V0.thread-invariants: a broken invariant is a card under Needs you on both fronts (one component),
// the newest first, with Fix it and Dismiss; a press sends the command with the card's id and the card goes; Settings →
// Automation lists the load and the thread invariants. With ?invariants=1 the mock has two open cards.
for (const phone of [false, true]) section(`V0.load-invariants ${phone ? "phone" : "desktop"}`, async ({ send, evaluate, waitFor, navigate, openScreen, shot }) => {
  const ctx = `V0.load-invariants ${phone ? "phone" : "desktop"}`;
  try {
    const needs = phone ? "#m-sec-needs" : "#sec-needs";
    const ready = `document.querySelectorAll('${needs} .invc').length === 2`;
    if (phone) await openScreen({ url: "?mock=rail&invariants=1", ready }, 390, 844);
    else {
      await send("Emulation.setTouchEmulationEnabled", { enabled: false });
      await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/?mock=rail&invariants=1`, ready);
    }
    const CARDS = `[...document.querySelectorAll('.invc')].map((c) => ({ head: c.querySelector('.invc-t')?.textContent, inNeeds: !!c.closest('${needs}'),
      buttons: [...c.querySelectorAll('.invc-a button')].map((b) => b.textContent.trim() + (b.disabled ? ' (off)' : '')), minH: Math.min(...[...c.querySelectorAll('.invc-a button')].map((b) => b.getBoundingClientRect().height)) }))`;
    const cs = await evaluate(CARDS);
    check(cs.map((c) => c.head).join("|") === "Thread invariant broken: thread-phantom-running|Load invariant broken: thaw-into-critical", `${ctx}: the cards, newest first (${JSON.stringify(cs)})`);
    check(cs.every((c) => c.inNeeds && c.buttons.join("|") === "Fix it|Dismiss"), `${ctx}: a card is not under Needs you with Fix it and Dismiss (${JSON.stringify(cs)})`);
    if (phone) check(cs.every((c) => c.minH >= 44), `${ctx}: a card's button is under 44 px (${JSON.stringify(cs)})`);
    await shot(`invariants-${phone ? "phone" : "desktop"}.png`);
    // The desktop dismisses the newest card, the phone fixes it: either sends its id and closes it.
    const [label, action] = phone ? ["Fix it", "host.invariantFix"] : ["Dismiss", "host.invariantDismiss"];
    await evaluate(`[...document.querySelectorAll('.invc')][0].querySelectorAll('.invc-a button').forEach((b) => { if (b.textContent.trim() === ${JSON.stringify(label)}) b.click(); })`);
    const after = await waitFor(`document.querySelectorAll('.invc').length === 1 && ${CARDS}`, { soft: true });
    const sent = await evaluate(`${COMMANDS(action)}.map((c) => c.args.id)`);
    check(sent.join("|") === "thread-phantom-running", `${ctx}: ${label} sent ${JSON.stringify(sent)}`);
    check(after && after[0].head === "Load invariant broken: thaw-into-critical", `${ctx}: ${label} did not close the card (${JSON.stringify(after)})`);
    // Settings → Hosts → the host → Diagnostics lists each invariant, the load ones and the thread ones apart.
    const groups = `[...document.querySelectorAll('section[aria-label$=" invariants"]')].map((g) => g.getAttribute('aria-label'))`;
    if (phone) await openScreen({ url: "?mock=rail&invariants=1&settings=hosts/desk/diagnostics", ready: `${groups}.length === 2` }, 390, 844);
    else await navigate(`${origin}/?mock=rail&invariants=1&dialog=settings&page=hosts/desk/diagnostics`, `${groups}.length === 2`);
    const gs = await evaluate(groups);
    check(gs.join("|") === "Load invariants|Thread invariants", `${ctx}: the host's Diagnostics list ${JSON.stringify(gs)}`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});
// FYR_SECTIONS=<regex> runs only the jobs whose name matches (a quick local run of one section; CI runs them all).
if (process.env.FYR_SECTIONS) { const re = new RegExp(process.env.FYR_SECTIONS); for (const l of [jobs, timedJobs]) l.splice(0, l.length, ...l.filter((j) => re.test(j.name))); }
const started = Date.now();
// V0.diff-line-comments (#641): comment on diff lines in the Changes tab and send them. Desktop: a press on a line's numbers
// opens the box under it, Shift extends to a range; one comment on the whole-branch diff and one on the since diff survive a
// reload; Send makes one thread.send that names file, side, lines and head, and the conversation folds the quotes. Phone: a
// tap picks a line, a second tap makes a range, Comment opens a sheet; every button 44 px. Light and dark.
const DCM_SEND = `(window.__fyrCommands || []).filter((c) => c.action === 'thread.send').map((c) => String(c.args.text))`;
const DCM_TYPE = (text) => `(() => { const t = document.querySelector('.dcm-ta'); t.focus(); t.value = ${JSON.stringify(text)}; t.dispatchEvent(new Event('input', { bubbles: true })); })()`;
const DCM_ADD = `[...document.querySelectorAll('.dcm-acts .btn')].find((b) => b.textContent === 'Add comment').click()`;
const DCM_OPEN = (pick) => `(() => { const f = [...document.querySelectorAll('.chg-file')]${pick}; if (!f) return false; if (f.getAttribute('aria-expanded') !== 'true') f.click(); return true; })()`;
const DCM_CHECKS = (ctx, phone) => `(() => {
  const bar = document.querySelector('.dcm-bar'), small = [];
  for (const b of document.querySelectorAll('.dcm-bar .btn, .dcm-pick .btn, .dcm-pend .btn, .dcm-acts .btn')) { const r = b.getBoundingClientRect(); if (r.width && (r.height < ${phone ? 43.5 : 0} || r.width < ${phone ? 43.5 : 0})) small.push(b.textContent + ' ' + Math.round(r.width) + 'x' + Math.round(r.height)); }
  const wide = [...document.querySelectorAll('.dcm-bar, .dcm-pend, .dcm-box, .dcm-pick, .dcm-lines')].filter((e) => e.getBoundingClientRect().right > innerWidth + 0.5).map((e) => e.className);
  return { bar: bar?.querySelector('.dcm-n')?.textContent ?? '', small, wide, doc: document.documentElement.scrollWidth <= innerWidth };
})()`;
for (const dark of [false, true]) section(`V0.diff-line-comments desktop${dark ? " dark" : ""}`, async ({ send, evaluate, waitFor, settle, navigate, key, shot }) => {
  const ctx = `V0.diff-line-comments desktop${dark ? " dark" : ""}`;
  const tag = dark ? "dark" : "light";
  try {
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: dark ? "dark" : "light" }] });
    const url = `${origin}/?mock=1&open=t_done&tab=changes`;
    await navigate(url, "document.querySelectorAll('.chg-file').length >= 2");
    // The since diff: one line.
    await evaluate(DCM_OPEN("[0]"));
    await waitFor(`document.querySelectorAll('.chg-diff .lnb').length >= 3`, { what: "the since diff's lines" });
    await evaluate(`document.querySelectorAll('.chg-diff .dl.add .lnb')[0].click()`);
    await waitFor(`!!document.querySelector('.dcm-box .dcm-ta')`, { what: "the comment box under the line" });
    await waitFor(`document.activeElement === document.querySelector('.dcm-ta')`, { what: "the box to take the focus" });
    await evaluate(DCM_TYPE("Since: why this line?"));
    await evaluate(DCM_ADD);
    await waitFor(`document.querySelectorAll('.dcm-pend').length === 1`, { what: "the first pending comment" });
    // The whole branch: a range by Shift.
    await evaluate(`[...document.querySelectorAll('.chg-mode')].find((b) => b.textContent.startsWith('Whole')).click()`);
    await waitFor(`document.querySelector('.chg-mode.on')?.textContent.startsWith('Whole')`, { what: "Whole branch" });
    await evaluate(DCM_OPEN(".find((f) => f.title.endsWith('render.ts'))"));
    await waitFor(`document.querySelectorAll('.chg-diff .dl.add .lnb').length >= 3`, { what: "render.ts's lines" });
    await evaluate(`document.querySelectorAll('.chg-diff .dl.add .lnb')[0].click()`);
    await waitFor(`!!document.querySelector('.dcm-box')`, { what: "the box" });
    await evaluate(`document.querySelectorAll('.chg-diff .dl.add .lnb')[2].dispatchEvent(new MouseEvent('click', { bubbles: true, shiftKey: true }))`);
    await waitFor(`document.querySelectorAll('.chg-diff .dl.pk').length >= 3`, { what: "a picked range" });
    const where = await evaluate(`document.querySelector('.dcm-box .dcm-where').textContent`);
    check(/^render\.ts:\d+-\d+ \(new\)$/.test(where), `${ctx}: the box names "${where}"`);
    await evaluate(DCM_TYPE("Whole: split this up"));
    await evaluate(DCM_ADD);
    await waitFor(`document.querySelectorAll('.dcm-pend').length === 1 && !document.querySelector('.dcm-box')`, { what: "the second pending comment" });
    // A reload keeps both.
    await navigate(url, "!!document.querySelector('.dcm-bar')");
    await settle();
    const a = await evaluate(DCM_CHECKS(ctx, false));
    check(a.bar === "2 comments on the diff" && !a.wide.length && a.doc, `${ctx}: after a reload ${JSON.stringify(a)}`);
    await evaluate(`[...document.querySelectorAll('.chg-mode')].find((b) => b.textContent.startsWith('Whole')).click()`);
    await evaluate(DCM_OPEN(".find((f) => f.title.endsWith('render.ts'))"));
    await waitFor(`document.querySelectorAll('.dcm-pend').length === 1`, { what: "the pending comment under its lines after a reload" });
    // The keyboard: c on a focused line opens the box; Escape closes it.
    await evaluate(`document.querySelectorAll('.chg-diff .dl.ctx .lnb')[0].focus()`);
    await send("Input.dispatchKeyEvent", { type: "keyDown", key: "c", code: "KeyC", text: "c" });
    await send("Input.dispatchKeyEvent", { type: "keyUp", key: "c", code: "KeyC" });
    await waitFor(`!!document.querySelector('.dcm-box')`, { what: "c to open the box" });
    const noDialog = await evaluate(`!document.querySelector('.dlg')`);
    check(noDialog, `${ctx}: c on a diff line also opened the new-thread dialog`);
    await evaluate(`document.querySelector('.dcm-pend').scrollIntoView({ block: 'center' })`);
    await settle();
    await shot(`diff-comments-${tag}-desktop.png`);
    await key("Escape");
    await waitFor(`!document.querySelector('.dcm-box')`, { what: "Escape to close the box" });
    // Send: one message, then nothing pending.
    await evaluate(`[...document.querySelectorAll('.dcm-bar .btn')].find((b) => b.textContent === 'Send').click()`);
    await waitFor(`${DCM_SEND}.length === 1 && !document.querySelector('.dcm-bar')`, { what: "the comments to be sent" });
    const sent = (await evaluate(DCM_SEND))[0];
    check(/^Comments on the diff \(2\):/.test(sent) && /render\.ts:\d+-\d+ \(new\) · whole branch at [0-9a-f]{7}\n```diff\n\+/.test(sent) && /:\d+ \(new\) · since [0-9a-f]{7}, at [0-9a-f]{7}\n/.test(sent) && sent.includes("Whole: split this up") && sent.includes("Since: why this line?"), `${ctx}: the message is ${JSON.stringify(sent)}`);
    const left = await evaluate(`Object.keys(localStorage).filter((k) => k.startsWith('fyr.diffComments.'))`);
    check(left.length === 0, `${ctx}: Send left drafts ${JSON.stringify(left)}`);
    // The conversation folds the quotes.
    await evaluate(`[...document.querySelectorAll('.th .tabs [role=tab]')].find((x) => x.textContent.trim().startsWith('Conversation')).click()`);
    await waitFor(`!!document.querySelector('.dcm-sent')`, { what: "the sent comments in the conversation" });
    const c = await evaluate(`(() => { const s = [...document.querySelectorAll('.dcm-sent')].pop(); s.scrollIntoView({ block: 'center' }); return { n: s.querySelectorAll('.dcm-q').length, open: s.querySelectorAll('.dcm-q[open]').length, head: s.querySelector('.dcm-sh').textContent }; })()`);
    check(c.n === 2 && c.open === 0 && c.head === "2 comments on the diff", `${ctx}: the sent message ${JSON.stringify(c)}`);
    await settle();
    await shot(`diff-comments-sent-${tag}-desktop.png`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
  await send("Emulation.setEmulatedMedia", { features: [] });
});
for (const dark of [false, true]) section(`V0.diff-line-comments phone${dark ? " dark" : ""}`, async ({ send, evaluate, waitFor, settle, openScreen, tapCenter, shot }) => {
  const ctx = `V0.diff-line-comments phone${dark ? " dark" : ""}`;
  const tag = dark ? "dark" : "light";
  try {
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: dark ? "dark" : "light" }] });
    await openScreen({ url: "?mock=1&open=t_done&tab=changes", ready: "document.querySelectorAll('.chg-file').length >= 2" }, 390, 844);
    await evaluate(DCM_OPEN("[0]"));
    await waitFor(`document.querySelectorAll('.chg-diff .dl.add').length >= 2`, { what: "the diff's lines" });
    await evaluate(`document.querySelectorAll('.chg-diff .dl.ctx')[0].scrollIntoView({ block: 'center' })`);
    await settle();
    const h = await evaluate(`document.querySelector('.chg-diff .dl.add').getBoundingClientRect().height`);
    check(h >= 25.5, `${ctx}: a diff line is ${h} px tall, under the 26 px tap target`);
    await evaluate(`(() => { const ls = document.querySelectorAll('.chg-diff .dl.ctx, .chg-diff .dl.add'); ls[0].setAttribute('data-t', 'a'); ls[2].setAttribute('data-t', 'b'); })()`);
    await tapCenter(".chg-diff .dl[data-t=a] .sg", "!!document.querySelector('.dcm-pick')");
    await tapCenter(".chg-diff .dl[data-t=b] .sg", "document.querySelectorAll('.chg-diff .dl.pk').length >= 3");
    const pw = await evaluate(`document.querySelector('.dcm-pick .dcm-where').textContent`);
    check(/^[^/]+:\d+-\d+ \(new\)(, \d+ \(old\))?$/.test(pw), `${ctx}: the pick bar names "${pw}"`);
    const p1 = await evaluate(DCM_CHECKS(ctx, true));
    check(!p1.small.length && !p1.wide.length && p1.doc, `${ctx}: the pick bar ${JSON.stringify(p1)}`);
    await shot(`diff-comments-pick-${tag}-phone.png`);
    await tapCenter(".dcm-pick .btn.p", "!!document.querySelector('.m-sheet.dcm-sheet .dcm-ta')");
    await evaluate(DCM_TYPE("From the phone"));
    await settle();
    const p2 = await evaluate(DCM_CHECKS(ctx, true));
    check(!p2.small.length && !p2.wide.length, `${ctx}: the sheet ${JSON.stringify(p2)}`);
    await shot(`diff-comments-sheet-${tag}-phone.png`);
    await evaluate(DCM_ADD);
    await waitFor(`!document.querySelector('.dcm-sheet') && document.querySelectorAll('.dcm-pend').length === 1 && !!document.querySelector('.dcm-bar')`, { what: "the pending comment" });
    await evaluate(`document.querySelector('.dcm-pend').scrollIntoView({ block: 'center' })`);
    await settle();
    const p3 = await evaluate(DCM_CHECKS(ctx, true));
    check(p3.bar === "1 comment on the diff" && !p3.small.length && !p3.wide.length && p3.doc, `${ctx}: the pending comment ${JSON.stringify(p3)}`);
    await shot(`diff-comments-pending-${tag}-phone.png`);
    await evaluate(`[...document.querySelectorAll('.dcm-bar .btn')].find((b) => b.textContent === 'Send').click()`);
    await waitFor(`${DCM_SEND}.length === 1 && !document.querySelector('.dcm-bar')`, { what: "the comment to be sent" });
    const sent = (await evaluate(DCM_SEND))[0];
    check(/^Comments on the diff \(1\):\n\n\S+:\d+-\d+ \(new\)(, \d+(-\d+)? \(old\))? · since [0-9a-f]{7}, at [0-9a-f]{7}\n/.test(sent) && sent.endsWith("From the phone"), `${ctx}: the message is ${JSON.stringify(sent)}`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
  await send("Emulation.setEmulatedMedia", { features: [] });
});

// Decision 0047 (PR 5), V0.project-groups-ui: Settings → Projects Groups card, Group sub-page,
// compact inheritance UX on ProjectEditor, New Project group selector, and ProviderPage Groups & projects
// switches on both desktop and phone.
for (const [front, w, ht] of [["desktop", 1280, 800], ["phone", 390, 844], ["phone", 360, 640]]) section(`V0.project-groups-ui ${front} ${w}`, async ({ send, evaluate, navigate, openScreen, waitFor, settle, shot }) => {
  const ctx = `V0.project-groups-ui ${front} ${w}x${ht}`;
  const phone = front === "phone";
  const root = phone ? ".m-settings" : ".setpane";
  const openPage = async (page, ready) => {
    const url = phone ? `?mock=rail&groups=1&settings=${page}` : `?mock=rail&groups=1&dialog=settings&page=${page}`;
    if (phone) await openScreen({ url, ready }, w, ht);
    else {
      await send("Emulation.setTouchEmulationEnabled", { enabled: false });
      await send("Emulation.setDeviceMetricsOverride", { width: w, height: ht, deviceScaleFactor: 1, mobile: false });
      await navigate(`${origin}/${url}`, ready);
    }
  };
  try {
    // 1. Settings → Projects: Groups card above flat Projects list, policy summary, group subtitle prefix.
    await openPage("projects", `document.querySelectorAll('${root} .pgcard .pgrow').length === 2`);
    const list = await evaluate(`(() => {
      const r = document.querySelector(${JSON.stringify(root)});
      const groups = [...r.querySelectorAll('.pgcard .pgrow')].map((x) => ({
        name: x.querySelector('.sr-t')?.textContent?.trim(),
        summary: x.querySelector('.pgsum')?.textContent?.trim(),
        members: x.querySelector('.pgmem')?.textContent?.trim(),
        count: x.querySelector('.pgcnt')?.textContent?.trim(),
      }));
      const subs = [...r.querySelectorAll('.pli .pls2')].map((x) => x.textContent?.trim());
      const newBtn = !!r.querySelector('.pgcard button[data-sub="group/new"]');
      const overflow = document.documentElement.scrollWidth - innerWidth;
      return { groups, subs, newBtn, overflow };
    })()`);
    check(list.newBtn && list.groups.length === 2, `${ctx}: Groups card missing rows or + New group (${JSON.stringify(list)})`);
    check(list.groups.some((g) => g.name === "Personal" && g.summary === "Settle · Auto-judge · High · Quiet hours" && g.members === "Fyr" && g.count === "1 project"), `${ctx}: Personal group row mismatch (${JSON.stringify(list.groups)})`);
    check(list.groups.some((g) => g.name === "Acme" && g.summary === "Listed providers only" && g.members === "acme/web" && g.count === "1 project"), `${ctx}: Acme group row mismatch (${JSON.stringify(list.groups)})`);
    check(list.subs.some((s) => s?.startsWith("Personal · ")) && list.subs.some((s) => s?.startsWith("Acme · ")), `${ctx}: project subtitles missing group prefix (${JSON.stringify(list.subs)})`);
    check(list.overflow <= 1, `${ctx}: Settings → Projects overflows horizontally (${list.overflow}px)`);
    if (w !== 360) await shot(`project-groups-list-${front}.png`);

    // V0.multi-project-scope: Show → By tool approvals lists the projects under each value, with where it comes from,
    // and no grips or Reorder (that view has no order). The choice is kept per device, so it is put back after.
    if (!phone) check(await evaluate(`document.querySelectorAll(${JSON.stringify(root)} + ' .pls .grip').length > 0`), `${ctx}: the order view has no grips to compare with`);
    try {
      await evaluate(`(() => { const s = document.querySelector(${JSON.stringify(root)} + ' select[aria-label="Show projects"]'); s.value = "toolApproval"; s.dispatchEvent(new Event("change", { bubbles: true })); })()`);
      await waitFor(`!!document.querySelector(${JSON.stringify(root)} + ' .pbys .pbh')`, { what: "By setting view" });
      const bys = await evaluate(`(() => {
        const r = document.querySelector(${JSON.stringify(root)});
        const heads = [...r.querySelectorAll('.pbys .pbh-t')].map((x) => x.textContent.trim());
        const rows = Object.fromEntries([...r.querySelectorAll('.pbys .pli')].map((x) => [x.querySelector('.pln').textContent.trim(), x.querySelector('.pls2').textContent.trim()]));
        const grips = r.querySelectorAll('.pls .grip, .pls [aria-roledescription]').length;
        const reorder = [...r.querySelectorAll('button')].some((b) => b.textContent.trim() === "Reorder") || [...document.querySelectorAll('.m-settings button, .setpane button')].some((b) => b.textContent.trim() === "Reorder");
        return { heads, fyr: rows["Fyr"], web: rows["acme/web"], grips, reorder, overflow: document.documentElement.scrollWidth - innerWidth };
      })()`);
      check(bys.heads.join("|") === "Ask me|Auto-judge" && bys.fyr === "From Personal" && bys.web === "From Acme" && !bys.grips && !bys.reorder, `${ctx}: By setting view (${JSON.stringify(bys)})`);
      check(bys.overflow <= 1, `${ctx}: By setting view overflows horizontally (${bys.overflow}px)`);
      if (w !== 360) await shot(`project-groups-bysetting-${front}.png`);
    } finally {
      await evaluate(`(() => { try { localStorage.removeItem("fyr.projectsView"); } catch {} return true; })()`);
    }

    // 2. Group sub-page (`projects/group/<id>`): Name, Members, Providers, Without asking, Priority, standing Quiet hours (no QuietNow), Delete.
    await openPage("projects/group/g_0000000000000001", `!!document.querySelector('${root} .pedit input[aria-label="Group name"]')`);
    const grp = await evaluate(`(() => {
      const r = document.querySelector(${JSON.stringify(root)});
      const titles = [...r.querySelectorAll('.sg-t')].map((x) => x.textContent?.trim());
      const hasQuietNow = !!r.querySelector('.qnow');
      const hasStrict = !!r.querySelector('button[aria-label="Only allow listed providers"]');
      const hasDelete = !!r.querySelector('.pdel button.danger');
      const overflow = document.documentElement.scrollWidth - innerWidth;
      return { titles, hasQuietNow, hasStrict, hasDelete, overflow };
    })()`);
    check(grp.titles.includes("Members") && grp.titles.includes("Providers") && grp.titles.includes("Without asking") && grp.titles.includes("Priority") && grp.titles.includes("Quiet hours"), `${ctx}: Group page missing sections (${JSON.stringify(grp.titles)})`);
    check(!grp.hasQuietNow, `${ctx}: Group page must NOT render per-project QuietNow`);
    check(grp.hasStrict && grp.hasDelete, `${ctx}: Group page missing strict switch or Delete button (${JSON.stringify(grp)})`);
    check(grp.overflow <= 1, `${ctx}: Group page overflows horizontally (${grp.overflow}px)`);
    if (w !== 360) await shot(`project-groups-page-${front}.png`);

    // V0.multi-project-scope: a member that sets something itself says so on its group's page, with the way back.
    await openPage("projects/group/g_0000000000000002", `!!document.querySelector('${root} .pgrp-mdiff')`);
    const mem = await evaluate(`(() => {
      const r = document.querySelector(${JSON.stringify(root)});
      const d = r.querySelector('.pgrp-mdiff');
      return { text: d?.textContent?.trim(), link: d?.querySelector('.pgrp-mrst')?.textContent?.trim(), overflow: document.documentElement.scrollWidth - innerWidth };
    })()`);
    check(mem.text?.startsWith("· Differs: Priority (High).") && mem.link === "Use Acme's", `${ctx}: group member differences (${JSON.stringify(mem)})`);
    check(mem.overflow <= 1, `${ctx}: Group page members overflow horizontally (${mem.overflow}px)`);

    // 3. ProjectEditor (Decision 0049 Pillar 5.1): 4 flat tabs (General, Agents & Policy, Playbook, Schedule & Lifecycle).
    // `p_web` in `Acme` sets Priority itself; each tab shows its unfolded groups directly with inheritance sources and no Override step.
    await openPage("projects/p_web", `!!document.querySelector('${root} .pgrp-diff')`);
    const gen = await evaluate(`(() => {
      const r = document.querySelector(${JSON.stringify(root)});
      const tabs = [...r.querySelectorAll('.pedit .set-tabs [role=tab]')].map((x) => x.textContent.replace(/\\d+$/, '').trim());
      const groups = [...r.querySelectorAll('.pedit .set-tabpanel > .sg > .sg-h .sg-t')].map((x) => x.textContent.trim());
      const diff = r.querySelector('.pgrp-diff')?.textContent?.trim();
      const editLink = r.querySelector('.pgrp-edit')?.textContent?.trim();
      return { tabs, groups, diff, editLink, overflow: document.documentElement.scrollWidth - innerWidth };
    })()`);
    check(gen.tabs.join("|") === "General|Agents & Policy|Playbook|Schedule & Lifecycle" && gen.groups.join("|") === "Identity|Folder|Group|Show on this device", `${ctx}: General tab (${JSON.stringify(gen)})`);
    check(gen.diff === "1 setting differs from Acme." && gen.editLink === "Edit Acme ›", `${ctx}: differing-settings line or Edit group link (${JSON.stringify(gen)})`);
    check(gen.overflow <= 1, `${ctx}: General tab overflows (${gen.overflow}px)`);
    if (w !== 360) await shot(`project-summary-${front}.png`);

    // Agents & Policy tab: Providers summary, Priority (Set here), Without asking (From Acme), Auto-merge.
    await evaluate(`[...document.querySelectorAll(${JSON.stringify(root)} + ' .pedit .set-tabs [role=tab]')].find((b) => /Agents & Policy/.test(b.textContent))?.click()`);
    await waitFor(`!!document.querySelector(${JSON.stringify(root)} + ' .pgrp-inh')`, { what: "Agents & Policy tab" });
    await settle();
    const ag = await evaluate(`(() => {
      const r = document.querySelector(${JSON.stringify(root)});
      const from = [...r.querySelectorAll('.psrc:not(.here)')].map((x) => x.textContent.trim());
      const here = [...r.querySelectorAll('.psrc.here')].map((x) => x.textContent.trim());
      const prov = r.querySelector('.pgrp-inh .sr-d')?.textContent?.trim();
      const setBtn = r.querySelector('.pgrp-set')?.textContent?.trim();
      const override = [...r.querySelectorAll('button')].some((b) => b.textContent.trim() === "Override");
      return { from, here, prov, setBtn, override, overflow: document.documentElement.scrollWidth - innerWidth };
    })()`);
    check(ag.from.length === 2 && ag.from.every((s) => s === "From Acme.") && ag.here.length === 1 && ag.here[0] === "Set here. Use Acme's", `${ctx}: Agents & Policy sources (${JSON.stringify(ag)})`);
    check(ag.prov?.startsWith("From Acme:") && ag.setBtn === "Set for this project" && !ag.override, `${ctx}: Providers summary, Set for this project, no Override (${JSON.stringify(ag)})`);
    check(ag.overflow <= 1, `${ctx}: Agents & Policy overflows (${ag.overflow}px)`);
    if (w !== 360) await shot(`project-groups-editor-${front}.png`);

    // A press on the option already on sends nothing: it would fork the setting from its group with no visible change.
    const before = await evaluate(`(window.__fyrCommands ?? []).length`);
    await evaluate(`document.querySelector(${JSON.stringify(root)} + ' [role=radiogroup][aria-label="Tool approvals"] [aria-checked=true]').click()`);
    await settle();
    const sent = await evaluate(`(window.__fyrCommands ?? []).slice(${before}).filter((c) => c.action === "project.update" || c.action === "front.projectShared")`);
    check(sent.length === 0, `${ctx}: a press on the option already on sent ${JSON.stringify(sent)}`);

    // Schedule & Lifecycle tab: Quiet hours (From Acme) with QuietNow still accessible.
    await evaluate(`[...document.querySelectorAll(${JSON.stringify(root)} + ' .pedit .set-tabs [role=tab]')].find((b) => /Schedule & Lifecycle/.test(b.textContent))?.click()`);
    await waitFor(`!!document.querySelector(${JSON.stringify(root)} + ' .qnow')`, { what: "Schedule & Lifecycle tab" });
    const lc = await evaluate(`(() => {
      const r = document.querySelector(${JSON.stringify(root)});
      return { from: [...r.querySelectorAll('.psrc:not(.here)')].map((x) => x.textContent.trim()), hasQuietNow: !!r.querySelector('.qnow'), overflow: document.documentElement.scrollWidth - innerWidth };
    })()`);
    check(lc.hasQuietNow && lc.from.includes("From Acme.") && lc.overflow <= 1, `${ctx}: Schedule & Lifecycle tab (${JSON.stringify(lc)})`);

    // "Use all of Acme's" on General tab sends project.update with reset: "all".
    await evaluate(`[...document.querySelectorAll(${JSON.stringify(root)} + ' .pedit .set-tabs [role=tab]')].find((b) => /General/.test(b.textContent))?.click()`);
    await waitFor(`!!document.querySelector(${JSON.stringify(root)} + ' .pgrp-rstall')`, { what: "General tab reset all" });
    await evaluate(`document.querySelector(${JSON.stringify(root)} + ' .pgrp-rstall').click()`);
    await waitFor(`!document.querySelector(${JSON.stringify(root)} + ' .pgrp-diff')`, { what: "differs line cleared after reset all" });
    const resetCmd = await evaluate(`(window.__fyrCommands ?? []).find((c) => c.action === 'project.update' && c.args?.reset === 'all')`);
    check(!!resetCmd, `${ctx}: Use all of Acme's did not send reset: "all"`);

    // 4. New Project step shows optional Group selector defaulting to None.
    await openPage("projects/new", `!!document.querySelector('${root} .pform select[aria-label="Group"]')`);
    const newProj = await evaluate(`(() => {
      const s = document.querySelector(${JSON.stringify(root)} + ' .pform select[aria-label="Group"]');
      return { value: s?.value, opts: [...(s?.options ?? [])].map((o) => o.textContent?.trim()) };
    })()`);
    check(newProj.value === "" && newProj.opts.includes("None") && newProj.opts.includes("Personal") && newProj.opts.includes("Acme"), `${ctx}: New Project group selector mismatch (${JSON.stringify(newProj)})`);

    // 5. Decision 0049 (Pillar 5.1): ProviderPage shows read-only "Projects & Groups" summary with links (no mutable switch matrix).
    await openPage("providers/claude", `!!document.querySelector('${root} section[aria-label="Projects & Groups"]')`);
    const prov = await evaluate(`(() => {
      const r = document.querySelector(${JSON.stringify(root)});
      const sec = r.querySelector('section[aria-label="Projects & Groups"]');
      const switches = sec ? sec.querySelectorAll('[role=switch]').length : -1;
      const links = sec ? [...sec.querySelectorAll('button')].map((b) => b.textContent?.trim()) : [];
      const overflow = document.documentElement.scrollWidth - innerWidth;
      return { hasSec: !!sec, switches, links, overflow };
    })()`);
    check(prov.hasSec && prov.switches === 0 && prov.links.some((l) => /Personal/.test(l)) && prov.links.some((l) => /Projects/.test(l)), `${ctx}: ProviderPage read-only Projects & Groups summary (${JSON.stringify(prov)})`);
    check(prov.overflow <= 1, `${ctx}: ProviderPage overflows horizontally (${prov.overflow}px)`);
  } catch (e) {
    failures.push(`${ctx}: ${e.message}`);
  }
});

// V0.phone-ergonomics: touch-target 44 px floor, collapsed MAsk hides its action bar, phone lens & MergeDialog
// render as BottomSheets closed by Back, and desktop project filter does not steal focus on outside click.
section('V0.phone-ergonomics', async (h) => {
  const { send, evaluate, waitFor, settle, navigate, tapCenter, openScreen } = h;
  try {
    // 1. Phone inbox: 44 px touch targets on lens row, host chips, and inline row buttons; lens opens BottomSheet closed by Back.
    await openScreen({ url: `?mock=rail` }, 390, 844);
    const inboxTargets = await evaluate(`(() => {
      const h = (sel) => [...document.querySelectorAll(sel)].filter((e) => e.getBoundingClientRect().height > 0).map((e) => Math.round(e.getBoundingClientRect().height));
      return { lensb: h('.m-lensb'), pfb: h('.m-lens .pfb'), hft: h('.m-screen .hft'), rneed: h('.m-app .rw .rneed .btn') };
    })()`);
    check(inboxTargets.lensb.length > 0 && inboxTargets.lensb.every((x) => x >= 44), `V0.phone-ergonomics: .m-lensb < 44px (${JSON.stringify(inboxTargets)})`);
    check(inboxTargets.pfb.length > 0 && inboxTargets.pfb.every((x) => x >= 44), `V0.phone-ergonomics: .m-lens .pfb < 44px (${JSON.stringify(inboxTargets)})`);
    check(inboxTargets.hft.every((x) => x >= 44), `V0.phone-ergonomics: .m-screen .hft < 44px (${JSON.stringify(inboxTargets)})`);
    check(inboxTargets.rneed.every((x) => x >= 44), `V0.phone-ergonomics: .rneed .btn < 44px (${JSON.stringify(inboxTargets)})`);

    // SectionLens opens a BottomSheet with grab handle and closes on Back without leaving inbox.
    await tapCenter(".m-lensb", "!!document.querySelector('.m-scrim:not([data-ghost]) .m-sheet.lensm')");
    await settle();
    const lensSheet = await evaluate(`(() => {
      const s = document.querySelector('.m-scrim:not([data-ghost]) .m-sheet.lensm');
      return { grab: !!s?.querySelector('.m-grab'), head: s?.querySelector('.m-shh')?.textContent ?? '', minH: Math.min(...[...(s?.querySelectorAll('[role=menuitem]') ?? [])].map((e) => Math.round(e.getBoundingClientRect().height))) };
    })()`);
    check(lensSheet.grab && lensSheet.head === "Sections" && lensSheet.minH >= 44, `V0.phone-ergonomics: SectionLens phone sheet wrong (${JSON.stringify(lensSheet)})`);
    await evaluate(`history.back()`);
    await waitFor(`!document.querySelector('.m-scrim:not([data-ghost]) .m-sheet.lensm')`, { what: "SectionLens sheet closes on Back" });
    check(await evaluate(`!!document.querySelector('.m-lensb')`), "V0.phone-ergonomics: Back from SectionLens left inbox");

    // 2. Phone Search: clear button (.m-sclear) is 44x44.
    await openScreen({ url: `?mock=1&search` }, 390, 844);
    await evaluate(`(() => { const i = document.querySelector('.m-sfield input'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(i, 'a'); i.dispatchEvent(new Event('input', { bubbles: true })); })()`);
    await waitFor(`!!document.querySelector('.m-sclear')`, { what: "phone search clear button" });
    const sclear = await evaluate(`(() => { const r = document.querySelector('.m-sclear').getBoundingClientRect(); return { w: Math.round(r.width), h: Math.round(r.height) }; })()`);
    check(sclear.w >= 44 && sclear.h >= 44, `V0.phone-ergonomics: .m-sclear < 44x44 (${JSON.stringify(sclear)})`);

    // 3. Phone docked ActionCard (V0.ux-action-card-and-merge): keeps .m-tabs and scrollable .convo visible above the expanded
    //    card (no .m-peekc stub), and collapsing MAsk hides .m-abar and expands .convo.
    await openScreen({ url: `?mock=1&open=t_ask` }, 390, 844);
    await waitFor(`!!document.querySelector('.m-ask .m-ah')`, { what: "phone MAsk card" });
    const beforeFold = await evaluate(`(() => {
      const convo = document.querySelector('.m-thread .convo')?.getBoundingClientRect();
      const tabs = document.querySelector('.m-thread .m-tabs')?.getBoundingClientRect();
      const card = document.querySelector('.m-ask');
      return {
        abar: !!document.querySelector('.m-abar'),
        peek: !!document.querySelector('.m-peekc'),
        tabsH: tabs ? Math.round(tabs.height) : 0,
        convoH: convo ? Math.round(convo.height) : 0,
        kind: card?.dataset.actionKind ?? '',
      };
    })()`);
    check(beforeFold.abar && !beforeFold.peek && beforeFold.tabsH >= 40 && beforeFold.convoH >= 80 && beforeFold.kind === "question", `V0.ux-action-card-and-merge: expanded phone ActionCard missing scrollable thread context (${JSON.stringify(beforeFold)})`);
    await tapCenter(".m-ask .m-ah", "!!document.querySelector('.m-ask.collapsed')");
    await settle();
    const afterFold = await evaluate(`({ collapsed: !!document.querySelector('.m-ask.collapsed'), abar: !!document.querySelector('.m-abar'), convoH: Math.round(document.querySelector('.m-thread .convo')?.getBoundingClientRect()?.height ?? 0) })`);
    check(afterFold.collapsed && !afterFold.abar && afterFold.convoH > beforeFold.convoH, `V0.phone-ergonomics: collapsed MAsk still rendered .m-abar or did not expand .convo (${JSON.stringify(afterFold)})`);

    // 4. MergeDialog on phone renders as BottomSheet (.m-sheet.m-merge) with drag handle, equal-width .m-bt buttons, and Back closes it.
    await openScreen({ url: `?mock=1&open=t_s2&tab=pr` }, 390, 844);
    await evaluate(`document.querySelector('.prv-merge')?.scrollIntoView({ block: 'center' })`);
    await tapCenter(".prv-merge", "!!document.querySelector('.m-scrim:not([data-ghost]) .m-sheet.m-merge')");
    await settle();
    const msheet = await evaluate(`(() => {
      const s = document.querySelector('.m-scrim:not([data-ghost]) .m-sheet.m-merge');
      const bs = [...(s?.querySelectorAll('.cfm-f .m-bt') ?? [])].map((b) => ({ w: Math.round(b.getBoundingClientRect().width), h: Math.round(b.getBoundingClientRect().height) }));
      return { grab: !!s?.querySelector('.m-grab'), head: !!s?.querySelector('.m-shh'), bs };
    })()`);
    check(msheet.grab && msheet.head && msheet.bs.length === 2 && Math.abs(msheet.bs[0].w - msheet.bs[1].w) <= 2 && msheet.bs.every((b) => b.h >= 44), `V0.phone-ergonomics: phone MergeDialog sheet wrong (${JSON.stringify(msheet)})`);
    await evaluate(`history.back()`);
    await waitFor(`!document.querySelector('.m-scrim:not([data-ghost]) .m-sheet.m-merge')`, { what: "MergeDialog sheet closes on Back" });
    check(await evaluate(`!!document.querySelector('.prv-merge')`), "V0.phone-ergonomics: Back from MergeDialog left PR tab");

    // 5. Desktop ProjectFilter: clicking outside onto search input does not steal focus back to the filter button.
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail`, "!!document.querySelector('.ib .pfb') && !!document.querySelector('.ib .search input')");
    await evaluate(`document.querySelector('.ib .pfb').click()`);
    await waitFor(`!!document.querySelector('.ctxm.lensm')`, { what: "desktop ProjectFilter menu" });
    await evaluate(`(() => { const inp = document.querySelector('.ib .search input'); inp.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, cancelable: true })); inp.focus(); })()`);
    await waitFor(`!document.querySelector('.ctxm.lensm')`, { what: "desktop ProjectFilter closes on outside click" });
    const focused = await evaluate(`document.activeElement === document.querySelector('.ib .search input')`);
    check(focused, "V0.phone-ergonomics desktop: outside click on ProjectFilter stole focus back from search input");
  } catch (e) {
    failures.push(`V0.phone-ergonomics: ${e.message}`);
  }
});

// V0.hold-and-stopped: Moving ends with one group per holder and its Resume all; Stopped is a section of its own that
// Settle all and ⇧E leave alone. The same on the desktop and on the phone (a 44 px button).
section("V0.hold-and-stopped", async ({ send, evaluate, waitFor, settle, navigate, key, tapCenter, openScreen }) => {
  const read = (m, row) => evaluate(`(() => {
    const ids = (k) => [...document.querySelectorAll('#${m}sec-' + k + ' ${row}')].map((e) => e.dataset.id);
    const heads = [...document.querySelectorAll('#${m}sec-working .ngh')].map((h) => { const b = h.querySelector('button'), s = h.querySelector('span'), r = b?.getBoundingClientRect(); return { text: s?.textContent ?? h.textContent, btn: b?.textContent.trim() ?? '', h: r ? Math.round(r.height) : 0, fits: !b || r.right <= innerWidth && s.getBoundingClientRect().right <= r.left }; });
    const held = [...document.querySelectorAll('#${m}sec-working [data-glyph=hold]')].length;
    return { stopped: ids('stopped'), seen: ids('seen'), heads, held, stoppedSettle: !!document.querySelector('#${m}sec-stopped [data-action=settle-all]'), seenSettle: !!document.querySelector('#${m}sec-seen [data-action=settle-all]') };
  })()`);
  const verify = (front, r, min) => {
    check(JSON.stringify(r.heads.map((h) => h.text)) === JSON.stringify(["On hold · 1 thread", "On hold by Release 4 lead · 3 threads"]) && r.held === 4, `V0.hold-and-stopped ${front}: the hold groups are wrong (${JSON.stringify(r)})`);
    check(r.heads.every((h) => h.btn === "Resume all" && h.h >= min && h.fits), `V0.hold-and-stopped ${front}: Resume all is missing, small or covered (${JSON.stringify(r.heads)})`);
    check(!r.stoppedSettle && r.seenSettle, `V0.hold-and-stopped ${front}: Settle all is on Stopped, or not on Finished (${JSON.stringify(r)})`);
  };
  const sent = (action) => `(window.__fyrCommands ?? []).filter((c) => c.action === '${action}').map((c) => c.threadId)`;
  const lead = (m) => `[...document.querySelectorAll('#${m}sec-working .ngh')].find((h) => /Release 4 lead/.test(h.textContent))?.querySelector('button')`;
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&hold=1&open=t_stop2`, "!!document.querySelector('#sec-stopped [data-id=t_stop2]')");
    await evaluate(`for (const k of ['stopped', 'seen', 'working']) { const h = document.querySelector('#sec-' + k + ' .sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); }`);
    await waitFor(`!!document.querySelector('#sec-working .ngh') && !!document.querySelector('#sec-seen [data-action=settle-all]')`, { what: "expanded hold groups and Finished Settle all" });
    await settle();
    const d = await read("", "[data-id]");
    verify("desktop", d, 20);
    check(JSON.stringify(d.stopped) === JSON.stringify(["t_stop1", "t_stop2"]) && !d.seen.includes("t_stop1"), `V0.hold-and-stopped desktop: Stopped's rows are wrong (${JSON.stringify(d)})`);
    // ⇧E on a row of Stopped keeps the section.
    await evaluate(`document.querySelector('#sec-stopped [data-id=t_stop2]').click()`);
    await evaluate(`document.activeElement?.blur()`);
    await key("E", "KeyE", 8);
    await waitFor(`/2 stopped threads kept/.test(document.querySelector('.toast')?.textContent ?? '')`, { what: "⇧E on Stopped to keep its threads and say so" });
    // Settle all on Finished sends nothing for what is stopped or on hold.
    await evaluate(`document.querySelector('#sec-seen [data-action=settle-all]').click()`);
    await waitFor(`${sent("thread.settle")}.length > 0`, { what: "Settle all on Finished" });
    const swept = await evaluate(sent("thread.settle"));
    check(!swept.some((id) => /^t_(held|stop)/.test(id)), `V0.hold-and-stopped desktop: Settle all took a held or stopped thread (${JSON.stringify(swept)})`);
    await evaluate(`${lead("")}.click()`);
    await waitFor(`${sent("thread.resume")}.length === 3 && document.querySelectorAll('#sec-working .ngh').length === 1`, { what: "Resume all to resume the lead's three threads" });

    await openScreen({ url: "?mock=rail&hold=1", ready: "!!document.querySelector('#m-sec-working .m-sec')" }, 390, 844);
    await evaluate(`for (const k of ['stopped', 'seen', 'working']) { const h = document.querySelector('#m-sec-' + k + ' .m-sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); }`);
    await waitFor(`!!document.querySelector('#m-sec-working .ngh') && !!document.querySelector('#m-sec-seen [data-action=settle-all]')`, { what: "expanded phone hold groups" });
    await settle();
    verify("phone", await read("m-", ".m-swp"), 44);
    await evaluate(`(() => { const b = ${lead("m-")}; b.id = 'lead-resume'; b.scrollIntoView({ block: 'center' }); })()`);
    await settle();
    await tapCenter("#lead-resume", `${sent("thread.resume")}.length === 3`);
    const res = await evaluate(sent("thread.resume"));
    check(JSON.stringify([...res].sort()) === JSON.stringify(["t_held1", "t_held2", "t_held3"]), `V0.hold-and-stopped phone: Resume all took the wrong threads (${JSON.stringify(res)})`);
  } catch (e) {
    failures.push(`V0.hold-and-stopped: ${e.message}`);
  }
});

// V0.settle-subgroup: Seen has no "Settle merged" button; Your move orders Answer -> Approve -> Unblock -> Settle;
// the Settle sub-group header shows "Settle all" on desktop and phone (>= 44 px touch target), settles only the Settle
// sub-group via settleBulk (V0.162: keeps pinned threads, toast names count, Undo works), and leaves other groups alone.
section('V0.settle-subgroup', async (h) => {
  const { send, evaluate, waitFor, settle, navigate, tapCenter, openScreen } = h;
  try {
    // Desktop
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&settle=pin`, "!!document.querySelector('#sec-needs [data-mk=\"gh:Settle\"] [data-action=settle-all]')");
    await settle();
    const desk = await evaluate(`(() => {
      const seenHasMergedBtn = [...document.querySelectorAll('#sec-seen .sec button')].some((b) => /Settle merged/i.test(b.textContent ?? ''));
      const heads = [...document.querySelectorAll('#sec-needs .ngh')].map((el) => el.dataset.mk?.replace(/^gh:/, ''));
      const btn = document.querySelector('#sec-needs [data-mk="gh:Settle"] [data-action=settle-all]');
      const otherBtns = [...document.querySelectorAll('#sec-needs .ngh:not([data-mk="gh:Settle"]) button')].length;
      return { seenHasMergedBtn, heads, btnText: btn?.textContent?.trim() ?? '', otherBtns };
    })()`);
    check(!desk.seenHasMergedBtn, `V0.settle-subgroup desktop: Seen still shows Settle merged (${JSON.stringify(desk)})`);
    check(JSON.stringify(desk.heads) === JSON.stringify(["Answer", "Approve", "Unblock", "Settle"]), `V0.settle-subgroup desktop: wrong group order (${JSON.stringify(desk.heads)})`);
    check(desk.btnText === "Settle all" && desk.otherBtns === 0, `V0.settle-subgroup desktop: Settle all button mismatch (${JSON.stringify(desk)})`);
    await evaluate(`document.querySelector('#sec-needs [data-mk="gh:Settle"] [data-action=settle-all]').click()`);
    await waitFor(`/Settled 2 threads; 1 pinned thread kept/.test(document.querySelector('.toast')?.textContent ?? '')`, { what: "desktop Settle all toast" });
    await waitFor(`!document.querySelector('#sec-needs [data-mk="gh:Settle"]')`, { what: "desktop Settle sub-group empties" });
    await evaluate(`(() => { const h = document.querySelector('#sec-seen .sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
    await waitFor(`!!document.querySelector('#sec-seen [data-id=t_poly]')`, { soft: true });
    const afterDesk = await evaluate(`({
      answer: !!document.querySelector('#sec-needs [data-id=t_lasso]'),
      approve: !!document.querySelector('#sec-needs [data-id=t_run_app]'),
      unblock: !!document.querySelector('#sec-needs [data-id=t_e2e]'),
      pinnedKept: !!document.querySelector('#sec-pinned [data-id=t_settle_pin]'),
      seenKept: !!document.querySelector('#sec-seen [data-id=t_poly]'),
      hasUndo: [...document.querySelectorAll('.toast button')].some((b) => /Undo/i.test(b.textContent ?? '')),
    })`);
    check(afterDesk.answer && afterDesk.approve && afterDesk.unblock && afterDesk.pinnedKept && afterDesk.seenKept && afterDesk.hasUndo, `V0.settle-subgroup desktop: Settle all affected wrong threads or lacked Undo (${JSON.stringify(afterDesk)})`);
    await evaluate(`[...document.querySelectorAll('.toast button')].find((b) => /Undo/i.test(b.textContent ?? '')).click()`);
    await waitFor(`(window.__fyrCommands ?? []).filter((c) => c.action === 'thread.unsettle').length === 2`, { what: "desktop Settle all Undo sends unsettle" });

    // Phone
    await openScreen({ url: `?mock=rail&settle=pin`, ready: `!!document.querySelector('#m-sec-needs [data-mk="gh:Settle"] [data-action=settle-all]')` }, 390, 844);
    await settle();
    const ph = await evaluate(`(() => {
      const seenHasMergedBtn = [...document.querySelectorAll('#m-sec-seen .m-sec button')].some((b) => /Settle merged/i.test(b.textContent ?? ''));
      const heads = [...document.querySelectorAll('#m-sec-needs .ngh')].map((el) => el.dataset.mk?.replace(/^gh:/, ''));
      const btn = document.querySelector('#m-sec-needs [data-mk="gh:Settle"] [data-action=settle-all]');
      const rect = btn?.getBoundingClientRect();
      return { seenHasMergedBtn, heads, btnText: btn?.textContent?.trim() ?? '', h: rect ? Math.round(rect.height) : 0 };
    })()`);
    check(!ph.seenHasMergedBtn, `V0.settle-subgroup phone: Seen still shows Settle merged (${JSON.stringify(ph)})`);
    check(JSON.stringify(ph.heads) === JSON.stringify(["Answer", "Approve", "Unblock", "Settle"]), `V0.settle-subgroup phone: wrong group order (${JSON.stringify(ph.heads)})`);
    check(ph.btnText === "Settle all" && ph.h >= 44, `V0.settle-subgroup phone: Settle all button missing or < 44px (${JSON.stringify(ph)})`);
    await evaluate(`document.querySelector('#m-sec-needs [data-mk="gh:Settle"] [data-action=settle-all]').scrollIntoView({ block: 'center' })`);
    await settle();
    await tapCenter('#m-sec-needs [data-mk="gh:Settle"] [data-action=settle-all]', `/Settled 2 threads; 1 pinned thread kept/.test(document.querySelector('.m-toast')?.textContent ?? '')`);
    await waitFor(`!document.querySelector('#m-sec-needs [data-mk="gh:Settle"]')`, { what: "phone Settle sub-group empties" });
    await evaluate(`(() => { const h = document.querySelector('#m-sec-seen .m-sec'); if (h && h.getAttribute('aria-expanded') !== 'true') h.click(); })()`);
    await waitFor(`!!document.querySelector('#m-sec-seen [data-id=t_poly]')`, { soft: true });
    const afterPh = await evaluate(`({
      answer: !!document.querySelector('#m-sec-needs [data-id=t_lasso]'),
      approve: !!document.querySelector('#m-sec-needs [data-id=t_run_app]'),
      unblock: !!document.querySelector('#m-sec-needs [data-id=t_e2e]'),
      pinnedKept: !!document.querySelector('#m-sec-pinned [data-id=t_settle_pin]'),
      seenKept: !!document.querySelector('#m-sec-seen [data-id=t_poly]'),
    })`);
    check(afterPh.answer && afterPh.approve && afterPh.unblock && afterPh.pinnedKept && afterPh.seenKept, `V0.settle-subgroup phone: Settle all affected wrong threads (${JSON.stringify(afterPh)})`);
  } catch (e) {
    failures.push(`V0.settle-subgroup: ${e.message}`);
  }
});

// Layout, responsive breakpoints & phone ergonomics hardening: short/narrow desktop (1280x540, 768x600),
// Changes composer anchoring, Settings sidebar scroll, phone touch targets & PR tab ergonomics.
section('V0.layout-responsive-ergonomics', async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen, key } = h;
  try {
    // 1. Short desktop (1280x540): rail hides .hmw prose, keeps Connected in view, and .convo keeps readable height above DecisionCard.
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 540, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&hosts=2&queue=1&open=t_lasso`, "!!document.querySelector('.th .ask') && document.querySelectorAll('.rail .rmid .rldr').length === 2");
    await settle();
    const shortDesk = await evaluate(`(() => {
      const rail = document.querySelector('.rail'), last = rail.querySelector('.rgear').getBoundingClientRect();
      const hmwShown = [...rail.querySelectorAll('.hmw')].filter((e) => getComputedStyle(e).display !== 'none' && e.getBoundingClientRect().height > 0).length;
      const convo = document.querySelector('.th > .convo').getBoundingClientRect();
      const askQ = document.querySelector('.th .ask .q').getBoundingClientRect();
      const cmp = document.querySelector('.th .cmpw').getBoundingClientRect();
      return { hmwShown, footBottom: Math.round(last.bottom), vh: innerHeight, railX: rail.scrollWidth - rail.clientWidth, convoH: Math.round(convo.height), askQH: Math.round(askQ.height), cmpBottom: Math.round(cmp.bottom) };
    })()`);
    check(shortDesk.hmwShown === 0 && shortDesk.footBottom <= shortDesk.vh + 1 && shortDesk.railX <= 1, `short desktop rail: .hmw visible or Connected clipped (${JSON.stringify(shortDesk)})`);
    check(shortDesk.convoH >= 84 && shortDesk.askQH > 0 && shortDesk.cmpBottom <= shortDesk.vh + 1, `short desktop thread: .convo squashed or composer clipped (${JSON.stringify(shortDesk)})`);

    // 2. Desktop Changes tab (1280x800): composer anchored at bottom in both nogit and populated states.
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    for (const [label, url] of [["nogit", "?mock=rail&open=t_deploy&tab=changes"], ["populated", "?mock=1&open=t_done&tab=changes"]]) {
      await navigate(`${origin}/${url}`, "!!document.querySelector('.th .chtab') && !!document.querySelector('.th .cmpw')");
      await settle();
      const ch = await evaluate(`(() => {
        const th = document.querySelector('.th').getBoundingClientRect(), cmp = document.querySelector('.th .cmpw').getBoundingClientRect();
        return { gap: Math.round(th.bottom - cmp.bottom), grow: getComputedStyle(document.querySelector('.th .chtab')).flexGrow };
      })()`);
      check(ch.grow === "1" && ch.gap <= 24, `desktop Changes (${label}): composer floats instead of anchoring at bottom (${JSON.stringify(ch)})`);
    }

    // 3. Narrow/short desktop (768x600): Home .st-nums switches to 2 columns, failed-thread actions wrap inside header, Settings nav scrolls & ThemePicker has roving tabIndex.
    await send("Emulation.setDeviceMetricsOverride", { width: 768, height: 600, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&hosts=2`, "!!document.querySelector('.home .st-fold')");
    await evaluate(`document.querySelector('.home .st-fold summary').click()`);
    await waitFor(`document.querySelectorAll('.home .st-today .st-nums .st-num').length === 4`);
    await settle();
    const narrowHome = await evaluate(`(() => {
      const cards = [...document.querySelectorAll('.home .st-today .st-nums .st-num')].map((e) => { const r = e.getBoundingClientRect(); return { top: Math.round(r.top), right: Math.round(r.right) }; });
      const rows = new Set(cards.map((c) => c.top)).size;
      const body = document.querySelector('.home .st-body');
      return { rows, overflow: body.scrollWidth - body.clientWidth, homeW: Math.round(document.querySelector('.home').getBoundingClientRect().width) };
    })()`);
    check(narrowHome.rows === 2 && narrowHome.overflow <= 1, `narrow desktop 768x600 home: .st-nums did not switch to 2 columns (${JSON.stringify(narrowHome)})`);

    // Failed thread actions wrap cleanly at 768x600
    await navigate(`${origin}/?mock=rail&open=t_e2e`, "!!document.querySelector('.th .tr .acts button')");
    await settle();
    const narrowActs = await evaluate(`(() => {
      const thh = document.querySelector('.th .thh').getBoundingClientRect();
      const acts = document.querySelector('.th .tr .acts');
      const btns = [...acts.querySelectorAll('button')].map((b) => Math.round(b.getBoundingClientRect().right));
      return { wrap: getComputedStyle(acts).flexWrap, maxRight: Math.max(...btns), thhRight: Math.round(thh.right) };
    })()`);
    check(narrowActs.wrap === "wrap" && narrowActs.maxRight <= narrowActs.thhRight + 1, `narrow desktop 768x600 failed thread: actions clipped (${JSON.stringify(narrowActs)})`);

    // Settings sidebar scrolls at 768x600 and ThemePicker roving tabIndex + arrow keys work
    await evaluate(`document.querySelector('.rail .rgear').click()`);
    await waitFor(`!!document.querySelector('.setpane .stn')`);
    await settle();
    const setNav = await evaluate(`(() => {
      const stn = document.querySelector('.setpane .stn');
      const items = [...stn.querySelectorAll('.stn-i')];
      const last = items[items.length - 1];
      last.scrollIntoView({ block: 'end' });
      const lr = last.getBoundingClientRect(), sr = stn.getBoundingClientRect();
      return { overflowY: getComputedStyle(stn).overflowY, count: items.length, lastVisible: lr.bottom <= sr.bottom + 1 && lr.height > 0 };
    })()`);
    check(setNav.overflowY === "auto" && setNav.lastVisible, `short desktop Settings: sidebar does not scroll to last nav row (${JSON.stringify(setNav)})`);

    // Check Usage KPIs grid dividers and Device ThemePicker ARIA roving tabIndex
    await evaluate(`[...document.querySelectorAll('.setpane .stn-i')].find((b) => /Usage/.test(b.textContent)).click()`);
    await waitFor(`document.querySelectorAll('.setpane .ug-kpi').length >= 3`);
    const kpi = await evaluate(`(() => {
      const el = document.querySelector('.setpane .ug-kpis');
      const borders = [...el.querySelectorAll('.ug-kpi')].map((k) => parseFloat(getComputedStyle(k).borderRightWidth));
      return { maxRightBorder: Math.max(...borders), overflow: el.scrollWidth - el.clientWidth };
    })()`);
    check(kpi.maxRightBorder === 0 && kpi.overflow <= 1, `narrow desktop Settings Usage: stray KPI border-right or overflow (${JSON.stringify(kpi)})`);

    await evaluate(`[...document.querySelectorAll('.setpane .stn-i')].find((b) => /This device/.test(b.textContent)).click()`);
    await waitFor(`document.querySelectorAll('.setpane .ui-tpick [role=radio]').length >= 2`);
    const tpBefore = await evaluate(`(() => {
      const radios = [...document.querySelectorAll('.setpane .ui-tpick [role=radio]')];
      radios.find((r) => r.getAttribute('aria-checked') === 'true')?.focus();
      return { tabIndices: radios.map((r) => r.tabIndex), checked: radios.findIndex((r) => r.getAttribute('aria-checked') === 'true') };
    })()`);
    check(tpBefore.tabIndices.filter((t) => t === 0).length === 1 && tpBefore.tabIndices[tpBefore.checked] === 0, `ThemePicker: missing roving tabIndex (${JSON.stringify(tpBefore)})`);
    await key("ArrowRight");
    await settle();
    const tpAfter = await evaluate(`(() => {
      const radios = [...document.querySelectorAll('.setpane .ui-tpick [role=radio]')];
      return { checked: radios.findIndex((r) => r.getAttribute('aria-checked') === 'true'), focused: radios.indexOf(document.activeElement) };
    })()`);
    check(tpAfter.checked === (tpBefore.checked + 1) % tpBefore.tabIndices.length && tpAfter.focused === tpAfter.checked, `ThemePicker: ArrowRight did not move selection and focus (${JSON.stringify({ tpBefore, tpAfter })})`);

    // 4. Phone (390x844): Status host grid full width, LoadStrip multi-host alignment, Changes Viewed 44x44 & summaries >= 44px, PR tab fade & bottom padding.
    await openScreen({ url: "?mock=rail&hosts=2&status", ready: "!!document.querySelector('.home.phone .st-sys')" }, 390, 844);
    await evaluate(`document.querySelectorAll('.home.phone .st-sys .st-fold').forEach((d) => { d.open = true; })`);
    await waitFor(`document.querySelectorAll('.home.phone .st-hosts .st-host').length >= 2`, { what: "phone Status host grid" });
    await settle();
    const phStatus = await evaluate(`(() => {
      const g = document.querySelector('.home.phone .st-hosts').getBoundingClientRect();
      const hs = [...document.querySelectorAll('.home.phone .st-hosts .st-host')].map((e) => { const r = e.getBoundingClientRect(); return { top: Math.round(r.top), left: Math.round(r.left) }; });
      return { gridW: Math.round(g.width), vw: innerWidth, sameRow: hs.length >= 2 && Math.abs(hs[0].top - hs[1].top) <= 2 && hs[1].left > hs[0].left };
    })()`);
    check(phStatus.gridW >= phStatus.vw - 40 && phStatus.sameRow, `phone Status: .st-hosts collapsed instead of full-width 2-col grid (${JSON.stringify(phStatus)})`);

    await openScreen({ url: "?mock=rail&hosts=2", ready: "document.querySelectorAll('.m-load .mlh').length === 2" }, 390, 844);
    await settle();
    const phStrip = await evaluate(`(() => {
      const b = document.querySelector('.m-load').getBoundingClientRect();
      const hs = [...document.querySelectorAll('.m-load .mlh')].map((e) => { const r = e.getBoundingClientRect(); return { top: Math.round(r.top), bottom: Math.round(r.bottom) }; });
      return { bTop: Math.round(b.top), bBottom: Math.round(b.bottom), hs };
    })()`);
    check(Math.abs(phStrip.hs[0].top - phStrip.hs[1].top) <= 1 && phStrip.hs[0].bottom <= phStrip.bBottom + 1, `phone multi-host LoadStrip: hosts misaligned or overflowing 44 px bar (${JSON.stringify(phStrip)})`);

    await openScreen({ url: "?mock=1&open=t_done&tab=changes", ready: "document.querySelectorAll('.m-app .chg-vw input').length > 0" }, 390, 844);
    await settle();
    const phViewed = await evaluate(`(() => {
      const inp = document.querySelector('.m-app .chg-vw input').getBoundingClientRect();
      const lbl = document.querySelector('.m-app .chg-vw').getBoundingClientRect();
      return { inpW: Math.round(inp.width), inpH: Math.round(inp.height), lblW: Math.round(lbl.width), lblH: Math.round(lbl.height) };
    })()`);
    check(phViewed.inpW >= 44 && phViewed.inpH >= 44 && phViewed.lblW >= 44 && phViewed.lblH >= 44, `phone Changes Viewed: checkbox target < 44x44 (${JSON.stringify(phViewed)})`);

    await openScreen({ url: "?mock=1&open=t_ended&tab=changes", ready: "!!document.querySelector('.m-app .chdone .ui-disc-btn')" }, 390, 844);
    await settle();
    const phChdone = await evaluate(`Math.round(document.querySelector('.m-app .chdone .ui-disc-btn').getBoundingClientRect().height)`);
    check(phChdone >= 44, `phone Changes .chdone summary < 44 px (${phChdone})`);

    await openScreen({ url: "?mock=1&changes", ready: "!!document.querySelector('.board.phone .bdfold summary')" }, 390, 844);
    await settle();
    const phBdfold = await evaluate(`Math.round(document.querySelector('.board.phone .bdfold summary').getBoundingClientRect().height)`);
    check(phBdfold >= 44, `phone Board .bdfold summary < 44 px (${phBdfold})`);

    await openScreen({ url: "?mock=1&open=t_stack&tab=pr", ready: PR_LOADED }, 390, 844);
    await settle();
    const phPr = await evaluate(`(() => {
      const prv = document.querySelector('.m-app .prv');
      const sw = prv.querySelector('.prv-sw');
      return { padB: parseFloat(getComputedStyle(prv).paddingBottom), scrollable: !!sw && sw.scrollWidth > sw.clientWidth + 2, fade: !!sw && sw.classList.contains('fade-r') };
    })()`);
    check(phPr.padB >= 32 && (!phPr.scrollable || phPr.fade), `phone PR tab: missing bottom padding or horizontal scroll fade (${JSON.stringify(phPr)})`);
  } catch (e) {
    failures.push(`V0.layout-responsive-ergonomics: ${e.message}`);
  }
});

// Decision 0049 Pillar 2 (V0.ux-shell-routing-scope): unified AppRoute across desktop & phone, main-pane Settings,
// lighthouse BrandMark -> home, shared ScopeFilterBar on Inbox and ChangesBoard, desktop bulk selection bar,
// removed ? keybar theme/details toggles, and phone combined More attention badge.
section("V0.ux-shell-routing-scope", async ({ send, evaluate, waitFor, settle, navigate, openScreen, key }) => {
  try {
    // 1. Desktop: main-pane Settings, URL sync (?settings=...), BrandMark -> home, shared ScopeFilterBar on Changes.
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&hosts=2`, "!!document.querySelector('.rail .rgear')");
    await evaluate(`document.querySelector('.rail .rgear').click()`);
    await waitFor(`!!document.querySelector('.th.setpane .stp')`, { soft: true });
    const s = await evaluate(`({
      pane: !!document.querySelector('.th.setpane'),
      dlg: !!document.querySelector('.dlg'),
      gearOn: document.querySelector('.rail .rgear')?.getAttribute('aria-current'),
      url: location.search,
      overflow: document.documentElement.scrollWidth - innerWidth,
    })`);
    check(s.pane && !s.dlg && s.gearOn === "page" && /[?&]settings=/.test(s.url) && s.overflow <= 1, `V0.ux-shell-routing-scope desktop Settings: ${JSON.stringify(s)}`);

    // Lighthouse BrandMark returns to Home (Status).
    await evaluate(`document.querySelector('.rail .brand').click()`);
    await waitFor(`!document.querySelector('.th.setpane') && !!document.querySelector('.home')`, { soft: true });
    const home = await evaluate(`({ home: !!document.querySelector('.home'), set: !!document.querySelector('.th.setpane'), url: location.search })`);
    check(home.home && !home.set && !/[?&]settings=/.test(home.url), `V0.ux-shell-routing-scope desktop BrandMark -> home: ${JSON.stringify(home)}`);

    // Shared ScopeFilterBar on ChangesBoard (search + ProjectFilter + host toggles) synced with Inbox.
    await evaluate(`document.querySelector('.rail .rchg').click()`);
    await waitFor(`!!document.querySelector('.th.bdpane .bdf .sfb-row')`, { soft: true });
    const bd = await evaluate(`({
      sfb: !!document.querySelector('.th.bdpane .bdf .sfb-row'),
      search: !!document.querySelector('.th.bdpane .bdf input[type=search]'),
      lens: !!document.querySelector('.th.bdpane .bdf .pfb'),
      hosts: document.querySelectorAll('.th.bdpane .bdf .hfrow .hft').length,
      toggles: [...document.querySelectorAll('.th.bdpane .bdf .bdchk')].map((l) => l.textContent.trim()),
      overflow: document.documentElement.scrollWidth - innerWidth,
    })`);
    check(bd.sfb && bd.search && bd.lens && bd.hosts >= 2 && bd.toggles.includes("Show ended") && bd.toggles.includes("Show settled") && bd.overflow <= 1, `V0.ux-shell-routing-scope desktop Changes ScopeFilterBar: ${JSON.stringify(bd)}`);

    // Toggling a host pill inside ChangesBoard syncs the Inbox host filter too.
    await evaluate(`document.querySelector('.th.bdpane .bdf .hfrow .hft')?.click()`);
    await settle();
    const sync = await evaluate(`({
      bdPressed: document.querySelector('.th.bdpane .bdf .hfrow .hft')?.getAttribute('aria-pressed'),
      ibPressed: document.querySelector('.ib .hfrow .hft')?.getAttribute('aria-pressed'),
    })`);
    check(sync.bdPressed === "false" && sync.ibPressed === "false", `V0.ux-shell-routing-scope host filter sync: ${JSON.stringify(sync)}`);
    await evaluate(`document.querySelector('.th.bdpane .bdf .hfrow .hft')?.click()`);
    await settle();

    // Desktop bulk selection bar when picked.size > 0, and ? keybar without theme/tool details toggles.
    await evaluate(`document.activeElement?.blur()`);
    await key("j");
    await key("x");
    await waitFor(`!!document.querySelector('.ib .selbar')`, { soft: true });
    const sel = await evaluate(`({
      bar: !!document.querySelector('.ib .selbar'),
      count: document.querySelector('.ib .selbar .selbar-n')?.textContent ?? '',
      btns: [...document.querySelectorAll('.ib .selbar button')].map((b) => b.textContent.trim()),
    })`);
    check(sel.bar && /1 selected/.test(sel.count) && sel.btns.join("|") === "Clear|Settle|Snooze…|Project…|Archive", `V0.ux-shell-routing-scope desktop selection bar: ${JSON.stringify(sel)}`);
    await evaluate(`[...document.querySelectorAll('.ib .selbar button')].find((b) => b.textContent.trim() === 'Clear')?.click()`);
    await waitFor(`!document.querySelector('.ib .selbar')`, { soft: true });
    check(await evaluate(`!document.querySelector('.ib .selbar')`), `V0.ux-shell-routing-scope Clear does not dismiss selection bar`);

    await key("?");
    await waitFor(`!!document.querySelector('.kbar')`, { soft: true });
    const kb = await evaluate(`({ theme: !!document.querySelector('.kbar .kh.theme'), details: !!document.querySelector('.kbar .kh.details') })`);
    check(!kb.theme && !kb.details, `V0.ux-shell-routing-scope ? keybar still has theme or details toggle (${JSON.stringify(kb)})`);
    await key("Escape");

    // 2. Phone: combined attention badge on top-level More button and shared ScopeFilterBar on ChangesBoard.
    await openScreen({ url: "?mock=rail&hosts=2", ready: "!!document.querySelector('.m-ih .mmore .m-mbdg')" }, 390, 844);
    await settle();
    const ph = await evaluate(`({
      badge: document.querySelector('.m-ih .mmore .m-mbdg')?.textContent?.trim() ?? '',
      aria: document.querySelector('.m-ih .mmore')?.getAttribute('aria-label') ?? '',
      lens: !!document.querySelector('.m-screen .m-lens .pfb'),
      hosts: document.querySelectorAll('.m-screen .hfrow .hft').length,
      overflow: document.documentElement.scrollWidth - innerWidth,
    })`);
    check(Number(ph.badge) > 0 && /need you/.test(ph.aria) && ph.lens && ph.hosts >= 2 && ph.overflow <= 1, `V0.ux-shell-routing-scope phone Inbox & More badge: ${JSON.stringify(ph)}`);

    await openScreen({ url: "?mock=rail&hosts=2&changes", ready: "!!document.querySelector('.board.phone .bdf .sfb-row')" }, 390, 844);
    await settle();
    const phBd = await evaluate(`({
      sfb: !!document.querySelector('.board.phone .bdf .sfb-row'),
      hosts: document.querySelectorAll('.board.phone .bdf .hfrow .hft').length,
      lens: !!document.querySelector('.board.phone .bdf .pfb'),
      overflow: document.documentElement.scrollWidth - innerWidth,
    })`);
    check(phBd.sfb && phBd.hosts >= 2 && phBd.lens && phBd.overflow <= 1, `V0.ux-shell-routing-scope phone Changes ScopeFilterBar: ${JSON.stringify(phBd)}`);
  } catch (e) {
    failures.push(`V0.ux-shell-routing-scope: ${e.message}`);
  }
});

// Decision 0049 (Wave B, Pillar 5): Consolidated 6-page Settings IA, 4-tab Host & Project views,
// legacy deep-link redirects, Phone projects/<id> routed inside Settings (no MProject), and flat NewThreadFormView.
section("V0.ux-settings-ia-and-new-thread", async (h) => {
  const { send, evaluate, waitFor, settle, navigate, openScreen } = h;
  try {
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });

    // 1. Legacy URL redirects map transparently to their 4-tab Host destinations.
    for (const [legacy, wantTab, wantSel] of [
      ["setup/desk", "Overview & Setup", ".setup-step"],
      ["automation/desk", "Updates & Automation", 'section[aria-label="Updates"] [role=switch]'],
      ["hosts/desk/leftovers", "Load & Diagnostics", 'section[aria-label="Load"]'],
    ]) {
      await navigate(`${origin}/?mock=rail&hosts=2&leftovers=1&dialog=settings&page=${legacy}`, `!!document.querySelector('.setpane ${wantSel}')`);
      const got = await evaluate(`({ tab: document.querySelector('.setpane .set-tabs [role=tab][aria-selected=true]')?.textContent?.trim(), has: !!document.querySelector('.setpane ${wantSel}') })`);
      check(got.tab === wantTab && got.has, `V0.ux-settings-ia-and-new-thread legacy ${legacy}: ${JSON.stringify(got)}`);
    }

    // 2. Host 4-tab view covers Overview & Setup, Updates & Automation, Load & Diagnostics, About.
    await navigate(`${origin}/?mock=rail&hosts=2&dialog=settings&page=hosts/desk`, "!!document.querySelector('.setpane .set-tabs [role=tab]')");
    const hostTabs = await evaluate(`[...document.querySelectorAll('.setpane .set-tabs [role=tab]')].map((b) => b.textContent.trim())`);
    check(hostTabs.join("|") === "Overview & Setup|Updates & Automation|Load & Diagnostics|About", `V0.ux-settings-ia-and-new-thread host tabs: ${JSON.stringify(hostTabs)}`);

    // 3. Flat NewThreadFormView: Folder tucked in More with project chosen, promoted when No project chosen, no competing submit button.
    await navigate(`${origin}/?mock=rail&hosts=2&dialog=new`, "!!document.querySelector('.dlg .ppick')");
    const ntInit = await evaluate(`({
      busy: !!document.querySelector('.dlg[data-fyr-busy], .dlg [data-fyr-busy]'),
      moreClosed: !document.querySelector('.dlg .ntmore')?.open,
      folderInMore: !!document.querySelector('.dlg .ntmore .fline'),
      quota: !!document.querySelector('.dlg .qp, .dlg .qlist'),
    })`);
    check(ntInit.busy && ntInit.moreClosed && ntInit.folderInMore && ntInit.quota, `V0.ux-settings-ia-and-new-thread desktop NewThreadFormView init: ${JSON.stringify(ntInit)}`);
    await evaluate(`document.querySelector('.dlg .ppick').click()`);
    await waitFor(`!!document.querySelector('.lcpop .nt-pop .pli.new')`);
    await evaluate(`document.querySelector('.lcpop .nt-pop .pli.new').click()`);
    await waitFor(`!!document.querySelector('.pform input')`);
    const npBtns = await evaluate(`[...document.querySelectorAll('.pform button')].map((b) => b.textContent.trim())`);
    check(npBtns.includes("Create project") && !npBtns.some((t) => /Create project and start/.test(t)), `V0.ux-settings-ia-and-new-thread desktop NewProjectStep buttons: ${JSON.stringify(npBtns)}`);

    // 4. Phone: ?project=p_fyr routes inside .m-settings (no .m-project) with multi-host context, and flat NewThreadFormView has quota + Folder in More.
    await openScreen({ url: "?mock=rail&hosts=2&project=p_fyr", ready: "!!document.querySelector('.m-settings .pedit .set-tabs')" }, 390, 844);
    const phProj = await evaluate(`({
      inSettings: !!document.querySelector('.m-settings .pedit'),
      noMProject: !document.querySelector('.m-project'),
      tabs: [...document.querySelectorAll('.m-settings .pedit .set-tabs [role=tab]')].map((b) => b.textContent.trim()),
      hostRow: document.querySelector('.m-settings .pedit .hostrow .hchip .mono')?.textContent ?? '',
      overflow: document.documentElement.scrollWidth - innerWidth,
    })`);
    check(phProj.inSettings && phProj.noMProject && phProj.tabs.join("|") === "General|Agents & Policy|Playbook|Schedule & Lifecycle" && phProj.hostRow === "desk" && phProj.overflow <= 1, `V0.ux-settings-ia-and-new-thread phone project in Settings: ${JSON.stringify(phProj)}`);

    await openScreen({ url: "?mock=rail&hosts=2&new", ready: "!!document.querySelector('.m-new .m-ppick')" }, 390, 844);
    const phNew = await evaluate(`({
      busy: !!document.querySelector('.m-new[data-fyr-busy]'),
      moreClosed: !document.querySelector('.m-new .ntmore')?.open,
      folderInMore: !!document.querySelector('.m-new .ntmore .m-fline'),
      quota: !!document.querySelector('.m-new .qp, .m-new .qlist'),
      overflow: document.documentElement.scrollWidth - innerWidth,
    })`);
    check(phNew.busy && phNew.moreClosed && phNew.folderInMore && phNew.quota && phNew.overflow <= 1, `V0.ux-settings-ia-and-new-thread phone NewThreadFormView: ${JSON.stringify(phNew)}`);
  } catch (e) {
    failures.push(`V0.ux-settings-ia-and-new-thread: ${e.message}`);
  }
});

// V0.thread-favorites: learned project/model favorites render on desktop and phone, apply project + model in one click,
// keep typed text intact, and keep 44 px touch targets without horizontal page overflow on phone.
section("V0.thread-favorites", async (h) => {
  const { openScreen, evaluate, waitFor } = h;
  try {
    await openScreen({ url: "?mock=rail&hosts=2&dialog=new", ready: "document.querySelectorAll('.dlg .ntf-chip').length >= 2" }, 1280, 800);
    await evaluate(`(() => { const ta = document.querySelector('.dlg textarea[aria-label=Prompt]'); ta.value = 'Check favorites'; ta.dispatchEvent(new Event('input', { bubbles: true })); })()`);
    await evaluate(`document.querySelector('.dlg .ntf-chip')?.click()`);
    await waitFor(`document.querySelector('.dlg .ntf-chip')?.getAttribute('aria-pressed') === 'true'`);
    const desk = await evaluate(`({
      n: document.querySelectorAll('.dlg .ntf-chip').length,
      pressed: document.querySelector('.dlg .ntf-chip')?.getAttribute('aria-pressed'),
      proj: document.querySelector('.dlg .ppick .pln')?.textContent?.trim() ?? '',
      model: document.querySelector('.dlg .agp .agmn')?.textContent?.trim() ?? '',
      text: document.querySelector('.dlg textarea[aria-label=Prompt]')?.value ?? '',
      focused: document.activeElement?.tagName ?? '',
    })`);
    check(desk.n >= 2 && desk.pressed === "true" && desk.proj === "acme/web" && desk.model === "Opus 5.5" && desk.text === "Check favorites" && desk.focused === "TEXTAREA", `V0.thread-favorites desktop: ${JSON.stringify(desk)}`);

    await openScreen({ url: "?mock=rail&hosts=2&new", ready: "document.querySelectorAll('.m-new .ntf-chip').length >= 2" }, 390, 844);
    await evaluate(`document.querySelector('.m-new .ntf-chip')?.click()`);
    await waitFor(`document.querySelector('.m-new .ntf-chip')?.getAttribute('aria-pressed') === 'true'`);
    const ph = await evaluate(`(() => {
      const chips = [...document.querySelectorAll('.m-new .ntf-chip')];
      return {
        n: chips.length,
        minH: Math.min(...chips.map((b) => Math.round(b.getBoundingClientRect().height))),
        pressed: chips[0]?.getAttribute('aria-pressed'),
        proj: document.querySelector('.m-new .m-ppick .pln')?.textContent?.trim() ?? '',
        focused: document.activeElement?.tagName ?? '',
        overflow: document.documentElement.scrollWidth - innerWidth,
      };
    })()`);
    check(ph.n >= 2 && ph.minH >= 44 && ph.pressed === "true" && ph.proj === "acme/web" && ph.focused !== "TEXTAREA" && ph.overflow <= 1, `V0.thread-favorites phone: ${JSON.stringify(ph)}`);
  } catch (e) {
    failures.push(`V0.thread-favorites: ${e.message}`);
  }
});

// V0.goals-client: a workspace's fixed row (V0.workspace-section holds its group), its page edits the list, and the round finishes it; on both
// fronts with the same components.
section("V0.goals-client", async (h) => {
  const { openScreen, navigate, evaluate, waitFor, key } = h;
  const inMenu = (word) => `[...document.querySelectorAll('[role=menuitem], .m-sheet .m-mi')].find((b) => b.textContent.startsWith('${word}'))`;
  const button = (box, word) => `[...document.querySelectorAll('${box} button')].find((b) => b.textContent.trim().startsWith('${word}'))`;
  const toast = button(".toast", "Undo") + " ?? " + button(".m-toast", "Undo");
  const type = (sel, text) => `(() => { const i = document.querySelector('${sel}'); i.value = '${text}'; i.dispatchEvent(new Event('input', { bubbles: true })); })()`;
  const field = '.gl input[aria-label="Add a point"]';
  try {
    for (const phone of [false, true]) {
      const on = phone ? "phone" : "desktop";
      const at = (url, ready) => (phone ? openScreen({ url, ready }, 390, 844) : navigate(`${origin}/${url}`, ready));
      // Without a goal the inbox has nothing new in it.
      await at("?mock=1", "!!document.querySelector('[data-id=t_ask]')");
      check(await evaluate("!document.querySelector('.rw.grow, [data-mk*=workspaces]')"), `V0.goals-client ${on}: an inbox without goals shows a goal control`);
      // One fixed row, once; the threads that wait are rows of Your move.
      await at("?mock=1&goals=1", "!!document.querySelector('[data-id=goal_search] .gbar')");
      const row = await evaluate(`({ n: document.querySelectorAll('[data-id=goal_search]').length, segs: document.querySelectorAll('[data-id=goal_search] .gbar i').length, text: document.querySelector('[data-id=goal_search]').textContent, asks: document.querySelector('[data-id=t_ask]')?.closest('[data-sec]').dataset.sec, member: !!document.querySelector('[data-id=t_w1]'), wide: document.documentElement.scrollWidth - innerWidth })`);
      check(row.n === 1 && row.segs === 6 && row.text.includes("2 in Your move · 3 moving") && row.text.includes("1/6") && row.asks === "needs" && !row.member && row.wide <= 1, `V0.goals-client ${on} row: ${JSON.stringify(row)}`);

      // The page: legacy ?goal= redirects to ?ws=; add a point, take it out, bring it back, tick the owner's check.
      await evaluate("localStorage.clear()"); // the other front's last look is kept per device
      await at("?mock=1&goals=1&goal=goal_search", "document.querySelectorAll('.gp [data-point]').length === 6");
      await waitFor("location.search.includes('ws=goal_search')", { what: `?goal= redirect to ?ws= on the ${on}` });
      await evaluate(type(field, "The demo is recorded"));
      await waitFor(`!${button(".gp-f", "Add")}.disabled`);
      await evaluate(`${button(".gp-f", "Add")}.click()`);
      await waitFor("document.querySelectorAll('.gp [data-point]').length === 7", { what: `the added point on the ${on}` });
      await evaluate("document.querySelector('[data-point=p7] .mmenu-b').click()");
      await waitFor(`!!${inMenu("Remove")}`, { what: "the point's menu" });
      await evaluate(`${inMenu("Remove")}.click()`);
      await waitFor(`document.querySelectorAll('.gp [data-point]').length === 6 && !!(${toast})`, { what: `the undo of a removed point on the ${on}` });
      await evaluate(`(${toast}).click()`);
      await waitFor("document.querySelectorAll('.gp [data-point]').length === 7", { what: `the point back on the ${on}` });
      await evaluate("document.querySelector('[data-point=p6] input').click()");
      await waitFor("document.querySelector('[data-point=p6]').classList.contains('done')", { what: `the ticked check on the ${on}` });
      // A state that moves under the page leaves the order and the text being typed alone (SPEC U26).
      await evaluate(`document.querySelector('${field}').focus()`);
      await evaluate(type(field, "half a tho"));
      const before = await evaluate("[...document.querySelectorAll('.gt [data-id]')].map((x) => x.dataset.id).join()");
      await evaluate(`window.__fyrThread('t_w2', { attention: { state: 'asking', section: 'needs', group: 'answer', reason: 'A question' } })`);
      await waitFor("document.querySelector('.gt [data-id=t_w2]').textContent.includes('question')", { what: `the thread's new state on the ${on}` });
      const still = await evaluate(`({ order: [...document.querySelectorAll('.gt [data-id]')].map((x) => x.dataset.id).join(), text: document.activeElement?.value ?? '' })`);
      check(still.order === before && still.text === "half a tho", `V0.goals-client ${on}: the page moved under the owner: ${JSON.stringify({ before, ...still })}`);
      // The lead takes a point out while the owner rewrites it: the field, its words and the focus stay.
      await evaluate("document.querySelector('[data-point=p3] .mmenu-b').click()");
      await waitFor(`!!${inMenu("Edit")}`);
      await evaluate(`${inMenu("Edit")}.click()`);
      await waitFor("document.activeElement?.closest('.gp-e')", { what: `the edit field on the ${on}` });
      await evaluate(type(".gp-e input", "my own words"));
      await evaluate("window.__fyrGoal('goal.points', { id: 'goal_search', points: [{ id: 'p3', remove: true }] })");
      await waitFor("document.querySelector('.gp-e')?.textContent.includes('took this point out')", { what: `the removed point's note on the ${on}` });
      const edit = await evaluate("({ v: document.querySelector('.gp-e input').value, on: document.activeElement === document.querySelector('.gp-e input') })");
      check(edit.v === "my own words" && edit.on, `V0.goals-client ${on}: the lead's edit took the owner's words: ${JSON.stringify(edit)}`);
      await evaluate(`${button(".gp-e", "Save")}.click()`);
      await waitFor("!document.querySelector('.gp-e') && document.querySelector('.gp').textContent.includes('my own words')", { what: `the words kept as a new point on the ${on}` });
      // Switch to Changes tab and Details tab (3-tab Workspace page).
      await evaluate(`${button(".gl-tabs", "Changes")}.click()`);
      await waitFor("!!document.querySelector('.ws-chg-tab, .gs-n')", { what: `Changes tab on the ${on}` });
      await evaluate(`${button(".gl-tabs", "Details")}.click()`);
      await waitFor("document.querySelectorAll('.gr [role=switch]').length === 3", { what: `Details tab on the ${on}` });
      // V0.goal-rules-client: a switch moves by a press and sends the owner's command; what a rule did is listed, waits
      // behind a press when it comes while the page is open, moves nothing, and a settle can be undone.
      const sw = (rule) => `document.querySelector('[data-rule=${rule}] [role=switch]')`;
      const rules = await evaluate("({ on: [...document.querySelectorAll('.gr [role=switch]')].map((x) => x.getAttribute('aria-checked')).join(), low: [...document.querySelectorAll('.gr label')].some((x) => x.offsetHeight < 44), text: document.querySelector('.gr').parentElement.textContent })");
      check(rules.on === "true,false,false" && !rules.low && rules.text.includes("Always yours"), `V0.goal-rules-client ${on}: the switches: ${JSON.stringify(rules)}`);
      // V0.switch-dot: the dot has the same gap to the track above, below and at its end, off and on.
      const gaps = await evaluate(`[...document.querySelectorAll('.gr [role=switch]')].map((x) => {
        const d = getComputedStyle(x, '::after'), w = parseFloat(d.width), h = parseFloat(d.height), top = parseFloat(d.top);
        const left = parseFloat(d.left) + (d.transform === 'none' ? 0 : new DOMMatrix(d.transform).e);
        return [top, x.clientHeight - top - h, x.getAttribute('aria-checked') === 'true' ? x.clientWidth - left - w : left];
      })`);
      check(gaps.length === 3 && gaps.flat().every((g) => Math.abs(g - 2) < 0.1), `V0.switch-dot ${on}: the dot is not centred (above, below, end): ${JSON.stringify(gaps)}`);
      await evaluate("document.querySelector('[data-rule=hold] b').click()");
      await waitFor(`${sw("hold")}.getAttribute('aria-checked') === 'true' && window.__fyrCommands.some((c) => JSON.stringify(c).includes('goal.rule'))`, { what: `the pressed rule on the ${on}` });
      const spot = `JSON.stringify([${sw("hold")}.getBoundingClientRect().top, document.querySelectorAll('.ga li').length])`;
      const was = await evaluate(spot);
      await evaluate("window.__fyrGoal('mock.act', { id: 'goal_search', thread: 't_s1', rule: 'settle' })");
      await waitFor(`!!${button(".gs:last-child", "Show 1 new")}`, { what: `the new line's press on the ${on}` });
      check((await evaluate(spot)) === was, `V0.goal-rules-client ${on}: a new line moved the page`);
      await evaluate(`${button(".gs:last-child", "Show 1 new")}.click()`);
      await waitFor(`document.querySelectorAll('.ga li').length === 3 && !!${button(".ga", "Undo")}`, { what: `the new line on the ${on}` });
      await evaluate(`${button(".ga", "Undo")}.click()`);
      await waitFor(`!${button(".ga", "Undo")} && document.querySelectorAll('.ga li').length === 3`, { what: `the undone settle on the ${on}` });
      // Back to Overview: a point opens the thread behind it, and leaving the thread comes back.
      await evaluate(`${button(".gl-tabs", "Overview")}.click()`);
      await waitFor("!!document.querySelector('[data-point=p2] button.gp-t')", { what: `Overview tab on the ${on}` });
      await evaluate("document.querySelector('[data-point=p2] button.gp-t').click()");
      await waitFor("location.search.includes('open=t_ask')", { what: `the thread behind a point on the ${on}` });
      if (phone) await evaluate("document.querySelector('.m-thread .m-tr1 button').click()");
      else await key("Escape");
      await waitFor("location.search.includes('ws=goal_search') && !!document.querySelector('.gl')", { what: `back on the workspace page on the ${on}` });
      // Since you last looked is a collapsed disclosure on Overview; opening it still holds the news.
      await evaluate("document.querySelector('.ws-news-fold .ui-disc-btn').click()");
      await waitFor("document.querySelectorAll('.ws-news-fold .gn li').length > 0", { what: `Since you last looked disclosure on the ${on}` });

      await evaluate("sessionStorage.clear()"); // the other front's round is kept per tab
      // The round: the last card is the workspace's. On the page: Close and its undo.
      await at("?mock=1&calm=1&goals=1&round", "!!document.querySelector('.rd .gbar')");
      await evaluate(`${button(".rd", "Not yet")}.click()`);
      await waitFor("!!document.querySelector('.rd-end')", { what: `the end of the round on the ${on}` });
      await at("?mock=1&calm=1&goals=1&ws=goal_flake", `!!${button(".gh", "Close")}`);
      await evaluate(`${button(".gh", "Close")}.click()`);
      await waitFor(`!!${button(".gh", "Reopen")} && !!(${toast})`, { what: `the closed workspace on the ${on}` });
      await evaluate(`(${toast}).click()`);
      await waitFor(`!!${button(".gh", "Close")}`, { what: `the workspace open again on the ${on}` });

      // Owner-led 0-thread 0-point multi-project workspace created via goal.create renders cleanly on desktop, 390px, and 360px.
      if (phone) {
        await openScreen({ url: "?mock=1&goals=1", ready: "!!document.querySelector('[data-id=goal_search]')" }, 360, 740);
      } else {
        await navigate(`${origin}/?mock=1&goals=1`, "!!document.querySelector('[data-id=goal_search]')");
      }
      await evaluate("window.__fyrGoal('goal.create', { title: 'Very long multi-repo workspace title for acme-wm and acme-bar coordination without truncation issues', lead: '', threads: [], projects: ['p_web', 'p_fyr'] })");
      await waitFor("!!document.querySelector('[data-id=goal_new1]')", { what: `owner-led workspace row on the ${on}` });
      const emptyRow = await evaluate("({ text: document.querySelector('[data-id=goal_new1]').textContent, bar: !!document.querySelector('[data-id=goal_new1] .gbar'), wide: document.documentElement.scrollWidth - innerWidth })");
      check(!emptyRow.bar && emptyRow.text.includes("No threads yet") && emptyRow.wide <= 1, `V0.workspace-ux empty row ${on}: ${JSON.stringify(emptyRow)}`);
      await evaluate("document.querySelector('[data-id=goal_new1]').click()");
      await waitFor("!!document.querySelector('.gl-foot')", { what: `owner-led workspace page on the ${on}` });
      const ownerLed = await evaluate("({ bar: !!document.querySelector('.gh .gbar'), doneWhen: !!document.querySelector('section[aria-label=\"Done when\"]'), foot: document.querySelector('.gl-foot')?.textContent ?? '', wide: document.documentElement.scrollWidth - innerWidth })");
      check(!ownerLed.bar && !ownerLed.doneWhen && ownerLed.foot.includes("+ New thread") && ownerLed.foot.includes("Start lead") && ownerLed.wide <= 1, `V0.workspace-ux owner-led ${on}: ${JSON.stringify(ownerLed)}`);

      // The offer: after the third thread it started; No ends it.
      await at("?mock=1&open=t_w3", "!!document.querySelector('.th .convo, .m-thread .convo')");
      check(await evaluate("!document.querySelector('.goffer')"), `V0.goals-client ${on}: a workspace is offered after one thread`);
      await evaluate("window.__fyrThread('t_w1', { parent: 't_w3' }); window.__fyrThread('t_w4', { parent: 't_w3' })");
      await waitFor("!!document.querySelector('.goffer')", { what: `the offer on the ${on}` });
      await evaluate(`${button(".goffer", "No")}.click()`);
      await waitFor("!document.querySelector('.goffer')", { what: `the offer gone on the ${on}` });
      if (!phone) {
        // A workspace opened from the round goes back to it.
        await evaluate("sessionStorage.clear()");
        await navigate(`${origin}/?mock=1&calm=1&goals=1&round`, "!!document.querySelector('.rd .gbar')");
        await evaluate("document.querySelector('.rd .rd-open').click()");
        await waitFor("!!document.querySelector('.gl')", { what: "the workspace opened from the round" });
        await key("Escape");
        await waitFor("!!document.querySelector('.rd .gbar')", { what: "the round again after the workspace" });
        // e on a workspace that still works warns before it stops anything.
        await navigate(`${origin}/?mock=1&goals=1&ws=goal_search`, "!!document.querySelector('.gl')");
        await key("e");
        await waitFor("[...document.querySelectorAll('.dlg, [role=dialog], [role=alertdialog]')].some((d) => d.textContent.includes('would stop'))", { what: "the warning before closing a workspace that works" });
        // A thread settled from the workspace's page gives the page back, and its run has stopped.
        await navigate(`${origin}/?mock=1&goals=1&ws=goal_search`, "!!document.querySelector('.gl')");
        await evaluate("document.querySelector('.gt [data-id=t_w2] .gt-b').click()");
        await waitFor("location.search.includes('open=t_w2')");
        await key("e");
        await waitFor("location.search.includes('ws=goal_search')", { what: "the workspace's page after its thread was settled" });
      }
    }
  } catch (e) {
    failures.push(`V0.goals-client: ${e.message}`);
  }
});

// V0.workspace-section: the open workspaces have a section of their own after Your move. A thread that waits is a row of Your
// move with its workspace's name; the others are in their workspace's group, which only the owner's press folds and unfolds.
section("V0.workspace-section", async (h) => {
  const { openScreen, navigate, evaluate, waitFor, key } = h;
  const ids = "[...document.querySelectorAll('.list [data-id], .m-list [data-id]')].map((x) => x.dataset.id)";
  const group = "[...document.querySelectorAll('.wsg [data-id]')].map((x) => x.dataset.id).join()";
  const fixed = "[...document.querySelectorAll('.list [data-id^=goal_], .m-list [data-id^=goal_]')].map((x) => x.dataset.id).join()";
  const arrow = (id) => `document.querySelector('[data-id=${id}] .wsf')`;
  const open = (id) => `${arrow(id)}.getAttribute('aria-expanded') === 'true'`;
  const long = "A workspace with a very long name about acme-wm and acme-bar that no narrow phone can show on one line";
  try {
    for (const [on, phone, w, ht] of [["desktop", false, 1280, 800], ["phone 390", true, 390, 844], ["phone 320", true, 320, 640]]) {
      const ctx = `V0.workspace-section ${on}`;
      const at = (url, ready) => (phone ? openScreen({ url, ready }, w, ht) : navigate(`${origin}/${url}`, ready));
      const ready = "!!document.querySelector('[data-id=goal_search] .wsf')";
      const wide = "Math.max(document.documentElement.scrollWidth - innerWidth, ...[...document.querySelectorAll('.list, .m-list')].map((x) => x.scrollWidth - x.clientWidth))";
      await at("?mock=1&goals=1", ready);
      await evaluate("localStorage.removeItem('fyr.workspacesOpen')");
      await at("?mock=1&goals=1", ready);

      // The order of the sections, folded at first, the oldest workspace first, and each row once.
      const first = await evaluate(`({ secs: [...document.querySelectorAll('[data-mk^="sec:"]')].map((x) => x.dataset.mk.slice(4)).join(), groups: document.querySelectorAll('.wsg').length, fixed: ${fixed}, ids: ${ids}, ask: document.querySelector('[data-id=t_ask]').textContent, merge: document.querySelector('[data-id=t_effect]').closest('[data-sec]').dataset.sec, own: document.querySelector('[data-id="ask:goal_flake"]')?.closest('[data-sec]').dataset.sec, wide: ${wide} })`);
      check(/^(pinned,)?needs,workspaces,/.test(first.secs) && first.groups === 0 && first.fixed === "goal_flake,goal_search,goal_swedish", `${ctx}: the section: ${JSON.stringify(first)}`);
      check(new Set(first.ids).size === first.ids.length, `${ctx}: a row is drawn twice: ${first.ids.join()}`);
      check(first.ask.includes("The map search is fast on a phone") && first.merge === "needs" && first.own === "needs" && first.wide <= 1, `${ctx}: what waits is not in Your move with its workspace: ${JSON.stringify(first)}`);

      // The arrow unfolds, by a press and by Enter on it; the name opens the workspace; the fold is kept on the device.
      const box = await evaluate(`(() => { const r = ${arrow("goal_search")}.getBoundingClientRect(); return { w: r.width, h: r.height, tag: ${arrow("goal_search")}.tagName, tab: ${arrow("goal_search")}.tabIndex, label: ${arrow("goal_search")}.getAttribute('aria-label') }; })()`);
      check(box.tag === "BUTTON" && box.tab === 0 && box.label.includes("The map search") && (!phone || (box.w >= 44 && box.h >= 44)), `${ctx}: the arrow: ${JSON.stringify(box)}`);
      await evaluate(`${arrow("goal_search")}.click()`);
      await waitFor(open("goal_search"), { what: `${ctx}: the unfolded group` });
      const g = await evaluate(`({ group: ${group}, ids: ${ids}, note: document.querySelector('.wsn')?.textContent ?? '', url: location.search, wide: ${wide}, low: [...document.querySelectorAll('.wsg [data-id], .wsr')].some((x) => x.offsetHeight < 44) })`);
      check(g.group === "t_w1,t_w2,t_w3" && g.note.includes("2 wait in Your move") && !g.url.includes("ws=") && new Set(g.ids).size === g.ids.length && g.wide <= 1 && !(phone && g.low), `${ctx}: the group: ${JSON.stringify(g)}`);
      // V0.lead-row: the first row is the lead, by its mark and its name; the workspace's title is not said again.
      const ld = await evaluate(`(() => { const r = document.querySelector('.wsg [data-id]'); return { id: r.dataset.id, t: r.querySelector('.hd .t').textContent, mark: !!r.querySelector('.ldmark svg'), marks: document.querySelectorAll('.wsg .ldmark').length }; })()`);
      check(ld.id === "t_w1" && ld.t === "Lead" && ld.mark && ld.marks === 1, `${ctx}: the lead's row: ${JSON.stringify(ld)}`);
      await at("?mock=1&goals=1", ready);
      check(await evaluate(open("goal_search")), `${ctx}: a reload folded the group`);
      if (!phone) {
        await evaluate(`${arrow("goal_search")}.focus()`);
        await key("Enter");
        await waitFor(`!(${open("goal_search")})`, { what: `${ctx}: Enter on the arrow folds` });
        check(await evaluate("!location.search.includes('ws=')"), `${ctx}: Enter on the arrow opened the workspace`);
        await key("Enter");
        await waitFor(open("goal_search"), { what: `${ctx}: Enter on the arrow unfolds` });
        await evaluate("document.activeElement.blur()");
        // With the marked row: g w goes to the section, → unfolds, ← folds, and j walks into the group.
        await key("g");
        await key("w");
        await waitFor("document.querySelector('[aria-selected=true]')?.dataset.sec === 'workspaces'", { what: `${ctx}: g w` });
        // goal_flake is first, but it is marked at its Close in Your move.
        const marked = await evaluate("document.querySelector('[aria-selected=true]').dataset.id");
        check(marked === "goal_search", `${ctx}: g w marks ${marked}`);
        await key("ArrowLeft");
        await waitFor(`!(${open(marked)})`, { what: `${ctx}: ← folds` });
        await key("ArrowRight");
        await waitFor(open(marked), { what: `${ctx}: → unfolds again` });
      }

      // News folds, unfolds and reorders nothing, also while the owner types; a thread that stops waiting comes to its group.
      await evaluate(`${open("goal_flake")} && ${arrow("goal_flake")}.click()`);
      if (!phone) await evaluate("(document.querySelector('.search input, input[type=search], .list input') ?? document.body).focus()");
      const was = await evaluate(`({ fixed: ${fixed}, focus: document.activeElement?.tagName })`);
      await evaluate("window.__fyrThread('t_w4', { lastActivityAt: new Date().toISOString(), title: 'News in the last workspace' }); window.__fyrThread('t_ask', { attention: { state: 'working', section: 'working', reason: 'Goes on' } })");
      await waitFor(`${group}.includes('t_ask')`, { what: `${ctx}: the answered thread in its group` });
      const news = await evaluate(`({ fixed: ${fixed}, focus: document.activeElement?.tagName, open: ${open("goal_search")}, others: ${open("goal_swedish")} || ${open("goal_flake")}, group: ${group} })`);
      check(news.fixed === was.fixed && news.focus === was.focus && news.open && !news.others, `${ctx}: news moved the workspaces: ${JSON.stringify({ was, news })}`);

      // A long name leaves room for what waits, on the row in Your move too, and nothing is wider than the screen.
      await evaluate(`window.__fyrGoal('goal.update', { id: 'goal_search', title: ${JSON.stringify(long)} })`);
      await waitFor(`document.querySelector('[data-id=goal_search]').textContent.includes('acme-bar')`, { what: `${ctx}: the long name` });
      const cut = await evaluate(`(() => { const e = document.querySelector('[data-id=t_effect] .wsof'); return { share: e.offsetWidth / e.parentElement.offsetWidth, wide: ${wide} }; })()`);
      check(cut.share <= 0.51 && cut.wide <= 1, `${ctx}: a long name: ${JSON.stringify(cut)}`);

      // The name opens the workspace.
      await evaluate("document.querySelector('[data-id=goal_swedish]').click()");
      await waitFor("location.search.includes('ws=goal_swedish')", { what: `${ctx}: the name opens the workspace` });

      // A large one: its settled threads are one line until a press, which leaves the group as it is.
      await at("?mock=rail&goals=big", "!!document.querySelector('[data-id=goal_big] .wsf')");
      await evaluate(`${open("goal_big")} || ${arrow("goal_big")}.click()`);
      await waitFor("!!document.querySelector('.wsr')", { what: `${ctx}: the large workspace's last line` });
      const big = await evaluate(`({ n: document.querySelectorAll('.wsg [data-id]').length, line: document.querySelector('.wsr').textContent, wide: ${wide} })`);
      check(big.n === 5 && big.line.includes("17 settled") && big.wide <= 1, `${ctx}: a large workspace: ${JSON.stringify(big)}`);
      await evaluate("document.querySelector('.wsr').click()");
      await waitFor("document.querySelectorAll('.wsg [data-id]').length === 22", { what: `${ctx}: its settled threads` });
      check(await evaluate(`${wide} <= 1 && document.querySelector('.wsr').getAttribute('aria-expanded') === 'true'`), `${ctx}: the settled threads are wider than the screen`);
      await evaluate("localStorage.removeItem('fyr.workspacesOpen')"); // the fold is kept per device: the next front starts folded
    }
  } catch (e) {
    failures.push(`V0.workspace-section: ${e.message}`);
  }
});

// V0.goal-progress: a large goal: finished points and settled threads are one line each until a press, a point with
// several threads shows them in place, and the lead's words are there; a point that gets done keeps its place.
section("V0.goal-progress", async (h) => {
  const { openScreen, navigate, evaluate, waitFor } = h;
  const url = "?mock=rail&goals=big&ws=goal_big";
  const ready = "document.querySelectorAll('.gfold').length === 3";
  const fold = (word) => `[...document.querySelectorAll('.gfold button')].find((b) => b.textContent.includes('${word}'))`;
  try {
    for (const phone of [false, true]) {
      const on = phone ? "phone" : "desktop";
      await (phone ? openScreen({ url, ready }, 390, 844) : navigate(`${origin}/${url}`, ready));
      const at = await evaluate("({ points: document.querySelectorAll('.gp [data-point]').length, rows: document.querySelectorAll('.gt [data-id]').length, says: document.querySelector('.gl-say')?.textContent ?? '', head: document.querySelector('.gh-w').textContent, stuck: document.querySelector('[data-point=p6]').textContent, wide: document.querySelector('.gl-b').scrollWidth - document.querySelector('.gl-b').clientWidth, low: [...document.querySelectorAll('.gfold button')].some((b) => b.offsetHeight < 44) })");
      check(at.points === 8 && at.rows === 6 && at.says.includes("8 of 11 points are close") && at.head.includes("1 choice") && at.head.includes("3 of 11 done") && at.stuck.includes("Fyr has seen no merge") && at.wide <= 0 && !(phone && at.low), `V0.goal-progress ${on}: ${JSON.stringify(at)}`);
      await evaluate("document.querySelector('[data-point=p2] .gp-t').click()");
      await waitFor("document.querySelectorAll('[data-point=p2] .gt li').length === 7", { what: `the threads behind a point on the ${on}` });
      await evaluate(`${fold("done")}.click()`);
      await waitFor("document.querySelectorAll('.gp [data-point]').length === 11", { what: `the finished points on the ${on}` });
      await evaluate(`${fold("settled")}.click()`);
      await waitFor("document.querySelectorAll('.gt [data-id]').length === 23", { what: `the settled threads on the ${on}` });
      const order = "[...document.querySelectorAll('[data-point]')].map((x) => x.dataset.point).join()";
      const before = await evaluate(order);
      await evaluate("document.querySelector('[data-point=p11] input').click()");
      await waitFor("document.querySelector('[data-point=p11]').classList.contains('done')", { what: `the ticked check on the ${on}` });
      check((await evaluate(order)) === before, `V0.goal-progress ${on}: a point that got done moved`);
    }
  } catch (e) {
    failures.push(`V0.goal-progress: ${e.message}`);
  }
});

// V0.one-needs-count: the header of Your move, the rail or the bottom bar, the window title, the status screen and a
// round started now all say the same number with workspaces open: their threads that wait and what they ask themselves (V0.workspace-section).
section("V0.one-needs-count", async (h) => {
  const { openScreen, navigate, evaluate, waitFor } = h;
  const num = (sel) => `(() => { const e = document.querySelector('${sel}'); return e ? Number(/\\d+/.exec(e.textContent)?.[0] ?? 0) : null; })()`;
  try {
    for (const phone of [false, true])
      {
        const want = 8;
        const ctx = `V0.one-needs-count ${phone ? "phone" : "desktop"}`;
        const at = (url, ready) => (phone ? openScreen({ url, ready }, 390, 844) : navigate(`${origin}/${url}`, ready));
        await at("?mock=1&goals=1", "!!document.querySelector('[data-mk=\"sec:workspaces\"]')");
        // V0.needs-count-title-flake: an effect writes the title after the render that moved the button.
        await waitFor(`Number(/^\\((\\d+)\\)/.exec(document.title)?.[1]) === ${num('[data-mk="sec:needs"] .sti')}`, { what: `${ctx}: the window title says the header's number` });
        const got = {
          header: await evaluate(num('[data-mk="sec:needs"] .sti')),
          badge: await evaluate(num(phone ? ".m-bdg" : '.ri[data-sec="needs"] .n')),
          title: await evaluate("Number(/^\\((\\d+)\\)/.exec(document.title)?.[1])"),
        };
        await evaluate(`document.querySelector('[data-mk="start-round"]').click()`);
        await waitFor("!!document.querySelector('.rd-left, .rd .m-op')", { what: `${ctx}: the round` });
        got.round = await evaluate("Number(/(\\d+) left/.exec(document.body.innerText)?.[1])");
        await at(phone ? "?mock=1&goals=1&status" : "?mock=1&goals=1", "!!document.querySelector('.home .st-cnt, .home .st-clear')");
        got.home = await evaluate("Number(/(\\d+)\\s+(in|waits?|need)/i.exec(document.querySelector('.home').innerText)?.[1] ?? document.querySelector('.home .st-cnt')?.textContent)");
        check(Object.values(got).every((n) => n === want), `${ctx}: want ${want} everywhere, got ${JSON.stringify(got)}`);
      }
  } catch (e) {
    failures.push(`V0.one-needs-count: ${e.message}`);
  }
});

// V0.workspace-stacks-ui: Settings → Projects → Stacks editor, Save as stack…, Live on <host> & stale commits,
// 1-tap Try/Rollback with dirty warning, selective per-branch Ship sheet, and CondAfter dependency badges across
// desktop (1280×800) and phone (390×844 and 360×740) with zero horizontal overflow and U26 stability.
section("V0.workspace-stacks-ui", async (h) => {
  const { openScreen, navigate, evaluate, waitFor } = h;
  const btn = (root, text) => `[...document.querySelectorAll('${root} button')].find((b) => b.textContent.trim().includes('${text}'))`;
  const clickBtn = (root, text) => evaluate(`${btn(root, text)}.click()`);
  try {
    for (const [label, phone, w, ht] of [
      ["desktop", false, 1280, 800],
      ["phone 390", true, 390, 844],
      ["phone 360", true, 360, 740],
    ]) {
      const open = (url, ready) => (phone ? openScreen({ url, ready }, w, ht) : navigate(`${origin}/${url}`, ready));

      // 1. Settings → Projects → Stacks card & Stack editor (EnvSlug + TryCmd edit reset warning).
      await open("?mock=rail&goals=big&settings=projects", "!!document.querySelector('.stkcard .stkrow')");
      const stacksCard = await evaluate("({ text: document.querySelector('.stkcard').textContent, wide: document.documentElement.scrollWidth - innerWidth })");
      check(stacksCard.text.includes("acme-wm + acme-bar") && stacksCard.text.includes("Live") && stacksCard.wide <= 1, `V0.workspace-stacks-ui ${label} Settings Stacks card: ${JSON.stringify(stacksCard)}`);
      await evaluate("document.querySelector('.stkcard .stkrow').click()");
      await waitFor("document.body.innerText.includes('FYR_WS_DIR_ACME_WM')", { what: `Stack editor on ${label}` });
      const stackEdit = await evaluate("({ text: document.body.innerText, wide: document.documentElement.scrollWidth - innerWidth })");
      check(stackEdit.text.includes("FYR_WS_DIR_ACME_WM") && stackEdit.text.includes("FYR_WS_DIR_ACME_BAR") && stackEdit.text.includes("Allow try command") && stackEdit.wide <= 1, `V0.workspace-stacks-ui ${label} Stack editor: ${JSON.stringify({ wide: stackEdit.wide })}`);

      // 2. Inbox WorkspaceRow shows Live slot status without overflow.
      await open("?mock=rail&goals=big", "!!document.querySelector('[data-id=goal_big]')");
      const rowInfo = await evaluate("({ text: document.querySelector('[data-id=goal_big]').textContent, wide: document.documentElement.scrollWidth - innerWidth })");
      check(rowInfo.text.includes("Live · 2 new") && rowInfo.wide <= 1, `V0.workspace-stacks-ui ${label} Inbox Live row: ${JSON.stringify(rowInfo)}`);

      // 3. Workspace page: single-line kicker with Live status, Try · 2 new button, dirty single-branch warning + Build HEAD anyway.
      await open("?mock=rail&goals=big&ws=goal_big", "!!document.querySelector('.gh-try')");
      const headerInfo = await evaluate("({ kicker: (document.querySelector('.glh-k') || document.querySelector('.m-nt'))?.textContent ?? '', tryText: document.querySelector('.gh-try').textContent, wide: document.documentElement.scrollWidth - innerWidth })");
      check(headerInfo.kicker.includes("Live · 2 new") && headerInfo.tryText.includes("Try · 2 new") && headerInfo.wide <= 1, `V0.workspace-stacks-ui ${label} header: ${JSON.stringify(headerInfo)}`);

      await evaluate(`window.__fyrTryError = { ok: false, error: 'acme-wm (fix/focus) has uncommitted files not in HEAD', result: { code: 'dirty', multiBranch: false, dirty: [{ projectName: 'acme-wm', branch: 'fix/focus', threadId: 't_big10', changeId: 'c_big_wm_dirty', dirtyFiles: 2 }] } }`);
      await evaluate("document.querySelector('.gh-try').click()");
      await waitFor("!!document.querySelector('.ws-try-prob')", { what: `dirty Try warning on ${label}` });
      const dirtyInfo = await evaluate("({ text: document.querySelector('.ws-try-prob').textContent, wide: document.documentElement.scrollWidth - innerWidth })");
      check(dirtyInfo.text.includes("Ask thread to commit") && dirtyInfo.text.includes("Build HEAD anyway") && dirtyInfo.wide <= 1, `V0.workspace-stacks-ui ${label} dirty warning: ${JSON.stringify(dirtyInfo)}`);
      await clickBtn(".ws-try-prob", "Build HEAD anyway");
      await waitFor("!document.querySelector('.ws-try-prob') && document.querySelector('.gh-try').textContent.trim() === 'Try'", { what: `Build HEAD anyway cleared warning on ${label}` });

      // 4. Changes tab: Try/Rollback, folded TryRun output, CondAfter badges, and Ship local changes… sheet.
      await clickBtn(".gl-tabs", "Changes");
      await waitFor("!!document.querySelector('.ws-try-sec') && !!document.querySelector('.chdep.pending')", { what: `Changes tab with CondAfter badges on ${label}` });
      const chgInfo = await evaluate("({ text: document.querySelector('.ws-chg-tab').textContent, pending: document.querySelector('.chdep.pending')?.textContent ?? '', fail: document.querySelector('.chdep.fail')?.textContent ?? '', outOpen: !!document.querySelector('.ws-try-out .offout'), wide: document.documentElement.scrollWidth - innerWidth })");
      check(
        chgInfo.pending.includes("Waiting for acme-wm #108") &&
          chgInfo.fail.includes("Upstream acme-wm #99 was closed/reverted") &&
          chgInfo.text.includes("Rollback") &&
          chgInfo.text.includes("Ship local changes") &&
          !chgInfo.outOpen &&
          chgInfo.wide <= 1,
        `V0.workspace-stacks-ui ${label} Changes tab: ${JSON.stringify(chgInfo)}`,
      );

      await clickBtn(".ws-chg-bar", "Ship local changes");
      await waitFor("!!document.querySelector('.ws-ship')", { what: `Ship local changes overlay on ${label}` });
      const shipInfo = await evaluate("({ text: document.querySelector('.ws-ship').textContent, wide: document.documentElement.scrollWidth - innerWidth })");
      check(
        shipInfo.text.includes("Push & open PR") &&
          shipInfo.text.includes("Push 3 new commits to PR #42") &&
          shipInfo.text.includes("Still working") &&
          shipInfo.text.includes("Uncommitted edits") &&
          shipInfo.text.includes("Ask to commit") &&
          shipInfo.text.includes("Merge in stack order") &&
          shipInfo.text.includes("Ship 2 branches") &&
          !shipInfo.text.includes("Combine into 1 PR") &&
          shipInfo.wide <= 1,
        `V0.workspace-stacks-ui ${label} Ship sheet: ${JSON.stringify({ wide: shipInfo.wide })}`,
      );
      await clickBtn(".ws-ship", "Cancel");
      await waitFor("!document.querySelector('.ws-ship')", { what: `Ship sheet closed on ${label}` });

      // 5. Details tab: attached Stack card, detach reveals Save as stack… overlay with the folder names folded.
      await clickBtn(".gl-tabs", "Details");
      await waitFor("!!document.querySelector('.ws-stk-card')", { what: `Details tab Stack card on ${label}` });
      await clickBtn(".ws-stk-card", "Detach");
      await waitFor(`!!${btn(".gl-b", "Save as stack")}`, { what: `Save as stack button after detach on ${label}` });
      await clickBtn(".gl-b", "Save as stack");
      await waitFor("!!document.querySelector('.ws-savestk')", { what: `Save as stack overlay on ${label}` });
      const saveInfo = await evaluate("({ text: document.querySelector('.ws-savestk').textContent, wide: document.documentElement.scrollWidth - innerWidth })");
      check(saveInfo.text.includes("A workspace works without one") && !saveInfo.text.includes("FYR_WS_") && saveInfo.wide <= 1, `V0.stack-explains-itself ${label} Save as stack, no command: ${JSON.stringify(saveInfo)}`);
      // V0.dialog-over-window: the dialog takes the focus in an effect, a frame after it is drawn. Type after that, as a
      // person does, or it takes the focus from the command's field.
      await waitFor("!!document.activeElement?.closest('[role=dialog]')?.querySelector('.ws-savestk')", { what: `the focus in the Save as stack overlay on ${label}` });
      // V0.stack-explains-itself: typing a command opens the folder names below it; nothing the owner types in moves,
      // and the name field holds a long name on the narrowest phone.
      const typed = await evaluate(`(async () => {
        const ta = document.querySelector('.ws-stk-cmd');
        ta.focus();
        const top = ta.getBoundingClientRect().top;
        ta.value = 'x';
        ta.dispatchEvent(new Event('input', { bubbles: true }));
        await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
        const inputs = [...document.querySelectorAll('.stk-nm-in')];
        return { text: document.querySelector('.ws-savestk').textContent, order: !!inputs[0] && ta.getBoundingClientRect().bottom < inputs[0].getBoundingClientRect().top, focus: document.activeElement === ta, top0: top, top1: ta.getBoundingClientRect().top, field: Math.min(...inputs.map((i) => i.clientWidth)), wide: document.documentElement.scrollWidth - innerWidth };
      })()`);
      check(
        typed.text.includes("FYR_WS_DIR_ACME_WEB") && typed.text.includes("FYR_WS_DIR_ACME_OPS") && typed.order && typed.focus && typed.field >= 250 && typed.wide <= 1,
        `V0.stack-explains-itself ${label} Save as stack, with a command: ${JSON.stringify(typed)}`,
      );
    }
  } catch (e) {
    failures.push(`V0.workspace-stacks-ui: ${e.message}`);
  }
});

// V0.dialog-over-window: a dialog opened from inside a pane (a workspace's page) covers the whole window: over the list
// beside it lies the dialog's scrim, so a press there closes the dialog and does not open the row under it.
section("V0.dialog-over-window", async (h) => {
  const { openScreen, navigate, evaluate, waitFor, send } = h;
  const click = (root, text) => evaluate(`[...document.querySelectorAll('${root} button')].find((b) => b.textContent.includes('${text}')).click()`);
  const openShip = async (on) => {
    await click(".gl-tabs", "Changes");
    await waitFor("!!document.querySelector('.ws-chg-bar')", { what: `the Changes tab on the ${on}` });
    await evaluate("[...document.querySelectorAll('.ws-chg-bar button')].find((b) => b.textContent.includes('Ship local changes')).focus()");
    await click(".ws-chg-bar", "Ship local changes");
    await waitFor("!!document.querySelector('.ws-ship')", { what: `the Ship dialog on the ${on}` });
  };
  const url = "?mock=rail&goals=big&ws=goal_big";
  const ready = "!!document.querySelector('.gl-tabs')";
  try {
    await navigate(`${origin}/${url}`, `${ready} && !!document.querySelector('.list [data-id]')`);
    await openShip("desktop");
    // What lies on top at points across the window, and which ancestor of the scrim makes a stacking context (for the message).
    const at = await evaluate(`(() => {
      const scrim = document.querySelector('.scrim:not([data-ghost])');
      const under = [];
      for (let x = 4; x < innerWidth; x += 40) for (let y = 4; y < innerHeight; y += 40) {
        const e = document.elementFromPoint(x, y);
        if (!scrim.contains(e)) under.push(x + ',' + y + ' ' + (e?.className || e?.tagName));
      }
      const ctx = [];
      for (let e = scrim.parentElement; e && e !== document.body; e = e.parentElement) {
        const c = getComputedStyle(e);
        const why = ['transform', 'filter', 'backdropFilter', 'isolation', 'contain', 'containerType', 'willChange', 'perspective', 'opacity', 'position', 'zIndex'].filter((k) => !['none', 'auto', 'normal', '1', 'static', 'relative', ''].includes(c[k])).map((k) => k + ':' + c[k]);
        if (why.length) ctx.push('.' + e.className + ' {' + why.join(';') + '}');
      }
      const row = document.querySelector('.list [data-id]').getBoundingClientRect();
      return { n: under.length, under: under.slice(0, 4), ctx, row: { x: row.left + 12, y: row.top + row.height / 2 }, url: location.search };
    })()`);
    check(at.n === 0, `V0.dialog-over-window: ${at.n} points of the window are not covered by the dialog: ${JSON.stringify(at)}`);
    await waitFor("document.querySelector('.ws-ship').closest('.dlg').contains(document.activeElement)", { what: "the focus in the dialog" });
    for (const type of ["mousePressed", "mouseReleased"]) await send("Input.dispatchMouseEvent", { type, x: at.row.x, y: at.row.y, button: "left", clickCount: 1 });
    await waitFor("!document.querySelector('.ws-ship')", { what: "a press over the list to close the dialog", soft: true });
    const after = await evaluate("({ open: !!document.querySelector('.scrim:not([data-ghost])'), url: location.search, focus: document.activeElement?.textContent ?? '' })");
    check(!after.open && after.url === at.url && after.focus.includes("Ship local changes"), `V0.dialog-over-window: a press over the list beside the dialog: ${JSON.stringify(after)}`);

    // Phone: the same dialog is a sheet over the whole screen, the bottom bar and the header too.
    await openScreen({ url, ready }, 390, 844);
    await openShip("phone");
    const sheet = await evaluate(`(() => { const s = document.querySelector('.m-scrim:not([data-ghost])'); const out = []; for (let y = 4; y < innerHeight; y += 40) for (const x of [4, innerWidth / 2, innerWidth - 4]) { const e = document.elementFromPoint(x, y); if (!s.contains(e)) out.push(x + ',' + y + ' ' + (e?.className || e?.tagName)); } return out; })()`);
    check(sheet.length === 0, `V0.dialog-over-window phone: not covered by the sheet: ${JSON.stringify(sheet.slice(0, 4))}`);
  } catch (e) {
    failures.push(`V0.dialog-over-window: ${e.message}`);
  }
});

// V0.calm-5x: calm defaults across desktop and phone — Your move open, Finished peeks unread with "Show N seen",
// Moving/Snoozed/Settled collapsed, empty sections omitted, slim rail (no live foot, no unblocked bell), thread header
// holds at most 1 primary button + ⋯, calm thread sparklines move inside Details (Resources), rare actions fold under
// More…, Status folds calm hosts/quotas, and Changes folds Untouched for 3 days.
section("V0.calm-5x", async ({ send, evaluate, waitFor, settle, navigate, openScreen, tapCenter }) => {
  try {
    // Desktop
    await send("Emulation.setTouchEmulationEnabled", { enabled: false });
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
    await navigate(`${origin}/?mock=rail&open=t_lasso`, "!!document.querySelector('.th .tmenu-b') && !!document.querySelector('#sec-seen [data-mk=\"more:seen-hidden\"]')");
    await settle();
    const d = await evaluate(`({
      railSecs: document.querySelectorAll('.rail .ri[data-sec]').length,
      railFoot: !!document.querySelector('.rail .foot'),
      railBell: !!document.querySelector('.rail .bell'),
      stoppedPresent: !!document.querySelector('#sec-stopped'),
      movingRows: document.querySelectorAll('#sec-working [data-id]').length,
      seenPeekRows: document.querySelectorAll('#sec-seen [data-id]').length,
      seenMore: document.querySelector('#sec-seen [data-mk="more:seen-hidden"]')?.textContent ?? '',
      headerBtns: [...document.querySelectorAll('.thh .acts button')].map((b) => b.textContent.trim()),
      calmHeaderMeters: !!document.querySelector('.thh .tlm'),
      restingMemChips: document.querySelectorAll('.one .tmem').length,
    })`);
    check(d.railSecs === 1 && !d.railFoot && !d.railBell, `V0.calm-5x desktop rail: ${JSON.stringify(d)}`);
    check(!d.stoppedPresent && d.movingRows === 0 && d.seenPeekRows >= 1 && /^Show \d+ seen$/.test(d.seenMore), `V0.calm-5x desktop inbox defaults: ${JSON.stringify(d)}`);
    check(d.headerBtns.length <= 2 && !d.calmHeaderMeters && d.restingMemChips === 0, `V0.calm-5x desktop thread header & rows: ${JSON.stringify(d)}`);
    // Resources sparklines live inside Details for calm threads.
    await navigate(`${origin}/?mock=1&open=t_done`, "!!document.querySelector('.thh .tdc')");
    check(!(await evaluate(`!!document.querySelector('.thh .tlm')`)), "V0.calm-5x desktop: calm thread still shows sparklines in header");
    await evaluate(`document.querySelector('.thh .tdc').click()`);
    await waitFor(`!!document.querySelector('.lcpop .tdpop')`, { what: "Details popover" });
    // Changes board folds Untouched for 3 days by default.
    await navigate(`${origin}/?mock=1&changes`, "!!document.querySelector('.board .bdfold')");
    check(await evaluate(`!document.querySelector('.board .bdfold').open`), "V0.calm-5x desktop: Untouched for 3 days started open");
    // Phone
    await openScreen({ url: "?mock=rail", ready: "!!document.querySelector('#m-sec-seen [data-mk=\"more:seen-hidden\"]')" }, 390, 844);
    await settle();
    const p = await evaluate(`({
      stoppedPresent: !!document.querySelector('#m-sec-stopped'),
      movingRows: document.querySelectorAll('#m-sec-working [data-id]').length,
      seenMore: document.querySelector('#m-sec-seen [data-mk="more:seen-hidden"]')?.textContent ?? '',
    })`);
    check(!p.stoppedPresent && p.movingRows === 0 && /^Show \d+ seen$/.test(p.seenMore), `V0.calm-5x phone inbox defaults: ${JSON.stringify(p)}`);
    await openScreen({ url: "?mock=rail&open=t_lasso", ready: "!!document.querySelector('.m-tr1 .b44:last-child')" }, 390, 844);
    await tapCenter(".m-tr1 .b44:last-child", "!!document.querySelector('.m-sheet .m-mi')");
    const sh = await evaluate(`[...document.querySelectorAll('.m-sheet .m-mi .ell')].map((e) => e.firstChild?.textContent ?? '')`);
    check(sh.includes("More…") && !sh.includes("Regenerate title"), `V0.calm-5x phone thread sheet did not fold rare items behind More… (${JSON.stringify(sh)})`);
  } catch (e) {
    failures.push(`V0.calm-5x: ${e.message}`);
  }
});

// Start the longest jobs first (LPT): V0.196 waits 10 real seconds for the auto-close clock, so starting it at t=0
// hides it behind the rest of the pool instead of stretching the tail.
const slowFirst = /^(V0\.196 auto-close|V0\.118 .* done|V0\.127 |V0\.189|V0\.184 |V0\.31 |V0\.169 |V0\.dialogs-review|V0\.137|V0\.reorder-one)/;
jobs.sort((a, b) => (slowFirst.test(b.name) ? 1 : 0) - (slowFirst.test(a.name) ? 1 : 0));

if (!TIMING_ONLY) await runJobs(jobs, TABS);
const poolDone = Date.now();
if (TIMING) await runJobs(timedJobs, 1);
clearTimeout(watchdog);
cleanup();
console.log(`time: ${jobs.length} jobs in ${TABS} tabs ${((poolDone - started) / 1000).toFixed(1)} s, then ${timedJobs.length} timed sections alone ${((Date.now() - poolDone) / 1000).toFixed(1)} s`);
if (process.env.FYR_LAYOUT_PROFILE) {
  const cats = { sections: [0, 0], phone: [0, 0], longPhone: [0, 0], longDesk: [0, 0] };
  for (const [ms, name] of jobTimes) {
    const k = name.startsWith("long ") ? (name.includes(": desktop ") ? "longDesk" : "longPhone") : /^(V0\.|U\d|#|decision )/.test(name) ? "sections" : "phone";
    cats[k][0] += ms; cats[k][1]++;
  }
  console.log(`  phases (tab-s): nav=${(prof.nav/1000).toFixed(1)}s wait=${(prof.wait/1000).toFixed(1)}s settle=${(prof.settle/1000).toFixed(1)}s reset=${(prof.reset/1000).toFixed(1)}s`);
  for (const [k, [ms, n]] of Object.entries(cats)) console.log(`  cat ${k.padEnd(10)}: ${(ms/1000).toFixed(1)} tab-s across ${n} jobs (avg ${(ms/Math.max(1,n)).toFixed(0)} ms)`);
  for (const [ms, name] of jobTimes.sort((a, b) => b[0] - a[0]).slice(0, 15)) console.log(`  ${(ms / 1000).toFixed(1)} s  ${name}`);
}
if (pageErrors.length) failures.push(...pageErrors.map((e) => `page error: ${e}`));
if (failures.length) {
  console.error(`layout test: ${failures.length} of ${checks} checks failed`);
  for (const f of failures.slice(0, 60)) console.error("  ✖ " + f);
  if (failures.length > 60) console.error(`  … ${failures.length - 60} more`);
  process.exit(1);
}
console.log(`layout test: ${checks} checks passed (${SCREENS.length} screens × ${SIZES.length} sizes)${timingSkipped ? `; ${timingSkipped} timing budgets skipped (FYR_LAYOUT_TIMING=0)` : ""}`);
process.exit(0);

