// V0.tailscale-operator-hint: the host setup card names the fix for Tailscale's 401 on `serve`.
import { test } from "node:test";
import assert from "node:assert/strict";
import { setupErrorGuidance, setupErrorHint, TAILSCALE_OPERATOR_FIX } from "../src/features/hosts/setup-hint.ts";

test("a 401 from tailscale serve names the operator fix", () => {
  const e = "tailscale serve (port 7443): sending serve config: 401 Unauthorized: must be root, or be an operator and able to run 'sudo tailscale' to serve a path or Unix socket";
  assert.equal(setupErrorHint(e), TAILSCALE_OPERATOR_FIX);
  assert.deepEqual(setupErrorGuidance(e), { text: "Run this on the host, then press Check now:", cmd: TAILSCALE_OPERATOR_FIX });
});

test("other errors get no hint", () => {
  assert.equal(setupErrorHint("gh repo list: not logged in"), null);
  assert.equal(setupErrorHint("tailscale serve: no such host"), null);
});

test("non-Tailscale and Serve errors carry actionable guidance", () => {
  assert.equal(setupErrorGuidance("Could not list GitHub repositories: not logged in")?.cmd, "gh auth login");
  assert.equal(setupErrorGuidance("Could not clone acme/app: Permission denied (publickey)")?.cmd, "gh auth setup-git");
  assert.match(setupErrorGuidance("tailscale serve (port 7443): Serve is not enabled on your tailnet")?.text ?? "", /Enable Serve/);
  assert.match(setupErrorGuidance("Could not list GitHub repositories: could not resolve host")?.text ?? "", /network/);
});
