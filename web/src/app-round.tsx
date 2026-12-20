// V0.round (decision 0050): the Round's state and what the owner does in it, for both fronts. useRoundState comes before
// the answers (a card in a round is answered by the same commands as in its thread, on the round's thread);
// useRoundActions after them. Hooks of the App in app.tsx; each takes and returns plain objects.

import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { parseJson } from "./decode.ts";
import { sessionStore } from "./prefs.ts";
import type { Decision, Thread } from "./types.ts";
import { settleRun } from "./actions.ts";
import { cardTakesKeys } from "./no-interrupt.ts";
import { cardKey, questionsOf, type CardState } from "./question.ts";
import { decodeRound, goOn, notNow, PRESS_GRACE_MS, roundAnswered, roundCard, roundKey, roundRefused, roundSent, startRound, syncRound, type Round, type RoundKind } from "./round.ts";
import { isDeskEntry, recordRoute } from "./desk-history.ts";
import { useLive } from "./latest.ts";
import type { useAppState } from "./app-state.tsx";
import type { useThreadActions } from "./app-actions.tsx";
import type { useAnswers, useDecisionCards } from "./app-cards.tsx";
import type { useNavHistory } from "./app-history.tsx";

const ROUND_KEY = "fyr.round";
const NONE: ReadonlyMap<string, Thread> = new Map();

function storedRound(): Round | null {
  try {
    return parseJson(sessionStore()?.getItem(ROUND_KEY) ?? null, (v) => decodeRound(v), null);
  } catch {
    return null;
  }
}

export function useRoundState(c: Pick<ReturnType<typeof useAppState>, "store" | "searchable" | "route" | "nav" | "phone" | "openThreadId" | "viewThread" | "roundFromRef">) {
  const { store, searchable, route, nav, phone, openThreadId, viewThread, roundFromRef } = c;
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
    for (const t of Object.values(store.threads)) {
      const card = roundCard(t);
      if (card) out.set(card.key, t);
    }
    return out;
  }, [on, store.threads]);

  // The host's news, before the paint. Nothing runs while no round is on screen; the first look after that catches up.
  const was = useRef(false);
  useLayoutEffect(() => {
    if (!on || !store.loaded) {
      if (!on) was.current = false;
      return;
    }
    const inView = was.current;
    was.current = true;
    const arrivals = Object.values(searchable);
    setRound((r) => (r ? syncRound(r, new Set(present.keys()), arrivals, inView) : startRound(arrivals)));
  }, [on, present, searchable, store.loaded]);

  // The card in view keeps the thread as it last was when someone else answers it, so nothing changes under the owner.
  const at = on ? (round?.at ?? null) : null;
  const kept = useRef<{ key: string; thread: Thread } | null>(null);
  const live = at ? present.get(at) : undefined;
  if (at && live) kept.current = { key: at, thread: live };
  const roundThread = live ?? (at && kept.current?.key === at ? kept.current.thread : undefined);
  const roundGone = !!roundThread && !live;

  // When the card in view appeared: 0 for the keys when it was there as the round opened (V0.no-interrupt (3)).
  const shown = useRef<{ on: boolean; key: string | null; keys: number; since: number }>({ on: false, key: null, keys: 0, since: 0 });
  if (shown.current.on !== on || shown.current.key !== at) shown.current = { on, key: at, keys: shown.current.on && on ? Date.now() : 0, since: Date.now() };

  // Set while the open thread was opened from the round: leaving it goes back there.
  const threadId = phone ? (nav.screen.name === "thread" ? nav.screen.id : null) : route.kind === "thread" ? route.id : null;
  useEffect(() => {
    if (roundFromRef.current !== threadId) roundFromRef.current = null;
  }, [threadId, roundFromRef]);

  return { round, setRound, roundOn: on, roundThread, roundGone, roundShown: shown, /** the thread the answers act on */ actThread: on ? roundThread : viewThread, actThreadId: on ? (roundThread?.id ?? null) : openThreadId };
}

/** A thread's command that answers its card: the round moves on once the host took it. Any other only runs. */
const ANSWERS = new Set(["action.run", "action.dismiss", "change.park", "thread.retry", "thread.settle"]);

/** What a round's screen is drawn from, the same on both fronts (round-ui.tsx). */
export interface RoundView {
  round: Round | null;
  kind: RoundKind | null;
  thread: Thread | undefined;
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
  later(): void;
  resume(): void;
  open(tab?: string): void;
  openThread(id: string): void;
  close(): void;
  /** a press now was meant for the card before this one */
  early(): boolean;
}

export function useRoundActions(
  c: Pick<ReturnType<typeof useAppState>, "api" | "searchable" | "phone" | "phoneRef" | "cmds" | "setCards" | "roundFromRef"> &
    Pick<ReturnType<typeof useNavHistory>, "navGo" | "navBack"> &
    Pick<ReturnType<typeof useDecisionCards>, "decision" | "card"> &
    Pick<ReturnType<typeof useThreadActions>, "navigateRoute" | "goHome"> &
    Pick<ReturnType<typeof useAnswers>, "answers" | "onCard"> &
    ReturnType<typeof useRoundState>,
) {
  const { api, searchable, phone, phoneRef, cmds, setCards, roundFromRef, navGo, navBack, decision, card, navigateRoute, goHome, answers, onCard, round, setRound, roundOn, roundThread, roundGone, roundShown } = c;
  const key = round?.at ?? null;
  const kind = (key?.slice(0, key.indexOf(":")) as RoundKind | undefined) ?? null;
  const roundRef = useLive(round);
  const goneRef = useLive(roundGone);

  // A round the page was loaded on is an entry of its own, so Back from a card's thread comes to it.
  useEffect(() => {
    if (roundOn && !phone && !isDeskEntry(history.state)) recordRoute({ kind: "round" }, "auto");
  }, [roundOn, phone]);

  /** The owner's answer to the card in view. What no longer waits, or is on its way already, sends nothing. */
  const act = async (fn: () => Promise<boolean>): Promise<boolean> => {
    if (!key || goneRef.current || roundRef.current?.at !== key || roundRef.current.sent.includes(key)) return false;
    setRound((r) => r && roundSent(r, key));
    let ok = false;
    try {
      ok = await fn();
    } finally {
      setRound((r) => r && (ok ? roundAnswered(r, key) : roundRefused(r, key)));
    }
    return ok;
  };

  const id = roundThread?.id;
  const toThread = (thread: string, tab?: string, from = false) => {
    if (from) roundFromRef.current = thread;
    if (phoneRef.current) navGo({ screen: { name: "thread", id: thread, ...(tab ? { tab } : {}) }, sheet: null });
    else navigateRoute({ kind: "thread", id: thread, ...(tab ? { tab } : {}) });
  };

  const roundView: RoundView = {
    round,
    kind,
    thread: roundThread,
    gone: roundGone,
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
    later: () => setRound((r) => r && notNow(r, goneRef.current)),
    resume: () => setRound((r) => r && goOn(r)),
    // Open the thread where the card is: a change ready to merge on its changes, everything else in the conversation.
    open: (tab) => id && toThread(id, tab ?? (kind === "merge" ? "changes" : "conv"), true),
    openThread: (x) => toThread(x),
    close: () => (phoneRef.current ? navBack() : goHome()),
    early: () => Date.now() - roundShown.current.since < PRESS_GRACE_MS,
  };

  /** Start round: a new one over what waits now. */
  const openRound = () => {
    setRound(startRound(Object.values(searchable)));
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
