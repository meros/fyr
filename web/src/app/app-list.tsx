// The desktop's thread list: shown or hidden (V0.40), its sections opening/closing consistently and jumped to, the
// open row kept in view, and sending in the open thread. A hook of the App in app.tsx; it takes and returns plain
// objects.

import { useEffect, useState } from "preact/hooks";
import { sectionOf, isPinned, type SectionKey } from "../features/inbox/inbox-order.ts";
import { placeOf } from "../features/inbox/still-list.ts";
import { markListFilter } from "../features/inbox/still-list-ui.ts";
import { cutSection } from "../features/inbox/selection.ts";
import { isOpen } from "../features/inbox/inbox.tsx";
import { listPref, listShown, setListPref } from "../state/prefs.ts";
import type { useAppState } from "./app-state.tsx";
import type { useThreadActions } from "./app-actions.tsx";
import { type SendArgs } from "../features/thread/composer.tsx";

export function useThreadList(c: Pick<ReturnType<typeof useAppState>, "store" | "route" | "setLastOpen" | "sel" | "setZone" | "sectionOpen" | "setSectionOpen" | "setExpanded" | "cmds" | "limits" | "listed" | "rows" | "sec" | "guest" | "order"> & Pick<ReturnType<typeof useThreadActions>, "openThread">) {
  const { store, route, setLastOpen, sel, setZone, sectionOpen, setSectionOpen, setExpanded, cmds, limits, listed, rows, sec, guest, order, openThread } = c;
  // ---- the thread list (V0.40): hideable, hidden by default in a narrow window ----
  const [listPrefState, setListPrefState] = useState<boolean | null>(() => listPref());
  const [winW, setWinW] = useState(() => (typeof window !== "undefined" ? window.innerWidth : 1440));
  useEffect(() => {
    const on = () => setWinW(window.innerWidth);
    window.addEventListener("resize", on);
    return () => window.removeEventListener("resize", on);
  }, []);
  const listOn = listShown(listPrefState, winW, route.kind !== "home");
  const toggleList = () => {
    setListPrefState(!listOn);
    setListPref(!listOn);
  };

  /** V0.ux-inbox-vocabulary-queue: toggling a section header or jumping from the Rail/lens uses the same persistent fold state (no auto-hide timer). */
  const toggleSection = (k: SectionKey) => {
    markListFilter(); // V0.list-motion (7): a fold changes what is shown, as a filter does
    const next = !isOpen(k, sectionOpen);
    setSectionOpen((o) => ({ ...o, [k]: next }));
  };
  const nameSection = (k: SectionKey) => {
    markListFilter();
    setSectionOpen((o) => ({ ...o, [k]: true }));
  };

  const jump = (k: SectionKey) => {
    if (!sec[k].length) return; // an empty section is not a place to go
    if (!listOn) {
      setListPrefState(true); // jumping to a section shows the list (V0.40)
      setListPref(true);
    }
    nameSection(k);
    // V0.workspace-section: a workspace that asks is marked at its ask in Your move, so the jump takes the first one marked here.
    const first = k === "workspaces" ? sec[k].find((t) => !sec.needs.some((n) => n.id === t.id)) : sec[k][0];
    document.getElementById(`sec-${k}`)?.scrollIntoView({ block: "start" });
    if (first) {
      // V0.109: the row g1–g6 marks is the open thread.
      if (route.kind === "thread" || route.kind === "goal") openThread(first.id);
      else setLastOpen(first.id);
      setZone("list");
    }
  };

  // V0.109, V0.186: the open thread's row is drawn when its section is open.
  const openId = route.kind === "thread" ? route.id : null;
  const openRow = route.kind === "thread" || route.kind === "goal" ? sel : null;
  const openSection = openRow && listed[openRow] ? sectionOf(listed[openRow]) : openId && store.threads[openId] ? sectionOf(store.threads[openId]) : null;
  /* eslint-disable react-hooks/exhaustive-deps -- expands the open thread's section only when the open thread, the open section or whether it is listed changes; on every rows update it would re-expand a section the owner folded */
  useEffect(() => {
    const k = cutSection(rows, openRow, limits, sectionOpen);
    if (k) (markListFilter(), setExpanded((x) => (x[k] ? x : { ...x, [k]: true })));
  }, [openRow, openSection, !!(openRow && listed[openRow]), limits, sectionOpen]);
  /* eslint-enable react-hooks/exhaustive-deps */

  // Keep the mark visible: when it changes, moves to another section or the pinned block, or is drawn again.
  // Deferred to rAF and skipped when already inside the viewport so clicking a visible row never forces a sync layout.
  const selPlace = sel && listed[sel] ? `${placeOf(rows, sel)?.section ?? sectionOf(listed[sel])}:${isPinned(listed[sel])}:${order.includes(sel)}:${guest?.why ?? ""}` : "";
  useEffect(() => {
    if (!sel) return;
    const id = CSS.escape(sel);
    const raf = requestAnimationFrame(() => {
      // V0.workspace-section: a workspace that asks is marked at its ask in Your move
      const el = document.querySelector<HTMLElement>(`.list [data-id="ask:${id}"]`) ?? document.querySelector<HTMLElement>(`.list [data-id="${id}"]`);
      if (!el) return;
      const list = el.closest<HTMLElement>(".list");
      if (list) {
        const er = el.getBoundingClientRect();
        const lr = list.getBoundingClientRect();
        if (er.top >= lr.top && er.bottom <= lr.bottom) return;
      }
      el.scrollIntoView({ block: "nearest" });
    });
    return () => cancelAnimationFrame(raf);
  }, [sel, selPlace, listOn]);

  const send = async (args: SendArgs): Promise<boolean> => (openId ? cmds.send(openId, args) : false);


  return { winW, listOn, toggleList, toggleSection, nameSection, jump, send };
}
