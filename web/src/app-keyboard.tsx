// The desktop keyboard: every key of the list, the thread, the decision card and the dialogs (the phone has touch
// forms for each). A hook of the App in app.tsx; it takes plain objects.

import { isTextTarget, takesActivateKey } from "./app-util.tsx";
import { sessionStore } from "./prefs.ts";
import { useEffect, useRef } from "preact/hooks";
import {
  SECTIONS,
  isAvailable,
  resolveRef,
} from "./store.ts";
import { stepRow } from "./selection.ts";
import { cardKey, goTo } from "./question.ts";
import { cardTakesKeys } from "./no-interrupt.ts";
import { escapeTarget } from "./settings/settings-nav.ts";
import { snoozeChoiceForKey } from "./snooze.ts";
import { takeOpen } from "./push.ts";
import { JUMP_EVENT, type JumpAsk } from "./jumps.ts";
import { openTraps } from "./focus-trap.ts";
import type { useAppState } from "./app-state.tsx";
import type { useAnswers, useDecisionCards } from "./app-cards.tsx";
import type { useThreadActions } from "./app-actions.tsx";
import type { useThreadList } from "./app-list.tsx";
import type { useProjectActions } from "./app-projects.tsx";
import type { useNavHistory } from "./app-history.tsx";
import { stopHold } from "./send-guard.ts";

export function useKeyboard(c: Pick<ReturnType<typeof useAppState>, "store" | "setLastOpen" | "view" | "sel" | "zone" | "setZone" | "picked" | "setPicked" | "dialog" | "setDialog" | "setCards" | "query" | "setQuery" | "setHelp" | "searchRef" | "phone" | "phoneRef" | "cmds" | "pendingOpen" | "setPendingOpen" | "settingsAt" | "setSettingsAt" | "openPicker" | "order" | "walkRows" | "viewThread"> & Pick<ReturnType<typeof useDecisionCards>, "decision" | "card"> & Pick<ReturnType<typeof useThreadActions>, "openThread" | "closePeek" | "closeThread" | "target" | "settle" | "settleGroup" | "archive" | "openSnooze" | "snoozeList" | "snooze" | "markUnseen"> & Pick<ReturnType<typeof useAnswers>, "submitAsk" | "answers" | "nextNeeding"> & Pick<ReturnType<typeof useThreadList>, "toggleList" | "jump"> & Pick<ReturnType<typeof useProjectActions>, "folderPickRef" | "closeFolderPick"> & Pick<ReturnType<typeof useNavHistory>, "navGo"> & Pick<ReturnType<typeof useAppState>, "board" | "setBoard">) {
  const { store, setLastOpen, view, sel, zone, setZone, picked, setPicked, dialog, setDialog, setCards, query, setQuery, setHelp, searchRef, phone, phoneRef, cmds, pendingOpen, setPendingOpen, settingsAt, setSettingsAt, openPicker, order, walkRows, viewThread, decision, card, openThread, closePeek, closeThread, target, settle, settleGroup, archive, openSnooze, snoozeList, snooze, markUnseen, submitAsk, answers, nextNeeding, toggleList, jump, folderPickRef, closeFolderPick, navGo, board, setBoard } = c;
  // ---- keyboard ----
  const gPending = useRef(0);
  const lastEsc = useRef(0);
  const keyRef = useRef<(e: KeyboardEvent) => void>(() => {});
  // V0.no-interrupt (3): when the open thread's decision came. One that is there when the owner opens the thread
  // takes the keys at once; one that arrives while it is open waits ARRIVAL_GRACE_MS.
  const shown = useRef<{ thread: string | null; decision: string | null; at: number }>({ thread: null, decision: null, at: 0 });
  const decisionId = decision?.id ?? null;
  const threadId = view?.id ?? null;
  useEffect(() => {
    const s = shown.current;
    shown.current = { thread: threadId, decision: decisionId, at: s.thread === threadId && decisionId !== s.decision ? Date.now() : 0 };
  }, [threadId, decisionId]);
  keyRef.current = (e: KeyboardEvent) => {
    if (phoneRef.current) return; // the phone has touch forms for every key (design/mobile, section 2)
    const k = e.key;
    const mod = e.metaKey || e.ctrlKey;

    if (folderPickRef.current) {
      if (k === "Escape") {
        e.preventDefault();
        closeFolderPick(null);
      }
      return;
    }
    // V0.dialogs-review (1): a modal panel the `dialog` state does not know (the Merge dialog, a confirmation, any
    // later one) is open, or one is open over the dialog: no app key acts under it, and Esc is the panel's own. The
    // rule reads the focus trap's stack, which every DialogScrim joins, so a new dialog cannot forget it.
    if (openTraps() > (dialog ? 1 : 0)) return;
    if (dialog) {
      if (k === "Escape") {
        e.preventDefault();
        // V0.119: on a Settings sub-page Esc goes to its list (a changed text field took its Esc first).
        const up = dialog === "settings" ? escapeTarget(settingsAt) : null;
        if (up) setSettingsAt(up);
        else setDialog(null);
        return;
      }
      // A digit typed in the snooze dialog's own date and time field is text, not a choice.
      if (dialog === "snooze" && !isTextTarget(e.target)) {
        // SPEC 0.5 V0.67: the keys in the order shown; V0.185: a choice that is off has no key.
        const p = snoozeChoiceForKey(snoozeList(), k);
        if (p) {
          e.preventDefault();
          snooze(p);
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
      if (k === "Escape") {
        if (el === searchRef.current && query) setQuery("");
        e.preventDefault();
        el?.blur();
        lastEsc.current = Date.now();
      }
      return;
    }

    // g1–g6
    if (gPending.current && Date.now() - gPending.current < 1500 && /^[1-6]$/.test(k)) {
      gPending.current = 0;
      e.preventDefault();
      const g = SECTIONS.find((s) => s.g === Number(k)); // V0.137: Waiting for a slot has no g key
      if (g) jump(g.key);
      return;
    }
    gPending.current = 0;

    // Decision card keys when the open thread has focus.
    if (zone === "thread" && view?.mode === "open" && decision && shown.current.decision === decision.id && cardTakesKeys(shown.current.at, Date.now())) {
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
    switch (k) {
      case "j":
      case "ArrowDown":
      case "k":
      case "ArrowUp": {
        e.preventDefault();
        const dir = k === "j" || k === "ArrowDown" ? 1 : -1;
        // V0.186: over the drawn rows only; a folded section is passed and stays folded.
        const to = stepRow(walkRows, order, sel, dir);
        // V0.109: j/k opens the row it marks when a thread is open; with nothing open it only marks it.
        if (to) {
          if (view) openThread(to, view.mode);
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
        if (zone === "thread" && view?.mode === "open") document.getElementById("composer")?.focus();
        else if (sel) openThread(sel, "open");
        // V0.home-next-decision: with no thread open and no row marked, Enter does the status screen's card: it opens
        // the thread the card shows (read from the screen, so the key does what the owner sees).
        else if (!view) {
          const next = document.querySelector<HTMLElement>(".th .home .st-card")?.dataset.id;
          if (next) openThread(next, "open");
        }
        return;
      case " ":
        e.preventDefault();
        if (!sel) return;
        if (view?.mode === "peek" && view.id === sel) closePeek();
        else openThread(sel, "peek");
        setZone("list");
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
        const n = new Set(picked);
        if (n.has(sel)) n.delete(sel);
        else n.add(sel);
        setPicked(n);
        return;
      }
      case "p":
        e.preventDefault();
        if (tgt) openPicker(picked.size ? [...picked] : [tgt]);
        return;
      case "c":
        e.preventDefault();
        setDialog("new");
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
        // V0.conversation-jumps: your previous or next message, the next card that waits for you, in the open
        // conversation. Desktop only: the phone has no keyboard and uses the bar beside the end arrow.
        if (!view) return;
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
        if (view?.mode === "peek") return closePeek();
        if (picked.size) return setPicked(new Set());
        const t = viewThread;
        const fromComposer = Date.now() - lastEsc.current < 800;
        if (t?.running && (zone === "thread" || fromComposer) && isAvailable(t, "thread.interrupt")) {
          // V0.stop-after-send (1): right after a send, Esc Esc (leave the field, then Esc) is a reflex, not a Stop.
          if (stopHold.held(t.id, Date.now())) return;
          void cmds.run("thread.interrupt", [t.id], { via: "esc" });
          return;
        }
        // V0.status-home: Esc in the list closes the thread; the first Esc brought the focus here.
        if (zone === "list" && view) return closeThread();
        if (!view && board) return setBoard(false); // V0.board-view: Esc leaves the board for the status screen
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

  /* eslint-disable react-hooks/exhaustive-deps -- opens a tapped notification's thread once, when it arrives or its thread loads; navGo and openThread (new each render) act through setters, and phone is read at that moment */
  useEffect(() => {
    // V0.client-refs: a tap names the ref; one from an older build names the id alone (decision 0031 C12).
    const want = pendingOpen && resolveRef(Object.values(store.threads), pendingOpen);
    if (!want || !store.threads[want]) return;
    if (phone) navGo({ screen: { name: "thread", id: want }, sheet: null });
    else openThread(want, "open");
    takeOpen(sessionStore()); // on screen now: done
    setPendingOpen(null);
  }, [pendingOpen, store.threads]);
  /* eslint-enable react-hooks/exhaustive-deps */

  // V0.50: Settings reloads the profiles after a provider changed.
}
