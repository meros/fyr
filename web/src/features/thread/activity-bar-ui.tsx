// Collapsible ActivityBar (Decision 0049 Pillar 1.2): merges PlanStrip and AgentsStrip into one compact
// expandable strip ("Plan · 2/5 · 2 subagents") above the conversation so they never double-stack.
// Built on ui/Disclosure (native <button aria-expanded>). Appears by itself without taking focus (SPEC U26).
import { useMemo, useState } from "preact/hooks";
import { activityBarModel } from "./activity-bar.ts";
import { conversationCache, findCall, type ToolCall } from "./conversation.ts";
import { relTime } from "../../ui/format.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { endedLabel, groupTasks, taskLine, taskStats } from "./tasks.ts";
import { SubTimeline } from "./tool-calls-ui.tsx";
import type { FyrEvent } from "../../state/types/events.ts";
import type { PlanStepDTO, TaskDTO } from "../../state/types/thread.ts";
import { Disclosure } from "../../ui/index.ts";
import { Chevron } from "../../ui/Glyphs.tsx";

export const TASK_ICON: Record<string, "working" | "settled" | "failed" | "seen"> = {
  running: "working",
  completed: "settled",
  failed: "failed",
  stopped: "seen",
};

function StepIcon({ s }: { s: PlanStepDTO }) {
  if (s.status === "done") return <StateIcon state="settled" size={14} />;
  if (s.status === "active") return <StateIcon state="working" size={14} />;
  return (
    <svg class="ic" width={14} height={14} viewBox="0 0 16 16" aria-label="To do" role="img">
      <circle cx="8" cy="8" r="5" fill="none" stroke="currentColor" stroke-width="1.5" />
    </svg>
  );
}

/** V0.subagent-timeline: a row whose Agent call is in the loaded conversation opens that subagent's timeline under it via ui/Disclosure. */
function TaskRow({ t, now, call, open, onOpen }: { t: TaskDTO; now: number; call?: ToolCall; open?: boolean; onOpen?: () => void }) {
  const line = taskLine(t);
  return (
    <Disclosure
      variant="row"
      chevron={false}
      expandable={!!call}
      open={!!open}
      onToggle={() => onOpen?.()}
      triggerClass={`tk ${t.status}${call ? " click" : ""}`}
      bodyClass="sub tksub"
      title={`${t.description}\n${line}`}
      summary={
        <>
          <StateIcon state={TASK_ICON[t.status] ?? "seen"} size={14} />
          <span class="tkt">
            <span class="tkd ell">{t.description || "Agent"}</span>
            <span class="tkl ell">{line}</span>
          </span>
          <span class="tks">{taskStats(t)}</span>
          <span class="tka">{relTime(t.startedAt, now)}</span>
        </>
      }
    >
      {call && <SubTimeline c={call} />}
    </Disclosure>
  );
}

export interface ActivityBarProps {
  steps?: PlanStepDTO[];
  tasks: TaskDTO[];
  running: boolean;
  now: number;
  events?: FyrEvent[];
  cwd?: string;
}

/** One compact expandable bar for the agent's plan steps and subagents, shared by desktop and phone. */
export function ActivityBar({ steps, tasks, running, now, events, cwd }: ActivityBarProps) {
  const [open, setOpen] = useState(false);
  const [showEnded, setShowEnded] = useState(false);
  const [openedTask, setOpenedTask] = useState<string | null>(null);

  const model = activityBarModel(steps, tasks, running);
  const g = groupTasks(tasks);

  // V0.subagent-timeline: locate Agent tool calls in loaded conversation events for subagent drill-down.
  const wanted = tasks.map((t) => t.toolUseId ?? "").join(",");
  const build = useMemo(conversationCache, []);
  const calls = useMemo(() => {
    const m = new Map<string, ToolCall>();
    if (!wanted.replace(/,/g, "")) return m;
    const items = build(events ?? [], { cwd });
    for (const id of wanted.split(",")) {
      const c = id ? findCall(items, id) : undefined;
      if (c) m.set(id, c);
    }
    return m;
  }, [build, events, wanted, cwd]);

  if (!model) return null;

  const renderTask = (t: TaskDTO) => {
    const call = t.toolUseId ? calls.get(t.toolUseId) : undefined;
    return <TaskRow t={t} now={now} key={t.id} call={call} open={openedTask === t.id} onOpen={() => setOpenedTask(openedTask === t.id ? null : t.id)} />;
  };

  return (
    <Disclosure
      variant="row"
      chevron={false}
      open={open}
      onToggle={setOpen}
      class={`ui-activity${open ? " open" : ""}`}
      triggerClass="ui-activity-sum"
      bodyClass="ui-activity-body"
      title={model.title}
      summary={
        <>
          <StateIcon state={model.icon} size={14} />
          <span class="ell">{model.summary}</span>
          {model.progressPct !== null && (
            <span class="sst-bar" aria-hidden="true">
              <span style={{ width: `${model.progressPct}%` }} />
            </span>
          )}
          <span class="chev" aria-hidden="true">
            <Chevron open={open} />
          </span>
        </>
      }
    >
      {model.hasPlan && steps && (
        <div class="ui-activity-sec">
          <ol class="sst-rows">
            {steps.map((s, i) => (
              <li class={`sst-step ${s.status}`} key={i}>
                <StepIcon s={s} />
                <span class="ell" title={s.text}>
                  {s.text}
                </span>
              </li>
            ))}
          </ol>
        </div>
      )}
      {model.hasTasks && (
        <div class={`ui-activity-sec agrows${openedTask ? " deep" : ""}`}>
          {g.running.map(renderTask)}
          {g.ended.length > 0 && (
            <button type="button" class="tkmore" onClick={() => setShowEnded(!showEnded)} aria-expanded={showEnded}>
              {endedLabel(g.ended)} <Chevron open={showEnded} />
            </button>
          )}
          {showEnded && g.ended.map(renderTask)}
        </div>
      )}
    </Disclosure>
  );
}
