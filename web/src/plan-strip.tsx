// V0.agent-plan: the agent's own steps under the thread header, one line until opened. Desktop and phone share it;
// the phone's rows are 44 px for touch (chrome.css).
import { useState } from "preact/hooks";
import type { PlanStepDTO } from "./types.ts";
import { StateIcon } from "./icons.tsx";
import { planLine, planView } from "./plan.ts";

function StepIcon({ s }: { s: PlanStepDTO }) {
  if (s.status === "done") return <StateIcon state="settled" size={14} />;
  if (s.status === "active") return <StateIcon state="working" size={14} />;
  return (
    <svg class="ic" width={14} height={14} viewBox="0 0 16 16" aria-label="To do" role="img">
      <circle cx="8" cy="8" r="5" fill="none" stroke="currentColor" stroke-width="1.5" />
    </svg>
  );
}

/** Appears by itself when the agent reports steps; it takes no focus and changes nothing the owner types into
 *  (V0.no-interrupt). It opens only on the owner's press. */
export function PlanStrip({ steps }: { steps: PlanStepDTO[] }) {
  const [open, setOpen] = useState(false);
  const v = planView(steps);
  return (
    <div class={`stepstrip${open ? " open" : ""}`}>
      <button class="sst-sum" onClick={() => setOpen(!open)} aria-expanded={open} title={planLine(steps)}>
        <StateIcon state={v.current ? "working" : "settled"} size={14} />
        <span class="ell">{planLine(steps)}</span>
        <span class="sst-bar" aria-hidden="true">
          <span style={{ width: `${(100 * v.done) / Math.max(v.total, 1)}%` }} />
        </span>
        <span class="chev">{open ? "▾" : "▸"}</span>
      </button>
      {open && (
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
      )}
    </div>
  );
}
