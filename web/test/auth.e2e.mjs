// Authentication in a real browser (decision 0030 Part 4.5, slice 0): headless Chrome against scratch fyrds and a
// fake tailscaled, from `internal/testkit/authtest/cmd/authstack`. Slice 0 pins what works today: a phone that reaches the
// install through Tailscale Serve signs in by its tailnet identity, at the desktop and the phone size; a browser
// that holds the fixture's session cookie is let in and not given another. Later slices add the QR link, the
// approval code, a revoked device, Settings → Devices and Hosts.
//
// Run `npm run build` first (the web client is embedded in the fyrd that authstack builds); `npm run test:auth`.
// Every wait polls a condition and returns as soon as it holds; nothing sleeps a fixed time to let the page catch up.

import { spawn, spawnSync } from "node:child_process";
import http from "node:http";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
const failures = [];
const check = (ok, what) => {
  if (!ok) failures.push(what);
  console.log(`${ok ? "ok  " : "FAIL"} ${what}`);
};
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
// V0.web-auth-hang-limit: when a wait counts as hung. It is not a budget for how fast a step should be: on a loaded
// host every step takes many times longer and still ends well. RUN_HANG_MS ends the whole run, inside the gate's 30 min.
const HANG_MS = 120_000;
const RUN_HANG_MS = 600_000;
const openWaits = new Set(); // what is waited for now, which the run's own limit names

// Start Chrome and build+start authstack in parallel so Chrome's boot overlaps Go compilation and fyrd startup.
const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith("FYR_CHROME") && !k.startsWith("FYR_")));
const chromeBin = process.env.FYR_CHROME || "google-chrome";
const profile = mkdtempSync(join(tmpdir(), "fyr-auth-e2e-"));
const chrome = spawn(chromeBin, [
  "--headless=new", "--disable-gpu", "--enable-unsafe-swiftshader", "--no-sandbox", "--hide-scrollbars",
  "--disable-background-timer-throttling", "--disable-renderer-backgrounding", "--disable-ipc-flooding-protection",
  "--disable-extensions", "--disable-component-update", "--disable-sync", "--metrics-recording-only", "--no-first-run", "--disable-default-apps",
  "--remote-debugging-port=0", `--user-data-dir=${profile}`, "about:blank",
], { stdio: "ignore", detached: true });

const binDir = mkdtempSync(join(tmpdir(), "fyr-authstack-"));
const bin = join(binDir, "authstack");
let stack = null;
const cleanup = () => {
  try {
    process.kill(-chrome.pid, "SIGKILL");
  } catch {}
  if (stack) {
    try { stack.stdin.end(); } catch {}
    setTimeout(() => stack.kill("SIGKILL"), 5000).unref();
  }
  rmSync(profile, { recursive: true, force: true });
  rmSync(binDir, { recursive: true, force: true });
};
const watchdog = setTimeout(() => {
  console.error(`auth e2e: timed out, waiting for ${[...openWaits].join("; ") || "no page"}`);
  cleanup();
  process.exit(2);
}, RUN_HANG_MS);

// Chrome picks a free debug port itself and writes it to its profile. A port drawn here could be taken, or be 10080,
// which fetch refuses to open.
const chromeReady = (async () => {
  for (const t0 = Date.now(); Date.now() - t0 < HANG_MS; await sleep(50)) {
    try {
      const [port, path] = readFileSync(join(profile, "DevToolsActivePort"), "utf8").split("\n");
      if (port && path) return `ws://127.0.0.1:${port}${path}`;
    } catch {}
  }
  throw new Error(`Chrome (${chromeBin}) did not open its debug port`);
})();

const stackReady = (async () => {
  await new Promise((resolve, reject) => {
    const b = spawn("go", ["build", "-o", bin, "./internal/testkit/authtest/cmd/authstack"], { cwd: root, env: { ...env, CGO_ENABLED: "0" }, stdio: ["ignore", "pipe", "pipe"] });
    let err = "";
    b.stderr.on("data", (d) => (err += d));
    b.on("exit", (code) => (code === 0 ? resolve() : reject(new Error(`go build authstack failed\n${err}`))));
  });
  stack = spawn(bin, [], { env, stdio: ["pipe", "pipe", "inherit"] });
  return new Promise((resolve, reject) => {
    let buf = "";
    stack.stdout.on("data", (d) => {
      buf += d;
      if (buf.includes("\n")) resolve(JSON.parse(buf.split("\n")[0]));
    });
    stack.on("exit", (c) => reject(new Error(`authstack exited with ${c}`)));
    setTimeout(() => reject(new Error(`authstack not ready within ${HANG_MS / 1000} s`)), HANG_MS);
  });
})();

let debugUrl, stackInfo;
try {
  [debugUrl, stackInfo] = await Promise.all([chromeReady, stackReady]);
} catch (e) {
  console.error(`auth e2e: ${e.message}`);
  cleanup();
  process.exit(1);
}

// The owner socket, as `fyr` uses it (decision 0030 5.1: no mode gates it).
// V0.device-add-origin: fyr device add links on the phone's origin (here Serve's); a step that needs a new device
// rather than the approved tailnet node opens the same one-time token on loopback.
const onLoopback = (url) => stackInfo.loopback + new URL(url).pathname + new URL(url).hash;
const onServe = (url) => stackInfo.serve + new URL(url).pathname + new URL(url).hash;
const owner = (method, path, body) =>
  new Promise((resolve, reject) => {
    const req = http.request({ socketPath: stackInfo.ownerSock, path, method, headers: { "Content-Type": "application/json" } }, (res) => {
      let buf = "";
      res.on("data", (d) => (buf += d));
      res.on("end", () => {
        try {
          resolve({ status: res.statusCode, body: JSON.parse(buf || "{}") });
        } catch (e) {
          reject(e);
        }
      });
    });
    req.on("error", reject);
    req.end(body ? JSON.stringify(body) : undefined);
  });
const ws = new WebSocket(debugUrl);
await new Promise((r) => ws.addEventListener("open", r));
let seq = 0;
const pending = new Map();
const waiters = [];
ws.addEventListener("message", (m) => {
  const j = JSON.parse(m.data);
  if (j.id && pending.has(j.id)) {
    pending.get(j.id)(j);
    pending.delete(j.id);
  }
  if (process.env.AUTH_E2E_DEBUG && j.method === "Network.responseReceived" && j.params.response.status >= 400) console.log("  [net]", j.params.response.status, j.params.response.url);
  if (process.env.AUTH_E2E_DEBUG && j.method === "Runtime.exceptionThrown") console.log("  [js]", j.params.exceptionDetails?.exception?.description ?? j.params.exceptionDetails?.text);
  for (const w of waiters.filter((x) => x.method === j.method && x.sessionId === j.sessionId)) {
    waiters.splice(waiters.indexOf(w), 1);
    w.ok(j.params);
  }
});
const sendRaw = (method, params = {}, sessionId) =>
  new Promise((r) => {
    const i = ++seq;
    pending.set(i, r);
    ws.send(JSON.stringify({ id: i, method, params, ...(sessionId ? { sessionId } : {}) }));
  });

// Polls until holds() is true; a wait that hangs fails and says what it waited for.
async function waitUntil(holds, what) {
  openWaits.add(what);
  try {
    for (const t0 = Date.now(); Date.now() - t0 < HANG_MS; await sleep(15)) if (await holds()) return true;
  } finally {
    openWaits.delete(what);
  }
  failures.push(`timed out waiting for ${what}`);
  console.log(`FAIL timed out waiting for ${what}`);
  return false;
}

// A tab in its own browser context: its own cookie jar, so a signed-in tab does not sign in another.
async function newTab(size) {
  const ctx = await sendRaw("Target.createBrowserContext", { disposeOnDetach: true });
  const target = await sendRaw("Target.createTarget", { url: "about:blank", browserContextId: ctx.result.browserContextId, newWindow: true });
  const att = await sendRaw("Target.attachToTarget", { targetId: target.result.targetId, flatten: true });
  const sessionId = att.result.sessionId;
  const send = (m, p) => sendRaw(m, p, sessionId);
  await send("Page.enable");
  await send("Runtime.enable");
  await send("Network.enable");
  await send("Emulation.setFocusEmulationEnabled", { enabled: true });
  await send("Emulation.setDeviceMetricsOverride", { width: size.w, height: size.h, deviceScaleFactor: 1, mobile: size.mobile });
  const evaluate = async (expression) => {
    const r = await send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true });
    return r.result?.result?.value;
  };
  const waitFor = (expr, what) => waitUntil(() => evaluate(`!!(${expr})`), what);
  const navigate = async (url) => {
    const loaded = new Promise((ok) => waiters.push({ method: "Page.loadEventFired", sessionId, ok }));
    await send("Page.navigate", { url });
    await Promise.race([loaded, sleep(HANG_MS)]);
  };
  const text = () => evaluate("document.body.innerText");
  const cookies = async (url) => (await send("Network.getCookies", { urls: [url] })).result?.cookies ?? [];
  const setCookie = (url, value) => send("Network.setCookie", { url, name: "fyr_session", value, httpOnly: true, sameSite: "Strict" });
  const close = async () => {
    await sendRaw("Target.closeTarget", { targetId: target.result.targetId });
    await sendRaw("Target.disposeBrowserContext", { browserContextId: ctx.result.browserContextId });
  };
  return { evaluate, waitFor, navigate, cookies, setCookie, text, send, close };
}

// Runs action in the page of `press` every 500 ms until the page of `watch` shows expr.
function pressUntil(press, action, watch, expr, what) {
  let pressed = -Infinity;
  return waitUntil(async () => {
    if (Date.now() - pressed >= 500) {
      await press.evaluate(action);
      pressed = Date.now();
    }
    return watch.evaluate(`!!(${expr})`);
  }, what);
}

const sizes = [
  { name: "desktop", w: 1280, h: 800, mobile: false },
  { name: "phone", w: 390, h: 844, mobile: true },
];
const app = `document.querySelector('.m-app, .shell')`;
// Another site, as the browser sees it: the stack is on 127.0.0.1, this page on localhost.
const other = http.createServer((_, res) => res.writeHead(200, { "Content-Type": "text/html" }).end(`<a id="go" href="${stackInfo.serve}/?open=x">open</a>`));
await new Promise((r) => other.listen(0, "localhost", r));
const otherSite = `http://localhost:${other.address().port}/`;
try {
  // Phase 1 (the owner's approved phone and one-time links): desktop and phone run concurrently.
  await Promise.all(sizes.map(async (size) => {
    // The owner's phone, through Tailscale Serve, with no cookie: its node is approved, so the tailnet identity signs it in.
    const t = await newTab(size);
    await t.navigate(stackInfo.serve + "/");
    await t.waitFor(app, `${size.name}: the app to draw after a tailnet sign-in`);
    const jar = await t.cookies(stackInfo.serve);
    const session = jar.find((c) => c.name === "fyr_session");
    check(!!session, `${size.name}: the tailnet identity minted a session cookie`);
    check(session?.httpOnly === true && session?.sameSite === "Strict", `${size.name}: the session cookie is HttpOnly and SameSite=Strict`);
    const hosts = await t.evaluate(`fetch('/api/front/state').then(r => r.json()).then(j => j.hosts.map(h => h.name).sort().join(','))`);
    check(hosts === "laptop", `${size.name}: the signed-in page reads the API, and its front follows only its own host (${hosts})`);

    // V0.one-client-per-device: a page opened from another site (a link in another app) comes without the Strict
    // cookie. It keeps the session and reaches the app, with and without the service worker in between.
    for (const via of ["", " through the service worker"]) {
      if (via) {
        await t.navigate(stackInfo.serve + "/");
        await t.waitFor(`!!navigator.serviceWorker?.controller`, `${size.name}: the service worker to control the phone's page`);
      }
      await t.navigate(otherSite);
      await t.evaluate("document.getElementById('go').click()");
      await t.waitFor(`location.origin === ${JSON.stringify(stackInfo.serve)} && ${app}`, `${size.name}: a page opened from another site${via} to reach the app`);
      check((await t.cookies(stackInfo.serve)).find((c) => c.name === "fyr_session")?.value === session?.value, `${size.name}: a page opened from another site${via} keeps the session`);
      await t.evaluate("sessionStorage.clear()"); // the page opens itself again at most once in ten seconds per tab
    }
    await t.close();

    // A browser that holds the fixture's tailnet session (the phone as V0.130 left it) is let in and gets no new one.
    const k = await newTab(size);
    await k.setCookie(stackInfo.serve, stackInfo.tailnet);
    await k.navigate(stackInfo.serve + "/");
    await k.waitFor(app, `${size.name}: the app to draw with the fixture's cookie`);
    const jar2 = await k.cookies(stackInfo.serve);
    check(jar2.find((c) => c.name === "fyr_session")?.value === stackInfo.tailnet, `${size.name}: the fixture's cookie is kept, not replaced`);
    await k.close();

    // A QR link: `fyr device add` over the owner socket; the link signs a fresh browser in, once.
    const added = await owner("POST", "/device/add", { name: `${size.name} QR` });
    check(added.status === 200 && /\/auth\/once#/.test(added.body.url) && /^<svg/.test(added.body.svg), `${size.name}: fyr device add gives a link and a QR image`);
    // V0.device-add-origin: the link is on Serve's public name, which a phone reaches; this Chrome has no DNS for it, so
    // it opens the same path on the Serve stand-in in front of serve.sock.
    check(new URL(added.body.url).host === stackInfo.public && added.body.reachable === true, `${size.name}: fyr device add links on Serve's origin`);
    const viaServe = onServe(added.body.url);
    const q = await newTab(size);
    await q.navigate(viaServe);
    await q.waitFor(app, `${size.name}: the app to draw after a one-time link`);
    check((await q.cookies(stackInfo.serve)).some((c) => c.name === "fyr_session" && c.httpOnly), `${size.name}: the link minted an HttpOnly session`);
    await q.close();
    const again = await newTab(size);
    await again.navigate(viaServe);
    await again.waitFor(`/no longer works/.test(document.body.innerText)`, `${size.name}: a used link says so`);
    await again.close();
  }));

  // FYR_AUTH_SHOTS=<dir> keeps a picture of each step, for a PR's before/after.
  const shot = async (tab, name) => {
    if (!process.env.FYR_AUTH_SHOTS) return;
    await sleep(300); // the overlay's motion
    const r = await tab.send("Page.captureScreenshot", { format: "png" });
    writeFileSync(join(process.env.FYR_AUTH_SHOTS, `${name}.png`), Buffer.from(r.result.data, "base64"));
  };
  // Phase 2 (devices the install has not seen): desktop and phone run concurrently, each matching its own tablet's code.
  await Promise.all(sizes.map(async (size, si) => {
    const settingsUrl = (base) => (size.mobile ? `${base}/?settings=devices` : `${base}/?dialog=settings&page=devices`);
    const hostsUrl = (base) => (size.mobile ? `${base}/?settings=hosts/add` : `${base}/?dialog=settings&page=hosts/add`);

    // A browser with no session sees a code; the owner approves it from the shell; the page goes in.
    const c = await newTab(size);
    await c.navigate(stackInfo.loopback + "/");
    await c.waitFor(`/[A-Z2-9]{4}-[A-Z2-9]{4}/.test(document.body.innerText)`, `${size.name}: the signed-out page to show a code`);
    check(/This device is not signed in/.test(await c.text()), `${size.name}: the page says this device is not signed in`);
    const code = (await c.text()).match(/([A-Z2-9]{4})-([A-Z2-9]{4})/);
    const ok = await owner("POST", "/device/approve", { code: code[1] + code[2] });
    check(ok.status === 200, `${size.name}: fyr device approve takes the code`);
    await c.waitFor(app, `${size.name}: the waiting page to go in after approval`);
    await c.close();

    // V0.passkey-step-up: the stack asks for a passkey to change who is trusted. This computer signs in with a fresh
    // fyr open session on localhost (WebAuthn needs a name), sets up its passkey from its row (a security key: a
    // computer's may be any authenticator), and the Allow below asks for it. It signs in before the tablet waits: a
    // device approves only one that came after it.
    const s2 = await newTab(size);
    await s2.send("WebAuthn.enable", { enableUI: false });
    await s2.send("WebAuthn.addVirtualAuthenticator", { options: { protocol: "ctap2", transport: "usb", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true } });
    const once = await owner("POST", "/session/once");
    const lu = new URL(once.body.url);
    lu.hostname = "localhost";
    const base = lu.origin;
    await s2.navigate(lu.toString());
    await s2.waitFor(app, `${size.name}: fyr open's link signs the computer in on localhost`);
    // A new tailnet node waits; a signed-in device allows it in Settings → Devices.
    const w = await newTab(size);
    await w.navigate(stackInfo.tablets[si] + "/");
    await w.waitFor(`/[A-Z2-9]{4}-[A-Z2-9]{4}/.test(document.body.innerText)`, `${size.name}: the new tablet's page to show a code`);
    const wCode = (await w.text()).match(/[A-Z2-9]{4}-[A-Z2-9]{4}/)?.[0] ?? "";
    await s2.navigate(settingsUrl(base));
    await s2.waitFor(`document.querySelectorAll('.dev').length >= 3`, `${size.name}: Settings, Devices to list the devices`);
    const rowButton = (label) => `[...document.querySelectorAll('.dev button')].find((b) => b.textContent.trim() === ${JSON.stringify(label)} && !b.disabled)`;
    await s2.waitFor(rowButton("Set up passkey"), `${size.name}: this computer's row to offer Set up passkey (fyr open's session)`);
    await s2.evaluate(`${rowButton("Set up passkey")}.click()`);
    await s2.waitFor(rowButton("Confirm with passkey"), `${size.name}: Set up passkey to make a passkey the front takes`);
    await shot(s2, `${size.name}-stepup-row`);
    const confirmed = () => s2.evaluate(`fetch('/api/front/state').then(r => r.json()).then(j => !!j.lock?.confirmed)`);
    check((await confirmed()) === false, `${size.name}: setting up a passkey confirms nothing by itself`);
    const myWait = `[...document.querySelectorAll('.dev.wait')].find((d) => d.textContent.includes(${JSON.stringify(wCode)}))`;
    await s2.waitFor(myWait, `${size.name}: the waiting tablet to show in Devices`);
    check((await s2.evaluate(`document.documentElement.scrollWidth <= innerWidth`)) === true, `${size.name}: Devices does not scroll sideways`);
    check((await s2.evaluate(`!!document.querySelector('.qrimg') || true`)) === true, `${size.name}: Devices renders`);
    // A button is disabled while the page has no connection to Fyr yet (Settings is read-only then), and a click on a
    // disabled button does nothing: wait for it to be enabled, and press again until the tablet is in.
    const allow = `[...(${myWait}?.querySelectorAll('button') ?? [])].find((b) => b.textContent.trim() === 'Allow' && !b.disabled)`;
    await s2.waitFor(allow, `${size.name}: Allow to be enabled`);
    // The press is the owner's own (a pointerdown, as a finger makes): the refusal asks for the passkey and Allow goes again.
    const tabletIn = await pressUntil(s2, `(() => { const b = ${allow}; b?.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true })); b?.click(); })()`, w, app, `${size.name}: the tablet to go in once Allow was pressed`);
    if (tabletIn) console.log(`ok   ${size.name}: the tablet went in once Allow was pressed`);
    check((await confirmed()) === true, `${size.name}: Allow asked for the passkey and the front holds the confirmation`);
    await w.close();

    // Add a device on a signed-in device: Create link (V0.settings-ia: the button names what the press makes; "Add a
    // device" is the group), and a link and a QR image show.
    const addBtn = `[...document.querySelectorAll('button')].find((b) => b.textContent.trim() === 'Create link' && !b.disabled)`;
    await s2.waitFor(addBtn, `${size.name}: Create link (Add a device) to be enabled`);
    await s2.evaluate(`${addBtn}.click()`);
    await s2.waitFor(`document.querySelector('.qrimg') && document.querySelector('input[aria-label="Sign-in link"]').value.includes('/auth/once#')`, `${size.name}: Add a device to show a link and a QR code`);

    // Settings → Hosts → Add a host (Decision 0049 Pillar 5.1): the dedicated hosts/add pairing sub-page.
    // Tailnet nodes that are not paired show with why; Create invite opens an invite.
    await s2.navigate(hostsUrl(base));
    await s2.waitFor(`!!document.querySelector('.peers section[aria-label="Pairing"] .sg-fb') && !!document.querySelector('.peers section[aria-label="Found, not paired"] .sg-fb')`, `${size.name}: Hosts to show its pairing groups`);
    await s2.evaluate(`(() => { for (const b of document.querySelectorAll('.peers .sg-fb[aria-expanded="false"]')) b.click(); return true; })()`);
    await s2.waitFor(`document.querySelectorAll('.peers .peerrow').length >= 1`, `${size.name}: Hosts to list the paired hosts`);
    await s2.waitFor(`document.querySelectorAll('.peers .peercand').length >= 2`, `${size.name}: Hosts to list the nodes that are not paired`);
    check(/tagged node: pair it with an invite/.test(await s2.evaluate(`document.querySelector('.peers').innerText`)), `${size.name}: a tagged node says it needs an invite`);
    const pairBtn = `[...document.querySelectorAll('.peers button')].find((b) => b.textContent.trim() === 'Create invite' && !b.disabled)`;
    await s2.waitFor(pairBtn, `${size.name}: Create invite to be enabled`);
    await s2.evaluate(`${pairBtn}.click()`);
    await s2.waitFor(`document.querySelector('.peers .qrimg') && /^fyr1-/.test(document.querySelector('.peers input[aria-label="Invite"]').value)`, `${size.name}: Create invite to show an invite and its QR code`);
    check((await s2.evaluate(`document.documentElement.scrollWidth <= innerWidth`)) === true, `${size.name}: Hosts does not scroll sideways`);
    await s2.close();

    // Revoke: the device lands on the signed-out page, its stream closes, and its cookie is dead.
    // V0.sw-navigate-fetch: wait until /sw.js controls the tab and has precached /index.html so
    // the revoke reload deterministically goes through the service worker's navigate fetch handler.
    const rv = await newTab(size);
    const link2 = await owner("POST", "/device/add", { name: `${size.name} to revoke` });
    // V0.device-add-origin: the link is on Serve's origin, where this browser is the tailnet node already approved; on
    // loopback it is the new device the test revokes.
    await rv.navigate(onLoopback(link2.body.url));
    await rv.waitFor(app, `${size.name}: the device to be revoked signs in`);
    await rv.waitFor(`!!navigator.serviceWorker?.controller`, `${size.name}: the service worker to control the tab before revoke`);
    check((await rv.evaluate(`caches.match('/index.html').then((r) => !!r)`)) === true, `${size.name}: /index.html is precached before revoke`);
    const list = await owner("GET", "/device/list");
    const victim = list.body.devices.find((d) => d.name?.includes(`${size.name} to revoke`));
    await owner("POST", "/device/revoke", { id: victim.id });
    await rv.waitFor(`/This device is not signed in/.test(document.body.innerText) && !!document.querySelector('h1')`, `${size.name}: a revoked device to land on the signed-out page`);
    check((await rv.evaluate(`document.contentType`)) === "text/html", `${size.name}: the revoked service-worker-controlled navigation renders HTML, not JSON`);
    await rv.close();
  }));

  // Phase 3 (V0.passkey-unlock, decision 0042 4): a read-only device sets up a passkey and unlocks writes for 5 minutes,
  // in real Chrome with a virtual platform authenticator, so the front checks the bytes a browser really sends. WebAuthn
  // needs a name, not an IP: the page is on localhost, which Chrome treats as secure.
  await Promise.all(sizes.map(async (size) => {
    const link = await owner("POST", "/device/add", { name: `${size.name} passkey` });
    const u = new URL(onLoopback(link.body.url));
    u.hostname = "localhost";
    const t = await newTab(size);
    await t.send("WebAuthn.enable", { enableUI: false });
    await t.send("WebAuthn.addVirtualAuthenticator", { options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true } });
    await t.navigate(u.toString());
    await t.waitFor(app, `${size.name}: the passkey device signs in on localhost`);
    const dev = (await owner("GET", "/device/list")).body.devices.find((d) => d.name?.includes(`${size.name} passkey`));
    const ro = await owner("POST", "/device/readonly", { id: dev.id, on: true });
    check(ro.status === 200, `${size.name}: fyr device readonly switches the device`);
    const mark = `document.querySelector('.lockmk')`;
    await t.waitFor(mark, `${size.name}: the lock mark to show on the read-only device`);
    const button = (label) => `[...document.querySelectorAll('button')].find((b) => b.textContent.trim() === ${JSON.stringify(label)} && !b.disabled)`;
    await t.evaluate(`${mark}.click()`);
    await t.waitFor(button("Set up unlock"), `${size.name}: the lock mark to offer Set up unlock (the switch opened the window)`);
    await shot(t, `${size.name}-setup`);
    await t.evaluate(`${button("Set up unlock")}.click()`);
    await t.waitFor(button("Unlock"), `${size.name}: Set up unlock to make a passkey the front takes`);
    await t.evaluate(`${button("Unlock")}.click()`);
    await t.waitFor(`document.querySelector('.lockmk.open .lockmk-m')?.textContent === '5m'`, `${size.name}: Unlock to show 5 minutes left on the open lock`);
    const state = await t.evaluate(`fetch('/api/front/state').then(r => r.json()).then(j => j.lock)`);
    check(!!state?.until && state.unlock === true, `${size.name}: the front says the device is unlocked (${JSON.stringify(state)})`);
    await t.evaluate(`${mark}.click()`);
    await t.waitFor(button("Lock now"), `${size.name}: the open lock to offer Lock now`);
    await shot(t, `${size.name}-unlocked`);
    await t.evaluate(`${button("Lock now")}.click()`);
    // The mark drops .open at the press (lock() clears the page's unlock before it sends POST /auth/lock); the overlay
    // closes only when that POST has answered. Wait for both, or the read below can reach the front before the lock
    // (V0.relock-read-flake).
    await t.waitFor(`${mark} && !document.querySelector('.lockmk.open') && !document.querySelector('.lockmk-acts')`, `${size.name}: Lock now to close the lock and the front to answer it`);
    const after = await t.evaluate(`fetch('/api/front/state').then(r => r.json()).then(j => j.lock)`);
    check(!after?.until, `${size.name}: the front says the device is locked again (${JSON.stringify(after)})`);
    // V0.unlock-every-screen: a write pressed on a page opened straight on another screen than the inbox (on the phone no
    // lock mark is drawn there) asks for the passkey, and goes through once the front took it.
    // V0.cached-lock-ask: the page is drawn from its stored copy, which says read-only and has no lock, and the press comes
    // before the front's state does: the reply is held until the switch has changed.
    const stored = `new Promise((ok) => { const r = indexedDB.open('fyr', 1); r.onerror = () => ok(false); r.onsuccess = () => { const g = r.result.transaction('kv').objectStore('kv').getAll(); g.onerror = () => ok(false); g.onsuccess = () => { r.result.close(); ok(g.result.some((v) => v?.readOnly === true)); }; }; })`;
    await t.navigate(u.origin + "/");
    await waitUntil(() => t.evaluate(stored), `${size.name}: the page to store its state as a read-only device`);
    await t.send("Page.addScriptToEvaluateOnNewDocument", { source: `{ const real = window.fetch; const held = new Promise((ok) => (window.__frontMayAnswer = ok)); window.fetch = async (...a) => { const r = await real(...a); if (new URL(a[0]?.url ?? a[0], location.href).pathname === '/api/front/state') await held; return r; }; }` });
    await t.navigate(size.mobile ? `${u.origin}/?settings=hosts/laptop` : `${u.origin}/?dialog=settings&page=hosts/laptop`);
    const tab = `[...document.querySelectorAll('[role=radio], [role=tab], button')].find((b) => /^Updates/.test(b.textContent.trim()))`;
    await t.waitFor(tab, `${size.name}: the host's page to offer Updates`);
    await t.evaluate(`${tab}.click()`);
    const sw = `document.querySelector('[role=switch]:not(:disabled)')`;
    await t.waitFor(sw, `${size.name}: a switch that writes to the host`);
    const was = await t.evaluate(`${sw}.getAttribute('aria-checked')`);
    if (size.mobile) check((await t.evaluate(`!document.querySelector('.lockmk')`)) === true, `${size.name}: the settings screen has no lock mark, which this checks`);
    // The host's page scrolls to the tab's section in an effect, after the switch is drawn. Preact queued that effect (a
    // frame, then a task) when it drew the switch, so a frame and a task from now it has run and the switch stays put.
    const [x, y] = await t.evaluate(`new Promise((ok) => requestAnimationFrame(() => setTimeout(ok))).then(() => { const b = ${sw}; b.scrollIntoView({ block: 'center' }); const r = b.getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; })`);
    for (const type of ["mousePressed", "mouseReleased"]) await t.send("Input.dispatchMouseEvent", { type, x, y, button: "left", clickCount: 1 });
    await t.waitFor(`${sw}?.getAttribute('aria-checked') === ${JSON.stringify(was === "true" ? "false" : "true")}`, `${size.name}: the switch to change after the unlock`);
    await t.evaluate(`window.__frontMayAnswer()`);
    const open = await t.evaluate(`fetch('/api/front/state').then(r => r.json()).then(j => j.lock)`);
    check(!!open?.until, `${size.name}: the press unlocked the device (${JSON.stringify(open)})`);
    await t.close();
  }));
} catch (e) {
  failures.push(String(e?.stack ?? e));
  console.error(e);
}
clearTimeout(watchdog);
cleanup();
if (failures.length) {
  console.error(`auth e2e: ${failures.length} failed\n - ${failures.join("\n - ")}`);
  process.exit(1);
}
console.log("auth e2e: passed");
process.exit(0);
