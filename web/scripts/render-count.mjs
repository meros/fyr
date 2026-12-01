// V0.app-state-renders: how many components re-render for the three updates that come most often, on a list of many
// threads, at desktop and phone size: one live thread update from the host's stream, one key typed in the search, and
// the 15 s clock tick. Run `npm run build` first, then `node scripts/render-count.mjs [threads]` (default 200). It
// serves web/dist in mock mode (&many=<threads>&renders=1, src/mock/mock-renders.ts) in headless Chrome and prints a
// table. A measurement, not a test: nothing fails on a number.

import { spawn } from "node:child_process";
import { createServer } from "node:http";
import { existsSync, mkdtempSync, readFileSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, extname, join } from "node:path";
import { fileURLToPath } from "node:url";

const many = Number(process.argv[2]) || 200;
// RENDER_DIST=<dir> serves another build, e.g. one from `node scripts/build.mjs --dev --out <dir>`, whose component
// names are not minified (RENDER_TOP=1 prints the most rendered ones).
const dist = process.env.RENDER_DIST || join(dirname(fileURLToPath(import.meta.url)), "..", "dist");
if (!existsSync(join(dist, "index.html"))) {
  console.error("render-count: web/dist is not built; run npm run build first");
  process.exit(1);
}
const TYPES = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2", ".png": "image/png", ".json": "application/json", ".webmanifest": "application/manifest+json" };
const server = createServer((req, res) => {
  const path = decodeURIComponent(new URL(req.url, "http://x").pathname);
  let file = join(dist, path === "/" ? "index.html" : path);
  if (!file.startsWith(dist) || !existsSync(file) || statSync(file).isDirectory()) file = join(dist, "index.html");
  res.writeHead(200, { "Content-Type": TYPES[extname(file)] ?? "application/octet-stream", "Cache-Control": "no-store" });
  res.end(readFileSync(file));
});
await new Promise((r) => server.listen(0, "127.0.0.1", r));
const origin = `http://127.0.0.1:${server.address().port}`;

const chromeBin = process.env.FYR_CHROME || "google-chrome";
const profile = mkdtempSync(join(tmpdir(), "fyr-renders-"));
const port = 9800 + Math.floor(Math.random() * 150);
const chrome = spawn(chromeBin, ["--headless=new", "--disable-gpu", "--no-sandbox", `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`, "about:blank"], { stdio: "ignore", detached: true });
const cleanup = () => {
  try {
    process.kill(-chrome.pid, "SIGKILL");
  } catch {}
  server.close();
  rmSync(profile, { recursive: true, force: true });
};
const guard = setTimeout(() => (console.error("render-count: timed out"), cleanup(), process.exit(2)), 180_000);

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
let version;
for (const t0 = Date.now(); Date.now() - t0 < 30_000; ) {
  try {
    version = await (await fetch(`http://127.0.0.1:${port}/json/version`)).json();
    if (version.webSocketDebuggerUrl) break;
  } catch {}
  await sleep(100);
}
const ws = new WebSocket(version.webSocketDebuggerUrl);
await new Promise((r) => ws.addEventListener("open", r));
let seq = 0;
const pending = new Map();
ws.addEventListener("message", (m) => {
  const j = JSON.parse(m.data);
  if (j.id && pending.has(j.id)) (pending.get(j.id)(j), pending.delete(j.id));
});
const send = (method, params = {}, sessionId) =>
  new Promise((r) => {
    const i = ++seq;
    pending.set(i, r);
    ws.send(JSON.stringify({ id: i, method, params, ...(sessionId ? { sessionId } : {}) }));
  });

async function evaluate(sid, expr) {
  const r = await send("Runtime.evaluate", { expression: expr, awaitPromise: true, returnByValue: true }, sid);
  if (r.result?.exceptionDetails) throw new Error(r.result.exceptionDetails.exception?.description ?? r.result.exceptionDetails.text);
  return r.result?.result?.value;
}
async function waitFor(sid, expr, ms = 20_000) {
  for (const t0 = Date.now(); Date.now() - t0 < ms; ) {
    if (await evaluate(sid, expr)) return;
    await sleep(100);
  }
  throw new Error(`no ${expr} within ${ms} ms; page: ${await evaluate(sid, "JSON.stringify([typeof __fyrRenders, document.querySelectorAll(\"[data-mk]\").length, location.href, document.body.innerText.slice(0, 300)])")}`);
}
// What renders after an update: wait until nothing renders for 400 ms (motion and timers settle), then read.
async function measure(sid, act) {
  await sleep(600);
  await evaluate(sid, "__fyrRenders(true), 0");
  await act();
  let last = -1;
  for (let i = 0; i < 40; i++) {
    await sleep(400);
    const n = await evaluate(sid, "__fyrRenders().total");
    if (n === last) break;
    last = n;
  }
  return evaluate(sid, "__fyrRenders()");
}

async function front(name, w, h, mobile) {
  const target = await send("Target.createTarget", { url: "about:blank" });
  const att = await send("Target.attachToTarget", { targetId: target.result.targetId, flatten: true });
  const sid = att.result.sessionId;
  await send("Page.enable", {}, sid);
  await send("Runtime.enable", {}, sid);
  await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile }, sid);
  if (mobile) await send("Emulation.setTouchEmulationEnabled", { enabled: true }, sid);
  // The 15 s clock: kept so the count can fire it at once instead of waiting.
  await send(
    "Page.addScriptToEvaluateOnNewDocument",
    { source: "(() => { const si = window.setInterval; window.__ticks = []; window.setInterval = (f, ms, ...a) => { if (ms === 15000) window.__ticks.push(f); return si(f, ms, ...a); }; })()" },
    sid,
  );
  await send("Page.navigate", { url: `${origin}/?mock=1&many=${many}&renders=1` }, sid);
  await waitFor(sid, "typeof __fyrRenders === 'function' && document.querySelectorAll('[data-mk^=\"row:\"]').length > 20");
  const rows = await evaluate(sid, "document.querySelectorAll('[data-mk^=\"row:\"]').length");
  const touchId = await evaluate(sid, "[...document.querySelectorAll('[data-mk^=\"row:\"]')].map((e) => e.getAttribute('data-mk').slice(4)).find((id) => /_m\\d+$/.test(id))");
  const out = { name, rows, touchId };
  out.sse = await measure(sid, () => evaluate(sid, `__fyrMockTouch(${JSON.stringify(touchId)}), 0`));
  out.tick = await measure(sid, () => evaluate(sid, "__ticks.forEach((f) => f()), 0"));
  // The search: the desktop's box is on the list, the phone's on its own screen (the bottom bar's Search).
  if (mobile) await evaluate(sid, "[...document.querySelectorAll('button.m-bi')].find((b) => /search/i.test(b.textContent))?.click(), 0");
  await waitFor(sid, "!!document.querySelector('input[placeholder=\"Search threads\"]')");
  await evaluate(sid, "document.querySelector('input[placeholder=\"Search threads\"]').focus(), 0");
  const rowsNow = () => evaluate(sid, "document.querySelectorAll('[data-mk^=\"row:\"]').length");
  // "(" is in every padded copy's title, so the list keeps most of its rows; then "1" narrows it to about half.
  out.key = await measure(sid, () => send("Input.insertText", { text: "(" }, sid));
  out.keyRows = await rowsNow();
  out.key2 = await measure(sid, () => send("Input.insertText", { text: "1" }, sid));
  out.key2Rows = await rowsNow();
  await send("Target.closeTarget", { targetId: target.result.targetId });
  return out;
}

const fronts = [await front("desktop 1280x800", 1280, 800, false), await front("phone 390x844", 390, 844, true)];
clearTimeout(guard);
cleanup();
console.log(`${many} threads in the mock`);
console.log("front               rows drawn  update            renders  row renders");
for (const f of fronts) {
  for (const [k, label, rows] of [["sse", "one thread update", f.rows], ["tick", "15 s tick", f.rows], ["key", 'search "("', f.keyRows], ["key2", 'search "(1"', f.key2Rows]]) {
    const c = f[k];
    if (!c) continue;
    console.log(`${f.name.padEnd(20)}${String(rows).padStart(10)}  ${label.padEnd(18)}${String(c.total).padStart(7)}  ${String(c.rows).padStart(11)}`);
  }
}
if (process.env.RENDER_TOP) console.log(fronts.map((f) => [f.name, f.touchId]));
if (process.env.RENDER_TOP) for (const f of fronts) for (const k of ["sse", "tick", "key", "key2"]) if (f[k]) console.log(f.name, k, Object.entries(f[k].byName).sort((a, b) => b[1] - a[1]).slice(0, 15));
process.exit(0);
