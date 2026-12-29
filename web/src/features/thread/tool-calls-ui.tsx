// Tool calls in the conversation (V0.21): cards, fold groups, call rows, subagent timelines, quiet lines and Copy.
// Decision 0049 Pillar 1: all disclosures use native <button aria-expanded> via ui/Disclosure, and copy uses ui/CopyButton + CodeWell.
import { copySource } from "../../ui/copy.ts";
import { useApi } from "../../api/api-context.ts";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import { onToolDetails, toolDetails } from "../../state/prefs.ts";
import { createContext } from "preact";
import { agentPrompt, capCalls, cutOutput, friendlyName, fullInput, groupStats, groupSummary, groupTone, segments, type Item, type ToolCall, type SubStep, runLabel, failureWait, fullOutputOf } from "./conversation.ts";
import { failureDetails, failureLine } from "./failure-words.ts";
import { renderMarkdown } from "./markdown.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { duration } from "../../ui/format.ts";
import { UndIcon } from "../hosts/undeclared-ctx.tsx";
import { Button, CodeWell, Disclosure } from "../../ui/index.ts";
import { HostContext, useDirectory } from "./thread-context.ts";
import { HumanizedThreads, openThreadLink, ThreadLink, ThreadText, useThreadLinks } from "./thread-links-ui.tsx";
import { splitThreadRefs, threadRef } from "./threadlinks.ts";
import { Chevron } from "../../ui/Glyphs.tsx";

export { HostContext };

/** "Show tool details" (V0.21): every group open and every machine line in full. */
export function useToolDetails(): boolean {
  const [on, setOn] = useState(toolDetails());
  useEffect(() => onToolDetails(setOn), []);
  return on;
}

/** #91: the icon of a group's tone; a recovered group keeps the failed shape and turns amber (.tl.rec in app.css). */
export const TONE_ICON = { failed: "failed", recovered: "failed", running: "working", ok: "settled" } as const;

/** A quiet machine line: one line, the exact text one tap away. */
export function QuietLine({ icon, line, full, fail, und }: { icon: "settled" | "failed" | "seen" | "working"; line: string; full?: string; fail?: boolean; und?: boolean }) {
  const more = !!full && full.trim() !== line.trim();
  return (
    <Disclosure
      variant="row"
      chevron={false}
      expandable={more}
      class={`ql${fail ? " fail" : ""}${und ? " und" : ""}`}
      triggerClass={`qlh${more ? " click" : ""}`}
      summary={
        <>
          {und ? <UndIcon /> : <StateIcon state={icon} size={12} />}
          <span class="ell">{more ? <HumanizedThreads text={line} /> : <ThreadText text={line} />}</span>
        </>
      }
    >
      {full && <CopyPre cls="qlx" text={full} />}
    </Disclosure>
  );
}

/** V0.error-voice: the provider's own text behind a disclosure, selectable, with Copy. One control on both fronts;
 *  phone.css gives the toggle the 44 px touch size. It opens only on the owner's press. */
export function FailureDetails({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  if (!text) return null;
  return (
    <>
      <DetailsToggle open={open} onToggle={() => setOpen(!open)} />
      {open && <DetailsText text={text} />}
    </>
  );
}

/** The trigger half of FailureDetails, built on ui/Disclosure, for a row that puts the toggle beside its line and the text under the whole row. */
export function DetailsToggle({ open, onToggle, what = "the provider's own text" }: { open: boolean; onToggle(): void; what?: string }) {
  return (
    <Disclosure
      variant="inline"
      chevron={false}
      triggerOnly
      open={open}
      onToggle={onToggle}
      triggerClass="fdt"
      title={`${open ? "Hide" : "Show"} ${what}`}
      summary="Details"
    />
  );
}

export function DetailsText({ text }: { text: string }) {
  return (
    <div class="fdx">
      <CopyPre cls="qlx" text={text} />
    </div>
  );
}

/** The end of a turn: a small mark; a tap shows how long a failed turn ran. A failure is one line in Fyr's voice
 *  (V0.error-voice), with the provider's text behind Details.
 *  V0.quota-wait: a run the provider stopped is not red; it was a wait, not the owner's failure. */
export function RunMark({ it }: { it: Extract<Item, { kind: "run" }> }) {
  const [open, setOpen] = useState(false);
  const facts = it.durationMs !== undefined ? duration(it.durationMs) : "";
  const wait = failureWait(it.failure?.class); // V0.overload-retry: a passing provider failure is a wait too
  const fail = !!it.failure && !wait;
  const icon = wait ? "seen" : it.failure ? "failed" : it.interrupted ? "seen" : "settled";
  const raw = it.failure ? failureDetails(it.failure) : "";
  if (!it.compact) {
    const word = it.failure ? failureLine(it.failure) : it.interrupted ? "Interrupted" : facts ? "Worked" : "Turn ended";
    return (
      <div class={`sys prose fwrap${fail ? " fail" : ""}`}>
        <StateIcon state={icon} size={14} />
        <span>{word}</span>
        {facts && <span class="tnum">{facts}</span>}
        <FailureDetails text={raw} />
      </div>
    );
  }
  // V0.21: words, never a bare symbol.
  const lbl = runLabel(it);
  return (
    <div class={`runmark fwrap${fail ? " fail" : ""}`}>
      <Disclosure
        variant="inline"
        chevron={false}
        triggerOnly
        open={open}
        onToggle={(next) => lbl.more && setOpen(next)}
        triggerClass="rm"
        title={[lbl.text, lbl.more].filter(Boolean).join(" · ")}
        summary={
          <>
            {it.failure && <StateIcon state={icon} size={12} />}
            <span class="prose">{lbl.text}</span>
            {open && lbl.more && <span class="rmx tnum">{lbl.more}</span>}
          </>
        }
      />
      <FailureDetails text={raw} />
    </div>
  );
}

/** A preformatted block with Copy via CodeWell; `copy` is the full text when the shown one is cut. */
export function CopyPre({ cls, text, copy }: { cls: string; text: string; copy?: string }) {
  return (
    <CodeWell class={cls} copy={copySource({ kind: "block", text: copy ?? text })} copyLabel="Copy">
      {text}
    </CodeWell>
  );
}

function callIcon(c: ToolCall) {
  return c.isError ? "failed" : c.done ? "settled" : "working";
}

/** One bordered card for consecutive tool calls: folded summary lines, with subagent rows as they were (V0.16). */
export function ToolCard({ calls, nested }: { calls: ToolCall[]; nested?: boolean }) {
  return (
    <div class={nested ? "act nested" : "act"}>
      {segments(calls).map((s) => (s.kind === "agents" ? <AgentsRow calls={s.calls} /> : <FoldGroup calls={s.calls} />))}
    </div>
  );
}

/** "Read 3 files · ran 2 commands", total time, an error mark; a tap opens the rows. */
function FoldGroup({ calls }: { calls: ToolCall[] }) {
  const details = useToolDetails();
  const [open, setOpen] = useState<boolean | null>(null);
  const [all, setAll] = useState(false);
  const isOpen = open ?? details;
  const st = groupStats(calls);
  const text = calls.length === 1 ? calls[0].label : groupSummary(calls);
  return (
    <>
      <Disclosure
        variant="row"
        chevron={false}
        triggerOnly
        open={isOpen}
        onToggle={() => setOpen(!isOpen)}
        triggerClass={`tl grp${groupTone(st) === "recovered" ? " rec" : ""}`}
        title={text}
        data-keys="self"
        summary={
          <>
            <StateIcon state={TONE_ICON[groupTone(st)]} size={14} />
            <span class="tlt ell">
              <HumanizedThreads text={text} unknown="another thread" />
              {st.failed > 0 && <b class="tlerr"> · {st.failed} failed</b>}
            </span>
            <span class="d">
              {st.durationMs !== null ? duration(st.durationMs) : ""} <Chevron open={isOpen} />
            </span>
          </>
        }
      />
      {isOpen &&
        capCalls(calls, all).map((r) =>
          r.kind === "more" ? (
            <button type="button" class="tl row more" key="more" data-keys="self" title="Show every call" onClick={() => setAll(true)}>
              <span class="tlm">⋯</span>
              <span class="tlt ell">{r.label}</span>
              <span class="d" />
            </button>
          ) : (
            <CallRow c={r.call} key={r.call.id} />
          ),
        )}
    </>
  );
}

export const ThreadIdContext = createContext("");

/** One call: its label; a tap shows the exact input and output (output cut at 200 lines). */
function CallRow({ c }: { c: ToolCall }) {
  const api = useApi();
  const [open, setOpen] = useState(false);
  const [all, setAll] = useState(false);
  const threadId = useContext(ThreadIdContext);
  const hostId = useContext(HostContext);
  const [whole, setWhole] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const loadWhole = async () => {
    if (!c.cutSeq || !hostId) return;
    setLoading(true);
    const ev = await api.fullEvent(hostId, threadId, c.cutSeq).catch(() => null);
    const text = ev ? fullOutputOf(ev, c.id) : null;
    setLoading(false);
    if (text !== null) {
      setWhole(text);
      setAll(true);
    }
  };
  const full = whole ?? c.output;
  const out = all ? { text: full, hidden: 0 } : cutOutput(full);
  const inputObj = c.input && typeof c.input === "object" ? (c.input as Record<string, unknown>) : null;
  const targetThread =
    (typeof inputObj?.id === "string" && threadRef(inputObj.id)) ||
    (c.name === "mcp__fyr__thread_new" && full ? splitThreadRefs(full).find((p) => p.kind === "thread")?.raw : null) ||
    null;
  return (
    <Disclosure
      variant="row"
      chevron={false}
      open={open}
      onToggle={setOpen}
      class={`tlr${open ? " open" : ""}`}
      triggerClass="tl row"
      bodyClass="tld"
      data-keys="self"
      summary={
        <>
          <StateIcon state={callIcon(c)} size={14} />
          <span class={`tlt ell${c.isError ? " err" : ""}`}>
            <HumanizedThreads text={c.label} unknown="another thread" />
          </span>
          <span class="d">{c.done ? duration(c.durationMs) : "running"}</span>
        </>
      }
    >
      <div class="tldh">
        {friendlyName(c.name)}
        {targetThread && (
          <>
            {" · "}
            <ThreadLink raw={targetThread} />
          </>
        )}
        {c.isError ? " · failed" : ""}
      </div>
      <CopyPre cls="tlin" text={fullInput(c.name, c.input)} />
      {c.output ? (
        <>
          <CopyPre cls={`tlout${c.isError ? " err" : ""}`} text={out.text} copy={c.output} />
          {c.cutSeq && whole === null && (
            <Button size="sm" class="btn sm tlall" disabled={loading} onClick={loadWhole}>
              {loading ? "Loading…" : "Load the full output"}
            </Button>
          )}
          {out.hidden > 0 && (
            <Button size="sm" class="btn sm tlall" onClick={() => setAll(true)}>
              Show all ({out.hidden.toLocaleString()} more lines)
            </Button>
          )}
        </>
      ) : (
        <div class="tldh">{c.done ? "No output" : "Running…"}</div>
      )}
    </Disclosure>
  );
}

/** V0.subagent-timeline: the prompt a subagent was given: three lines, a tap shows it whole (desktop and phone alike). */
function SubPrompt({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  if (!text) return null;
  return (
    <Disclosure
      variant="row"
      chevron={false}
      triggerOnly
      open={open}
      onToggle={setOpen}
      triggerClass={`subprompt prose${open ? " open" : ""}`}
      title={open ? "Fold the prompt" : "Show the whole prompt"}
      summary={
        <>
          <span class="subpl">Prompt</span>
          {text}
        </>
      }
    />
  );
}

function SubProse({ text }: { text: string }) {
  const api = useApi();
  const dir = useDirectory();
  const host = useContext(HostContext);
  const box = useRef<HTMLDivElement>(null);
  const html = renderMarkdown(text, host, api.attachmentUrl);
  useThreadLinks(box, html, host);
  const onOpen = (e: Event) => openThreadLink(e, dir.openThread);
  return <div ref={box} class="subtext prose md" onClick={onOpen} onKeyDown={onOpen} dangerouslySetInnerHTML={{ __html: html }} />;
}

/** V0.subagent-timeline: a subagent's prompt, then its texts and tool calls in order; in an Agent row and in the agents strip. */
export function SubTimeline({ c }: { c: ToolCall }) {
  return (
    <>
      <SubPrompt text={agentPrompt(c)} />
      {c.sub.map((s: SubStep, i) =>
        s.kind === "calls" ? <ToolCard key={i} calls={s.calls} nested /> : <SubProse key={i} text={s.text} />,
      )}
    </>
  );
}

function AgentsRow({ calls }: { calls: ToolCall[] }) {
  const [open, setOpen] = useState(false);
  const failed = calls.some((c) => c.isError);
  const done = calls.every((c) => c.done);
  const ms = done ? Math.max(...calls.map((c) => c.durationMs ?? 0)) : null;
  const desc = calls[0].description || calls[0].summary;
  const n = calls.length;
  return (
    <>
      <Disclosure
        variant="row"
        chevron={false}
        triggerOnly
        open={open}
        onToggle={setOpen}
        triggerClass="al click"
        title={calls.map((c) => c.description || c.summary).join("\n")}
        summary={
          <>
            <StateIcon state={failed ? "failed" : done ? "settled" : "working"} size={14} />
            <span class="nm ell">{calls[0].name}</span>
            <span class="s ell">
              {n} {n === 1 ? "subagent" : "subagents"} · {desc} <Chevron open={open} />
            </span>
            <span class="d">{ms !== null ? duration(ms) : ""}</span>
          </>
        }
      />
      {open && (
        <div class="sub">
          {calls.map((c) => (
            <div class="subw">
              <div class="subh ell">
                {c.description || c.summary} · {c.subMessages} {c.subMessages === 1 ? "message" : "messages"}
              </div>
              <SubTimeline c={c} />
            </div>
          ))}
        </div>
      )}
    </>
  );
}
