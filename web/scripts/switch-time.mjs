// V0.fast-thread-switch: how long a switch from one thread to another takes, from the press to the frame that shows
// the new thread's conversation, on a busy host: many threads, long timelines, a stream of live updates, a slow
// timeline read and a slow CPU. Run `npm run build` first, then `node scripts/switch-time.mjs`. Settings by env:
// SWITCH_THREADS (200), SWITCH_TALL events per thread (400), SWITCH_LOAD live updates a second (20), SWITCH_LAG ms a
// timeline read takes (0), SWITCH_CPU slowdown (4), SWITCH_N switches per run (8), RENDER_DIST another build.
// Each thread is opened twice: a first open (never seen on this device) and a revisit. A measurement, not a test.

import { spawn } from "node:child_process";
import { createServer } from "node:http";
import { existsSync, mkdtempSync, readFileSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, extname, join } from "node:path";
import { fileURLToPath } from "node:url";

const many = Number(process.env.SWITCH_THREADS) || 200;
const tall = Number(process.env.SWITCH_TALL) || 400;
const load = Number(process.env.SWITCH_LOAD ?? 20);
const lag = Number(process.env.SWITCH_LAG ?? 0);
const cpu = Number(process.env.SWITCH_CPU ?? 4);
const n = Number(process.env.SWITCH_N) || 8;
// RENDER_DIST=<dir> serves another build, e.g. one from `node scripts/build.mjs --dev --out <dir>`, whose component
// names are not minified (RENDER_TOP=1 prints the most rendered ones).
const dist = process.env.RENDER_DIST || join(dirname(fileURLToPath(import.meta.url)), "..", "dist");
if (!existsSync(join(dist, "index.html"))) {
  console.error("switch-time: web/dist is not built; run npm run build first");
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
const profile = mkdtempSync(join(tmpdir(), "fyr-switch-"));
const port = 9800 + Math.floor(Math.random() * 150);
const chrome = spawn(chromeBin, ["--headless=new", "--disable-gpu", "--no-sandbox", `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`, "about:blank"], { stdio: "ignore", detached: true });
const cleanup = () => {
  try {
    process.kill(-chrome.pid, "SIGKILL");
  } catch {}
  server.close();
  rmSync(profile, { recursive: true, force: true });
};
const guard = setTimeout(() => (console.error("switch-time: timed out"), cleanup(), process.exit(2)), 900_000);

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
let traceEvents = [];
let traceDone = null;
ws.addEventListener("message", (m) => {
  const j = JSON.parse(m.data);
  if (j.method === "Tracing.dataCollected") traceEvents.push(...j.params.value);
  if (j.method === "Tracing.tracingComplete") traceDone?.();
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

const PAGE_FN = `window.__switch = (id, mobile) => new Promise((resolve) => {
  const lt = []; const po = new PerformanceObserver((l) => { for (const e of l.getEntries()) lt.push(e.duration); });
  try { po.observe({ type: "longtask" }); } catch {}
  const done = () => { const c = document.querySelector('.convo[data-thread="' + id + '"]'); return c && !c.querySelector('.skel-conv') && c.querySelector('.cv'); };
  const t0 = performance.now();
  const row = document.querySelector('[data-mk="row:' + id + '"]');
  if (!row) return resolve({ error: "no row " + id });
  const target = mobile ? (row.querySelector('.m-row') || row.firstElementChild || row) : row;
  target.click();
  let mount = 0;
  const tick = () => {
    if (!mount && document.querySelector('.convo[data-thread="' + id + '"]')) mount = performance.now() - t0;
    if (done()) return requestAnimationFrame(() => setTimeout(() => { po.disconnect(); resolve({ ms: performance.now() - t0, mount, longest: Math.max(0, ...lt), long: lt.reduce((a, b) => a + b, 0) }); }, 0));
    if (performance.now() - t0 > 30000) return resolve({ error: "timeout" });
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
})`;

async function front(name, w, h, mobile) {
  const target = await send("Target.createTarget", { url: "about:blank" });
  const att = await send("Target.attachToTarget", { targetId: target.result.targetId, flatten: true });
  const sid = att.result.sessionId;
  await send("Page.enable", {}, sid);
  await send("Runtime.enable", {}, sid);
  await send("Emulation.setDeviceMetricsOverride", { width: w, height: h, deviceScaleFactor: 1, mobile }, sid);
  if (mobile) await send("Emulation.setTouchEmulationEnabled", { enabled: true }, sid);
  // SWITCH_REDUCED=1: the owner asked for less motion (no pane transition).
  if (process.env.SWITCH_REDUCED) await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] }, sid);
  await send("Page.navigate", { url: `${origin}/?mock=1&many=${many}&tall=${tall}&load=${load}&lag=${lag}` }, sid);
  await waitFor(sid, "document.querySelectorAll('[data-mk^=\"row:\"]').length > 20");
  await evaluate(sid, PAGE_FN + ", 0");
  const ids = await evaluate(sid, "[...document.querySelectorAll('[data-mk^=\"row:\"]')].map((e) => e.getAttribute('data-mk').slice(4)).filter((id) => /_m\\d+$/.test(id))");
  await send("Emulation.setCPUThrottlingRate", { rate: cpu }, sid);
  await sleep(1500);
  const pick = ids.slice(0, n);
  const first = [], again = [];
  for (const round of [first, again])
    for (const id of pick) {
      if (mobile) {
        // The phone shows one screen: back to the list first.
        await evaluate(sid, "document.querySelector('.convo') && history.back(), 0");
        await waitFor(sid, `!!document.querySelector('[data-mk="row:${id}"]') && !document.querySelector('.convo')`, 10_000).catch(() => {});
      }
      await sleep(500);
      const prof = process.env.SWITCH_PROFILE && round === again && id === pick[pick.length - 1];
      if (prof) (await send("Profiler.enable", {}, sid), await send("Profiler.setSamplingInterval", { interval: 200 }, sid), await send("Profiler.start", {}, sid));
      const trace = process.env.SWITCH_TRACE && round === again && id === pick[pick.length - 1];
      if (trace) (traceEvents = [], await send("Tracing.start", { categories: "devtools.timeline,blink,v8.execute", transferMode: "ReportEvents" }, sid));
      const r = await evaluate(sid, `__switch(${JSON.stringify(id)}, ${mobile})`);
      if (trace) {
        const done = new Promise((res) => (traceDone = res));
        await send("Tracing.end", {}, sid);
        await done;
        traceTop(name, traceEvents);
      }
      if (prof) profileTop(name, (await send("Profiler.stop", {}, sid)).result.profile);
      if (r.error) throw new Error(`${name}: ${r.error}`);
      round.push(r);
    }
  await send("Emulation.setCPUThrottlingRate", { rate: 1 }, sid);
  await send("Target.closeTarget", { targetId: target.result.targetId });
  return { name, first, again };
}

// SWITCH_TRACE=1: the main thread's work in the last revisit by kind (layout, style, paint, script), in ms.
function traceTop(name, evs) {
  const main = evs.find((e) => e.name === "thread_name" && e.args?.name === "CrRendererMain");
  const by = new Map();
  for (const e of evs) {
    if (e.ph !== "X" || !e.dur || (main && (e.pid !== main.pid || e.tid !== main.tid))) continue;
    by.set(e.name, (by.get(e.name) ?? 0) + e.dur / 1000);
  }
  console.log(`${name} trace (inclusive ms):\n` + [...by].sort((a, b) => b[1] - a[1]).slice(0, 25).map(([k, ms]) => `  ${String(Math.round(ms)).padStart(6)}  ${k}`).join("\n"));
}

// SWITCH_PROFILE=1: a CPU profile of the last revisit, by self time and by total time (a dev build names the functions).
function profileTop(name, p) {
  const byId = new Map(p.nodes.map((n) => [n.id, n]));
  const parent = new Map();
  for (const n of p.nodes) for (const c of n.children ?? []) parent.set(c, n.id);
  const dt = new Map();
  for (let i = 0; i < p.samples.length; i++) dt.set(p.samples[i], (dt.get(p.samples[i]) ?? 0) + (p.timeDeltas[i] ?? 0));
  const self = new Map(), total = new Map();
  const key = (n) => `${n.callFrame.functionName || "(anon)"} ${n.callFrame.url.split("/").pop()}:${n.callFrame.lineNumber + 1}`;
  for (const [id, us] of dt) {
    const k = key(byId.get(id));
    self.set(k, (self.get(k) ?? 0) + us);
    const seen = new Set();
    for (let c = id; c !== undefined; c = parent.get(c)) {
      const kk = key(byId.get(c));
      if (seen.has(kk)) continue;
      seen.add(kk);
      total.set(kk, (total.get(kk) ?? 0) + us);
    }
  }
  const top = (m) => [...m].sort((a, b) => b[1] - a[1]).slice(0, Number(process.env.SWITCH_PROFILE) > 1 ? Number(process.env.SWITCH_PROFILE) : 30).map(([k, us]) => `  ${String(Math.round(us / 1000)).padStart(6)} ms  ${k}`).join("\n");
  console.log(`${name} self:\n${top(self)}\n${name} total:\n${top(total)}`);
}

const stat = (xs, k) => {
  const v = xs.map((x) => x[k]).sort((a, b) => a - b);
  return { med: v[Math.floor(v.length / 2)], max: v[v.length - 1] };
};
const fronts = [];
for (const [name, w, h, m] of [["desktop", 1280, 800, false], ["phone", 390, 844, true]]) if (!process.env.SWITCH_FRONT || process.env.SWITCH_FRONT === name) fronts.push(await front(name, w, h, m));
clearTimeout(guard);
cleanup();
console.log(`${many} threads, ${tall} events each, ${load} live updates/s, timeline read ${lag} ms, CPU ${cpu}x slower, ${n} switches`);
console.log("front     open     switch ms (median / max)  pane shown ms (median)  longest task ms   long tasks ms (median)");
for (const f of fronts)
  for (const [label, xs] of [["first", f.first], ["revisit", f.again]]) {
    const s = stat(xs, "ms"), l = stat(xs, "longest"), t = stat(xs, "long"), m = stat(xs, "mount");
    console.log(`${f.name.padEnd(10)}${label.padEnd(9)}${(Math.round(s.med) + " / " + Math.round(s.max)).padStart(18)}${String(Math.round(m.med)).padStart(24)}${String(Math.round(l.max)).padStart(22)}${String(Math.round(t.med)).padStart(24)}`);
  }
if (process.env.SWITCH_RAW) console.log(JSON.stringify(fronts));
process.exit(0);
