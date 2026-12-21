// V0.157: Settings → Devices: the words, the counts, the notice.
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  blockedLine,
  codeShow,
  deviceLine,
  devicesNeed,
  devicesSummary,
  howWords,
  sessionLines,
  splitDevices,
  typedCode,
  type AuthState,
  type DeviceRow,
} from "../src/devices.ts";

const NOW = Date.parse("2026-11-17T12:00:00Z");
const ago = (min: number) => new Date(NOW - min * 60_000).toISOString();
const dev = (o: Partial<DeviceRow>): DeviceRow => ({
  id: "d",
  name: "Chrome",
  how: "local",
  created: ago(1000),
  lastSeen: ago(5),
  ...o,
});

test("how a device got in", () => {
  assert.equal(howWords("tailnet"), "Tailscale");
  assert.equal(howWords("code"), "Approval code");
  assert.equal(howWords("odd"), "odd");
});

test("a device's line", () => {
  assert.equal(
    deviceLine(dev({ how: "tailnet", lastSeen: ago(12) }), NOW),
    "Tailscale · last used 12 min ago",
  );
  assert.equal(
    deviceLine(dev({ how: "link", lastSeen: ago(0) }), NOW),
    "One-time link · last used now",
  );
});

test("V0.one-client-per-device: one row for a phone, its sessions under it, and where else it is", () => {
  const s = (id: string, min: number) => ({
    id,
    name: "Chrome on Android",
    created: ago(9000),
    lastSeen: ago(min),
  });
  const phone = dev({
    id: "node:n1",
    name: "phone",
    agent: "Chrome on Android",
    how: "tailnet",
    lastSeen: ago(12),
    count: 12,
    hosts: ["host-b"],
    sessions: [s("a", 12), s("b", 180)],
  });
  assert.equal(
    deviceLine(phone, NOW),
    "Chrome on Android · Tailscale · last used 12 min ago · also on host-b",
  );
  assert.deepEqual(sessionLines(phone, NOW), {
    label: "12 sessions",
    lines: [
      "Chrome on Android · last used 12 min ago",
      "Chrome on Android · last used 3 h ago",
      "10 older",
    ],
  });
  assert.equal(
    sessionLines(dev({ count: 1, sessions: [s("a", 1)] }), NOW),
    null,
  );
  assert.equal(
    sessionLines(dev({}), NOW),
    null,
    "a host before it sends no count",
  );
  assert.equal(
    deviceLine(
      dev({
        how: "link",
        count: 0,
        lastSeen: "0001-01-01T00:00:00Z",
        hosts: ["host-b", "host-c"],
      }),
      NOW,
    ),
    "One-time link · signed in on host-b, host-c",
  );
  assert.match(
    deviceLine(dev({ blocked: true }), NOW),
    /cannot sign in again$/,
  );
  assert.equal(
    blockedLine({ id: "node:n1", name: "phone", at: ago(5) }, NOW),
    "Signed out 5 min ago",
  );
});

test("the code as shown and as typed", () => {
  assert.equal(codeShow("ABCD1234"), "ABCD-1234");
  assert.equal(codeShow(undefined), "");
  assert.equal(typedCode("abcd-12 34zz"), "ABCD1234");
});

test("the nav's line and count", () => {
  const s = (devices: DeviceRow[]): AuthState => ({ devices, audit: [] });
  assert.equal(devicesSummary(null), "");
  assert.equal(devicesSummary(s([dev({})])), "1 device");
  assert.equal(devicesSummary(s([dev({}), dev({ id: "e" })])), "2 devices");
  assert.equal(
    devicesSummary(s([dev({}), dev({ id: "w", pending: true })])),
    "1 device · 1 waiting",
  );
  assert.equal(devicesNeed(s([dev({ pending: true })])), 1);
  assert.equal(devicesNeed(null), 0);
  const sp = splitDevices(s([dev({}), dev({ id: "w", pending: true })]));
  assert.deepEqual([sp.signedIn.length, sp.waiting.length], [1, 1]);
});

test("V0.readonly-client: a read-only device says so on its line", () => {
  assert.equal(
    deviceLine(dev({ how: "tailnet", lastSeen: ago(12), readOnly: true }), NOW),
    "Tailscale · last used 12 min ago · read-only, no unlock yet",
  );
  assert.equal(
    deviceLine(
      dev({
        how: "tailnet",
        lastSeen: ago(12),
        readOnly: true,
        unlock: ["phone.example.ts.net"],
      }),
      NOW,
    ),
    "Tailscale · last used 12 min ago · read-only, unlock set up",
  );
  assert.equal(
    deviceLine(
      dev({
        how: "tailnet",
        lastSeen: ago(12),
        readOnly: true,
        unlockSetupUntil: new Date(NOW + 60_000).toISOString(),
      }),
      NOW,
    ),
    "Tailscale · last used 12 min ago · read-only, may set up an unlock now",
  );
});

test("V0.passkey-step-up: a full device's line says when it has a passkey or may set one up, and nothing otherwise", () => {
  assert.equal(
    deviceLine(
      dev({
        how: "local",
        lastSeen: ago(0),
        unlock: ["laptop.example.ts.net"],
      }),
      NOW,
    ),
    "Link from the host · last used now · passkey set up",
  );
  assert.equal(
    deviceLine(
      dev({
        how: "local",
        lastSeen: ago(0),
        unlockSetupUntil: new Date(NOW + 60_000).toISOString(),
      }),
      NOW,
    ),
    "Link from the host · last used now · may set up a passkey now",
  );
  assert.equal(
    deviceLine(dev({ how: "link", lastSeen: ago(0) }), NOW),
    "One-time link · last used now",
  );
});

// V0.root-key (decision 0051 3): a Run as root key belongs to an address; its row says whether the machine has it.
test("this device's Run as root keys at this address, and their words", async () => {
  const { rootKeysHere, rootKeyWords } = await import("../src/devices.ts");
  const k = {
    id: "a",
    name: "phone · host-a.example.ts.net",
    rpId: "host-a.example.ts.net",
    origin: "https://host-a.example.ts.net",
    fingerprint: "ab12 cd34 ef56 7890",
    created: ago(1),
  };
  const root = {
    helper: true,
    keys: [k, { ...k, id: "b", rpId: "other.example" }],
  };
  assert.deepEqual(
    rootKeysHere(root, "Host-A.example.ts.net").map((x) => x.id),
    ["a"],
  );
  assert.deepEqual(rootKeysHere(undefined, "x"), []);
  assert.match(
    rootKeyWords(k),
    /run fyr root key add and check that it shows this fingerprint/,
  );
  assert.match(rootKeyWords({ ...k, added: true }), /^Added on this machine/);
  assert.match(rootKeyWords({ ...k, synced: true }), /also guards root/);
});
