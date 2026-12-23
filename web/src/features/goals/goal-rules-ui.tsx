// V0.goal-rules-client (decision 0050, SPEC 3.19 and 13.6b): what a goal may do alone, and what Fyr did by that, on its
// page. One component for both fronts; the phone differs in touch sizes (goals.css `.phone`). A switch moves by the
// owner's press alone. They stand last on the page, the list under the switches, so that a new line moves nothing the
// owner reads or is about to press (U26); one that arrives while the page is open waits behind "Show N new".

import { useEffect, useRef, useState } from "preact/hooks";
import { useGoals } from "../../app/app-goals.tsx";
import { whenLabel } from "../../ui/format.ts";
import { ACT_WORDS, GOAL_RULES, actsUpTo, type Goal, type GoalRule } from "./goals.ts";
import type { Thread } from "../../state/types/thread.ts";
import { Button, Switch } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";

function RuleSwitch({ g, rule, label, desc }: { g: Goal; rule: GoalRule; label: string; desc: string }) {
  const goals = useGoals();
  const on = !!g.rules[rule];
  // What the owner pressed shows at once and holds until the host's goal says it, or the host refuses.
  const [pressed, setPressed] = useState<boolean | null>(null);
  const busy = useRef(false);
  useEffect(() => setPressed(null), [on]);
  const press = async (v: boolean) => {
    if (busy.current) return;
    busy.current = true;
    setPressed(v);
    const ok = await goals.rule(g, rule, v);
    busy.current = false;
    if (!ok) setPressed(null);
  };
  return (
    <li data-rule={rule}>
      <label>
        <span class="gr-t">
          <b>{label}</b>
          <span>{desc}</span>
        </span>
        <Switch checked={pressed ?? on} label={`${label}. ${desc}`} onChange={(v) => void press(v)} />
      </label>
    </li>
  );
}

/** The switches. A finished goal has none: finishing ended its rules. */
export function GoalRules({ g }: { g: Goal }) {
  if (g.finishedAt) return null;
  return (
    <section class="gs" aria-label="What this goal may do alone">
      <h2>What this goal may do alone</h2>
      <ul class="gr">
        {GOAL_RULES.map((r) => (
          <RuleSwitch key={r.rule} g={g} {...r} />
        ))}
      </ul>
      <p class="gs-n">Each covers what happens after you turn it on. Always yours, whatever is on: merges, questions, tool approvals, production, root, and anything sent under your name.</p>
    </section>
  );
}

const ACTS_FIRST = 6;

/** What Fyr did under the rules, newest first. Each line opens its thread; a settle can be undone here. */
export function GoalActs({ g, threads, now }: { g: Goal; threads: Record<string, Thread>; now: number }) {
// the phone's buttons keep their touch size; the desktop's are small
  const { phone } = useFront();
  const goals = useGoals();
  const [upTo, setUpTo] = useState(g.acts[0]?.at ?? "");
  const [whole, setWhole] = useState(false);
  if (!g.acts.length && !GOAL_RULES.some((r) => g.rules[r.rule])) return null;
  const list = actsUpTo(g.acts, upTo);
  const later = g.acts.length - list.length;
  return (
    <section class="gs" aria-label="Without you">
      <h2>
        Without you
        {later > 0 && (
          <Button variant="ghost" size={phone ? undefined : "sm"} onClick={() => setUpTo(g.acts[0].at)}>
            Show {later} new
          </Button>
        )}
      </h2>
      {list.length === 0 ? (
        <p class="gs-n">Nothing yet.</p>
      ) : (
        <ul class="gn ga">
          {(whole ? list : list.slice(0, ACTS_FIRST)).map((a) => (
            <li key={`${a.thread}:${a.rule}:${a.at}`}>
              <button type="button" onClick={() => goals.openThread(g, a.thread)}>
                <b class="st-k">{ACT_WORDS[a.rule]}</b>
                <span class="ell">{threads[a.thread]?.title || "A thread that is not here anymore"}</span>
                <span class="gn-w tnum">{whenLabel(a.at, now)}</span>
              </button>
              {a.undo && (
                <Button variant="ghost" size={phone ? undefined : "sm"} aria-label={`Undo: bring back “${threads[a.thread]?.title || "Untitled"}”`} onClick={() => goals.unsettle(a.thread)}>
                  Undo
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      {!whole && list.length > ACTS_FIRST && (
        <Button variant="ghost" size="sm" onClick={() => setWhole(true)}>
          Show all {list.length}
        </Button>
      )}
    </section>
  );
}
