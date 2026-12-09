// The phone's decision cards: the ask card, the approval card and their header (split from phone.tsx).

import { ChangeLine } from "./decline-ui.tsx";
import { I } from "./phone-icons.tsx";
import { haptic } from "./native.ts";
import { type ComponentChildren } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import type { Decision, Thread } from "./types.ts";
import { StateIcon } from "./icons.tsx";
import { approvalView } from "./approval-view.ts";
import { prForEffect } from "./offers.ts";
import { answerOf, back, goTo, pickStay, chooseOther, questionsOf, setOther, settledOf, skip, type CardState } from "./question.ts";
import { ADVANCE_MS, askCommit, stepLabel } from "./mobile.ts";
import { EffectBody, ApprovalBody } from "./decision-card.tsx";
import { Button, Card, CardHeader, IconButton, Input, cx } from "./ui/index.ts";
import { decisionChoices, decisionHead, decisionLead, optionLook, type ChoiceId } from "./decision.ts";
import { DecisionActions, DecisionHead, SuggestedMark } from "./decision-ui.tsx";


// ---- decisions ----

function CardHead({ children, collapsed, onCollapse, onCancel }: { children: ComponentChildren; collapsed: boolean; onCollapse(): void; onCancel?(): void }) {
  return (
    <CardHeader raw class="m-ah" onClick={onCollapse}>
      <StateIcon state="asking" size={14} />
      {children}
      <span class="sp" />
      {onCancel && (
        <IconButton variant="ghost" label="Cancel the question" class="b44 m-ahx" onClick={(e) => (e.stopPropagation(), onCancel())}>
          {I.close}
        </IconButton>
      )}
      <IconButton variant="ghost" label={collapsed ? "Show the question" : "Show the conversation"} class="b44" onClick={(e) => (e.stopPropagation(), onCollapse())}>
        {collapsed ? I.up : I.down}
      </IconButton>
    </CardHeader>
  );
}

export function MAsk({ d, card, onCard, collapsed, onCollapse, submit, cancel }: { d: Decision; card: CardState; onCard(fn: (cs: CardState) => CardState): void; collapsed: boolean; onCollapse(): void; submit(): void; cancel(): void }) {
  const qs = questionsOf(d);
  const q = qs[card.index];
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const qRef = useRef<HTMLDivElement>(null);
  const [clamped, setClamped] = useState(false);
  const [readAll, setReadAll] = useState(false);
  const otherRef = useRef<HTMLInputElement>(null);
  const bodyRef = useRef<HTMLDivElement>(null);
  const [below, setBelow] = useState(0);
  /** Options under the fold get a "↓ N more options" band above the Answer bar (README, Decisions). */
  const measure = () => {
    const body = bodyRef.current;
    if (!body) return setBelow(0);
    const bottom = body.getBoundingClientRect().bottom;
    setBelow([...body.querySelectorAll(".m-op")].filter((el) => el.getBoundingClientRect().top > bottom - 24).length);
  };
  useLayoutEffect(measure, [card.index, readAll, collapsed, card.otherOpen]);
  useEffect(() => () => {
    if (timer.current) clearTimeout(timer.current);
  }, []);
  useLayoutEffect(() => {
    setReadAll(false);
  }, [card.index]);
  useLayoutEffect(() => {
    const el = qRef.current;
    setClamped(!!el && el.scrollHeight > el.clientHeight + 2);
  }, [card.index, readAll, q?.question]);
  useEffect(() => {
    if (card.otherOpen) otherRef.current?.focus();
  }, [card.otherOpen, card.index]);
  if (!q) return null;
  const step = stepLabel(card.index, qs.length);
  const commit = askCommit(card, d);
  const picks = card.picks[card.index] ?? [];
  const otherOn = card.other[card.index] !== null || card.otherOpen;
  const passed = settledOf(card, d, card.index) && !picks.length && !otherOn;

  const tap = (i: number) => {
    const idx = card.index;
    onCard((cs) => pickStay(cs, d, i));
    if (!q.multiSelect && idx < qs.length - 1) {
      if (timer.current) clearTimeout(timer.current);
      timer.current = setTimeout(() => onCard((cs) => (cs.index === idx ? goTo(cs, d, idx + 1) : cs)), ADVANCE_MS);
    }
  };
  const onCommit = () => {
    if (commit.act === "submit") submit();
    else if (commit.act === "cancel") cancel();
    else if (commit.act === "next") onCard((cs) => goTo(cs, d, cs.index + 1));
  };

  return (
    <>
      <Card as="div" tone="beam" elevation="float" class={cx("m-ask", collapsed && "collapsed")}>
        <CardHead collapsed={collapsed} onCollapse={onCollapse} onCancel={cancel}>
          <b>{step.text}</b>
          {step.dots && qs.length > 1 && (
            <span class="m-dots">
              {qs.map((_, i) => (
                <i class={i === card.index ? "on" : settledOf(card, d, i) ? "done" : ""} />
              ))}
            </span>
          )}
          {q.multiSelect && <span class="mt">multi-select</span>}
        </CardHead>
        {!collapsed && (
          <div class="m-abody" ref={bodyRef} onScroll={measure}>
            {card.index === 0 && <div class="m-asker">{d.agent ? `Asked by subagent “${d.agent}”` : "Asked by the thread"}</div>}
            {qs.slice(0, card.index).map((pq, i) => (
              <div class="m-prev">
                <b>{i + 1}</b>
                <span class="ell">{answerOf(card, d, i) ?? (card.skipped[i] ? "Skipped" : "Not answered")}</span>
                <button type="button" class="ed" onClick={() => onCard((cs) => goTo(cs, d, i))} aria-label={`Change the answer to: ${pq.question}`}>
                  Change
                </button>
              </div>
            ))}
            <div ref={qRef} class={cx("m-q", !readAll && "clamp")}>
              {q.question}
            </div>
            {(clamped || readAll) && (
              <button type="button" class="m-rd" onClick={() => setReadAll(!readAll)}>
                {readAll ? "Show less" : "Read all"}
              </button>
            )}
            <div class="m-opts" role={q.multiSelect ? "group" : "radiogroup"}>
              {q.options.map((o, i) => {
                const on = picks.includes(o.label);
                const look = optionLook(o); // V0.one-decision: the suggested option says so, as on the desktop
                return (
                  <button type="button" class={cx("ui-opt m-op", q.multiSelect && "multi", on && "on", look.suggested && "sugg")} role={q.multiSelect ? "checkbox" : "radio"} aria-checked={on} onClick={() => tap(i)}>
                    <i class="mk" />
                    <span class="ot">
                      <span class="a">
                        {look.label}
                        {look.suggested && <SuggestedMark />}
                      </span>
                      {o.description && <span class="d">{o.description}</span>}
                    </span>
                  </button>
                );
              })}
              <button type="button" class={cx("ui-opt m-op", q.multiSelect && "multi", otherOn && "on")} role={q.multiSelect ? "checkbox" : "radio"} aria-checked={otherOn} onClick={() => onCard((cs) => chooseOther(cs, d))}>
                <i class="mk" />
                <span class="ot">
                  <span class="a">Other…</span>
                  {!otherOn && <span class="d">Answer in your own words.</span>}
                </span>
              </button>
              {otherOn && (
                <Input
                  ref={otherRef}
                  class="m-otherf"
                  value={card.other[card.index] ?? ""}
                  placeholder="Your answer"
                  enterKeyHint={commit.act === "next" ? "next" : "send"}
                  onInput={(e) => {
                    const v = (e.target as HTMLInputElement).value;
                    onCard((cs) => setOther({ ...cs, otherOpen: true }, d, v));
                  }}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      onCommit();
                    }
                  }}
                />
              )}
            </div>
            {/* V0.ask-cancel: Back to the question before, and Skip to leave this one for the agent */}
            <div class="m-asknav">
              {card.index > 0 && (
                <Button size="sm" class="m-navb" onClick={() => onCard((cs) => back(cs, d))}>
                  {I.back}
                  Back
                </Button>
              )}
              <Button size="sm" pressed={passed} class={cx("m-navb", passed && "on")} onClick={() => onCard((cs) => skip(cs, d))}>
                {passed ? "Unskip" : "Skip this question"}
              </Button>
            </div>
          </div>
        )}
        {!collapsed && below > 0 && (
          <button type="button" class="m-below" onClick={() => bodyRef.current?.scrollBy({ top: bodyRef.current.clientHeight * 0.8, behavior: "smooth" })}>
            ↓ {below} more {below === 1 ? "option" : "options"}
          </button>
        )}
      </Card>
      <div class="m-abar">
        <Button variant="primary" class="m-bt p" disabled={!commit.enabled} onClick={onCommit}>
          {commit.label}
        </Button>
      </div>
    </>
  );
}

export function MAllow({ d, t, host, collapsed, onCollapse, commit, onRefresh }: { d: Decision; t: Thread; host: string; collapsed: boolean; onCollapse(): void; commit(ok: boolean, change?: string): void; onRefresh?(change: string): void }) {
  // V0.decline-reason: the line of Change… on a merge ask
  const [chg, setChg] = useState<{ id: string; text: string } | null>(null);
  const change = chg && chg.id === d.id ? chg : null;
  const pr = prForEffect(t, d);
  const v = approvalView(d, t, pr);
  const { approval: a, effect: x } = v;
  // V0.one-decision: the desktop's row of choices, one press each (no pick-then-send bar): the default is the night
  // primary, the others secondary, a sensitive yes red. 44 px targets (phone.css, touch size).
  const choices = decisionChoices(v);
  const lead = decisionLead(v, pr);
  const send = (ok: boolean, text?: string) => {
    haptic("firm");
    commit(ok, text);
  };
  const choose = (id: ChoiceId) => (id === "yes" ? send(true) : id === "no" ? send(false) : setChg(change ? null : { id: d.id, text: "" }));
  return (
    <Card as="div" tone="beam" elevation="float" class={cx("m-ask dcard", collapsed && "collapsed")}>
      <CardHead collapsed={collapsed} onCollapse={onCollapse}>
        <DecisionHead text={decisionHead(v, pr)} />
      </CardHead>
      {!collapsed && (
        <div class="m-abody">
          {lead && <div class="m-q">{lead}</div>}
          {a ? <ApprovalBody a={a} host={host || v.host} who={d.agent ? `asked by subagent “${d.agent}”` : "asked by this thread"} cls="m-appr" /> : x && <EffectBody d={d} x={x} cls="m-eff" hostId={t.hostId} />}
          <DecisionActions phone choices={choices} github={v.github} open={change ? "change" : null} onChoose={choose} onRefresh={onRefresh} />
          {change && <ChangeLine class="m-chgf" value={change.text} onInput={(text) => setChg({ id: d.id, text })} onSend={() => change.text.trim() && send(false, change.text)} onCancel={() => setChg(null)} />}
        </div>
      )}
    </Card>
  );
}
