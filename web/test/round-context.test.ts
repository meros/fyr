// V0.round-question-context: screenshots, HTML previews and the agent's message for a question card in the Round.
import { test } from "node:test";
import assert from "node:assert/strict";
import { askContext, earlierPreviewsLabel, groupContextItems } from "../src/features/round/round-context.ts";
import { assistantText, ev, toolResult, toolUse } from "../src/mock/mock-events.ts";
import type { FyrEvent } from "../src/state/types/events.ts";

let seq = 0;
const t0 = Date.UTC(2026, 11, 28, 17, 0);
const mk = (type: string, data: unknown): FyrEvent => ev(++seq, t0 + seq * 1000, "t1", type, data);
const dec = (id: string, question = "Which layout?") => ({ id, kind: "ask" as const, questions: [{ question, options: [{ label: "A" }, { label: "B" }] }] });

test("V0.round-question-context: extracts previews and outcome message from the asking run, dropping process narration", () => {
  seq = 0;
  const d = dec("d1");
  const events: FyrEvent[] = [
    mk("user", { text: "Compare two layouts" }),
    mk("run.started", {}),
    mk("msg", assistantText("Let me capture both screenshots first.")),
    mk("msg", toolUse("s1", "mcp__fyr__show", { url: "http://localhost:3000/a" })),
    mk("preview", { kind: "image", attachmentId: "att_a", title: "Option A", caption: "Sidebar open", width: 1280, height: 800 }),
    mk("msg", toolResult("s1")),
    mk("msg", assistantText("Now option B.")),
    mk("msg", toolUse("s2", "mcp__fyr__show", { url: "http://localhost:3000/b" })),
    mk("preview", { kind: "image", attachmentId: "att_b", title: "Option B", caption: "Sidebar collapsed", width: 1280, height: 800 }),
    mk("msg", toolResult("s2")),
    mk("msg", assistantText("Option A keeps the list visible; Option B gives the card full width.")),
    mk("msg", toolUse("a1", "mcp__fyr__ask", { questions: d.questions })),
    mk("decision.opened", { decision: d }),
    mk("msg", toolResult("a1")),
    mk("msg", assistantText("Waiting for your pick.")),
    mk("run.ended", { durationMs: 5000 }),
  ];

  const ctx = askContext(events, d);
  assert.deepEqual(
    ctx.items.map((x) => (x.kind === "preview" ? `preview:${x.card.attachmentId}` : `msg:${x.text}`)),
    [
      "preview:att_a",
      "preview:att_b",
      "msg:Option A keeps the list visible; Option B gives the card full width.",
      "msg:Waiting for your pick.",
    ],
  );
  assert.equal(ctx.previews.length, 2);
  assert.equal(ctx.earlierPreviews.length, 0);

  const grouped = groupContextItems(ctx.items);
  assert.equal(grouped.length, 3);
  assert.equal(grouped[0].kind, "images");
  if (grouped[0].kind === "images") assert.deepEqual(grouped[0].cards.map((c) => c.attachmentId), ["att_a", "att_b"]);
  assert.equal(grouped[1].kind, "assistant");
  assert.equal(grouped[2].kind, "assistant");
});

test("V0.round-question-context: captures previews and messages emitted right after an async ask in the same run", () => {
  seq = 0;
  const d = dec("d_async");
  const events: FyrEvent[] = [
    mk("user", { text: "Show the chart and ask" }),
    mk("run.started", {}),
    mk("msg", toolUse("a1", "mcp__fyr__ask", { questions: d.questions })),
    mk("decision.opened", { decision: d }),
    mk("preview", { kind: "html", attachmentId: "att_chart", title: "Latency chart", caption: "", width: 640, height: 320 }),
    mk("msg", assistantText("The p95 doubles above 4 workers in the chart.")),
    mk("run.ended", { durationMs: 3000 }),
  ];

  const ctx = askContext(events, d);
  assert.deepEqual(
    ctx.items.map((x) => x.kind),
    ["preview", "assistant"],
  );
  assert.equal(ctx.previews[0].kind, "html");
  // HTML previews never merge into an image grid.
  const grouped = groupContextItems(ctx.items);
  assert.deepEqual(grouped.map((g) => g.kind), ["preview", "assistant"]);
});

test("V0.round-question-context: scopes open items to after the owner's last message or answered question, keeping earlier previews folded", () => {
  seq = 0;
  const d1 = dec("d1", "First question?");
  const d2 = dec("d2", "Second question?");
  const events: FyrEvent[] = [
    mk("user", { text: "Turn 1" }),
    mk("run.started", {}),
    mk("preview", { kind: "image", attachmentId: "att_old1", title: "Old 1", caption: "" }),
    mk("preview", { kind: "image", attachmentId: "att_old2", title: "Old 2", caption: "" }),
    mk("msg", assistantText("Old explanation.")),
    mk("decision.opened", { decision: d1 }),
    mk("run.ended", {}),
    mk("decision.closed", { id: "d1", asked: true, answer: "First question? → A" }),
    mk("run.started", {}),
    mk("preview", { kind: "image", attachmentId: "att_new", title: "New shot", caption: "" }),
    mk("msg", assistantText("Updated after your first answer.")),
    mk("decision.opened", { decision: d2 }),
    mk("run.ended", {}),
  ];

  const ctx = askContext(events, d2);
  assert.deepEqual(ctx.previews.map((p) => p.attachmentId), ["att_new"]);
  assert.deepEqual(
    ctx.items.filter((x) => x.kind === "assistant").map((x) => x.text),
    ["Updated after your first answer."],
  );
  assert.deepEqual(ctx.earlierPreviews.map((p) => p.attachmentId), ["att_old2", "att_old1"], "newest first");
  assert.equal(earlierPreviewsLabel(ctx.earlierPreviews.length), "2 earlier previews in this thread");
  assert.equal(earlierPreviewsLabel(1), "1 earlier preview in this thread");
});

test("V0.round-question-context: mid-run tool approval and Fyr notices do not cut off previews from the same turn", () => {
  seq = 0;
  const d = dec("d_after_appr");
  const events: FyrEvent[] = [
    mk("user", { text: "Build and check" }),
    mk("run.started", {}),
    mk("preview", { kind: "image", attachmentId: "att_shot", title: "Before approval", caption: "" }),
    mk("decision.opened", { decision: { id: "d_tool", kind: "approval", tool: "Bash" } }),
    mk("decision.closed", { id: "d_tool", answer: "Approved" }),
    mk("user", { text: "[Fyr] Heavy job admitted." }),
    mk("msg", assistantText("The screenshot above shows the current header.")),
    mk("decision.opened", { decision: d }),
  ];

  const ctx = askContext(events, d);
  assert.deepEqual(ctx.previews.map((p) => p.attachmentId), ["att_shot"]);
  assert.equal(ctx.earlierPreviews.length, 0);
  assert.equal(ctx.items.length, 2);
});

test("V0.round-question-context: deduplicates an assistant message identical to the sole question and omits quiet turns", () => {
  seq = 0;
  const d = dec("d_dup", "Should we keep the sidebar?");
  const events: FyrEvent[] = [
    mk("user", { text: "Check sidebar" }),
    mk("run.started", {}),
    mk("view.forced", {}),
    mk("msg", assistantText("Updated the live view.")),
    mk("run.ended", {}),
    mk("run.started", {}),
    mk("msg", assistantText("Should we keep the sidebar?")),
    mk("decision.opened", { decision: d }),
    mk("run.ended", {}),
  ];

  const ctx = askContext(events, d);
  assert.deepEqual(ctx.items, []);
});

test("V0.round-question-context: handover/retry between show and ask keeps the preview and the asking run's message", () => {
  seq = 0;
  const d = dec("d_ho");
  const events: FyrEvent[] = [
    mk("user", { text: "Compare options" }),
    mk("run.started", {}),
    mk("preview", { kind: "image", attachmentId: "att_before_ho", title: "Mockup", caption: "" }),
    mk("msg", assistantText("Run 1 stopped on quota.")),
    mk("run.ended", { failure: { class: "quota", message: "out" } }),
    mk("handover", { from: "a", to: "b", rung: "manual" }),
    mk("run.started", {}),
    mk("msg", assistantText("Picking up from the mockup above.")),
    mk("decision.opened", { decision: d }),
    mk("run.ended", {}),
  ];

  const ctx = askContext(events, d);
  assert.deepEqual(ctx.previews.map((p) => p.attachmentId), ["att_before_ho"]);
  assert.deepEqual(
    ctx.items.filter((x) => x.kind === "assistant").map((x) => x.text),
    ["Picking up from the mockup above."],
  );
});
