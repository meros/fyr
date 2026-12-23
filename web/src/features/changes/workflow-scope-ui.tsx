// V0.github-merge-recheck: shared hook for a Merge on GitHub card (desktop decision card, phone decision card, and the
// change card's need strip). Clicking Merge on GitHub arms a bounded, debounced change.refresh when the owner returns
// to Fyr (focus / visibilitychange); Check now fires change.refresh immediately. Never moves focus or interrupts typing
// (U26).

import { useEffect, useRef, useState } from "preact/hooks";
import { CHECK_FEEDBACK_MS, armReturnRefresh, initReturnRefresh, noteManualCheck, noteReturnLeave, onReturnToFyr, type GitHubMerge } from "./workflow-scope.ts";

export interface GitHubMergeRefresh {
  /** whether a Check now or return-to-Fyr refresh is in flight */
  checking: boolean;
  /** onClick / middle-click handler for the Merge on GitHub link: arms refresh on return */
  onOpenGitHub(): void;
  /** onClick handler for Check now: fires change.refresh immediately */
  onCheckNow(): void;
}

export function useGitHubMergeRefresh(github: GitHubMerge | null | undefined, onRefresh?: (change: string) => void): GitHubMergeRefresh {
  const change = github?.change ?? "";
  const url = github?.url ?? "";
  const checkedAt = github?.checkedAt ?? "";
  const active = !!change && !!onRefresh;

  const stateRef = useRef(initReturnRefresh());
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const refreshRef = useRef(onRefresh);
  refreshRef.current = onRefresh;
  const [checking, setChecking] = useState(false);

  // Reset when the card switches to a different change or PR, or leaves GitHub-only mode.
  useEffect(() => {
    stateRef.current = initReturnRefresh();
    if (timerRef.current) {
      clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    setChecking(false);
  }, [change, url]);

  // Clear the checking spinner as soon as the host pushes a fresh checkedAt for this PR.
  useEffect(() => {
    if (timerRef.current) {
      clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    setChecking(false);
  }, [checkedAt]);

  // Listen for leave (blur / hidden) and return (focus / visible) while this card is active.
  useEffect(() => {
    if (!active) return;
    const fire = () => {
      refreshRef.current?.(change);
      setChecking(true);
      if (timerRef.current) clearTimeout(timerRef.current);
      timerRef.current = setTimeout(() => {
        timerRef.current = null;
        setChecking(false);
      }, CHECK_FEEDBACK_MS);
    };
    const onReturn = () => {
      const next = onReturnToFyr(stateRef.current, Date.now());
      stateRef.current = next.state;
      if (next.refresh) fire();
    };
    const onBlur = () => {
      stateRef.current = noteReturnLeave(stateRef.current);
    };
    const onVis = () => {
      if (document.hidden) stateRef.current = noteReturnLeave(stateRef.current);
      else onReturn();
    };
    window.addEventListener("focus", onReturn);
    window.addEventListener("blur", onBlur);
    document.addEventListener("visibilitychange", onVis);
    return () => {
      window.removeEventListener("focus", onReturn);
      window.removeEventListener("blur", onBlur);
      document.removeEventListener("visibilitychange", onVis);
      if (timerRef.current) {
        clearTimeout(timerRef.current);
        timerRef.current = null;
      }
    };
  }, [active, change]);

  const onOpenGitHub = () => {
    if (!active) return;
    stateRef.current = armReturnRefresh(stateRef.current, Date.now());
  };

  const onCheckNow = () => {
    if (!active) return;
    stateRef.current = noteManualCheck(stateRef.current, Date.now());
    refreshRef.current?.(change);
    setChecking(true);
    if (timerRef.current) clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => {
      timerRef.current = null;
      setChecking(false);
    }, CHECK_FEEDBACK_MS);
  };

  return { checking, onOpenGitHub, onCheckNow };
}
