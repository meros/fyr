// V0.root-any-host: what this device can do for root on each host, and the steps that set it up there.
import { test } from "node:test";
import assert from "node:assert/strict";
import { addCommand, changeablePaths, decodeHostRoot, hostRootWords, rootKeyGone, rootKeyMade, rootWay, setupStep, withLocal, type HostRoot } from "../src/features/hosts/root-host.ts";

const origin = "https://fyr.example.com";
const here = { mine: ["k1"], works: true, origin };
const key = { id: "k1", name: "phone", rpId: "fyr.example.com", origins: [origin], fingerprint: "ab12 cd34 ef56 7890" };
const host = (p: Partial<HostRoot> = {}): HostRoot => ({ helper: true, install: "nixos", keys: [], ...p });

test("each host decides by itself: one is ready while another is not set up", () => {
  assert.equal(rootWay(host({ keys: [key] }), here), "ready");
  assert.equal(rootWay(host(), here), "setup");
  assert.equal(rootWay(host({ keys: [{ ...key, origins: ["https://other.example"] }] }), here), "setup", "a key belongs to an address");
  assert.equal(rootWay(host({ keys: [{ ...key, id: "k2" }] }), here), "setup", "another device's key is not this one's");
  assert.equal(rootWay(host({ helper: false }), here), "helper");
  assert.equal(rootWay(host({ helper: false, install: undefined }), here), "none", "macOS has no helper to install");
  assert.equal(rootWay(null, here), "unknown");
  assert.equal(rootWay(host({ keys: [key] }), { ...here, works: false }), "none");
});

test("the setup is one step at a time", () => {
  assert.equal(setupStep(host({ helper: false }), here), "helper");
  assert.equal(setupStep(host(), { ...here, mine: [] }), "make");
  assert.equal(setupStep(host(), here), "ask");
  assert.equal(setupStep(host({ prompt: "no agent" }), here), "terminal");
  assert.equal(setupStep(host({ ask: { id: "k1", state: "asking" } }), here), "asking");
  assert.equal(setupStep(host({ ask: { id: "k2", state: "asking" } }), here), "ask", "another device's prompt is not this one's");
  assert.equal(setupStep(host({ keys: [key] }), here), "done");
  assert.equal(addCommand(key.fingerprint), "fyr root key add ab12-cd34-ef56-7890");
});

test("a host's answer is read defensively, and an older host has none", () => {
  assert.equal(decodeHostRoot({ error: "not found" }), null);
  assert.equal(decodeHostRoot(null), null);
  const r = decodeHostRoot({ helper: true, install: "nixos", keys: [key, { name: "no id" }, 3], ask: { id: "k1", state: "failed", error: "closed" } });
  assert.deepEqual(r?.keys.map((k) => k.id), ["k1"]);
  assert.deepEqual(r?.ask, { id: "k1", state: "failed", error: "closed" });
  assert.equal(decodeHostRoot({ helper: true, keys: [], ask: { id: "k1", state: "odd" } })?.ask, undefined);
});

test("a host's words name the password only where a prompt can show", () => {
  assert.match(hostRootWords("setup", host(), false), /its own screen/);
  assert.doesNotMatch(hostRootWords("setup", host({ prompt: "no agent" }), false), /screen/);
  assert.equal(hostRootWords("ready", host(), true), "Offline.");
});

test("a key this page made or removed counts before the front's next state", () => {
  rootKeyMade("new");
  assert.deepEqual(withLocal(["k1"]), ["k1", "new"]);
  rootKeyGone("k1");
  assert.deepEqual(withLocal(["k1"]), ["new"]);
});

test("the files a script uses that the owner's programs can change", () => {
  assert.deepEqual(changeablePaths("bash ./a.sh && cp ~/x /etc/x; cat /etc/hosts"), ["./a.sh", "~/x"]);
  assert.deepEqual(changeablePaths('sh "/home/owner/run.sh"'), ["/home/owner/run.sh"]);
  assert.deepEqual(changeablePaths("systemctl restart a.service; ls /opt/home/x"), []);
});
