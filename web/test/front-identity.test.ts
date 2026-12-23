// Decision 0031 2.6, V0.forget-front: the client does not know which front it is connected through, except in the
// places that need it: the shell hands the front's name to Settings → This device (useHostActions), and the front's
// feed (hostfeed.ts, decodeFront) and the store's update banner (bannerDeploy) read the front's own state. A guard over
// every source file but the mock (it plays a host), so a new label or fallback that asks "which front?" fails here
// first; the modules allowed are found by the functions they declare (test/source.ts), and the type rules are checked
// by the compiler (npm run typecheck).
import { test } from "node:test";
import assert from "node:assert/strict";
import type { Api } from "../src/api/contract.ts";
import type { Store } from "../src/state/store.ts";
import type { hostPath } from "../src/api/urls.ts";
import { declaration, sourceFiles } from "./source.ts";

const files = sourceFiles(/\.tsx?$/).filter((f) => !f.path.startsWith("mock/"));
const matching = (re: RegExp) => files.filter((f) => re.test(f.code)).map((f) => f.path);

test("only the modules of 2.6 read the front's identity", () => {
  assert.ok(files.length > 50, "the scan finds the client's files");
  const allowed = new Set([declaration("useHostActions").path, declaration("decodeFront").path, declaration("bannerDeploy").path]);
  const pat = /\b(?:store|fullStore|rawStore|p\.store)\.(?:host|hostId|machine|front)\b|\bfront\.front\b/;
  assert.deepEqual(matching(pat).filter((f) => !allowed.has(f)), []);
  // The shell's host actions read it once: to hand the name to Settings → This device. The banner reads it through
  // the store (bannerDeploy).
  const shell = files.find((f) => f.path === declaration("useHostActions").path)!;
  assert.deepEqual(shell.code.match(/\b(?:store|fullStore|rawStore)\.(?:host|hostId|machine|front)\b/g) ?? [], ["store.front"]);
});

// Slice 2b: the Store has no host, hostId or machine of the front's at all.
type FrontHostKeys = Extract<keyof Store, "host" | "hostId" | "machine">;
const storeKeepsNoFrontHost: [FrontHostKeys] extends [never] ? true : false = true;

// Every Api method that reaches a host takes a HostId, never a string: the only methods whose first argument is a
// string are the front's own (its commands and the push subscription, keyed by endpoint).
type FirstArg<F> = F extends (...a: infer P) => unknown ? (P extends [] ? never : P[0]) : never;
type StringFirst = { [K in keyof Api]-?: string extends FirstArg<NonNullable<Api[K]>> ? K : never }[keyof Api];
type FrontMethods = "frontCommand" | "pushUnsubscribe" | "pushHidden" | "pushPrefs" | "pushTest" | "pushStatus";
const apiHostsAreIds: [StringFirst] extends [FrontMethods] ? ([FrontMethods] extends [StringFirst] ? true : false) : false = true;
// The URL function takes its host as a HostId, not a string.
const urlHostIsId: string extends Parameters<typeof hostPath>[0] ? false : true = true;

// Decision 0031 slice 2b (#453): no call can leave its host out or default to one. The types above do most of it
// (hostid.ts: a string is not a HostId); this guard holds the rest: the patterns that made a call go to "" or to the
// first host.
test("slice 2b: no empty host id, no host by name, no first-host fallback", () => {
  assert.ok(storeKeepsNoFrontHost && apiHostsAreIds && urlHostIsId, "checked by the compiler");
  assert.deepEqual(matching(/\bhostId\s*\?\?\s*""/), [], 'a host id that may be "" (`hostId ?? ""`)');
  assert.deepEqual(matching(/\bhostIdByName\b|\bhostForProject\b|\bprofilesOfHost\b|\bhostOf\(/), [], "a host-by-name or first-host helper");
  assert.deepEqual(matching(/hosts?\??\.?\[0\]\??\.(?:id|name)\b/), [], "the first host's id or name");
});

test("no label says which host is this install, and the self fallbacks are gone", () => {
  assert.deepEqual(matching(/\(this install\)/i), [], 'a host labelled "(this install)"');
  assert.deepEqual(matching(/\bhostLabel\b|\bhostRows\b/), [], "a self fallback");
  // The modules that list, filter, mark and pick hosts take no "self" host of the front's.
  for (const name of ["settingsHosts", "hostChoices", "activeFilters", "hostMarkOf", "HostField"]) {
    const path = declaration(name).path;
    const code = files.find((f) => f.path === path)!.code;
    assert.ok(!/\bself\b/.test(code), `${path} (${name}) still takes the front's own host`);
  }
});
