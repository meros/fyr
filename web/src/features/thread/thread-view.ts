// What the thread screen of both fronts reads from its thread: the decision that waits, the docked Run card, the tabs,
// and the PR the PR tab shows. Where the tab lives differs by front, so the caller gives it: the desktop keeps it in
// the pane (and the URL's), the phone in the screen's history entry.

import { useEffect, useState } from "preact/hooks";
import type { Thread } from "../../state/types/thread.ts";
import { currentDecision } from "../../api/decode.ts";
import { dockRun } from "./runcard.ts";
import { threadPrs } from "./offers.ts";
import { pickPr, resolveSelectedPr } from "../changes/pr.ts";
import { threadTabs } from "./view.ts";

/** `linkedPr`: a PR the screen was opened on (the phone's deep link); `setTab` moves to a tab. */
export function useThreadView(t: Thread, setTab: (tab: string) => void, linkedPr?: string) {
  const [selectedPr, setSelectedPr] = useState<{ id: string; url: string } | null>(null);
  // V0.quiet-header: a PR picked in Details is the one the PR tab shows, over one picked before from the header; another
  // thread starts on its own
  useEffect(() => {
    setSelectedPr((prev) => resolveSelectedPr(prev, t.id, linkedPr));
  }, [t.id, linkedPr]);
  const prs = threadPrs(t);
  const activePr = pickPr(prs, selectedPr?.id === t.id ? selectedPr.url : linkedPr, t.pr?.url);
  const selectPr = (url: string) => setSelectedPr({ id: t.id, url });
  return {
    decision: currentDecision(t),
    dock: dockRun(t),
    tabs: threadTabs(t),
    prs,
    activePr,
    selectPr,
    /** shows a PR on the PR tab */
    openPr: (url: string) => {
      selectPr(url);
      setTab("pr");
    },
  };
}
