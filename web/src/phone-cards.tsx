// The phone's decision cards: the ask card, the approval card and their header (split from phone.tsx).

import { ChangeLine } from "./decline-ui.tsx";
import { I } from "./phone-icons.tsx";
import { reducedMotion } from "./motion-ui.tsx";
import { haptic } from "./native.ts";
import { type ComponentChildren } from "preact";
import { useContext, useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import type { Decision, Thread } from "./types.ts";
import { StateIcon } from "./icons.tsx";
import { approvalView } from "./approval-view.ts";
import { prForEffect } from "./offers.ts";
import { answerOf, back, cardHasProgress, goTo, nextOpen, pickStay, chooseOther, questionsOf, setOther, settledOf, skip, type CardState } from "./question.ts";
import { ADVANCE_MS, askCommit, stepLabel } from "./mobile.ts";
import { EffectBody, ApprovalBody, RuleOffer } from "./decision-card.tsx";
import type { RuleOfferText } from "./approval.ts";
import { Badge, Button, Card, CardHeader, IconButton, Input, cx } from "./ui/index.ts";
import { decisionChoices, decisionHead, decisionLead, optionLook, type ChoiceId } from "./decision.ts";
import { DecisionActions, DecisionHead, DecisionPendingContext, SuggestedMark } from "./decision-ui.tsx";


// ---- decisions ----

function CardHead({ children, more = 0, collapsed, onCollapse, onCancel, cancelDisabled }: { children: ComponentChildren; more?: number; collapsed: boolean; onCollapse(): void; onCancel?(): void; cancelDisabled?: boolean }) {
  return (
    <CardHeader raw class="m-ah" onClick={onCollapse}>
      <StateIcon state="asking" size={14} />
      {children}
      <span class="sp" />
      {more > 0 && (
        <Badge tone="beam" variant="soft" class="ml">
          +{more} more
        </Badge>
      )}
      {onCancel && (
        <IconButton variant="ghost" label="Cancel the question" class="b44 m-ahx" disabled={cancelDisabled} onClick={(e) => (e.stopPropagation(), !cancelDisabled && onCancel())}>
          {I.close}
        </IconButton>
      )}
      <IconButton variant="ghost" label={collapsed ? "Show the question" : "Show the conversation"} class="b44" onClick={(e) => (e.stopPropagation(), onCollapse())}>
        {collapsed ? I.up : I.down}
      </IconButton>
    </CardHeader>
  );
}

export function MAsk({ d, more = 0, card, onCard, collapsed, onCollapse, submit, cancel }: { d: Decision; more?: number; card: CardState; onCard(fn: (cs: CardState) => CardState): void; collapsed: boolean; onCollapse(): void; submit(): Promise<unknown> | void; cancel(): Promise<unknown> | void }) {
  const qs = questionsOf(d);
  const q = qs[card.index];
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const qRef = useRef<HTMLDivElement>(null);
  const [clamped, setClamped] = useState(false);
  const [readAll, setReadAll] = useState(false);
  const otherRef = useRef<HTMLInputElement>(null);
  const focusOtherRef = useRef(false);
  const bodyRef = useRef<HTMLDivElement>(null);
  const [below, setBelow] = useState(0);
  const ctxBusy = useContext(DecisionPendingContext);
  const [busyId, setBusyId] = useState<string | null>(null);
  const mounted = useRef(true);
  useEffect(() => () => {
    mounted.current = false;
  }, []);
  const busy = ctxBusy || busyId === d.id;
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
  // V0.no-interrupt-hardening: focus the Other field only when the owner explicitly taps "Other…", never on mount when
  // returning to a thread whose card already had otherOpen: true (which would pop the virtual keyboard unasked).
  useEffect(() => {
    if (!card.otherOpen) {
      focusOtherRef.current = false;
      return;
    }
    if (focusOtherRef.current && otherRef.current) {
      focusOtherRef.current = false;
      otherRef.current.focus();
    }
  }, [card.otherOpen, card.index]);
  if (!q) return null;
  const step = stepLabel(card.index, qs.length);
  const commit = askCommit(card, d);
  const picks = card.picks[card.index] ?? [];
  const otherOn = card.other[card.index] !== null || card.otherOpen;
  const passed = settledOf(card, d, card.index) && !picks.length && !otherOn;

  const tap = (i: number) => {
    if (busy) return;
    const idx = card.index;
    onCard((cs) => pickStay(cs, d, i));
    if (!q.multiSelect && idx < qs.length - 1) {
      if (timer.current) clearTimeout(timer.current);
      timer.current = setTimeout(() => onCard((cs) => (cs.index === idx ? goTo(cs, d, idx + 1) : cs)), ADVANCE_MS);
    }
  };
  const runPending = async (fn: () => Promise<unknown> | void) => {
    if (busy) return;
    setBusyId(d.id);
    try {
      await fn();
    } finally {
      if (mounted.current) setBusyId((cur) => (cur === d.id ? null : cur));
    }
  };
  const onCancel = () => void runPending(cancel);
  const onCommit = () => {
    if (busy) return;
    if (commit.act === "submit") void runPending(submit);
    else if (commit.act === "cancel") void runPending(cancel);
    else if (commit.act === "next") onCard((cs) => goTo(cs, d, nextOpen(cs, d)));
  };

  return (
    <>
      <Card as="div" tone="beam" elevation="float" class={cx("m-ask", collapsed && "collapsed")} data-fyr-busy={!collapsed || cardHasProgress(card) ? "" : undefined}>
        <CardHead more={more} collapsed={collapsed} onCollapse={onCollapse} onCancel={onCancel} cancelDisabled={busy}>
          <b>{step.text}</b>
          {step.dots && qs.length > 1 && (
            <span class="m-dots">
              {qs.map((_, i) => (
                <i key={i} class={i === card.index ? "on" : settledOf(card, d, i) ? "done" : ""} />
              ))}
            </span>
          )}
          {q.multiSelect && <span class="mt">multi-select</span>}
        </CardHead>
        {!collapsed && (
          <div class="m-abody" ref={bodyRef} onScroll={measure}>
            {card.index === 0 && <div class="m-asker">{d.agent ? `Asked by subagent “${d.agent}”` : "Asked by the thread"}</div>}
            {qs.slice(0, card.index).map((pq, i) => (
              <div key={i} class="m-prev">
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
                  <button key={`${i}:${o.label}`} type="button" class={cx("ui-opt m-op", q.multiSelect && "multi", on && "on", look.suggested && "sugg")} role={q.multiSelect ? "checkbox" : "radio"} aria-checked={on} disabled={busy} onClick={() => tap(i)}>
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
              <button
                type="button"
                class={cx("ui-opt m-op", q.multiSelect && "multi", otherOn && "on")}
                role={q.multiSelect ? "checkbox" : "radio"}
                aria-checked={otherOn}
                disabled={busy}
                onClick={() => {
                  onCard((cs) => chooseOther(cs, d));
                  if (otherRef.current) otherRef.current.focus();
                  else focusOtherRef.current = true;
                }}
              >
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
                  disabled={busy}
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
                <Button size="sm" class="m-navb" disabled={busy} onClick={() => onCard((cs) => back(cs, d))}>
                  {I.back}
                  Back
                </Button>
              )}
              <Button size="sm" pressed={passed} class={cx("m-navb", passed && "on")} disabled={busy} onClick={() => onCard((cs) => skip(cs, d))}>
                {passed ? "Unskip" : "Skip this question"}
              </Button>
            </div>
          </div>
        )}
        {!collapsed && below > 0 && (
          <button type="button" class="m-below" onClick={() => bodyRef.current?.scrollBy({ top: bodyRef.current.clientHeight * 0.8, behavior: reducedMotion() ? "auto" : "smooth" })}>
            ↓ {below} more {below === 1 ? "option" : "options"}
          </button>
        )}
      </Card>
      {!collapsed && (
        <div class="m-abar">
          <Button variant="primary" class="m-bt p" loading={busy} disabled={busy || !commit.enabled} onClick={onCommit}>
            {commit.label}
          </Button>
        </div>
      )}
    </>
  );
}

export function MAllow({ d, more = 0, t, host, collapsed, onCollapse, commit, onRefresh, offer, onRule }: { d: Decision; more?: number; t: Thread; host: string; collapsed: boolean; onCollapse(): void; commit(ok: boolean, change?: string): Promise<unknown> | void; onRefresh?(change: string): void; /** V0.approval-rule-suggest */ offer?: RuleOfferText | null; onRule?(key: string, accept: boolean): unknown }) {
  // V0.decline-reason: the line of Change… on a merge ask
  const [chg, setChg] = useState<{ id: string; text: string } | null>(null);
  const ctxBusy = useContext(DecisionPendingContext);
  const [busy, setBusy] = useState<{ id: string; choice: ChoiceId } | null>(null);
  const mounted = useRef(true);
  useEffect(() => () => {
    mounted.current = false;
  }, []);
  const pendingChoice = busy && busy.id === d.id ? busy.choice : null;
  const pending: ChoiceId | boolean = pendingChoice ?? ctxBusy;
  const change = chg && chg.id === d.id ? chg : null;
  const pr = prForEffect(t, d);
  const v = approvalView(d, t, pr);
  const { approval: a, effect: x } = v;
  // V0.one-decision: the desktop's row of choices, one press each (no pick-then-send bar): the default is the night
  // primary, the others secondary, a sensitive yes red. 44 px targets (phone.css, touch size).
  const choices = decisionChoices(v);
  const lead = decisionLead(v, pr);
  const send = async (ok: boolean, text?: string) => {
    if (pending) return;
    haptic("firm");
    const choice: ChoiceId = ok ? "yes" : text !== undefined ? "change" : "no";
    setBusy({ id: d.id, choice });
    try {
      await commit(ok, text);
    } finally {
      if (mounted.current) setBusy((cur) => (cur?.id === d.id ? null : cur));
    }
  };
  const choose = (id: ChoiceId) => {
    if (pending) return;
    if (id === "yes") void send(true);
    else if (id === "no") void send(false);
    else setChg(change ? null : { id: d.id, text: "" });
  };
  return (
    <Card as="div" tone="beam" elevation="float" class={cx("m-ask dcard", collapsed && "collapsed")} data-fyr-busy={change ? "" : undefined}>
      <CardHead more={more} collapsed={collapsed} onCollapse={onCollapse}>
        <DecisionHead text={decisionHead(v, pr)} />
      </CardHead>
      {!collapsed && (
        <div class="m-abody">
          {lead && <div class="m-q">{lead}</div>}
          {a ? <ApprovalBody a={a} host={host || v.host} who={d.agent ? `asked by subagent “${d.agent}”` : "asked by this thread"} cls="m-appr" /> : x && <EffectBody d={d} x={x} cls="m-eff" hostId={t.hostId} />}
          {a && offer && onRule && <RuleOffer phone offer={offer} onRule={onRule} />}
          <DecisionActions phone choices={choices} github={v.github} open={change ? "change" : null} busy={pending} onChoose={choose} onRefresh={onRefresh} />
          {change && <ChangeLine class="m-chgf" value={change.text} busy={!!pending} onInput={(text) => setChg({ id: d.id, text })} onSend={() => !pending && change.text.trim() && void send(false, change.text)} onCancel={() => setChg(null)} />}
        </div>
      )}
    </Card>
  );
}
