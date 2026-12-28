// The desktop keyboard: every key of the list, the thread, the decision card and the single modal stack (the phone has
// touch forms for each). A hook of the App in app.tsx; it takes plain objects.

import { isTextTarget, takesActivateKey } from "./app-util.tsx";
import { sessionStore } from "../state/prefs.ts";
import { useEffect, useRef } from "preact/hooks";
import { SECTIONS } from "../features/inbox/inbox-order.ts";
import { isAvailable, resolveRef } from "../state/store.ts";
import { stepRow } from "../features/inbox/selection.ts";
import { cardKey, goTo } from "../features/thread/question.ts";
import { cardTakesKeys } from "./no-interrupt.ts";
import { escapeTarget } from "../settings/settings-nav.ts";
import { snoozeChoiceForKey } from "../features/snooze-quiet/snooze.ts";
import { takeOpen } from "../pwa/push.ts";
import { JUMP_EVENT, type JumpAsk } from "./jumps.ts";
import { stopHold } from "../features/thread/send-guard.ts";
import type { useAppState } from "./app-state.tsx";
import type { useAnswers, useDecisionCards } from "./app-cards.tsx";
import type { useThreadActions } from "./app-actions.tsx";
import type { useThreadList } from "./app-list.tsx";
import type { useNavHistory } from "./app-history.tsx";
import type { useRoundActions } from "./app-round.tsx";
import type { useGoalActions } from "./app-goals.tsx";

export function useKeyboard(
  c: Pick<
    ReturnType<typeof useAppState>,
    "store" | "route" | "setLastOpen" | "sel" | "zone" | "setZone" | "picked" | "setPicked" | "modalStack" | "setCards" | "query" | "setQuery" | "setHelp" | "searchRef" | "phone" | "phoneRef" | "cmds" | "pendingOpen" | "setPendingOpen" | "order" | "walkRows" | "sec" | "unfolded" | "toggleFold" | "viewThread" | "roundFromRef" | "goalFromRef"
  > &
    Pick<ReturnType<typeof useDecisionCards>, "decision" | "card"> &
    Pick<ReturnType<typeof useThreadActions>, "openThread" | "goHome" | "closeThread" | "openSettings" | "target" | "settle" | "settleGroup" | "archive" | "openSnooze" | "snoozeList" | "snooze" | "markUnseen"> &
    Pick<ReturnType<typeof useAnswers>, "submitAsk" | "answers" | "nextNeeding"> &
    Pick<ReturnType<typeof useThreadList>, "toggleList" | "jump"> &
    Pick<ReturnType<typeof useNavHistory>, "navGo"> &
    Pick<ReturnType<typeof useRoundActions>, "openRound" | "onRoundKey"> &
    Pick<ReturnType<typeof useGoalActions>, "goalById" | "goalsShell">,
) {
  const { store, route, setLastOpen, sel, zone, setZone, picked, setPicked, modalStack, setCards, query, setQuery, setHelp, searchRef, phone, phoneRef, cmds, pendingOpen, setPendingOpen, order, walkRows, sec, unfolded, toggleFold, viewThread, decision, card, openThread, goHome, closeThread, openSettings, target, settle, settleGroup, archive, openSnooze, snoozeList, snooze, markUnseen, submitAsk, answers, nextNeeding, toggleList, jump, navGo, roundFromRef, openRound, onRoundKey, goalById, goalsShell, goalFromRef } = c;
  // ---- keyboard ----
  const gPending = useRef(0);
  const keyRef = useRef<(e: KeyboardEvent) => void>(() => {});
  // V0.no-interrupt (3): when the open thread's decision came. One that is there when the owner opens the thread
  // takes the keys at once; one that arrives while it is open waits ARRIVAL_GRACE_MS.
  const shown = useRef<{ thread: string | null; decision: string | null; at: number }>({ thread: null, decision: null, at: 0 });
  const decisionId = decision?.id ?? null;
  const threadId = route.kind === "thread" ? route.id : null;
  useEffect(() => {
    const s = shown.current;
    shown.current = { thread: threadId, decision: decisionId, at: s.thread === threadId && decisionId !== s.decision ? Date.now() : 0 };
  }, [threadId, decisionId]);

  keyRef.current = (e: KeyboardEvent) => {
    if (phoneRef.current) return; // the phone has touch forms for every key (design/mobile, section 2)
    const k = e.key;
    const mod = e.metaKey || e.ctrlKey;

    // Decision 0049 (Pillar 2.2): single modal stack owns Escape and blocks all background shortcuts.
    const top = modalStack.top;
    if (top) {
      if (k === "Escape" && !e.defaultPrevented) {
        e.preventDefault();
        modalStack.dismissTop();
        return;
      }
      // A digit typed in the snooze dialog's own date and time field is text, not a choice.
      if (top.kind === "snooze" && !isTextTarget(e.target)) {
        // SPEC 0.5 V0.67: the keys in the order shown; V0.185: a choice that is off has no key.
        const p = snoozeChoiceForKey(snoozeList(top.ids), k);
        if (p) {
          e.preventDefault();
          snooze(p, top.ids);
        }
      }
      return;
    }

    if (mod && (k === "k" || k === "K")) {
      e.preventDefault();
      searchRef.current?.focus();
      searchRef.current?.select();
      return;
    }
    if (mod && (k === "z" || k === "Z") && !e.shiftKey && !isTextTarget(e.target)) {
      if (cmds.canUndo()) {
        e.preventDefault();
        void cmds.doUndo();
      }
      return;
    }
    if (mod || e.altKey) return;

    const el = e.target as HTMLElement | null;
    // Focused native controls (buttons, links, summaries, checkboxes, radios, interactive roles) own Enter and Space.
    if (takesActivateKey(e.target, k)) return;
    if (isTextTarget(e.target)) {
      if (el?.dataset?.other && decision?.kind === "ask" && card && k === "Tab") {
        e.preventDefault();
        setCards((c) => ({ ...c, [decision.id]: goTo(card, decision, card.index + (e.shiftKey ? -1 : 1)) }));
        return;
      }
      // Decision 0049 (Pillar 2.1): Esc step 2 — blur active text field (clearing inbox search when non-empty).
      if (k === "Escape") {
        if (el === searchRef.current && query) setQuery("");
        e.preventDefault();
        el?.blur();
      }
      return;
    }

    // g1–g6, and gw for Workspaces (V0.workspace-section)
    if (gPending.current && Date.now() - gPending.current < 1500 && /^[1-6w]$/.test(k)) {
      gPending.current = 0;
      e.preventDefault();
      const g = SECTIONS.find((s) => s.g === k);
      if (g) jump(g.key);
      return;
    }
    gPending.current = 0;

    // V0.round: the round has the pane and its keys; the list's must not act on a thread that is not in view.
    if (route.kind === "round" && onRoundKey(e)) return;

    // Decision card keys when the open thread has focus.
    if (zone === "thread" && route.kind === "thread" && decision && shown.current.decision === decision.id && cardTakesKeys(shown.current.at, Date.now())) {
      if (decision.kind === "ask" && card) {
        const r = cardKey(card, decision, k, { shift: e.shiftKey });
        if (r.handled) {
          e.preventDefault();
          setCards((c) => ({ ...c, [decision.id]: r.state }));
          if (r.focusOther) document.getElementById("composer")?.focus();
          if (r.submit) submitAsk(decision);
          if (r.cancel) void answers.cancel(decision);
          return;
        }
      } else if ((decision.kind === "approval" || decision.kind === "effect") && (k === "1" || k === "2")) {
        e.preventDefault();
        void answers.allow(decision, k === "1");
        return;
      }
    }

    const tgt = target();
    // V0.goals-client: a goal's row and page. `e` finishes it, as it settles a thread; the keys of one thread name where
    // its threads are, for a goal has many.
    const goal = goalById(tgt);
    if (goal && ("eurx".includes(k) || (!picked.size && "s#p".includes(k)))) {
      e.preventDefault();
      if (k === "e" && !goal.finishedAt) void goalsShell.finish(goal);
      else cmds.notify(goal.finishedAt ? "This workspace is closed." : "That key is for one thread. Open the workspace to reach its threads.");
      return;
    }
    // V0.workspace-section: the arrow of the marked workspace, from the keys.
    if (goal && !goal.finishedAt && zone === "list" && !e.defaultPrevented && (k === "ArrowRight" || k === "ArrowLeft") && sec.groups[goal.id]) {
      e.preventDefault();
      if (unfolded.has(goal.id) !== (k === "ArrowRight")) toggleFold(goal.id);
      return;
    }
    switch (k) {
      case "j":
      case "ArrowDown":
      case "k":
      case "ArrowUp": {
        e.preventDefault();
        const dir = k === "j" || k === "ArrowDown" ? 1 : -1;
        // V0.186: over the drawn rows only; a folded section is passed and stays folded.
        const to = stepRow(walkRows, order, sel, dir);
        // V0.109: j/k opens the row it marks when a thread is open; otherwise it only marks it.
        if (to) {
          if (route.kind === "thread" || route.kind === "goal") openThread(to);
          else setLastOpen(to);
        }
        setZone("list");
        return;
      }
      case "n":
      case "N":
        e.preventDefault();
        nextNeeding(k === "n" ? 1 : -1);
        return;
      case "Enter":
        e.preventDefault();
        if (zone === "thread" && route.kind === "thread") document.getElementById("composer")?.focus();
        else if (route.kind === "goal" && sel === route.id) document.getElementById("composer")?.focus();
        else if (sel) openThread(sel);
        // V0.home-next-decision: on Home with no row marked, Enter opens the status screen's card.
        else if (route.kind === "home") {
          const next = document.querySelector<HTMLElement>(".th .home .st-card")?.dataset.id;
          if (next) openThread(next);
        }
        return;
      case "e":
        e.preventDefault();
        if (tgt) settle(tgt);
        return;
      case "E":
        e.preventDefault();
        settleGroup();
        return;
      case "s":
        e.preventDefault();
        openSnooze(picked.size ? [...picked] : tgt ? [tgt] : []);
        return;
      case "#":
        e.preventDefault();
        archive(picked.size ? [...picked] : tgt ? [tgt] : []);
        return;
      case "u":
        e.preventDefault();
        if (tgt) markUnseen(tgt);
        return;
      case "r":
        e.preventDefault();
        if (tgt) void cmds.run("thread.retry", [tgt]);
        return;
      case "x": {
        e.preventDefault();
        if (!sel) return;
        if (goalById(sel)) return cmds.notify("A workspace is not picked with threads. Unfold it to pick its own.");
        const n = new Set(picked);
        if (n.has(sel)) n.delete(sel);
        else n.add(sel);
        setPicked(n);
        return;
      }
      case "p":
        e.preventDefault();
        if (tgt) modalStack.openPicker(picked.size ? [...picked] : [tgt]);
        return;
      case "a":
        e.preventDefault();
        openRound();
        return;
      case "c":
        e.preventDefault();
        modalStack.openNew();
        return;
      case "g":
        gPending.current = Date.now();
        return;
      case "/":
        e.preventDefault();
        searchRef.current?.focus();
        return;
      case "[":
      case "]":
      case "w":
        // V0.conversation-jumps: your previous or next message, the next card that waits for you, in the open conversation.
        if (route.kind !== "thread") return;
        e.preventDefault();
        window.dispatchEvent(new CustomEvent<JumpAsk>(JUMP_EVENT, { detail: k === "w" ? { kind: "needs", dir: 1 } : { kind: "own", dir: k === "[" ? -1 : 1 } }));
        return;
      case "?":
        e.preventDefault();
        setHelp((h) => !h);
        return;
      case "\\":
        e.preventDefault();
        toggleList();
        return;
      case "Escape": {
        e.preventDefault();
        // Decision 0049 (Pillar 2.1): predictable 3-step Escape:
        // 1) Top modal/overlay (handled above)
        // 2) Active text field (handled above) or Stop button when focused on Stop
        const t = viewThread;
        if (el?.closest?.("[data-stop]") && (t?.running || !!t?.starting) && isAvailable(t, "thread.interrupt")) {
          if (!stopHold.held(t.id, Date.now())) void cmds.run("thread.interrupt", [t.id], { via: "esc" });
          return;
        }
        // 3) Clear bulk selection / return focus to list / close open pane (Settings sub-page -> Settings list -> Home)
        if (picked.size) return setPicked(new Set());
        if (route.kind === "settings") {
          const up = escapeTarget(route.at);
          if (up) openSettings(up);
          else goHome();
          return;
        }
        if (route.kind === "changes") return goHome();
        if (route.kind === "goal") return closeThread();
        if (route.kind === "thread") {
          if (zone === "thread" && roundFromRef.current !== route.id && goalFromRef.current?.thread !== route.id) return setZone("list");
          return closeThread();
        }
        setZone("list");
        return;
      }
    }
  };

  useEffect(() => {
    const h = (e: KeyboardEvent) => keyRef.current(e);
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, []);

  /* eslint-disable react-hooks/exhaustive-deps -- opens a tapped notification's thread once, when it arrives or its thread loads */
  useEffect(() => {
    const want = pendingOpen && resolveRef(Object.values(store.threads), pendingOpen);
    if (!want || !store.threads[want]) return;
    if (phone) navGo({ screen: { name: "thread", id: want }, sheet: null });
    else openThread(want);
    takeOpen(sessionStore());
    setPendingOpen(null);
  }, [pendingOpen, store.threads]);
  /* eslint-enable react-hooks/exhaustive-deps */
}
