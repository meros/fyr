// V0.error-voice: a provider, CLI or deploy failure is one line in Fyr's voice, read from its class; the provider's
// own text is behind Details; and the run end the live status line already says is not said twice.
import { test } from "node:test";
import assert from "node:assert/strict";
import { failureDetails, failureLine, isProviderWait, liveWaitRunKey, overloadWhat } from "../src/features/thread/failure-words.ts";
import { failedWhy } from "../src/features/inbox/rows.ts";
import type { Thread } from "../src/state/types/thread.ts";

test("each class reads as what happened and what is next", () => {
  const cases: [string, string, string][] = [
    ["api", "API Error: 400 {\"type\":\"invalid_request_error\"}", "The provider returned an error · Retry to go on"],
    ["auth", "Invalid API key · Please run /login", "The provider refused the sign-in · sign in on the host, then Retry"],
    ["mcp", "MCP server fyr failed to start", "A tool server failed to start · check its setup, then Retry"],
    ["process", "exit status 137", "The agent stopped unexpectedly · Retry to go on"],
    ["restart", "the host restarted", "Fyr restarted during the run · Retry to go on"],
    ["error", "something odd", "The run failed · Retry to go on"],
    ["quota", "Individual quota reached. Please upgrade your subscription to increase your limits.", "Out of quota · the run stopped"],
    ["overloaded", "API Error: 529 Overloaded. This is a server-side issue, usually temporary", "The provider is overloaded · the run stopped"],
  ];
  for (const [cls, message, line] of cases) {
    assert.equal(failureLine({ class: cls, message }), line, cls);
    // Never the provider's words in the line, never "Oops", never a raw class name in parentheses.
    assert.ok(!line.includes(message) && !/oops|\(\w+\)/i.test(line), `${cls}: ${line}`);
    assert.equal(failureDetails({ class: cls, message }), message, `${cls}: the raw text is behind Details`);
  }
});

test("a passing provider failure is named by its status, as the host does", () => {
  assert.equal(overloadWhat("API Error: 529 Overloaded."), "The provider is overloaded");
  assert.equal(overloadWhat("API Error: 429 Too Many Requests"), "The provider is limiting requests");
  assert.equal(overloadWhat("API Error: Connection error."), "Fyr cannot reach the provider");
  assert.equal(overloadWhat("API Error: 503 Service unavailable"), "The provider is having trouble");
  assert.ok(isProviderWait("quota") && isProviderWait("overloaded") && !isProviderWait("api") && !isProviderWait(undefined));
});

test("Details is empty when the raw text says nothing more", () => {
  assert.equal(failureDetails({ class: "api", message: "" }), "");
  assert.equal(failureDetails({ class: "api", message: "The provider returned an error" }), "");
});

const thread = (o: Partial<Thread>) => ({ running: false, attention: { state: "waiting", section: "working", reason: "The provider is overloaded · retrying at 18:20 (2 of 7)" }, failure: { class: "overloaded", message: "API Error: 529 Overloaded." }, ...o }) as Thread;
const run = (key: string, cls: string | null) => ({ kind: "run", key, failure: cls ? { class: cls, message: "x" } : null });

test("one fact, one line: the newest run end of a live provider wait is the status line's", () => {
  const items = [{ kind: "user", key: "u1" }, run("r1", "overloaded"), { kind: "assistant", key: "a1" }, run("r2", "overloaded")];
  assert.equal(liveWaitRunKey(items, thread({})), "r2", "the newest run end goes; the status line says it");
  assert.equal(liveWaitRunKey(items, thread({ running: true })), null, "a retry that runs: the run end is history");
  assert.equal(liveWaitRunKey(items, thread({ attention: { state: "failed", section: "needs" } })), null, "a failure that is the owner's stays");
  assert.equal(liveWaitRunKey([...items, { kind: "user", key: "u2" }], thread({})), null, "the owner wrote after it");
  assert.equal(liveWaitRunKey([run("r1", "api")], thread({})), null, "another class: not the wait");
  assert.equal(liveWaitRunKey(items, undefined), null);
});

test("a failed row says what happened, not the provider's words", () => {
  const failed = (reason: string, message: string, cls = "api") => ({ attention: { state: "failed", section: "needs", reason }, failure: { class: cls, message } }) as Thread;
  assert.equal(failedWhy(failed("API Error: 400 bad request", "API Error: 400 bad request")), "The provider returned an error");
  assert.equal(failedWhy(failed("", "exit status 1", "process")), "The agent stopped unexpectedly");
  assert.equal(failedWhy(failed("Still out of quota after 3 tries · resets 20:39", "Individual quota reached.", "quota")), "Still out of quota after 3 tries · resets 20:39", "the host's own words stay");
});
