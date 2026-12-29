// V0.ux-shell-routing-scope (amends V0.app-state-renders): the single modal stack for both desktop and phone.
// `new`, `snooze`, `picker`, `handover`, `folderPicker`, `confirm`, and `merge` all live in one ordered stack, so
// keyboard handling, Esc dismissal, and overlay stacking share one source of truth (no openTraps() or folderPickRef hacks).
// Settings is no longer a modal: it is a main-pane route (route.ts).

import { useEffect, useMemo, useReducer, useRef } from "preact/hooks";
import type { Ask } from "../ui/confirm.ts";
import type { MergeAsk } from "../features/changes/pr.ts";
import type { RunsOnStart } from "../features/thread/runs-on.ts";
import type { PickOptions } from "../features/projects/folder-picker.tsx";

export type BaseModalKind = "new" | "snooze" | "picker" | "handover" | "goal";
export type OverlayModalKind = "folderPicker" | "confirm" | "merge";
export type ModalKind = BaseModalKind | OverlayModalKind;

/** V0.workspace-ux: optional workspace binding when opening NewThreadFormView from inside a workspace. */
export interface NewThreadTarget {
  goalId: string;
  asLead?: boolean;
}

export type ModalEntry =
  | { kind: "new"; id: number; workspace?: NewThreadTarget }
  | { kind: "snooze"; id: number; ids: string[] }
  | { kind: "picker"; id: number; ids: string[] }
  | { kind: "handover"; id: number; threadId: string; start: RunsOnStart }
  | { kind: "goal"; id: number; threadId?: string; goalId?: string }
  | { kind: "folderPicker"; id: number; options: PickOptions; resolve: (path: string | null) => void }
  | { kind: "confirm"; id: number; ask: Ask; resolve: (ok: boolean) => void }
  | { kind: "merge"; id: number; ask: MergeAsk; resolve: (ok: boolean) => void };

export type ModalInput =
  | { kind: "new"; workspace?: NewThreadTarget }
  | { kind: "snooze"; ids: string[] }
  | { kind: "picker"; ids: string[] }
  | { kind: "handover"; threadId: string; start: RunsOnStart }
  | { kind: "goal"; threadId?: string; goalId?: string }
  | { kind: "folderPicker"; options: PickOptions; resolve: (path: string | null) => void }
  | { kind: "confirm"; ask: Ask; resolve: (ok: boolean) => void }
  | { kind: "merge"; ask: MergeAsk; resolve: (ok: boolean) => void };

export interface ModalStackState {
  stack: ModalEntry[];
  nextId: number;
}

export type ModalStackAction =
  | { type: "push"; entry: ModalInput }
  | { type: "remove"; id: number }
  | { type: "removeKind"; kind: ModalKind }
  | { type: "pop" };

const BASE_KINDS = new Set<ModalKind>(["new", "snooze", "picker", "handover", "goal"]);

export function initialModalStack(): ModalStackState {
  return { stack: [], nextId: 1 };
}

export function topModal(s: ModalStackState): ModalEntry | null {
  return s.stack.length ? s.stack[s.stack.length - 1] : null;
}

/** Pure stack reducer.
 *  - Pushing a base modal (`new`, `snooze`, `picker`, `handover`) replaces any existing base modal.
 *  - Pushing an overlay modal (`folderPicker`, `confirm`, `merge`) replaces any existing entry of the same kind and
 *    stacks on top of whatever base/overlay modal is open underneath. */
export function modalStackReducer(s: ModalStackState, a: ModalStackAction): ModalStackState {
  switch (a.type) {
    case "push": {
      const id = s.nextId;
      const entry = { ...a.entry, id } as ModalEntry;
      const filtered = BASE_KINDS.has(entry.kind)
        ? s.stack.filter((m) => !BASE_KINDS.has(m.kind))
        : s.stack.filter((m) => m.kind !== entry.kind);
      return { stack: [...filtered, entry], nextId: id + 1 };
    }
    case "remove": {
      const next = s.stack.filter((m) => m.id !== a.id);
      return next.length === s.stack.length ? s : { ...s, stack: next };
    }
    case "removeKind": {
      const next = s.stack.filter((m) => m.kind !== a.kind);
      return next.length === s.stack.length ? s : { ...s, stack: next };
    }
    case "pop":
      return s.stack.length ? { ...s, stack: s.stack.slice(0, -1) } : s;
  }
}

/** Cancel/dismiss callback for promise-backed modal entries so callers never hang. */
function cancelEntry(m: ModalEntry): void {
  if (m.kind === "folderPicker") m.resolve(null);
  else if (m.kind === "confirm" || m.kind === "merge") m.resolve(false);
}

/** Single modal stack hook for the app shell. Every modal action keeps a stable identity across renders. */
export function useModalStack() {
  const [state, dispatch] = useReducer(modalStackReducer, undefined, initialModalStack);
  const stackRef = useRef<ModalEntry[]>(state.stack);
  stackRef.current = state.stack;
  // Track which entry ids have already had their promise resolved so double-dismiss is a no-op.
  const settledRef = useRef(new Set<number>());

  const settleAndCancel = (m: ModalEntry) => {
    if (settledRef.current.has(m.id)) return;
    settledRef.current.add(m.id);
    cancelEntry(m);
  };

  useEffect(
    () => () => {
      for (const m of stackRef.current) settleAndCancel(m);
    },
    [],
  );

  const actions = useMemo(
    () => ({
      openNew: (workspace?: NewThreadTarget) => dispatch({ type: "push", entry: { kind: "new", ...(workspace ? { workspace } : {}) } }),
      openSnoozeDialog: (ids: string[]) => dispatch({ type: "push", entry: { kind: "snooze", ids } }),
      openPicker: (ids: string[]) => dispatch({ type: "push", entry: { kind: "picker", ids } }),
      openHandover: (threadId: string, start: RunsOnStart = "own") => dispatch({ type: "push", entry: { kind: "handover", threadId, start } }),
      openGoal: (threadId: string) => dispatch({ type: "push", entry: { kind: "goal", threadId } }),
      openGoalAdd: (goalId: string) => dispatch({ type: "push", entry: { kind: "goal", goalId } }),
      pickFolder: (options: PickOptions = {}): Promise<string | null> =>
        new Promise((resolve) => {
          for (const m of stackRef.current) if (m.kind === "folderPicker") settleAndCancel(m);
          dispatch({ type: "push", entry: { kind: "folderPicker", options, resolve } });
        }),
      askConfirm: (ask: Ask): Promise<boolean> =>
        new Promise((resolve) => {
          for (const m of stackRef.current) if (m.kind === "confirm") settleAndCancel(m);
          dispatch({ type: "push", entry: { kind: "confirm", ask, resolve } });
        }),
      askMerge: (ask: MergeAsk): Promise<boolean> =>
        new Promise((resolve) => {
          for (const m of stackRef.current) if (m.kind === "merge") settleAndCancel(m);
          dispatch({ type: "push", entry: { kind: "merge", ask, resolve } });
        }),
      resolveFolder: (id: number, path: string | null) => {
        const m = stackRef.current.find((x) => x.id === id);
        if (m && m.kind === "folderPicker" && !settledRef.current.has(id)) {
          settledRef.current.add(id);
          m.resolve(path);
        }
        dispatch({ type: "remove", id });
      },
      resolveConfirm: (id: number, ok: boolean) => {
        const m = stackRef.current.find((x) => x.id === id);
        if (m && m.kind === "confirm" && !settledRef.current.has(id)) {
          settledRef.current.add(id);
          m.resolve(ok);
        }
        dispatch({ type: "remove", id });
      },
      resolveMerge: (id: number, ok: boolean) => {
        const m = stackRef.current.find((x) => x.id === id);
        if (m && m.kind === "merge" && !settledRef.current.has(id)) {
          settledRef.current.add(id);
          m.resolve(ok);
        }
        dispatch({ type: "remove", id });
      },
      closeModal: (id: number) => {
        const m = stackRef.current.find((x) => x.id === id);
        if (m) settleAndCancel(m);
        dispatch({ type: "remove", id });
      },
      closeKind: (kind: ModalKind) => {
        for (const m of stackRef.current) if (m.kind === kind) settleAndCancel(m);
        dispatch({ type: "removeKind", kind });
      },
      dismissTop: () => {
        const m = stackRef.current.at(-1);
        if (!m) return;
        settleAndCancel(m);
        dispatch({ type: "remove", id: m.id });
      },
    }),
    [],
  );

  return { modals: state.stack, top: topModal(state), ...actions };
}
