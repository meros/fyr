// The event builders the fixtures are made of (a message, a tool call and its result, an ask), the long texts
// they share, and the whole turns: the ask thread's, the previews' and Map perf's calm turn (V0.21).

import type { Decision, ThreadDTO } from "../state/types/thread.ts";
import type { FyrEvent } from "../state/types/events.ts";


export const LONG_TITLE =
  "Migrate the listing search from the legacy Elasticsearch cluster to OpenSearch without downtime and keep the old index readable for rollback";
export const LONG_BRANCH = "feature/very-long-branch-name-without-any-spaces-that-keeps-going-and-going-until-it-overflows";
export const LONG_URL =
  "https://github.com/acme/web/actions/runs/12345678901/job/98765432101234567890?pr=1234&check_suite_focus=true&very_long_query_parameter=abcdefghijklmnopqrstuvwxyz";
const LONG_OPTION =
  "Keep both gestures, but only enable tap-outside on screens wider than 400 px so the lasso never fights with the backdrop on small phones";

const SIX_LINE_QUESTION = [
  "The filter sheet currently closes on pointerdown on the backdrop, and the lasso starts on the same event.",
  "On iPhone mini this means every lasso stroke that starts near the sheet edge closes the sheet instead.",
  "I can change the close gesture, add a guard zone, or keep the current behaviour and only fix the lasso.",
  "Each choice changes how the sheet feels on every phone, not only the small ones.",
  "The tests in src/map/lasso cover the lasso, but nothing covers the sheet gestures yet.",
  "Which gesture should close the filter sheet?",
].join(" ");

export function iso(ms: number): string {
  return new Date(ms).toISOString();
}

export function askDecision(now: number): Decision {
  return {
    id: "d_ask",
    kind: "ask",
    createdAt: iso(now - 2 * 60_000),
    agent: "explore gestures",
    questions: [
      {
        question: SIX_LINE_QUESTION,
        header: "Close gesture",
        multiSelect: false,
        options: [
          { label: "Swipe down", description: "Matches the iOS sheet the app already uses." },
          { label: "Tap outside", description: "Simpler; conflicts with the lasso on small screens." },
          { label: LONG_OPTION, description: "Most forgiving; two code paths to test, and a width breakpoint to keep in sync with the CSS." },
        ],
      },
      {
        question: "Which devices should the new test cover?",
        header: "Devices",
        multiSelect: true,
        options: [
          { label: "iPhone mini", description: "The device from the bug report." },
          { label: "Pixel 8", description: "The most common Android phone in analytics." },
          { label: "iPad", description: "Sheet is a popover there." },
          { label: "Desktop", description: "Sanity check only." },
        ],
      },
    ],
  };
}

export function ev(seq: number, at: number, subject: string, type: string, data: unknown): FyrEvent {
  return { seq, at: iso(at), subject, type, data };
}

export function assistantText(text: string, parent: string | null = null) {
  return { type: "assistant", parent_tool_use_id: parent, message: { content: [{ type: "text", text }] } };
}
export function toolUse(id: string, name: string, input: unknown, parent: string | null = null) {
  return { type: "assistant", parent_tool_use_id: parent, message: { content: [{ type: "tool_use", id, name, input }] } };
}
export function toolResult(id: string, isError = false, parent: string | null = null, content = "ok") {
  return { type: "user", parent_tool_use_id: parent, message: { content: [{ type: "tool_result", tool_use_id: id, content, is_error: isError }] } };
}

export function askEvents(id: string, now: number): FyrEvent[] {
  let s = 0;
  let t = now - 20 * 60_000;
  const e = (type: string, data: unknown, step = 20_000) => ev(++s, (t += step), id, type, data);
  return [
    e("user", {
      text: "The lasso tool closes the filter sheet on iPhone mini. Fix it and open a PR. Screenshot and log attached.",
      images: 1,
      attachments: [
        { id: "fx_img", name: "IMG_4170 – filtret stängs.png", mediaType: "image/png", size: 845_312 },
        { id: "fx_log", name: "playwright-mobile-safari-" + LONG_BRANCH + ".log", mediaType: "text/plain", size: 23_100_000 },
        { id: "fx_pdf", name: "spec.pdf", mediaType: "application/pdf", size: 120_000 },
      ],
    }),
    e("run.started", {}),
    e("msg", assistantText("I traced it to `FilterSheet.tsx`: the sheet closes on `pointerdown` on the backdrop, and the lasso starts on the same event.")),
    e("msg", toolUse("tu1", "Read", { file_path: "src/map/FilterSheet.tsx" })),
    e("msg", toolResult("tu1"), 400),
    e("msg", toolUse("tu2", "Task", { description: "explore gestures", prompt: "Explore how the other sheets in src/ui close: which event closes each one (pointerdown, click, swipe), and whether any of them starts a gesture on the same event.\n\nRead the code, do not change it. Report one line per sheet, then a recommendation for FilterSheet." })),
    e("msg", assistantText("Looking at the other sheets.", "tu2")),
    e("msg", toolUse("tu2a", "Grep", { pattern: "onPointerDown" }, "tu2")),
    e("msg", toolResult("tu2a", false, "tu2")),
    e("msg", toolUse("tu2b", "Read", { file_path: "src/ui/Sheet.tsx" }, "tu2")),
    e("msg", toolResult("tu2b", false, "tu2")),
    e("msg", assistantText("All other sheets close on swipe down.", "tu2")),
    e("msg", toolResult("tu2"), 100_000),
    e("msg", toolUse("tu3", "Edit", { file_path: "src/map/FilterSheet.tsx", old_string: "x", new_string: "y" })),
    e("msg", toolResult("tu3"), 1000),
    e("msg", toolUse("tu4", "Bash", { command: "yarn test src/map/lasso --reporter=dot && yarn lint src/map" })),
    e("msg", toolResult("tu4", true), 12_000),
    e("msg", toolUse("tu5", "Bash", { command: "yarn test src/map/lasso" })),
    e("msg", toolResult("tu5"), 9000),
    e("preview", { kind: "image", attachmentId: "pv_phone", title: "Filter sheet on iPhone mini — swipe down", caption: "Current behaviour on mobile Safari.", width: 390, height: 844 }),
    e("preview", { kind: "image", attachmentId: "pv_phone_after", title: "Filter sheet on iPhone mini — guard zone", caption: "With a 32 px guard zone along the edge.", width: 390, height: 844 }),
    e(
      "msg",
      assistantText(
        "The lasso no longer closes the sheet, and the tests pass.\n\n- CI run: " +
          LONG_URL +
          "\n- Branch: `" +
          LONG_BRANCH +
          "`\n\nRaw HTML is escaped: <script>alert('x')</script> <b>not bold</b>\n\n```ts\nsheet.on('pointerdown', close)\n```\n\nBefore I wire the close gesture, two choices for you.",
      ),
    ),
    e("task", { kind: "started", id: "k3", description: "Check iPad popover", status: "running" }),
    e("task", { kind: "ended", id: "k3", description: "Check iPad popover", status: "completed", summary: "The popover already closes on swipe down." }),
    e("task", { kind: "ended", id: "k4", description: "Run the visual diff", status: "failed", summary: "Playwright could not start: no display" }),
    e("decision.opened", { decision: askDecision(now) }),
  ];
}

export function simpleEvents(id: string, now: number, prompt: string, reply: string, failure: ThreadDTO["failure"] = null): FyrEvent[] {
  let s = 0;
  let t = now - 30 * 60_000;
  const e = (type: string, data: unknown) => ev(++s, (t += 30_000), id, type, data);
  return [
    e("user", { text: prompt, images: 0 }),
    e("run.started", {}),
    e("msg", toolUse(`${id}-b1`, "Bash", { command: "gh pr view --json state" })),
    e("msg", toolResult(`${id}-b1`)),
    e("msg", assistantText(reply)),
    e("run.ended", { failure, interrupted: false, durationMs: 840_000 }),
  ];
}

export function previewEvents(subject: string, start: number, now: number, stress: boolean): FyrEvent[] {
  let seq = start;
  const at = (m: number) => iso(now - m * 60_000);
  const out: FyrEvent[] = [
    ev(++seq, Date.parse(at(9)), subject, "preview", { kind: "image", attachmentId: "pv_phone", title: "Filter sheet on iPhone mini", caption: "After the fix: the lasso no longer closes the sheet.", width: 390, height: 844 }),
    ev(++seq, Date.parse(at(8)), subject, "preview", { kind: "image", attachmentId: "pv_desk", title: "Map at desktop width", caption: "", width: 1280, height: 800, url: "http://localhost:5173/map?lasso=1" }),
    ev(++seq, Date.parse(at(7)), subject, "preview", { kind: "html", attachmentId: "pv_chart", title: "Test durations by file", caption: "lasso.test.ts takes 37 % of the run.", width: 640, height: 300 }),
  ];
  if (stress)
    out.push(
      ev(++seq, Date.parse(at(6)), subject, "preview", { kind: "image", attachmentId: "pv_tall", title: LONG_TITLE, caption: "Full page at 390 px: " + LONG_URL, width: 390, height: 2600, url: LONG_URL }),
      ev(++seq, Date.parse(at(5)), subject, "msg", assistantText("Inline: ![the sheet](/api/attachments/pv_phone) and an outside image stays a link: ![remote](https://example.com/x.png)")),
      ev(++seq, Date.parse(at(4)), subject, "preview", { kind: "html", attachmentId: "pv_gl", title: "WebGL triangle", caption: "A 3D canvas in the sandbox." }),
      ev(++seq, Date.parse(at(3)), subject, "preview", { kind: "html", attachmentId: "pv_site", title: "Folder preview", caption: "index.html with its own script, module, JSON and image." }),
    );
  return out;
}


/** V0.21: one turn with every kind of machine line, plumbing, card tools and a mixed group (?mock=rail, Map perf). */
// V0.message-links-files: with &files the thread's last message names paths the mock host has (mock-files.ts), one it
// has not, and a URL written as code. Behind a flag, so the many checks that open this thread see it as it was.
const FILE_LINKS =
  typeof location !== "undefined" && new URLSearchParams(location.search).has("files")
    ? " The slow setup is at `src/map/lasso.test.ts:9`, the config is [vitest.config.ts](vitest.config.ts), the marker is `public/marker.png`, the tile data is `dist/tiles.bin`, the printed part is `cad/ring.stl` (there is no `src/map/old.ts`), and the report is at `http://localhost:51204/__vitest__/`."
    : "";
// V0.message-links-threads: with &threads the thread's last message names known threads (inline code, bare prose,
// markdown link) and a non-thread code identifier, so layout tests check both fronts without changing the default height.
const THREAD_LINKS =
  typeof location !== "undefined" && new URLSearchParams(location.search).has("threads")
    ? " The follow-up (`t_search`) and t_babysit should take over the remaining checks; see [the lasso thread](t_lasso) (ignore `t_not_a_thread`)."
    : "";

export function calmTurn(subject: string, now: number): FyrEvent[] {
  const out: FyrEvent[] = [];
  let seq = 0;
  const T = now - 20 * 60_000;
  const e = (sec: number, type: string, data: unknown) => out.push(ev(++seq, T + sec * 1000, subject, type, data));
  const cwd = "/home/owner/src/acme/web";
  e(0, "user", { id: "m_map1", text: "Map perf: the vitest suite for src/map takes 38 s. Find the slow tests and fix them.", images: 0 });
  e(0, "message.state", { id: "m_map1", state: "read" });
  e(0, "run.started", {});
  e(1, "msg", { type: "assistant", parent_tool_use_id: null, message: { content: [{ type: "thinking", thinking: "The suite is slow; profile first." }] } });
  e(2, "msg", toolUse("ts0", "Bash", { command: 'settask "[web] map perf"' }));
  e(2.1, "msg", toolResult("ts0"));
  e(2.2, "msg", toolUse("td0", "TodoWrite", { todos: [{ content: "Profile", status: "in_progress" }] }));
  e(2.3, "msg", toolResult("td0"));
  e(3, "msg", assistantText("Three files take 31 of the 38 seconds. Let me look at them."));
  const calls: [string, string, Record<string, unknown>, number, boolean, string?][] = [
    ["m1", "Read", { file_path: `${cwd}/src/map/lasso.test.ts` }, 0.3, false],
    ["m2", "Read", { file_path: `${cwd}/src/map/tiles/very/deeply/nested/folder/structure/tiles.test.ts` }, 0.2, false],
    ["m3", "Read", { file_path: `${cwd}/src/map/snapshot.test.ts` }, 0.2, false],
    ["m4", "Grep", { pattern: "beforeEach", path: `${cwd}/src/map` }, 0.4, false],
    ["m5", "Bash", { command: "yarn vitest src/map --reporter=verbose --pool=forks 2>&1 | tee /tmp/vitest.log", description: "Run the map tests with timings" }, 38, false, "✓ lasso.test.ts (14.2 s)\n✓ tiles.test.ts (9.8 s)\n✓ snapshot.test.ts (7.1 s)"],
    ["m6", "WebSearch", { query: "vitest isolate false speed up jsdom" }, 2.1, false],
    ["m7", "Edit", { file_path: `${cwd}/src/map/lasso.test.ts`, old_string: "a\nb\nc", new_string: Array.from({ length: 12 }, (_, i) => `l${i}`).join("\n") }, 0.6, false],
    ["m8", "Bash", { command: "yarn vitest src/map 2>&1 | tail -n 400", description: "Run the map tests again" }, 31, true, Array.from({ length: 400 }, (_, i) => (i === 399 ? "FAIL src/map/snapshot.test.ts > renders the sheet: snapshot mismatch" : `  ✓ src/map/case-${i}.test.ts > renders tile ${i} (${(i % 9) + 1} ms)`)).join("\n")],
  ];
  // Calls run one after another: each result lands its duration after its call.
  let t = 4;
  for (const [id, name, input, dur, err, text] of calls) {
    e((t += 0.1), "msg", toolUse(id, name, input));
    e((t += dur), "msg", toolResult(id, err, null, text ?? "ok"));
  }
  // A step after the calls, so the finished run's last stretch folds too (V0.runs-fold).
  e((t += 0.5), "effect.result", { action: "cache.clear", ok: true, text: "Cleared the vitest cache" });
  e((t += 1), "task", { kind: "started", id: "mt1", description: "Profile the map render", status: "running" });
  e((t += 40), "task", { kind: "ended", id: "mt1", description: "Profile the map render", status: "completed", summary: "Render takes 4 ms a tile" });
  e((t += 1), "task", { kind: "ended", id: "mt2", description: "Bisect the snapshot failure", status: "failed", summary: "Could not start a browser" });
  // show: tool loading and the call itself are hidden; only the cards remain
  e((t += 1), "msg", toolUse("q1", "ToolSearch", { query: "select:mcp__fyr__show" }));
  e((t += 0.2), "msg", toolResult("q1"));
  for (const [id, pv, title, w, h, kind] of [
    ["s1", "pv_phone", "Filter sheet on iPhone mini", 390, 844, "image"],
    ["s2", "pv_chart", "Test durations by file", 640, 300, "html"],
  ] as const) {
    e((t += 0.3), "msg", toolUse(id, "mcp__fyr__show", { path: kind === "image" ? "/tmp/shot.png" : undefined, html: kind === "html" ? "<div>…</div>" : undefined, title }));
    e((t += 0.6), "msg", toolResult(id, false, null, `attachment ${pv} · ${w}×${h}`));
    e((t += 0.1), "preview", { kind, attachmentId: pv, title, caption: kind === "image" ? "After the fix: the lasso no longer closes the sheet." : "lasso.test.ts takes 37 % of the run.", width: w, height: h });
  }
  // effect_request: the decision and its result, never the call
  e((t += 1), "msg", toolUse("ef1", "mcp__fyr__effect_request", { action: "deploy.staging", args: { ref: "map-perf" }, reason: "Tests pass" }));
  e((t += 0.2), "msg", toolResult("ef1", false, null, "Requested; the owner decides."));
  e((t += 30), "decision.closed", { id: "d_dep", answer: "Approve" });
  e((t += 60), "effect.result", { action: "deploy.staging", ok: true, text: "Deploy succeeded · build 20261114-112026\n\nhttps://staging.example/build/20261114-112026\n12 services restarted, 0 errors." });
  e((t += 0.1), "user", { text: "[Fyr] Your effect_request deploy.staging succeeded: Deploy succeeded · build 20261114-112026", images: 0 });
  e((t += 2), "msg", toolUse("pl1", "mcp__fyr__pr_link", { url: "https://github.com/acme/web/pull/4182" }));
  e((t += 0.2), "msg", toolResult("pl1"));
  e((t += 1), "msg", assistantText("Snapshot test still fails on the sheet; the other two files now take 9 s instead of 24 s."));
  e((t += 1), "run.ended", { failure: null, interrupted: false, durationMs: 840_000 });
  // V0.33: a second run reads one message; the next one waits in the agent's queue.
  e((t += 60), "user", { id: "m_map2", text: "Fix the snapshot test too.", images: 0 });
  e(t, "message.state", { id: "m_map2", state: "read" });
  e(t, "run.started", {});
  e((t += 1), "msg", assistantText(`The snapshot differs only in the sheet's shadow. I'll run that test alone first.${FILE_LINKS}${THREAD_LINKS}`));
  e((t += 2), "msg", toolUse("sn1", "Bash", { command: "yarn vitest src/map/snapshot", description: "Run the snapshot test" }));
  // Decision 0048: a CLI that steers with the message has it at once and reads it at its next step; no Cancel.
  e((t += 25), "user", { id: "m_map4", text: "And leave the shadow token as it is.", images: 0 });
  e(t, "message.state", { id: "m_map4", state: "accepted" });
  e((t += 5), "user", { id: "m_map3", text: "Keep the snapshot itself; only make the test faster.", images: 0 });
  e(t, "message.state", { id: "m_map3", state: "queued" });
  return out;
}

/** V0.fast-thread-switch: &tall=<n> gives each padded thread a long timeline of real-looking turns (the owner's message,
 *  markdown with a list and code, tool calls with long outputs, an end), so the switch time is measured on a thread as
 *  long as a working day's, not on a six-event fixture. */
export function tallEvents(id: string, now: number, n: number): FyrEvent[] {
  const out: FyrEvent[] = [];
  let seq = 0;
  let t = now - n * 20_000;
  const e = (type: string, data: unknown) => out.push(ev(++seq, (t += 20_000), id, type, data));
  for (let turn = 0; out.length < n; turn++) {
    e("user", { id: `${id}-u${turn}`, text: `Step ${turn}: fix the flaky map test and explain what you changed in \`src/map/lasso.ts\`.`, images: 0 });
    e("run.started", {});
    e("msg", assistantText(`Looking at **step ${turn}**. The sheet closes on \`pointerdown\`, and:\n\n- the lasso starts on the same event\n- the backdrop has no guard\n- the test waits with a sleep\n\n\`\`\`ts\nsheet.on("pointerdown", close)\nlasso.on("pointerdown", start)\n\`\`\``));
    for (let k = 0; k < 6; k++) {
      const tid = `${id}-t${turn}-${k}`;
      const name = ["Read", "Grep", "Bash", "Edit", "Bash", "Read"][k];
      const input = name === "Bash" ? { command: `yarn vitest src/map --reporter=verbose # ${turn}.${k}`, description: "Run the map tests" } : name === "Grep" ? { pattern: "pointerdown", path: "src/map" } : name === "Edit" ? { file_path: "src/map/lasso.ts", old_string: "a\nb", new_string: "c\nd\ne" } : { file_path: `src/map/file-${k}.ts` };
      e("msg", toolUse(tid, name, input));
      e("msg", toolResult(tid, false, null, Array.from({ length: name === "Bash" ? 60 : 12 }, (_, i) => `  ✓ src/map/case-${i}.test.ts > renders tile ${i} (${(i % 9) + 1} ms)`).join("\n")));
    }
    e("msg", assistantText(`Done with step ${turn}. The test now waits for the sheet's \`closed\` event instead of a sleep, and the lasso stops the backdrop's \`pointerdown\`.\n\n1. Ran the suite 50 times: green.\n2. Ran it under load: green.`));
    e("run.ended", { failure: null, interrupted: false, durationMs: 240_000 });
  }
  return out.slice(0, n);
}

/** V0.thread-milestones: a PR's way from the merge ask to dev, as the host logs it: the ask held back, a question
 *  answered, the ask shown, merged with its next step, the host's facts (CI, merged, the stage reached). */
export function mergeFlowEvents(id: string, now: number): FyrEvent[] {
  let s = 0;
  let t = now - 50 * 60_000;
  const e = (type: string, data: unknown) => ev(++s, (t += 60_000), id, type, data);
  const pr = "https://github.com/acme/web/pull/1201";
  const args = { change: "c_s1", head: "9b2c14f", method: "squash", pr, title: "Simplify the lasso polygon before hit-testing" };
  const ask = { decision: { id: "d_s1", kind: "effect", effect: { action: "pr.merge", args }, brief: { what: "The lasso stays smooth with 2,000 points." } } };
  return [
    e("user", { text: "The lasso lags with long polygons. Fix it.", images: 0 }),
    e("run.started", {}),
    e("msg", toolUse(`${id}-b1`, "Bash", { command: "go test ./lasso/..." })),
    e("msg", toolResult(`${id}-b1`)),
    e("msg", assistantText("Should the simplification keep every corner sharper than 30°, or only the polygon's outline?")),
    e("run.ended", { failure: null, interrupted: false, durationMs: 240_000 }),
    e("decision.closed", { id: "d_q1", asked: true, answer: "Should the simplification keep sharp corners? → Keep corners over 30°" }),
    e("run.started", {}),
    e("msg", assistantText("Done: the polygon is simplified before hit-testing, keeping corners over 30°. PR #1201 is open; I asked you to merge it.")),
    e("run.ended", { failure: null, interrupted: false, durationMs: 420_000 }),
    e("milestone", { change: "c_s1", text: "CI on PR #1201: failed", ok: false }),
    e("decision.closed", { id: "d_s0", answer: "Not asked: CI failed on 9b2c14f", gate: true, reason: "CI failed on 9b2c14f", action: "pr.merge", args }),
    e("milestone", { change: "c_s1", text: "CI on PR #1201: passed", ok: true }),
    e("decision.opened", ask),
    e("effect.result", { action: "pr.merge", args, ok: true, text: "", then: "dev" }),
    e("milestone", { change: "c_s1", text: "PR #1201: merged", ok: true, phase: "merged" }),
    e("milestone", { change: "c_s1", text: "Deploy to dev on PR #1201: succeeded", ok: true }),
    e("run.started", {}),
    e("msg", assistantText("Checked on dev: a 2,000-point lasso selects in 4 ms.")),
    e("run.ended", { failure: null, interrupted: false, durationMs: 60_000 }),
  ];
}
