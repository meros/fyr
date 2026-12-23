// SPEC 0.5 V0.41: pacing. The outcome reads at full weight; the work folds into one line per stretch.
import { test } from "node:test";
import assert from "node:assert/strict";
import { buildConversation, entryOf, pace, roles, liveRun, type Entry } from "../src/features/thread/conversation.ts";

let seq = 0;
const ev = (type: string, data: unknown, sec?: number) => {
  seq++;
  return { seq, at: new Date(1_700_000_000_000 + (sec ?? seq) * 1000).toISOString(), subject: "t", type, data };
};
const text = (t: string) => ev("msg", { type: "assistant", parent_tool_use_id: null, message: { content: [{ type: "text", text: t }] } });
const toolUse = (id: string, name = "Bash", input: unknown = { command: "yarn test", description: "Run the tests" }) => ev("msg", { type: "assistant", parent_tool_use_id: null, message: { content: [{ type: "tool_use", id, name, input }] } });
const result = (id: string, isError = false) => ev("msg", { type: "user", parent_tool_use_id: null, message: { content: [{ type: "tool_result", tool_use_id: id, content: "ok", is_error: isError }] } });

/** "fold" or "<role>:<kind>[:text]" for each entry. */
function shape(entries: Entry[]): string[] {
  return entries.map((e) => (e.kind === "fold" ? `fold(${e.items.map((i) => i.kind).join(",")})` : `${e.role}:${e.item.kind}${e.item.kind === "assistant" ? `:${e.item.text}` : ""}`));
}

test("a finished run: the last message is the outcome; the earlier ones fold with the work, and the fold says the time (V0.runs-fold)", () => {
  const items = buildConversation([
    ev("user", { text: "Fix it" }),
    ev("run.started", {}),
    text("I'll look before I touch anything."),
    toolUse("a"),
    result("a"),
    text("Test first, then the code:"),
    toolUse("b", "Read", { file_path: "/x/a.ts" }),
    result("b"),
    toolUse("c", "Edit", { file_path: "/x/a.ts", old_string: "a", new_string: "b" }),
    result("c"),
    text("160 tests pass and the typecheck is clean."),
    ev("run.ended", { durationMs: 12_000 }),
  ]);
  assert.deepEqual(shape(pace(items)), [
    "outcome:user",
    "fold(assistant,tools,assistant,tools)",
    "outcome:assistant:160 tests pass and the typecheck is clean.",
  ]);
  const fold = pace(items)[1] as Extract<Entry, { kind: "fold" }>;
  assert.equal(fold.text, "Worked 12 s · 2 messages · ran the tests · read 1 file · edited 1 file");
  assert.equal(fold.durationMs, null, "the time is said once");
});

test("an earlier message folds with the steps after it", () => {
  const items = buildConversation([
    ev("run.started", {}),
    text("Test first."),
    toolUse("a"),
    result("a"),
    ev("effect.result", { action: "x", ok: true, text: "Done" }),
    toolUse("b", "Read", { file_path: "/x/a.ts" }),
    result("b"),
    toolUse("c", "Edit", { file_path: "/x/a.ts", old_string: "a", new_string: "b" }),
    result("c"),
    text("160 tests pass."),
    ev("run.ended", { durationMs: 12_000 }),
  ]);
  assert.deepEqual(shape(pace(items)), ["fold(assistant,tools,effect,tools)", "outcome:assistant:160 tests pass."]);
  const fold = pace(items).find((e) => e.kind === "fold") as Extract<Entry, { kind: "fold" }>;
  assert.equal(fold.text, "Worked 12 s · 1 message · ran the tests · read 1 file · edited 1 file");
  assert.equal(fold.steps, 5);
  assert.equal(fold.failed, 0);
});

test("failures are outcomes; a successful effect and an answer are steps", () => {
  const items = buildConversation([
    ev("run.started", {}),
    toolUse("a"),
    result("a", true),
    ev("task", { kind: "ended", id: "k", description: "Bisect", status: "failed", summary: "no browser" }),
    ev("decision.closed", { answer: "Approve" }),
    ev("effect.result", { action: "deploy", ok: true, text: "Fyr now runs build 1" }),
    ev("effect.result", { action: "deploy", ok: false, text: "Deploy failed" }),
    ev("run.ended", { failure: { class: "api", message: "overloaded" } }),
  ]);
  assert.deepEqual(roles(items), ["process", "outcome", "process", "process", "outcome", "outcome"]);
  // a failed call keeps its mark on the line; a stretch of system lines only stays as it is
  assert.deepEqual(shape(pace(items)), ["process:tools", "outcome:task", "process:answer", "process:effect", "outcome:effect", "outcome:run"]);
});

test("while the run goes on, the newest message reads as the outcome and the steps after it stay open", () => {
  const evs = [
    ev("user", { text: "Go" }),
    ev("run.started", {}),
    text("A new deploy went live; not mine."),
    toolUse("a"),
    result("a"),
    text("Test first:"),
    toolUse("b"),
    result("b"),
    text("160 tests pass. I'll check the layout."),
    toolUse("c", "Bash", { command: "make shots", description: "Take the screenshots" }),
    ev("effect.result", { action: "x", ok: true, text: "Done" }),
  ];
  const items = buildConversation(evs);
  assert.equal(liveRun(items), 1);
  assert.deepEqual(shape(pace(items)), [
    "outcome:user",
    "fold(assistant,tools,assistant,tools)",
    "outcome:assistant:160 tests pass. I'll check the layout.",
    "process:tools",
    "process:effect",
  ]);
  // once a newer message arrives, the one before folds too
  const later = pace(buildConversation([...evs, result("c"), text("The layout holds at 700 px."), ev("run.ended", {})]));
  assert.deepEqual(shape(later), [
    "outcome:user",
    "fold(assistant,tools,assistant,tools,assistant,tools,effect)",
    "outcome:assistant:The layout holds at 700 px.",
    "end:run",
  ]);
});

test("the owner's message in the middle of a run splits the steps and closes the answer before it; one step alone is not folded", () => {
  const items = buildConversation([
    ev("run.started", {}),
    text("Checking the repo."),
    toolUse("a"),
    result("a"),
    ev("user", { text: "Also make the panel hideable" }),
    toolUse("b"),
    result("b"),
    text("Done: the panel hides with \\."),
    ev("run.ended", {}),
  ]);
  // V0.midrun-answer: the agent's last text before the message it read is an outcome too
  assert.deepEqual(shape(pace(items)), ["outcome:assistant:Checking the repo.", "process:tools", "outcome:user", "process:tools", "outcome:assistant:Done: the panel hides with \\.", "end:run"]);
});

test("events without run markers: the last message before the owner's next one is the outcome", () => {
  const items = buildConversation([ev("user", { text: "a" }), text("one"), toolUse("a"), result("a"), text("two"), ev("user", { text: "b" }), text("three")]);
  assert.deepEqual(roles(items), ["outcome", "process", "process", "outcome", "outcome", "outcome"]);
  assert.equal(liveRun(items), undefined);
});

test("with tool details on, nothing folds", () => {
  const items = buildConversation([ev("run.started", {}), toolUse("a"), result("a"), ev("effect.result", { action: "x", ok: true, text: "Done" }), toolUse("b"), result("b"), text("two"), ev("run.ended", {})], { details: true });
  assert.ok(!pace(items, { details: true }).some((e) => e.kind === "fold"));
  assert.ok(pace(items).some((e) => e.kind === "fold"));
});

test("subagents in a folded line are named as subagents", () => {
  const items = buildConversation([ev("run.started", {}), toolUse("a", "Task", { description: "explore" }), toolUse("b", "Task", { description: "explore" }), result("a"), result("b"), ev("effect.result", { action: "x", ok: true, text: "Done" }), text("Found it."), ev("run.ended", {})]);
  const fold = pace(items).find((e) => e.kind === "fold") as Extract<Entry, { kind: "fold" }>;
  assert.equal(fold.text, "Started 2 subagents");
});

// V0.midrun-answer: an answer the owner's mid-run message closed is not folded away.
const reported = (state: string) => [
  ev("user", { text: "Price a parallel coding workstation" }),
  ev("run.started", {}),
  text("A: the priced comparison table."),
  ev("user", { text: "Compare with on demand cloud runner prices", id: "m1" }),
  toolUse("a", "mcp__fyr__offer_action", { label: "x" }),
  ev("message.state", { id: "m1", state }),
  result("a"),
  text("Looking up the cloud prices."),
  toolUse("b"),
  result("b"),
  toolUse("c"),
  result("c"),
  toolUse("d"),
  result("d"),
  text("B: the cloud comparison."),
  ev("run.ended", {}),
];

test("the reported run: the answer before the owner's mid-run message and the last answer are both outcomes", () => {
  const items = buildConversation(reported("read"));
  assert.deepEqual(shape(pace(items)), [
    "outcome:user",
    "outcome:assistant:A: the priced comparison table.",
    "process:tools",
    "outcome:user",
    "fold(assistant,tools)",
    "outcome:assistant:B: the cloud comparison.",
    "end:run",
  ]);
});

test("a mid-run message the agent never read closes no answer", () => {
  for (const state of ["cancelled", "lost"]) {
    const items = buildConversation(reported(state));
    const rs = roles(items);
    const a = items.findIndex((it) => it.kind === "assistant" && it.text.startsWith("A:"));
    assert.equal(rs[a], "process", state);
  }
});

test("a text in an earlier run is not closed by a message read in a later one", () => {
  const items = buildConversation([
    ev("run.started", {}),
    text("one"),
    toolUse("a"),
    result("a"),
    text("two"),
    ev("run.ended", {}),
    ev("run.started", {}),
    toolUse("b"),
    result("b"),
    ev("user", { text: "and?", id: "m2" }),
    ev("message.state", { id: "m2", state: "read" }),
    text("three"),
    ev("run.ended", {}),
  ]);
  assert.deepEqual(shape(pace(items)), ["fold(assistant,tools)", "outcome:assistant:two", "end:run", "process:tools", "outcome:user", "outcome:assistant:three", "end:run"]);
});

test("messages alone fold too (V0.runs-fold)", () => {
  const items = buildConversation([ev("run.started", {}), text("one"), text("two"), text("three"), ev("run.ended", {})]);
  assert.deepEqual(shape(pace(items)), ["fold(assistant,assistant)", "outcome:assistant:three", "end:run"]);
  const fold = pace(items)[0] as Extract<Entry, { kind: "fold" }>;
  assert.equal(fold.text, "2 messages");
});

// V0.ask-closes-answer: the text the agent wrote before it asked the owner something is not folded away.
test("the reported run: the explanation before a question card and the closing line are both outcomes", () => {
  const items = buildConversation([
    ev("user", { text: "Go on" }),
    ev("run.started", {}),
    toolUse("a"),
    result("a"),
    text("## How a call is stored today\n\n| Value | What it says |\n|---|---|\n| No answer | how the call went |"),
    toolUse("q", "mcp__fyr__ask", { questions: [{ question: "Change the data model too?" }] }),
    result("q"),
    text("I'll wait for your answer."),
    ev("run.ended", {}),
  ]);
  assert.deepEqual(shape(pace(items)), [
    "outcome:user",
    "process:tools",
    "outcome:assistant:## How a call is stored today\n\n| Value | What it says |\n|---|---|\n| No answer | how the call went |",
    "outcome:assistant:I'll wait for your answer.",
    "end:run",
  ]);
});

test("AskUserQuestion and a Run card request close the text before them too; narration between stays quiet", () => {
  for (const name of ["AskUserQuestion", "mcp__fyr__run_request"]) {
    const items = buildConversation([
      ev("run.started", {}),
      text("Looking."),
      toolUse("a"),
      result("a"),
      text("Here is what I found."),
      toolUse("q", name, {}),
      result("q"),
      text("Next I check the logs."),
      toolUse("b"),
      result("b"),
      text("Done."),
      ev("run.ended", {}),
    ]);
    const rs = roles(items);
    const said = items.map((it, i) => (it.kind === "assistant" ? `${rs[i]}:${it.text}` : "")).filter(Boolean);
    assert.deepEqual(said, ["process:Looking.", "outcome:Here is what I found.", "process:Next I check the logs.", "outcome:Done."], name);
  }
});

test("a question in a later run does not close a text from an earlier run", () => {
  const items = buildConversation([
    ev("run.started", {}),
    text("First."),
    toolUse("a"),
    result("a"),
    text("Earlier answer."),
    ev("run.ended", {}),
    ev("run.started", {}),
    toolUse("q", "mcp__fyr__ask", {}),
    result("q"),
    ev("run.ended", {}),
  ]);
  const rs = roles(items);
  assert.deepEqual(
    items.map((it, i) => (it.kind === "assistant" ? `${rs[i]}:${it.text}` : "")).filter(Boolean),
    ["process:First.", "outcome:Earlier answer."],
  );
});

// V0.runs-fold
const longRun = (end: object | null) => [
  ev("run.started", {}),
  text("First I look."),
  toolUse("a"),
  result("a"),
  text("Now I fix it."),
  toolUse("b"),
  result("b"),
  text("It works."),
  ...(end ? [ev("run.ended", end)] : []),
];

test("the fold loses nothing: every item is drawn once, folded or not", () => {
  for (const end of [null, {}, { durationMs: 60_000 }, { interrupted: true, durationMs: 60_000 }]) {
    const items = buildConversation(longRun(end));
    const drawn = pace(items).flatMap((e) => (e.kind === "fold" ? e.items : [e.item])).map((i) => i.key);
    const want = items.filter((i) => i.kind !== "run" || !(end && "durationMs" in end && !("interrupted" in end))).map((i) => i.key);
    assert.deepEqual(drawn, want);
  }
});

test("a run that was stopped keeps its own end line", () => {
  assert.deepEqual(shape(pace(buildConversation(longRun({ interrupted: true, durationMs: 60_000 })))), ["fold(assistant,tools,assistant,tools)", "outcome:assistant:It works.", "end:run"]);
});

test("a message the owner may be reading does not fold; a jump finds the fold that holds a message", () => {
  const items = buildConversation(longRun({ durationMs: 60_000 }));
  const second = items.find((i) => i.kind === "assistant" && i.text === "Now I fix it.")!;
  assert.deepEqual(shape(pace(items, { keep: new Set([second.key]) })), ["fold(assistant,tools)", "process:assistant:Now I fix it.", "process:tools", "outcome:assistant:It works."]);
  const holder = entryOf(pace(items), second.key);
  assert.equal(holder?.kind, "fold");
});

test("a message of another thread, read during a run, folds; one that starts a run stays", () => {
  const items = buildConversation([
    ev("user", { text: "Take this over", from: "t_other" }),
    ev("run.started", {}),
    toolUse("a"),
    result("a"),
    ev("user", { text: "Main moved", from: "t_other", id: "m9" }),
    ev("message.state", { id: "m9", state: "read" }),
    toolUse("b"),
    result("b"),
    text("Done."),
    ev("run.ended", {}),
  ]);
  const p = pace(items);
  assert.deepEqual(shape(p), ["outcome:user", "fold(tools,user,tools)", "outcome:assistant:Done.", "end:run"]);
  assert.match((p[1] as Extract<Entry, { kind: "fold" }>).text, /^1 from another thread · /);
});
