// V0.message-links-threads: thread id recognition, host-aware resolution, humanizeThreads, markdown marking, and approval fields.
import { describe, test } from "node:test";
import assert from "node:assert/strict";
import { humanizeThreads, resolveThreadLink, splitThreadRefs, threadHref, threadRef, threadUrl, threadUrlRef } from "../src/features/thread/threadlinks.ts";
import { renderMarkdown, setMarkdownOrigin } from "../src/features/thread/markdown.ts";
import { describeApproval } from "../src/features/thread/approvals.ts";
import { callLabel } from "../src/features/thread/conversation/tools.ts";
import { hid } from "./helpers.ts";

const HA = hid("F7QK-2M9X-AB34-CD56");
const HB = hid("B9LM-4K1Z-EF78-GH90");

describe("threadlinks", () => {
  test("V0.message-links-threads: threadRef recognizes bare and qualified thread ids only", () => {
    for (const ok of [
      "t_52bd1a870500fe40",
      "t_1",
      "t_mapperf",
      "t_ho_a1b2c3",
      "F7QK-2M9X-AB34-CD56/t_52bd1a870500fe40",
      "host-a/t_1",
      " t_52bd1a870500fe40 ",
    ]) {
      assert.equal(threadRef(ok), ok.trim(), ok);
    }
    for (const no of [
      "",
      "t_",
      "t_abc-",
      "t_abc_",
      "foo_t_1",
      "a/b/t_1",
      "web/src/t_1.ts",
      "t_1.ts",
      "https://example.com/?open=t_1",
      "t_1 extra",
    ]) {
      assert.equal(threadRef(no), null, no);
    }
  });

  test("V0.message-links-threads: threadUrlRef extracts same-origin and relative thread URLs", () => {
    const origin = "https://fyr.example";
    assert.equal(threadUrlRef("/?open=t_52bd1a870500fe40", origin), "t_52bd1a870500fe40");
    assert.equal(threadUrlRef("?open=t_52bd1a870500fe40&tab=changes", origin), "t_52bd1a870500fe40");
    assert.equal(threadUrlRef("https://fyr.example/?open=F7QK-2M9X%2Ft_52bd1a870500fe40", origin), "F7QK-2M9X/t_52bd1a870500fe40");
    assert.equal(threadUrlRef("https://other.example/?open=t_52bd1a870500fe40", origin), null, "different origin stays external");
    assert.equal(threadUrlRef("https://fyr.example/docs?open=t_52bd1a870500fe40", origin), null, "non-root path");
    assert.equal(threadUrlRef("https://fyr.example/?open=not_a_thread", origin), null);
    assert.equal(threadHref("t_52bd1a870500fe40", origin), "t_52bd1a870500fe40");
    assert.equal(threadHref("F7QK-2M9X%2Ft_52bd1a870500fe40", origin), "F7QK-2M9X/t_52bd1a870500fe40");
  });

  test("V0.message-links-threads: splitThreadRefs respects word boundaries in prose", () => {
    const parts = splitThreadRefs("See (t_52bd1a870500fe40), t_1's PR, and F7QK-2M9X-AB34-CD56/t_2. Ignore foo_t_3, src/t_4.ts, t_5.title, id=t_6.");
    const refs = parts.filter((p) => p.kind === "thread").map((p) => p.raw);
    assert.deepEqual(refs, ["t_52bd1a870500fe40", "t_1", "F7QK-2M9X-AB34-CD56/t_2"]);
  });

  test("V0.message-links-threads: resolveThreadLink prefers current host and refuses ambiguous bare ids (C12)", () => {
    const titles: Record<string, string> = {
      [`${HA}/t_only_a`]: "Alpha work",
      [`${HB}/t_only_b`]: "Beta work",
      [`${HA}/t_both`]: "Both on A",
      [`${HB}/t_both`]: "Both on B",
      [`${HA}/t_empty`]: "",
    };
    assert.deepEqual(resolveThreadLink("t_only_a", titles, HA), { id: `${HA}/t_only_a`, title: "Alpha work" });
    assert.deepEqual(resolveThreadLink("t_only_b", titles, HA), { id: `${HB}/t_only_b`, title: "Beta work" }, "unique bare id on another host resolves");
    assert.deepEqual(resolveThreadLink("t_both", titles, HA), { id: `${HA}/t_both`, title: "Both on A" }, "same host wins on collision");
    assert.deepEqual(resolveThreadLink("t_both", titles, HB), { id: `${HB}/t_both`, title: "Both on B" });
    assert.equal(resolveThreadLink("t_both", titles), null, "ambiguous bare id without host stays unlinked");
    assert.deepEqual(resolveThreadLink(`${HB}/t_both`, titles, HA), { id: `${HB}/t_both`, title: "Both on B" }, "qualified ref resolves explicitly");
    assert.deepEqual(resolveThreadLink("t_empty", titles, HA), { id: `${HA}/t_empty`, title: "Untitled thread" });
    assert.equal(resolveThreadLink("t_start", titles, HA), null, "unknown identifier stays unlinked");
  });

  test("V0.message-links-threads: humanizeThreads replaces only known threads", () => {
    const titles: Record<string, string> = { [`${HA}/t_52bd1a870500fe40`]: "Virtual display harness" };
    assert.equal(
      humanizeThreads("Hand off to t_52bd1a870500fe40 (ignore t_start)", titles, HA),
      "Hand off to Virtual display harness (ignore t_start)",
    );
    assert.equal(threadUrl(`${HA}/t_1`, "?mock=rail"), `/?mock=rail&open=${encodeURIComponent(`${HA}/t_1`)}`);
  });

  test("V0.message-links-threads: markdown marks code spans, prose, links, and same-origin URLs without nesting or code blocks", () => {
    setMarkdownOrigin("https://fyr.example");
    try {
      assert.equal(
        renderMarkdown("The thread (`t_52bd1a870500fe40`) takes over.", HA).trim(),
        '<p>The thread (<code class="md-thread" data-thread="t_52bd1a870500fe40">t_52bd1a870500fe40</code>) takes over.</p>',
      );
      assert.equal(
        renderMarkdown("See t_52bd1a870500fe40 and F7QK-2M9X-AB34-CD56/t_2.", HA).trim(),
        '<p>See <span class="md-thread" data-thread="t_52bd1a870500fe40">t_52bd1a870500fe40</span> and <span class="md-thread" data-thread="F7QK-2M9X-AB34-CD56/t_2">F7QK-2M9X-AB34-CD56/t_2</span>.</p>',
      );
      assert.equal(
        renderMarkdown("Open [the follow-up](t_52bd1a870500fe40) or [t_52bd1a870500fe40](t_52bd1a870500fe40).", HA).trim(),
        '<p>Open <span class="md-thread" data-thread="t_52bd1a870500fe40" data-thread-keep="1">the follow-up</span> or <span class="md-thread" data-thread="t_52bd1a870500fe40">t_52bd1a870500fe40</span>.</p>',
      );
      assert.equal(
        renderMarkdown("See https://fyr.example/?open=t_52bd1a870500fe40 now.", HA).trim(),
        '<p>See <a href="https://fyr.example/?open=t_52bd1a870500fe40" class="md-thread" data-thread="t_52bd1a870500fe40" target="_blank" rel="noopener noreferrer">https://fyr.example/?open=t_52bd1a870500fe40</a> now.</p>',
      );
      // Fenced code blocks are not altered.
      const fenced = renderMarkdown("```\nt_52bd1a870500fe40\n```", HA);
      assert.ok(!fenced.includes("md-thread"), "fenced code block must stay verbatim");
      // Outer external links never wrap a nested md-thread inside <a>.
      const nested = renderMarkdown("[see t_52bd1a870500fe40](https://other.example/x)", HA);
      assert.ok(!nested.includes("md-thread"), "external link text must not nest a thread link");
      // Qualified thread ref does not get marked as md-path.
      const qual = renderMarkdown("`F7QK-2M9X-AB34-CD56/t_52bd1a870500fe40`", HA);
      assert.ok(qual.includes('class="md-thread"') && !qual.includes("md-path"));
    } finally {
      setMarkdownOrigin(null);
    }
  });

  test("V0.message-links-threads: approval cards and tool labels mark thread targets", () => {
    const send = describeApproval({ tool: "mcp__fyr__thread_send", input: { id: "t_52bd1a870500fe40", text: "Check CI" } });
    assert.deepEqual(send.fields[0], { label: "Thread", value: "t_52bd1a870500fe40", thread: true });
    const read = describeApproval({ tool: "mcp__fyr__thread_read", input: { id: "t_52bd1a870500fe40" } });
    assert.deepEqual(read.fields[0], { label: "Thread", value: "t_52bd1a870500fe40", thread: true });
    assert.equal(callLabel("mcp__fyr__thread_send", { id: "t_52bd1a870500fe40", text: "hi" }, ""), "Messaged t_52bd1a870500fe40");
    assert.equal(callLabel("mcp__fyr__thread_read", { id: "t_52bd1a870500fe40" }, ""), "Read t_52bd1a870500fe40");
  });
});
