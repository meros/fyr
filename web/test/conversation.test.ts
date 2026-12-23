import { test } from "node:test";
import assert from "node:assert/strict";
import { agentPrompt, buildConversation, findCall, summarizeInput, toolRows } from "../src/features/thread/conversation.ts";
import { renderMarkdown } from "../src/features/thread/markdown.ts";

let seq = 0;
const ev = (type: string, data: unknown) => ({ seq: ++seq, at: new Date(1_700_000_000_000 + seq * 1000).toISOString(), subject: "t", type, data });
const msg = (type: string, content: unknown[], parent: string | null = null) => ev("msg", { type, parent_tool_use_id: parent, message: { content } });

test("tool calls group, subagent messages fold under their Task, errors and run ends show", () => {
  const items = buildConversation([
    ev("user", { text: "hi", images: 2 }),
    msg("assistant", [{ type: "text", text: "Looking" }]),
    msg("assistant", [{ type: "tool_use", id: "t1", name: "Bash", input: { command: "yarn test" } }]),
    msg("user", [{ type: "tool_result", tool_use_id: "t1", is_error: true }]),
    msg("assistant", [{ type: "tool_use", id: "t2", name: "Task", input: { description: "explore" } }]),
    msg("assistant", [{ type: "tool_use", id: "s1", name: "Read", input: { file_path: "a.ts" } }], "t2"),
    msg("user", [{ type: "tool_result", tool_use_id: "s1" }], "t2"),
    msg("assistant", [{ type: "text", text: "found it" }], "t2"),
    msg("user", [{ type: "tool_result", tool_use_id: "t2" }]),
    ev("run.ended", { failure: { class: "api", message: "overloaded" }, interrupted: false }),
    ev("effect.result", { action: "cache.clear", ok: true, text: "Cleared" }),
    ev("something.new", {}),
  ]);
  assert.deepEqual(items.map((i) => i.kind), ["user", "assistant", "tools", "run", "effect"]);
  const user = items[0] as Extract<(typeof items)[0], { kind: "user" }>;
  assert.equal(user.images, 2);
  const tools = items[2] as Extract<(typeof items)[0], { kind: "tools" }>;
  assert.equal(tools.calls.length, 2);
  assert.equal(tools.calls[0].isError, true);
  assert.equal(tools.calls[0].summary, "yarn test");
  assert.equal(tools.calls[1].subMessages, 3);
  const steps = tools.calls[1].sub;
  assert.equal(steps[0].kind === "calls" && steps[0].calls[0].summary, "a.ts");
  assert.equal(steps[0].kind === "calls" && steps[0].calls[0].done, true);
});

test("a subagent's timeline keeps its texts and tool calls in order, and its prompt", () => {
  const items = buildConversation([
    msg("assistant", [{ type: "tool_use", id: "a1", name: "Agent", input: { description: "check", prompt: "  Run echo one and echo two.  " } }]),
    msg("assistant", [{ type: "text", text: "Starting." }], "a1"),
    msg("assistant", [{ type: "tool_use", id: "b1", name: "Bash", input: { command: "echo one" } }], "a1"),
    msg("user", [{ type: "tool_result", tool_use_id: "b1" }], "a1"),
    msg("assistant", [{ type: "tool_use", id: "b2", name: "Bash", input: { command: "echo two" } }], "a1"),
    msg("user", [{ type: "tool_result", tool_use_id: "b2" }], "a1"),
    msg("assistant", [{ type: "thinking", thinking: "hidden" }], "a1"),
    msg("assistant", [{ type: "text", text: "Both printed." }], "a1"),
    msg("assistant", [{ type: "tool_use", id: "b3", name: "Read", input: { file_path: "x.ts" } }], "a1"),
    msg("assistant", [{ type: "text", text: "Done: one, two." }], "a1"),
    msg("user", [{ type: "tool_result", tool_use_id: "a1", content: "Done: one, two." }]),
  ]);
  const agent = (items[0] as Extract<(typeof items)[0], { kind: "tools" }>).calls[0];
  assert.equal(agentPrompt(agent), "Run echo one and echo two.");
  assert.deepEqual(
    agent.sub.map((s) => (s.kind === "text" ? `text:${s.text}` : `calls:${s.calls.map((c) => c.summary).join(",")}`)),
    ["text:Starting.", "calls:echo one,echo two", "text:Both printed.", "calls:x.ts", "text:Done: one, two."],
  );
  assert.equal(agentPrompt({ ...agent, input: { description: "x" } }), "");
  // the agents strip finds the Agent call, and a call inside its timeline, by id
  assert.equal(findCall(items, "a1"), agent);
  assert.equal(findCall(items, "b2")?.summary, "echo two");
  assert.equal(findCall(items, "nope"), undefined);
});

test("markdown escapes raw HTML and unsafe links", () => {
  const html = renderMarkdown("<script>x</script>\n\nSee [a](javascript:alert) and <b>b</b> and [b](https://ok.example)");
  assert.ok(!html.includes("<script>"));
  assert.ok(html.includes("&lt;script&gt;"));
  assert.ok(!html.includes("javascript:"));
  assert.ok(html.includes('href="https://ok.example"'));
  assert.ok(html.includes("&lt;b&gt;b&lt;/b&gt;"), "inline HTML escaped");
});

test("consecutive Task calls fold into one subagents row; Edit shows a diff stat", () => {
  const call = (id: string, name: string) => ({ id, name, summary: "", label: name, description: "", input: {}, output: "", isError: false, done: true, startedAt: 0, durationMs: 1, subMessages: 0, sub: [] });
  const rows = toolRows([call("1", "Read"), call("2", "Task"), call("3", "Task"), call("4", "Agent"), call("5", "Bash"), call("6", "Task")]);
  assert.deepEqual(rows.map((r) => (r.kind === "agents" ? `agents:${r.calls.length}` : r.call.name)), ["Read", "agents:3", "Bash", "agents:1"]);
  assert.equal(summarizeInput("Edit", { file_path: "a.ts", old_string: "x\ny", new_string: "z" }), "a.ts +1 −2");
});

test("a user event's attachments become chips", () => {
  const items = buildConversation([
    { seq: 1, at: "2026-11-14T09:00:00Z", subject: "t", type: "user", data: { text: "", attachments: [{ id: "a1", name: "x.png", mediaType: "image/png", size: 10 }, { bad: true }] } },
  ]);
  assert.equal(items[0].kind, "user");
  assert.deepEqual((items[0] as any).attachments, [{ id: "a1", name: "x.png", mediaType: "image/png", size: 10 }]);
});

// SPEC V0.133: a tool call the agent CLI refused without asking Fyr shows as
// one failed line that says it was not the owner; the same item on desktop
// and phone (the conversation is one component).
test("a CLI refusal shows as a line that names the tool and says it was not the owner", () => {
  const items = buildConversation([
    msg("assistant", [{ type: "tool_use", id: "r1", name: "Bash", input: { command: "cat build.output" } }]),
    msg("user", [{ type: "tool_result", tool_use_id: "r1", is_error: true, content: "The user doesn't want to take this action right now." }]),
    ev("tool.refused", { tool: "Bash", toolUseId: "r1", why: "Fyr had closed the agent's input, so the CLI could not ask for permission and refused this tool call; not the owner." }),
  ]);
  const line = items.find((i) => i.kind === "effect") as Extract<(typeof items)[0], { kind: "effect" }>;
  assert.ok(line, "no line for the refusal");
  assert.equal(line.ok, false);
  assert.equal(line.action, "refused");
  assert.match(line.line, /^Bash was refused without asking you/);
  assert.match(line.text, /not the owner/);
});

// SPEC V0.143: the agent stopping to respond and Fyr's restart each show as one line in the conversation, the
// restart naming the background tasks that ended with the process.
test("an unresponsive agent and its restart show as lines", () => {
  const items = buildConversation([
    ev("agent.unresponsive", { since: "2026-11-17T07:58:42Z", reason: "it did not take a message within 1 min" }),
    ev("agent.restarted", { why: "the owner pressed Restart", tasks: ["Run Cloud SQL proxy to the clone"] }),
  ]);
  const lines = items.filter((i) => i.kind === "effect") as Extract<(typeof items)[0], { kind: "effect" }>[];
  assert.equal(lines.length, 2);
  assert.equal(lines[0].ok, false);
  assert.match(lines[0].line, /^The agent stopped responding: it did not take a message/);
  assert.equal(lines[1].ok, true);
  assert.match(lines[1].line, /^Agent restarted; ended Run Cloud SQL proxy to the clone/);
  assert.match(lines[1].text, /unread messages go to the new process/);
});
