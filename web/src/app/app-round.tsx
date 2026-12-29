// V0.round (decision 0050): the Round's state and what the owner does in it, for both fronts. useRoundState comes before
// the answers (a card in a round is answered by the same commands as in its thread, on the round's thread);
// useRoundActions after them. Hooks of the App in app.tsx; each takes and returns plain objects.

import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { parseJson } from "../api/decode.ts";
import { sessionStore } from "../state/prefs.ts";
import type { Decision, Thread } from "../state/types/thread.ts";
import type { FyrEvent } from "../state/types/events.ts";
import { settleRun } from "../features/thread/actions.ts";
import { cardTakesKeys } from "./no-interrupt.ts";
import { currentDecision } from "../api/decode.ts";
import { cardKey, questionsOf, type CardState } from "../features/thread/question.ts";
import { finishCovers, finishing, decodeRound, goOn, leaveBatch, leftOut, notNow, PRESS_GRACE_MS, roundAnswered, roundBatch, roundCard, roundKey, roundRefused, roundSent, startRound, syncRound, type Round, type RoundItem, type RoundKind } from "../features/round/round.ts";
import { goalAsk, goalAskRows, openGoals, type Goal } from "../features/goals/goals.ts";
import type { useGoalActions } from "./app-goals.tsx";
import { isDeskEntry, recordRoute } from "./desk-history.ts";
import { useLive } from "./latest.ts";
import type { useAppState } from "./app-state.tsx";
import type { useConnection } from "./app-connection.tsx";
import type { useThreadActions } from "./app-actions.tsx";
import type { useAnswers, useDecisionCards } from "./app-cards.tsx";
import type { useNavHistory } from "./app-history.tsx";
import { mergedElsewhere, mergedElsewhereText } from "../features/changes/merged-elsewhere.ts";
import { fromRound } from "../api/origin.ts";
import { currentPress, withPress } from "../api/press.ts";

const ROUND_KEY = "fyr.round";
const NONE: ReadonlyMap<string, Thread> = new Map();

function storedRound(): Round | null {
  try {
    return parseJson(sessionStore()?.getItem(ROUND_KEY) ?? null, (v) => decodeRound(v), null);
  } catch {
    return null;
  }
}

export function useRoundState(c: Pick<ReturnType<typeof useAppState>, "store" | "searchable" | "route" | "nav" | "phone" | "openThreadId" | "viewThread" | "roundFromRef" | "goalFromRef" | "goalOf" | "askRows">) {
  const { store, searchable, route, nav, phone, openThreadId, viewThread, roundFromRef, goalFromRef, goalOf, askRows } = c;
  const on = phone ? nav.screen.name === "round" : route.kind === "round";
  const [round, setRound] = useState<Round | null>(storedRound);
  useEffect(() => {
    try {
      if (round) sessionStore()?.setItem(ROUND_KEY, JSON.stringify(round));
    } catch {
      // a full or blocked storage: the round lasts as long as the page
    }
  }, [round]);

  // The cards that wait now, over every thread: a search or a filter typed meanwhile never takes one out of the round.
  const present = useMemo(() => {
    if (!on) return NONE;
    const out = new Map<string, Thread>();
    for (const t of [...Object.values(store.threads), ...goalAskRows(openGoals(store.goals))]) {
      const card = roundCard(t);
      if (card) out.set(card.key, t);
    }
    return out;
  }, [on, store.threads, store.goals]);

  // The host's news, before the paint. Nothing runs while no round is on screen; the first look after that catches up.
  const was = useRef(false);
  useLayoutEffect(() => {
    if (!on || !store.loaded) {
      if (!on) was.current = false;
      return;
    }
    const inView = was.current;
    was.current = true;
    const scopeId = round?.scope;
    const scopedGoal = scopeId ? store.goals.find((g) => g.id === scopeId) : undefined;
    const scopeArrivals = (all: Thread[]) =>
      scopedGoal ? all.filter((t) => t.goal?.id === scopedGoal.id || scopedGoal.threads.includes(t.id)) : all;
    const arrivals = scopeArrivals([...Object.values(searchable), ...askRows, ...(scopedGoal ? goalAskRows([scopedGoal]) : [])]);
    const finish = finishing(askRows);
    setRound((r) => (r ? syncRound(r, new Set([...present].filter(([k, t]) => k === r.at || !finishCovers(t, goalOf, finish)).map(([k]) => k)), arrivals, inView, goalOf) : startRound(arrivals, goalOf)));
  }, [on, present, searchable, askRows, goalOf, store.loaded, store.goals, round?.scope]);

  // The card in view keeps the thread as it last was when someone else answers it, so nothing changes under the owner.
  const at = on ? (round?.at ?? null) : null;
  const batch = useMemo(() => (on && round ? roundBatch(round) : []), [on, round]);
  const kept = useRef<ReadonlyMap<string, Thread>>(NONE);
  const inCard = at ? [at, ...batch.map((i) => i.key)] : [];
  kept.current = new Map(inCard.flatMap((k) => { const t = present.get(k) ?? kept.current.get(k); return t ? [[k, t] as const] : []; }));
  const roundThread = at ? kept.current.get(at) : undefined;
  // V0.round-merges: a shared card lists each merge with its own thread; it is gone when none of them waits any more.
  const roundMerges: RoundMerge[] = batch.flatMap((i) => {
    const thread = kept.current.get(i.key);
    return thread ? [{ item: i, thread, gone: !i.done && !present.has(i.key) }] : [];
  });
  const roundGone = batch.length ? roundMerges.every((m) => m.gone) : !!at && !!roundThread && !present.has(at);
  /** one card while its merges land, whichever of them the round stands on */
  const cardId = batch[0]?.batch ?? at;

  // When the card in view appeared: 0 for the keys when it was there as the round opened (V0.no-interrupt (3)).
  const shown = useRef<{ on: boolean; key: string | null; keys: number; since: number }>({ on: false, key: null, keys: 0, since: 0 });
  if (shown.current.on !== on || shown.current.key !== cardId) shown.current = { on, key: cardId, keys: shown.current.on && on ? Date.now() : 0, since: Date.now() };

  // Set while the open thread or goal was opened from the round, or the thread from that goal: leaving it goes back there.
  const openId = phone ? (nav.screen.name === "thread" || nav.screen.name === "goal" ? nav.screen.id : null) : route.kind === "thread" || route.kind === "goal" ? route.id : null;
  useEffect(() => {
    const from = goalFromRef.current;
    if (roundFromRef.current !== openId && !(from?.thread === openId && from?.goal === roundFromRef.current)) roundFromRef.current = null;
  }, [openId, roundFromRef, goalFromRef]);

  // V0.round-question-context: a question card in the Round needs its thread's timeline so what the agent showed
  // (screenshots, HTML previews) and said right before it appears beside the question, without opening the thread.
  const roundAskThreadId =
    on && roundThread && !roundMerges.length && roundCard(roundThread)?.kind === "decision" && currentDecision(roundThread)?.kind === "ask"
      ? roundThread.id
      : null;

  return { round, setRound, roundOn: on, roundThread, roundGone, roundMerges, roundCardId: cardId, roundShown: shown, roundAskThreadId, /** the thread the answers act on */ actThread: on ? roundThread : viewThread, actThreadId: on ? (roundThread?.id ?? null) : openThreadId };
}

/** A thread's command that answers its card: the round moves on once the host took it. Any other only runs. */
const ANSWERS = new Set(["action.run", "action.dismiss", "change.park", "thread.retry", "thread.settle"]);

/** V0.round-merges: one merge of a shared card. */
export interface RoundMerge {
  item: RoundItem;
  thread: Thread;
  /** answered somewhere else, or taken back */
  gone: boolean;
}

/** What a round's screen is drawn from, the same on both fronts (round-ui.tsx). */
export interface RoundView {
  round: Round | null;
  kind: RoundKind | null;
  /** what names the card in view: it is drawn anew when this changes */
  id: string | null;
  /** V0.round-merges: the merges of a shared card; empty for a card of one */
  merges: RoundMerge[];
  leaveOut(key: string, out: boolean): void;
  /** merge what is not left out, one after another; the rest come back as cards of their own */
  mergeAll(): Promise<void>;
  apart(): void;
  openMerge(m: RoundMerge): void;
  thread: Thread | undefined;
  /** V0.round-question-context: the thread's timeline while a question card is in view; undefined while loading */
  events?: FyrEvent[];
  /** true when reading the thread's timeline failed (rule 11: not loaded is not empty) */
  eventsFailed?: boolean;
  /** V0.merged-card-goes: why, when the PR of a merge ended on GitHub */
  goneWhy?: string;
  /** the card in view no longer waits: answered elsewhere, or withdrawn */
  gone: boolean;
  decision: Decision | null;
  card: CardState | null;
  onCard(fn: (cs: CardState) => CardState): void;
  submit(d: Decision, cs?: CardState): Promise<boolean>;
  cancel(d: Decision): Promise<boolean>;
  allow(d: Decision, ok: boolean, change?: string): Promise<boolean>;
  /** a command on the card's thread */
  run(action: string, args?: Record<string, unknown>): Promise<boolean>;
  /** the same for the Merge dialog, which shows the host's refusal itself: its text, or null */
  send(action: string, args?: Record<string, unknown>): Promise<string | null>;
  /** V0.goals-client: the goal's own card: finish it, not yet, or tick the check in view */
  goal(answer: "finish" | "notYet" | "tick", g: Goal): Promise<boolean>;
  later(): void;
  resume(): void;
  open(tab?: string): void;
  openThread(id: string): void;
  close(): void;
  /** a press now was meant for the card before this one */
  early(): boolean;
}

export function useRoundActions(
  c: Pick<ReturnType<typeof useAppState>, "api" | "store" | "searchable" | "phone" | "phoneRef" | "cmds" | "setCards" | "roundFromRef" | "goalOf" | "askRows"> &
    Pick<ReturnType<typeof useConnection>, "eventsFailed"> &
    Pick<ReturnType<typeof useNavHistory>, "navGo" | "navBack"> &
    Pick<ReturnType<typeof useDecisionCards>, "decision" | "card"> &
    Pick<ReturnType<typeof useThreadActions>, "navigateRoute" | "goHome"> &
    Pick<ReturnType<typeof useAnswers>, "answers" | "onCard"> &
    Pick<ReturnType<typeof useGoalActions>, "goalsShell"> &
    ReturnType<typeof useRoundState>,
) {
  const { api, store, eventsFailed, searchable, phone, phoneRef, cmds, setCards, roundFromRef, navGo, navBack, decision, card, navigateRoute, goHome, answers, onCard, round, setRound, roundOn, roundThread, roundGone, roundMerges, roundCardId, roundShown, roundAskThreadId, goalOf, askRows, goalsShell } = c;
  const key = round?.at ?? null;
  const kind = roundMerges.length ? "merges" : ((key?.slice(0, key.indexOf(":")) as RoundKind | undefined) ?? null);
  const gones = (ms: RoundMerge[]) => new Set(ms.filter((m) => m.gone).map((m) => m.item.key));
  const roundRef = useLive(round);
  const goneRef = useLive(roundGone);
  const mergesRef = useLive(roundMerges);

  // A round the page was loaded on is an entry of its own, so Back from a card's thread comes to it.
  useEffect(() => {
    if (roundOn && !phone && !isDeskEntry(history.state)) recordRoute({ kind: "round" }, "auto");
  }, [roundOn, phone]);

  const id = roundThread?.id;

  /** The owner's answer to the card in view. What no longer waits, or is on its way already, sends nothing. */
  const act = async (fn: () => Promise<boolean>): Promise<boolean> => {
    if (!key || goneRef.current || roundRef.current?.at !== key || roundRef.current.sent.includes(key)) return false;
    setRound((r) => r && roundSent(r, key));
    let ok = false;
    try {
      // V0.round-measure: the commands this answer sends say they came from the Round.
      ok = await fromRound([id, roundThread?.goal?.id ?? (id ? goalOf.get(id)?.id : undefined)], fn);
    } finally {
      setRound((r) => r && (ok ? roundAnswered(r, key) : roundRefused(r, key)));
    }
    return ok;
  };

  /** V0.round-merges: one answer per merge, each with the thread's own command; one after another, as Merge all green
   *  does, so two merges to one branch do not meet. The card stands until the last has its answer. */
  const mergeAll = async () => {
    if (roundRef.current?.sent.length) return;
    const list = roundMerges.filter((m) => !m.gone && !m.item.out && !m.item.done);
    if (!list.length) return;
    setRound((r) => r && list.reduce((x, m) => roundSent(x, m.item.key), r));
    const took: string[] = [];
    const press = currentPress(); // V0.unlock-every-screen: every merge of the card is this press's
    for (const m of list) {
      const d = currentDecision(m.thread);
      if (!d || !(await withPress(press, () => fromRound([m.thread.id], () => answers.mergeOne(m.thread.id, d))).catch(() => false))) continue;
      took.push(m.item.key);
      setRound((r) => r && roundAnswered(r, m.item.key));
    }
    // Refused ones still wait; what someone else answered meanwhile does not.
    setRound((r) => r && leaveBatch(r, took, new Set([...gones(mergesRef.current)].filter((k) => !took.includes(k)))));
  };

  const toThread = (thread: string, tab?: string, from = false) => {
    if (from) roundFromRef.current = thread;
    if (phoneRef.current) navGo({ screen: { name: "thread", id: thread, ...(tab ? { tab } : {}) }, sheet: null });
    else navigateRoute({ kind: "thread", id: thread, ...(tab ? { tab } : {}) });
  };

  // V0.merged-card-goes: the card keeps the thread as it was; the store has it as it is.
  const elsewhere = roundGone && roundThread && !roundMerges.length ? mergedElsewhere(currentDecision(roundThread), store.threads[roundThread.id]) : null;
  const roundView: RoundView = {
    round,
    kind,
    id: roundCardId,
    merges: roundMerges,
    leaveOut: (k, out) => setRound((r) => r && (r.sent.length ? r : leftOut(r, k, out))),
    mergeAll,
    apart: () => setRound((r) => r && (r.sent.length ? r : leaveBatch(r, [], gones(mergesRef.current)))),
    openMerge: (m) => toThread(m.thread.id, "changes", true),
    thread: roundThread,
    events: roundAskThreadId ? store.events[roundAskThreadId] : undefined,
    eventsFailed: roundAskThreadId ? !!eventsFailed[roundAskThreadId] : false,
    gone: roundGone,
    goneWhy: elsewhere ? `${mergedElsewhereText(elsewhere)} This no longer waits for you.` : undefined,
    decision,
    card,
    onCard,
    submit: (d, cs) => act(() => answers.submit(d, cs)),
    cancel: (d) => act(() => answers.cancel(d)),
    allow: (d, ok, change) => act(() => answers.allow(d, ok, change)),
    run: async (action, args) => {
      if (!id) return false;
      const go = async () => (action === "thread.settle" ? (await cmds.took(action, [id], args, settleRun(roundThread))).length : await cmds.run(action, [id], args)) > 0;
      return ANSWERS.has(action) ? act(go) : go();
    },
    send: async (action, args) => {
      let err: string | null = "It no longer waits for you.";
      await act(async () => {
        const r = await api.command(roundThread!.hostId, action, id, args);
        err = r.ok ? null : (r.error ?? "The merge did not start.");
        return r.ok;
      });
      return err;
    },
    goal: (answer, g) =>
      act(() => {
        const point = goalAsk(g)?.point;
        if (answer === "tick") return point ? goalsShell.tick(g, point, true) : Promise.resolve(false);
        return answer === "finish" ? goalsShell.finish(g) : goalsShell.notYet(g);
      }),
    later: () =>
      setRound((r) => {
        if (!r || (roundMerges.length && r.sent.length)) return r; // on their way: the card goes on by itself
        return notNow(r, roundMerges.length ? gones(roundMerges) : new Set(goneRef.current && r.at ? [r.at] : []));
      }),
    resume: () => setRound((r) => r && goOn(r)),
    // Open the thread where the card is: a change ready to merge on its changes, everything else in the conversation.
    // A shared card has no thread of its own: each merge opens its own.
    open: (tab) => roundThread?.goal ? ((roundFromRef.current = roundThread.goal.id), goalsShell.open(roundThread.goal.id)) : id && !roundMerges.length && toThread(id, tab ?? (kind === "merge" ? "changes" : "conv"), true),
    openThread: (x) => toThread(x),
    close: () => {
      const scope = roundRef.current?.scope;
      if (phoneRef.current) navBack();
      else if (scope) navigateRoute({ kind: "goal", id: scope });
      else goHome();
    },
    early: () => Date.now() - roundShown.current.since < PRESS_GRACE_MS,
  };

  /** Start round: a new one over what waits now (or scoped to one workspace when workspaceId is given). */
  const openRound = (workspaceId?: string) => {
    const g = workspaceId ? goalsShell.goals.find((x) => x.id === workspaceId) : undefined;
    const rows = g
      ? [
          ...g.threads.flatMap((tid) => (searchable[tid] ? [searchable[tid]] : [])),
          ...goalAskRows([g]),
        ]
      : [...Object.values(searchable), ...askRows];
    setRound(startRound(rows, goalOf, g?.id));
    if (phoneRef.current) navGo({ screen: { name: "round" }, sheet: null });
    else navigateRoute({ kind: "round" });
  };

  /** The desktop's keys while the round has the pane; false: the key is the app's. */
  const onRoundKey = (e: KeyboardEvent): boolean => {
    const ask = decision?.kind === "ask" && card ? decision : null;
    const ready = !roundGone && cardTakesKeys(roundShown.current.keys, Date.now());
    const r = roundKey({ key: e.key, shift: e.shiftKey, repeat: e.repeat }, { card: !!roundThread, ready, questions: ask ? questionsOf(ask).length : 0 });
    if (r.do === "pass") return false;
    if (r.do === "none") return true;
    e.preventDefault();
    if (r.do === "back") roundView.close();
    else if (r.do === "later") roundView.later();
    else if (r.do === "thread") roundView.open();
    // The card's own button, so a key does what the press does, and a button that is off does nothing.
    else if (r.do === "press") document.querySelector<HTMLElement>(`.rd [data-key="${r.n}"]:not(:disabled)`)?.click();
    else if (ask && card) {
      const k = cardKey(card, ask, e.key, { shift: e.shiftKey });
      setCards((x) => ({ ...x, [ask.id]: k.state }));
      if (k.submit) void roundView.submit(ask, k.state);
      if (k.cancel) void roundView.cancel(ask);
    }
    return true;
  };

  return { roundView, openRound, onRoundKey };
}
