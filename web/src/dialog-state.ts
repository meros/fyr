// V0.app-state-renders: the desktop's dialogs and what each is for, in one reducer: which dialog is open, the threads
// Snooze and the project picker act on, the thread (and whether all its quota peers) the handover is for, and the page
// Settings shows. Each open names its targets in the same step, so a dialog never opens on the targets of the last one.

import { useMemo, useReducer } from "preact/hooks";
import type { Dialog } from "./app-util.tsx";
import { parsePage, type PageRef } from "./settings/settings-nav.ts";

export type DialogState = {
  dialog: Dialog;
  /** the threads the Snooze dialog snoozes */
  snoozeTargets: string[];
  /** V0.45: the thread the handover dialog is for */
  handoverId: string | null;
  /** V0.quota-account-out: the dialog opened from "Hand over all" */
  handoverAll: boolean;
  /** V0.30: the threads the project picker files */
  pickIds: string[];
  /** V0.119: the page the desktop Settings dialog shows */
  settingsAt: PageRef;
};

export type DialogAction =
  /** Settings opens on the page it showed last */
  | { type: "open"; dialog: "new" | "settings" }
  | { type: "close" }
  | { type: "snooze"; ids: string[] }
  | { type: "handover"; id: string; all: boolean }
  | { type: "picker"; ids: string[] }
  | { type: "settings"; at: PageRef }
  | { type: "settingsAt"; at: PageRef };

export function initialDialogs(page: string | null, deep: PageRef | null = null): DialogState {
  return { dialog: deep ? "settings" : null, snoozeTargets: [], handoverId: null, handoverAll: false, pickIds: [], settingsAt: deep ?? parsePage(page) };
}

export function dialogReducer(s: DialogState, a: DialogAction): DialogState {
  switch (a.type) {
    case "open":
      return { ...s, dialog: a.dialog };
    case "close":
      // The targets stay: Snooze's choices still read them while the dialog's pick runs.
      return { ...s, dialog: null, handoverAll: false };
    case "snooze":
      return { ...s, dialog: "snooze", snoozeTargets: a.ids };
    case "handover":
      return { ...s, dialog: "handover", handoverId: a.id, handoverAll: a.all };
    case "picker":
      return { ...s, dialog: "picker", pickIds: a.ids };
    case "settings":
      return { ...s, dialog: "settings", settingsAt: a.at };
    case "settingsAt":
      return { ...s, settingsAt: a.at };
  }
}

/** The dialogs' state and the steps that open and close them; the steps keep their identity across renders. */
export function useDialogs(page: string | null, deep: PageRef | null = null) {
  const [state, dispatch] = useReducer(dialogReducer, { page, deep }, (init) => initialDialogs(init.page, init.deep));
  const steps = useMemo(
    () => ({
      /** Opens New thread, Settings (on the page it showed last) or Changes, or closes the open dialog. */
      setDialog: (d: "new" | "settings" | null) => dispatch(d === null ? { type: "close" } : { type: "open", dialog: d }),
      openSnoozeDialog: (ids: string[]) => dispatch({ type: "snooze", ids }),
      openHandover: (id: string, all = false) => dispatch({ type: "handover", id, all }),
      openPicker: (ids: string[]) => dispatch({ type: "picker", ids }),
      openSettings: (at: PageRef) => dispatch({ type: "settings", at }),
      setSettingsAt: (at: PageRef) => dispatch({ type: "settingsAt", at }),
    }),
    [],
  );
  return { ...state, ...steps };
}
