// Decision 0046, V0.provider-policy: ProviderPolicy resolution, fail-closed picker filtering,
// and progressive-disclosure policy editor helpers.
import { test } from "node:test";
import assert from "node:assert/strict";
import { chooseProject, forProject, initialForm, settleForm, type FormCtx } from "../src/new-thread.ts";
import { handoverTargets, handoverTargetsForHost } from "../src/handover.ts";
import { effectiveProviders, projectDefaults } from "../src/projects.ts";
import { addPolicyEntry, isPolicyExpanded, movePolicyEntry, removePolicyEntry, reorderPolicyTier, updatePolicyEntry } from "../src/provider-policy.ts";
import type { Profile, Project } from "../src/types.ts";
import { hid, TH, thread } from "./helpers.ts";

const profiles: Profile[] = [
  { id: "claude", name: "Claude", color: "#000", models: ["opus", "sonnet"], defaultModel: "opus", authKind: "cli-login" },
  { id: "work", name: "Work", color: "#111", models: ["sonnet", "haiku"], defaultModel: "sonnet", authKind: "cli-login", projects: ["p_work"] },
  { id: "api", name: "OpenRouter", color: "#222", models: ["gpt-5"], defaultModel: "gpt-5", authKind: "api-key" },
  { id: "down", name: "Down", color: "#333", models: ["x"], unavailable: "needs login", authKind: "cli-login" },
];

test("Decision 0046: effectiveProviders preserves backward compatibility with legacy profile/model/effort", () => {
  assert.deepEqual(effectiveProviders(undefined), { primary: [], fallback: [] });
  assert.deepEqual(effectiveProviders({ profile: "claude", model: "sonnet", effort: "high" }), {
    primary: [{ profile: "claude", model: "sonnet", effort: "high" }],
    fallback: [],
  });
  assert.deepEqual(
    effectiveProviders({ profile: "claude", providers: { strict: true } }),
    { strict: true, primary: [], fallback: [] },
    "explicit providers policy overrides legacy fields even when empty",
  );
});

test("Decision 0046: forProject enforces fail-closed strict policy alongside provider.projects", () => {
  const strictEmpty: Project = { id: "p_empty", name: "Empty", providers: { strict: true } };
  assert.deepEqual(forProject(profiles, strictEmpty), [], "strict + empty lists allows zero providers");

  const strictWork: Project = {
    id: "p_work",
    name: "Work",
    providers: { primary: [{ profile: "work" }], fallback: [{ profile: "api" }], strict: true },
  };
  assert.deepEqual(
    forProject(profiles, strictWork).map((p) => p.id),
    ["work", "api"],
  );

  // Provider-side projects limit still blocks `work` even if another project lists it.
  const strictOther: Project = {
    id: "p_other",
    name: "Other",
    providers: { primary: [{ profile: "work" }, { profile: "claude" }], strict: true },
  };
  assert.deepEqual(
    forProject(profiles, strictOther).map((p) => p.id),
    ["claude"],
  );

  // Scratch (undefined project) allows only unlimited providers.
  assert.deepEqual(
    forProject(profiles, undefined).map((p) => p.id),
    ["claude", "api", "down"],
  );
});

test("Decision 0046: New thread clears previous profile and notes fail-closed empty strict project", () => {
  const pNormal: Project = { id: "p_norm", name: "Normal", folder: "/norm", profile: "claude", model: "opus" };
  const pStrictEmpty: Project = { id: "p_empty", name: "Acme", folder: "/acme", providers: { strict: true } };
  const pMulti: Project = {
    id: "p_multi",
    name: "Multi",
    folder: "/multi",
    providers: { primary: [{ profile: "down" }, { profile: "api", model: "gpt-5" }], strict: true },
  };
  const ctx: FormCtx = { projects: [pNormal, pStrictEmpty, pMulti], profiles: { [TH]: profiles }, hosts: [{ name: "h1", id: TH, online: true }] };

  let f = settleForm(initialForm(), ctx, "p_norm", {});
  assert.equal(f.profile, "claude");

  f = chooseProject(f, pStrictEmpty, ctx);
  assert.equal(f.profile, "", "switching to strict-empty project must clear previous profile");
  assert.equal(f.model, "");
  assert.match(f.note, /No providers configured for Acme on this host/);

  // Primary skips unavailable `down` and selects next eligible `api`.
  assert.deepEqual(projectDefaults(pMulti, forProject(profiles, pMulti)), { cwd: "/multi", profile: "api", model: "gpt-5" });
});

test("Decision 0046: handoverTargets respects project isolation and strict policy", () => {
  const hostA = hid("HOST-A");
  const pWork: Project = {
    id: "HOST-A/p_work",
    rid: "p_work",
    hostId: hostA,
    name: "Work",
    providers: { primary: [{ profile: "work" }], fallback: [{ profile: "api" }], strict: true },
  };
  const pEmpty: Project = { id: "HOST-A/p_empty", rid: "p_empty", hostId: hostA, name: "Empty", providers: { strict: true } };
  const t = thread("HOST-A/t1", "seen", "seen", { hostId: hostA, profile: "work", projectId: "HOST-A/p_work" });

  assert.deepEqual(
    handoverTargets(t, profiles, pWork).map((p) => p.id),
    ["api"],
    "only allowed other providers appear in handover",
  );
  assert.deepEqual(handoverTargets(t, profiles, pEmpty), [], "strict empty project offers zero handover targets");
  assert.deepEqual(
    handoverTargetsForHost(t, hostA, profiles, pWork).map((p) => p.id),
    ["api"],
  );
});

test("Decision 0046: provider policy editor helpers manage Primary/Fallback tiers and prevent duplicates", () => {
  assert.equal(isPolicyExpanded({}), false);
  assert.equal(isPolicyExpanded({ primary: [{ profile: "claude" }] }), false);
  assert.equal(isPolicyExpanded({ primary: [{ profile: "claude" }, { profile: "api" }] }), true);
  assert.equal(isPolicyExpanded({ fallback: [{ profile: "api" }] }), true);
  assert.equal(isPolicyExpanded({ strict: true }), true);

  const r1 = addPolicyEntry({ primary: [{ profile: "claude" }] }, "primary", { profile: "api" });
  assert.ok("policy" in r1);
  assert.deepEqual(r1.policy.primary, [{ profile: "claude" }, { profile: "api" }]);

  // Duplicate across Primary and Fallback rejected cleanly.
  const dup = addPolicyEntry(r1.policy, "fallback", { profile: "claude" });
  assert.ok("error" in dup);

  // Move from Primary to Fallback.
  const moved = movePolicyEntry(r1.policy, "primary", 1, "fallback");
  assert.deepEqual(moved.primary, [{ profile: "claude" }]);
  assert.deepEqual(moved.fallback, [{ profile: "api" }]);

  // Reorder within a tier.
  const reordered = reorderPolicyTier({ primary: [{ profile: "claude" }, { profile: "api" }] }, "primary", 0, 1);
  assert.deepEqual(reordered.primary, [{ profile: "api" }, { profile: "claude" }]);

  // Update entry rejects duplicate tuple.
  const badEdit = updatePolicyEntry({ primary: [{ profile: "claude" }, { profile: "api" }] }, "primary", 1, { profile: "claude" });
  assert.ok("error" in badEdit);

  // Remove entry.
  const removed = removePolicyEntry(moved, "fallback", 0);
  assert.deepEqual(removed.fallback, []);
});
