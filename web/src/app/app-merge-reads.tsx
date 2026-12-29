// V0.merged-card-goes: the owner merges on GitHub and comes back. The host reads its PRs every two minutes, so until then
// the card looked as if it still waited. Coming back, and a merge card that comes on screen, asks the host to read those
// PRs now (change.refresh). It draws nothing and moves nothing.

import { useEffect, useRef } from "preact/hooks";
import type { Thread } from "../state/types/thread.ts";
import type { useAppState } from "./app-state.tsx";
import type { useRoundState } from "./app-round.tsx";
import { AWAY_MIN_MS, dueReads, mergeCards, READ_AGAIN_MS, setMergeWitness, type MergeCard } from "../features/changes/merged-elsewhere.ts";
import { useLive } from "./latest.ts";

export function useMergeReads(c: Pick<ReturnType<typeof useAppState>, "api" | "cmds" | "store" | "moves" | "viewThread" | "threadsRef"> & Pick<ReturnType<typeof useRoundState>, "roundOn" | "roundThread" | "roundMerges">) {
  const { api, cmds, store, moves, viewThread, threadsRef, roundOn, roundThread, roundMerges } = c;
  const notify = useLive(cmds.notify);
  useEffect(() => {
    setMergeWitness({ thread: (id) => threadsRef.current[id], notify: (text) => notify.current(text) });
    return () => setMergeWitness(null);
  }, [notify, threadsRef]);

  // The card in view first, then the rows of Your move: a return reads what the owner can see waiting.
  const inView: (Thread | undefined)[] = roundOn ? (roundMerges.length ? roundMerges.map((m) => m.thread) : [roundThread]) : [viewThread];
  const live = useLive({ store, inView, all: [...inView, ...moves] });
  const last = useRef(new Map<string, number>());

  const read = useLive((cards: MergeCard[]) => {
    if (live.current.store.readOnly) return; // such a device may not ask
    for (const x of cards) {
      const t = threadsRef.current[x.thread];
      if (!t) continue;
      last.current.set(x.key, Date.now());
      // Fyr asks this by itself, so a refusal is not the owner's to read: the card may be asked for again, and the poll
      // still comes. The stream may be down (a phone coming back opens a new one); the command does not need it.
      const failed = () => last.current.delete(x.key);
      void api.command(t.hostId, "change.refresh", t.id, { change: x.change }).then((r) => r.ok || failed(), failed);
    }
  });

  // Coming back: the page shows again, or its window has the focus again.
  useEffect(() => {
    let left: number | null = document.hidden || !document.hasFocus() ? Date.now() : null;
    let again: ReturnType<typeof setTimeout> | undefined;
    const leave = () => {
      left ??= Date.now();
      clearTimeout(again);
    };
    const back = () => {
      const away = left === null ? 0 : Date.now() - left;
      left = null;
      if (away < AWAY_MIN_MS) return;
      const due = dueReads(mergeCards(live.current.all), last.current, Date.now());
      read.current(due);
      if (!due.length) return;
      const keys = new Set(due.map((x) => x.key));
      clearTimeout(again);
      again = setTimeout(() => read.current(mergeCards(live.current.all).filter((x) => keys.has(x.key))), READ_AGAIN_MS);
    };
    const onVis = () => (document.hidden ? leave() : back());
    window.addEventListener("blur", leave);
    window.addEventListener("focus", back);
    document.addEventListener("visibilitychange", onVis);
    return () => {
      clearTimeout(again);
      window.removeEventListener("blur", leave);
      window.removeEventListener("focus", back);
      document.removeEventListener("visibilitychange", onVis);
    };
  }, [live, read]);

  // A merge card that comes on screen: the open thread's, or the Round's.
  const opened = mergeCards(inView).map((x) => x.key).join("\n");
  const connected = store.conn === "live";
  useEffect(() => {
    if (opened && connected) read.current(dueReads(mergeCards(live.current.inView), last.current, Date.now(), true));
  }, [opened, connected, live, read]);
}
