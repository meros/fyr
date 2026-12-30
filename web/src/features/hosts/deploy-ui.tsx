// SPEC 0.5 V0.39, amended by V0.118, V0.update-off-top, and Decision 0049 Pillar 1:
// The update status hook (`useDeploy`) shared by SystemBanner (top slot for failures and Restart now)
// and DeployMark (quiet spinner/dot mark in the desktop rail and phone inbox header, opening in AnchoredOverlay).
import { useEffect, useRef, useState } from "preact/hooks";
import { canRestartNow, deployLine, deployOnTop, deployShown, OK_SHOW_MS, type DeployLine, type DeployProgress } from "./deploy.ts";
import { AnchoredOverlay, Button, useDismissedKey } from "../../ui/index.ts";
import type { Thread } from "../../state/types/thread.ts";
import { useFront } from "../../app/front.ts";

export const DEPLOY_DISMISSED_KEY = "fyr.deploy.dismissed";

export interface DeployState {
  line: DeployLine | null;
  /** whether anything shows, on top or as the mark */
  shown: boolean;
  /** V0.update-off-top: the line on top (a failure, or Restart now) rather than the mark */
  onTop: boolean;
  dismiss(): void;
}

/** The status's state, shared by SystemBanner (top slot) and DeployMark: the phase's sentence, whether it shows, and #85's
 *  dismissal (a dismissed or gone result stays gone on reload). */
export function useDeploy(p: DeployProgress | null, threads: Record<string, Thread>, conn: string, holdOk?: boolean): DeployState {
  const [now, setNow] = useState(Date.now());
  const dismissed = useDismissedKey(DEPLOY_DISMISSED_KEY);
  // #85: a result is one update: its phase and build, so the same result read again after a restart stays dismissed
  const key = p ? `${p.phase}:${p.build ?? ""}` : "";
  const [seen, setSeen] = useState<{ key: string; at: number } | null>(null); // V0.118 (2): when this page first saw it
  useEffect(() => {
    if (!p) return;
    const iv = setInterval(() => setNow(Date.now()), 5000);
    return () => clearInterval(iv);
  }, [p]);
  useEffect(() => {
    if (key) setSeen((s) => (s?.key === key ? s : { key, at: Date.now() }));
  }, [key]);
  const line = deployLine(p, threads, now, conn);
  const seenAt = seen?.key === key ? seen.at : null;
  const dismiss = () => dismissed.dismiss(key);
  // V0.118 (2): a success goes by itself after a few seconds, and stays gone after a reload (#85's key)
  useEffect(() => {
    if (line?.tone !== "ok" || seenAt === null || dismissed.isDismissed(key) || holdOk) return;
    const tm = setTimeout(() => dismissed.dismiss(key), Math.max(0, OK_SHOW_MS - (Date.now() - seenAt)));
    return () => clearTimeout(tm);
  }, [line?.tone, seenAt, key, dismissed, holdOk]);
  const shown = !!line && !dismissed.isDismissed(key) && deployShown(p, line, holdOk ? null : seenAt, now);
  return { line, shown, onTop: shown && deployOnTop(p, line, conn), dismiss };
}

/** V0.update-off-top: the quiet mark of a running update or a fresh success. It appears and goes by itself without
 *  taking the focus or moving anything the owner uses (U26): it is a small button in a place that keeps its size. The
 *  sentence is its title (the desktop's tooltip on hover) and its accessible name; a press shows it via AnchoredOverlay:
 *  a popover beside the rail on desktop, a bottom sheet on phone (no hover there). While the update waits for work Fyr
 *  runs itself, Restart now stands under it (V0.update-waits-for-work). */
export function DeployMark({ p, threads, conn, holdOk, onRestartNow }: { p: DeployProgress | null; threads: Record<string, Thread>; conn: string; holdOk?: boolean; onRestartNow: () => void }) {
// b44: on the phone the mark is a 44 px target for a finger
  const { phone } = useFront();
  const { line, shown, onTop } = useDeploy(p, threads, conn, holdOk);
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const on = !!line && shown && !onTop;
  useEffect(() => {
    if (!on) setOpen(false);
  }, [on]);
  if (!on || !line) return null;
  return (
    <>
      <button ref={btn} type="button" class={`umk ${line.tone}${phone ? " b44" : ""}`} title={line.text} aria-label={line.text} aria-expanded={open} onClick={() => setOpen(!open)}>
        {line.tone === "busy" ? <span class="dbn-spin" aria-hidden="true" /> : <span class="dbn-dot" aria-hidden="true" />}
      </button>
      <AnchoredOverlay open={open} anchor={btn} place="right" label="Update" layer onClose={() => setOpen(false)}>
        <p class={phone ? "umk-t m" : "umk-t"}>{line.text}</p>
        {canRestartNow(p, conn) && (
          <div class={phone ? "umk-acts m" : "umk-acts"}>
            <Button
              onClick={() => {
                setOpen(false);
                onRestartNow();
              }}
            >
              Restart now
            </Button>
          </div>
        )}
      </AnchoredOverlay>
    </>
  );
}
