// The open decision and its answers (useDecisionCards, useAnswers), the seen mark, the window title and whether focus
// is in a text field. Hooks of the App in app.tsx; each takes and returns plain objects.

import { isTextTarget } from "./app-util.tsx";
import { syncWindowPresence } from "../features/inbox/badge.ts";
import { useEffect, useRef, useState } from "preact/hooks";
import type { Decision, Thread } from "../state/types/thread.ts";
import { createKeyGuard } from "../features/thread/send-guard.ts";
import { currentDecision } from "../api/decode.ts";
import { markSent, SEEN_DELAY_MS, setWindowFocus, shouldMarkSeen } from "../state/seen.ts";
import { arrive } from "../features/inbox/arrived.ts";
import { allowArgs, answerArgs, answerThenNext, cardKey, initCard, setOther, submitOf, updateCard, type CardState } from "../features/thread/question.ts";
import type { useAppState } from "./app-state.tsx";
import type { useThreadActions } from "./app-actions.tsx";
import { decisionDone, decisionSensitive } from "../features/changes/sensitive.ts";
import { threadPrs } from "../features/thread/offers.ts";
import { mergeMethod } from "../features/changes/pr.ts";
import { lastKeyAt } from "../features/thread/activity.ts";
import { useLive } from "./latest.ts";
import { moveOnAfterAnswer } from "./no-interrupt.ts";
import { decisionGitHubMerge } from "../features/changes/workflow-scope.ts";


export function useDecisionCards(c: Pick<ReturnType<typeof useAppState>, "api" | "threadsRef" | "tracker" | "setTracker" | "cards" | "setCards" | "help" | "setInText" | "moves" | "gatedRef" | "viewThread"> & { /** the thread whose decision is answered: the open one, or the round's (V0.round) */ actThread: Thread | undefined }) {
  const { api, threadsRef, tracker, setTracker, cards, setCards, help, setInText, moves, gatedRef, viewThread, actThread } = c;
  // Decision card state follows the open decision.
  const decision: Decision | null = actThread ? currentDecision(actThread) : null;
  /* eslint-disable react-hooks/exhaustive-deps -- only a newly opened decision (its id) seeds a card; the decision and the cards are read at that moment */
  useEffect(() => {
    if (decision?.kind === "ask" && !cards[decision.id]) setCards((c) => ({ ...c, [decision.id]: initCard(decision) }));
  }, [decision?.id]);
  /* eslint-enable react-hooks/exhaustive-deps */
  const card = decision?.kind === "ask" ? (cards[decision.id] ?? null) : null;

  // ---- mark seen (SPEC 6.4) ----
  const trackerRef = useRef(tracker);
  trackerRef.current = tracker;
  useEffect(() => {
    const onFocus = () => setTracker((x) => setWindowFocus(x, true, Date.now()));
    const onBlur = () => setTracker((x) => setWindowFocus(x, false, Date.now()));
    window.addEventListener("focus", onFocus);
    window.addEventListener("blur", onBlur);
    return () => {
      window.removeEventListener("focus", onFocus);
      window.removeEventListener("blur", onBlur);
    };
  }, [setTracker]);

  // Arm a single one-shot timer only when the open thread is done, atEnd, focused, and not yet marked seen.
  useEffect(() => {
    if (!viewThread || gatedRef.current) return;
    if (tracker.focusedSince === null || !shouldMarkSeen(tracker, viewThread, tracker.focusedSince + SEEN_DELAY_MS)) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const tryMark = () => {
      const tr = trackerRef.current;
      const t = tr.threadId ? threadsRef.current[tr.threadId] : undefined;
      if (!t || gatedRef.current || tr.focusedSince === null) return;
      const now = Date.now();
      if (shouldMarkSeen(tr, t, now)) {
        setTracker((x) => markSent(x, t));
        // upTo: only what this view showed counts as seen (API v0, SPEC 6.4).
        void api.command(t.hostId, "thread.markSeen", t.id, { upTo: t.activityAt });
        return;
      }
      // Guard against a timer firing 1-2 ms before SEEN_DELAY_MS has elapsed.
      const left = SEEN_DELAY_MS - (now - tr.focusedSince);
      if (left > 0 && shouldMarkSeen(tr, t, tr.focusedSince + SEEN_DELAY_MS)) {
        timer = setTimeout(tryMark, left);
      }
    };
    const delay = Math.max(0, SEEN_DELAY_MS - (Date.now() - tracker.focusedSince));
    timer = setTimeout(tryMark, delay);
    return () => {
      if (timer !== undefined) clearTimeout(timer);
    };
  }, [api, gatedRef, setTracker, threadsRef, tracker, viewThread]);

  // ---- the window title and app badge ----
  useEffect(() => {
    syncWindowPresence(moves.length, viewThread?.title);
  }, [moves.length, viewThread?.title]);

  // Track whether focus is in a text field only while the key-hint bar (?) is visible, so focusing/blurring inputs
  // never triggers a full App re-render during normal typing.
  useEffect(() => {
    if (!help) return;
    const f = () => setInText(isTextTarget(document.activeElement));
    const out = () => setTimeout(f, 0);
    f();
    document.addEventListener("focusin", f);
    document.addEventListener("focusout", out);
    return () => {
      document.removeEventListener("focusin", f);
      document.removeEventListener("focusout", out);
    };
  }, [help, setInText]);


  return { decision, card };
}

/** Answering the open thread's decision, for both fronts: the card's state, the three commands (each says whether the
 *  host took it), and the desktop's walk on to the next thread that needs the owner.
 *
 *  `answers` is what the phone calls: it stays on the thread it answered, which its own screen leaves. `submitAsk`,
 *  `nextNeeding` and `answerField` are the desktop's: it walks on once the host took the answer and says so in an
 *  arrival bar, and its composer is the answer field of an open question (the phone's card has its own field). */
export function useAnswers(c: Pick<ReturnType<typeof useAppState>, "api" | "cmds" | "cards" | "phoneRef" | "roundFromRef" | "setCards" | "store" | "sel" | "secThreads" | "setArrival" | "modalStack" | "threadsRef"> & Pick<ReturnType<typeof useDecisionCards>, "decision" | "card"> & Pick<ReturnType<typeof useThreadActions>, "openThread" | "closeThread"> & { actThreadId: string | null; navBack(): void }) {
  const { api, cmds, actThreadId: openThreadId, phoneRef, roundFromRef, closeThread, navBack, cards, setCards, store, sel, secThreads: sec, setArrival, modalStack, threadsRef, decision, card, openThread } = c;
  const openIdRef = useLive(openThreadId);
  const secRef = useLive(sec);
  const selRef = useLive(sel);
  const openThreadRef = useLive(openThread);
  const mountedRef = useRef(true);
  useEffect(
    () => () => {
      mountedRef.current = false;
    },
    [],
  );
  const [busyIds, setBusyIds] = useState<ReadonlySet<string>>(() => new Set());
  const guard = useRef(createKeyGuard(setBusyIds)).current;
  /** `cs`: the card as the press left it, when the press itself sends (V0.round); else the card as it is. */
  const submit = (d: Decision, given?: CardState): Promise<boolean> =>
    guard.run(
      d.id,
      async () => {
        const cs = given ?? cards[d.id];
        const send = cs ? submitOf(cs, d) : null;
        if (!send || !openThreadId) return false;
        return (await cmds.run("thread.answer", [openThreadId], answerArgs(d, send))) > 0;
      },
      false,
    );
  /** V0.ask-cancel: close the card without answering; the agent hears why it has no answer. */
  const cancel = (d: Decision): Promise<boolean> =>
    guard.run(d.id, async () => (openThreadId ? (await cmds.run("thread.cancelAsk", [openThreadId], { decisionId: d.id })) > 0 : false), false);
  const allow = (d: Decision, ok: boolean, changeText?: string): Promise<boolean> =>
    guard.run(
      d.id,
      async () => {
        if (!openThreadId) return false;
        // V0.sensitive-pr: the yes to a sensitive merge asks first, with its reason, in the Merge dialog (V0.dialogs-review:
        // the one every merge asks in).
        const id = openThreadId;
        const t = threadsRef.current[id];
        // V0.workflow-scope: Fyr cannot merge it (the host refuses too); the card's yes is a link to GitHub, so 1 does nothing
        if (ok && decisionGitHubMerge(t, d)) return false;
        const why = ok ? decisionSensitive(t, d) : "";
        const plain = async () => (await cmds.run("thread.answer", [id], allowArgs(d, ok, changeText))) > 0;
        if (!why) return plain();
        const args = (d.effect?.args ?? {}) as Record<string, unknown>;
        const pr = t ? threadPrs(t).find((x) => x.url === args.pr) : undefined;
        // The ask's change, for the PR's title where the thread's PR list does not have it: the dialog says the same
        // about one merge wherever it starts.
        const change = t?.changes.find((c) => c.id === args.change || (!!c.pr?.url && c.pr.url === args.pr));
        const num = Number(/\/pull\/(\d+)/.exec(String(args.pr ?? ""))?.[1] ?? pr?.number ?? 0);
        return modalStack.askMerge({
          number: num || undefined,
          title: pr?.title ?? change?.pr?.title ?? change?.title,
          repo: pr?.repo ?? change?.pr?.repo,
          method: mergeMethod(args.method),
          sha: typeof args.head === "string" ? args.head : undefined,
          sensitive: why,
          done: decisionDone(d) || undefined,
          decision: d,
          hostId: t?.hostId,
          run: async () => {
            if (!t) return "The thread is gone.";
            const r = await api.command(t.hostId, "thread.answer", id, allowArgs(d, ok));
            return r.ok ? null : (r.error ?? "The merge did not start.");
          },
        });
      },
      false,
    );
  /** V0.round-merges: the yes to one low-risk merge of a round's shared card, on its own thread. Only for the ask the
   *  owner saw: one that closed or changed since, or that needs its own press (sensitive, GitHub only), sends nothing. */
  const mergeOne = (id: string, d: Decision): Promise<boolean> =>
    guard.run(
      d.id,
      async () => {
        const t = threadsRef.current[id];
        if (!t || currentDecision(t)?.id !== d.id || decisionGitHubMerge(t, d) || decisionSensitive(t, d)) return false;
        return (await cmds.run("thread.answer", [id], allowArgs(d, true))) > 0;
      },
      false,
    );
  const decisionBusy = !!decision && busyIds.has(decision.id);

  /** The one way both fronts change the open card: an updater on the card as it is now. */
  const onCard = (fn: (cs: CardState) => CardState) => {
    if (decision) setCards((x) => updateCard(x, decision.id, fn));
  };

  /** Opens the next (or previous) thread that needs the owner; returns its id. */
  const nextNeeding = (dir: 1 | -1, from?: string | null): string | undefined => {
    const list = secRef.current.needs.map((t) => t.id).filter((id) => id !== from);
    if (!list.length) return;
    // V0.goals-client: the marked row may be the goal's; the open thread is the one to go on from.
    const cur = from ?? openIdRef.current ?? selRef.current;
    const i = cur ? list.indexOf(cur) : -1;
    const j = i < 0 ? (dir === 1 ? 0 : list.length - 1) : (i + dir + list.length) % list.length;
    openThreadRef.current(list[j]);
    return list[j];
  };

  /** The desktop's submit: once the host took the answer, the next thread that needs the owner opens, with an arrival bar. */
  const submitAsk = (d: Decision) => {
    if (!openThreadId) return;
    const id = openThreadId;
    const from = { id, title: store.threads[id]?.title ?? "" };
    const at = Date.now();
    void answerThenNext(
      () => submit(d),
      () => {
        if (!mountedRef.current) return;
        // V0.no-interrupt-rest (3): the host's yes can come late. An owner who has opened another thread or interacted
        // since is left where they are. Read live refs after await.
        if (!moveOnAfterAnswer({ stillOpen: openIdRef.current === id, keyAfter: lastKeyAt() > at })) return;
        if (roundFromRef.current === id) return closeThread();
        const to = nextNeeding(1, id);
        if (to) setArrival(arrive(from, to, secRef.current.needs.map((t) => t.id)));
      },
    );
  };

  /** V0.round (7): an answer in a thread opened from the round goes back to the round, as submitAsk does, unless the
   *  owner has moved or pressed a key since. */
  const thenRound = async (run: () => Promise<boolean>): Promise<boolean> => {
    const id = openThreadId;
    const at = Date.now();
    const ok = await run();
    if (ok && id && roundFromRef.current === id && moveOnAfterAnswer({ stillOpen: openIdRef.current === id, keyAfter: lastKeyAt() > at })) {
      if (phoneRef.current) navBack();
      else closeThread();
    }
    return ok;
  };

  /** Enter in the desktop's answer field: the text answers the active question, then submit or move on. */
  const answerEnter = () => {
    if (!decision || decision.kind !== "ask" || !card) return;
    const r = cardKey(card, decision, "Enter", { inOther: true });
    setCards((x) => ({ ...x, [decision.id]: r.state }));
    if (r.submit) submitAsk(decision);
    if (r.cancel) void cancel(decision);
  };
  const answerField =
    decision?.kind === "ask" && card && openThreadId
      ? {
          index: card.index,
          text: card.other[card.index] ?? "",
          setText: (text: string) => onCard((cs) => setOther(cs, decision, text)),
          submit: answerEnter,
          chosen: card.otherOpen,
          busy: decisionBusy,
        }
      : null;

  return { answers: { submit, cancel, allow, mergeOne }, decisionBusy, onCard, submitAsk, thenRound, nextNeeding, answerField };
}
