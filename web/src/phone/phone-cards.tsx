// The phone's decision cards (MAsk, MAllow), built on the shared ui/ActionCard, ui/OptionGrid, and DecisionActions
// (Decision 0049 Pillar 4) for full desktop/phone parity while preserving 44 px touch ergonomics and SPEC U26 guards.

import { I } from "./phone-icons.tsx";
import { reducedMotion } from "../ui/motion-ui.tsx";
import { haptic } from "../app/native.ts";
import type { ComponentChildren } from "preact";
import { useContext, useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import type { Decision, Thread } from "../state/types/thread.ts";
import type { HostId } from "../state/hostid.ts";
import { StateIcon } from "../ui/icons.tsx";
import { approvalView } from "../features/thread/approval-view.ts";
import { prForEffect } from "../features/thread/offers.ts";
import { questionFirst } from "../features/inbox/rows.ts";
import { answerOf, back, cardHasProgress, goTo, nextOpen, pickSends, pickStay, chooseOther, questionsOf, setOther, settledOf, skip, type CardState } from "../features/thread/question.ts";
import { ADVANCE_MS, askCommit, stepLabel } from "../app/mobile.ts";
import { EffectBody, ApprovalBody } from "../features/thread/decision-card.tsx";
import { MergeLead } from "../features/changes/merge-brief-ui.tsx";
import type { RuleOfferText } from "../features/thread/approval.ts";
import { ActionCard, Button, IconButton, Input, OptionGrid, cx } from "../ui/index.ts";
import { decisionChoices, decisionHead, decisionLead, optionLook, type ChoiceId } from "../features/thread/decision.ts";
import { DecisionActions, DecisionHead, DecisionPendingContext, RoundPlaceContext, SuggestedMark } from "../features/thread/decision-ui.tsx";
import { HumanizedThreads, ThreadText } from "../features/thread/thread-links-ui.tsx";

// ---- decisions ----

export function MAsk({
  d,
  more = 0,
  card,
  onCard,
  collapsed = false,
  onCollapse,
  submit,
  cancel,
  hostId,
  belowCard,
}: {
  d: Decision;
  more?: number;
  card: CardState;
  onCard(fn: (cs: CardState) => CardState): void;
  /** the thread's dock folds the card; in a round it is the screen (V0.round) */
  collapsed?: boolean;
  onCollapse?(): void;
  submit(cs?: CardState): Promise<unknown> | void;
  cancel(): Promise<unknown> | void;
  hostId?: HostId;
  /** V0.round-question-context: context rendered below the card and above the sticky Answer bar in the Round */
  belowCard?: ComponentChildren;
}) {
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
  const inRound = !!useContext(RoundPlaceContext);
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
    const sends = inRound ? pickSends(card, d, i) : null; // V0.round (6): as on the desktop
    if (sends) return void runPending(() => submit(sends));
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
    if (commit.act === "submit") void runPending(() => submit());
    else if (commit.act === "cancel") void runPending(cancel);
    else if (commit.act === "next") onCard((cs) => goTo(cs, d, nextOpen(cs, d)));
  };

  return (
    <>
      <ActionCard
        kind="question"
        docked
        more={more}
        collapsed={collapsed}
        onCollapse={onCollapse}
        collapseLabel={collapsed ? "Show the question" : "Show the conversation"}
        class="m-ask"
        headerClass="m-ah"
        bodyClass="m-abody"
        bodyRef={bodyRef}
        onBodyScroll={measure}
        data-fyr-busy={!collapsed || cardHasProgress(card) ? "" : undefined}
        icon={<StateIcon state="asking" size={14} />}
        header={
          <>
            <b>{step.text}</b>
            {step.dots && qs.length > 1 && (
              <span class="m-dots">
                {qs.map((_, i) => (
                  <i key={i} class={i === card.index ? "on" : settledOf(card, d, i) ? "done" : ""} />
                ))}
              </span>
            )}
            {q.multiSelect && <span class="mt">multi-select</span>}
          </>
        }
        headerEnd={
          <IconButton
            variant="ghost"
            label="Cancel the question"
            class="b44 m-ahx"
            disabled={busy}
            onClick={(e) => {
              e.stopPropagation();
              if (!busy) onCancel();
            }}
          >
            {I.close}
          </IconButton>
        }
        bodyAfter={
          below > 0 ? (
            <button type="button" class="m-below" onClick={() => bodyRef.current?.scrollBy({ top: bodyRef.current.clientHeight * 0.8, behavior: reducedMotion() ? "auto" : "smooth" })}>
              ↓ {below} more {below === 1 ? "option" : "options"}
            </button>
          ) : undefined
        }
      >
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
        <div ref={qRef} class={cx("m-q", !readAll && !inRound && "clamp")}>
          {/* V0.owner-words: cut on the phone, the sentence that asks stands first; Read all shows it as written */}
          <ThreadText text={!readAll && !inRound ? questionFirst(q.question) : q.question} host={hostId} />
        </div>
        {!inRound && (clamped || readAll) && (
          <button type="button" class="m-rd" onClick={() => setReadAll(!readAll)}>
            {readAll ? "Show less" : "Read all"}
          </button>
        )}
        <OptionGrid class="m-opts" multi={!!q.multiSelect} ariaLabel={q.question}>
          {q.options.map((o, i) => {
            const on = picks.includes(o.label);
            const look = optionLook(o); // V0.one-decision: the suggested option says so, as on the desktop
            return (
              <button key={`${i}:${o.label}`} type="button" class={cx("ui-opt m-op", q.multiSelect && "multi", on && "on", look.suggested && "sugg")} role={q.multiSelect ? "checkbox" : "radio"} aria-checked={on} disabled={busy} onClick={() => tap(i)}>
                <i class="mk" />
                <span class="ot">
                  <span class="a">
                    <HumanizedThreads text={look.label} host={hostId} />
                    {look.suggested && <SuggestedMark />}
                  </span>
                  {o.description && (
                    <span class="d">
                      <HumanizedThreads text={o.description} host={hostId} />
                    </span>
                  )}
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
        </OptionGrid>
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
      </ActionCard>
      {belowCard}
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

export function MAllow({
  d,
  more = 0,
  t,
  host,
  collapsed = false,
  onCollapse,
  commit,
  onRefresh,
  offer,
  onRule,
}: {
  d: Decision;
  more?: number;
  t: Thread;
  host: string;
  collapsed?: boolean;
  onCollapse?(): void;
  commit(ok: boolean, change?: string): Promise<unknown> | void;
  onRefresh?(change: string): void;
  /** V0.approval-rule-suggest */
  offer?: RuleOfferText | null;
  onRule?(key: string, accept: boolean): unknown;
}) {
  // V0.decline-reason: the line of Change… on a merge ask
  const [chg, setChg] = useState<{ id: string; text: string } | null>(null);
  const ctxBusy = useContext(DecisionPendingContext);
  const inRound = !!useContext(RoundPlaceContext);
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
  const kind = x?.details.action === "pr.merge" ? "merge" : "approval";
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
    <ActionCard
      kind={kind}
      docked
      more={more}
      collapsed={collapsed}
      onCollapse={onCollapse}
      collapseLabel={collapsed ? "Show the card" : "Show the conversation"}
      class="m-ask dcard"
      headerClass="m-ah"
      bodyClass="m-abody"
      data-fyr-busy={change ? "" : undefined}
      icon={<StateIcon state="asking" size={14} />}
      header={<DecisionHead text={decisionHead(v, inRound ? null : pr)} />}
      lead={inRound && kind === "merge" ? <MergeLead d={d} title={lead} hostId={t.hostId} /> : lead ? <div class="m-q">{lead}</div> : undefined}
    >
      {a ? <ApprovalBody a={a} host={host || v.host} hostId={t.hostId} who={d.agent ? `asked by subagent “${d.agent}”` : "asked by this thread"} cls="m-appr" /> : x && <EffectBody d={d} x={x} cls="m-eff" hostId={t.hostId} pr={pr} />}
      <DecisionActions
        choices={choices}
        github={v.github}
        open={change ? "change" : null}
        busy={pending}
        ruleOffer={a && offer && onRule ? { offer, onRule } : null}
        changeLine={
          change
            ? {
                class: "m-chgf",
                value: change.text,
                busy: !!pending,
                onInput: (text) => setChg({ id: d.id, text }),
                onSend: () => !pending && change.text.trim() && void send(false, change.text),
                onCancel: () => setChg(null),
              }
            : null
        }
        onChoose={choose}
        onRefresh={onRefresh}
      />
    </ActionCard>
  );
}
