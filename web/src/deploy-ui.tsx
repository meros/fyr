// SPEC 0.5 V0.39, amended by V0.118 and V0.update-off-top: the update status. The top of the window holds a line only
// when it needs the owner's press or something is broken (V0.update-off-top), so the update's line (DeployBanner) shows
// there only for a failure (red, with Details and ×, until it is dismissed) and while it waits with Restart now (V0.83).
// That line is in the layout (the top of the page on the desktop, below the safe area on the phone), never over a
// control: it pushes the content down instead. A running update and its short success are a quiet mark instead
// (DeployMark): a spinner, or a green dot for a few seconds, in the desktop rail above the connection foot and in the
// phone's inbox header beside the connection; the sentence shows on hover and on a press. Desktop and phone share this
// file (CLAUDE.md).
import { useEffect, useRef, useState } from "preact/hooks";
import { storedGet, storedSet } from "./prefs.ts";
import { canRestartNow, deployLine, deployOnTop, deployShown, OK_SHOW_MS, type DeployLine, type DeployProgress } from "./deploy.ts";
import { HoverCard, usePopoverDismiss } from "./card-ui.tsx";
import { BottomSheet } from "./motion-ui.tsx";
import type { Thread } from "./types.ts";

const DISMISSED_KEY = "fyr.deploy.dismissed";

/** #85: the update result the owner dismissed on this device; it outlives a reload and the next start. */
function readDismissed(): string | null {
  return storedGet(DISMISSED_KEY);
}

function saveDismissed(key: string): void {
  storedSet(DISMISSED_KEY, key);
}

interface DeployState {
  line: DeployLine | null;
  /** whether anything shows, on top or as the mark */
  shown: boolean;
  /** V0.update-off-top: the line on top (a failure, or Restart now) rather than the mark */
  onTop: boolean;
  dismiss(): void;
}

/** The status's state, shared by the line on top and the mark: the phase's sentence, whether it shows, and #85's
 *  dismissal (a dismissed or gone result stays gone on reload). */
function useDeploy(p: DeployProgress | null, threads: Record<string, Thread>, conn: string, holdOk?: boolean): DeployState {
  const [now, setNow] = useState(Date.now());
  const [hidden, setHidden] = useState<string | null>(readDismissed); // #85: a dismissed result stays dismissed on reload
  // #85: a result is one update: its phase and build, so the same result read again after a restart stays dismissed
  const key = p ? `${p.phase}:${p.build ?? ""}` : "";
  const [seen, setSeen] = useState<{ key: string; at: number } | null>(null); // V0.118 (2): when this page first saw it
  useEffect(() => {
    const iv = setInterval(() => setNow(Date.now()), 5000);
    return () => clearInterval(iv);
  }, []);
  useEffect(() => {
    if (key) setSeen((s) => (s?.key === key ? s : { key, at: Date.now() }));
  }, [key]);
  const line = deployLine(p, threads, now, conn);
  const seenAt = seen?.key === key ? seen.at : null;
  const dismiss = () => (setHidden(key), saveDismissed(key));
  // V0.118 (2): a success goes by itself after a few seconds, and stays gone after a reload (#85's key)
  useEffect(() => {
    if (line?.tone !== "ok" || seenAt === null || hidden === key || holdOk) return;
    const tm = setTimeout(dismiss, Math.max(0, OK_SHOW_MS - (Date.now() - seenAt)));
    return () => clearTimeout(tm);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- dismiss reads key, which is a dependency
  }, [line?.tone, seenAt, key, hidden, holdOk]);
  const shown = !!line && hidden !== key && deployShown(p, line, holdOk ? null : seenAt, now);
  return { line, shown, onTop: shown && deployOnTop(p, line, conn), dismiss };
}

export function DeployBanner({
  p,
  threads,
  conn,
  phone,
  onRestartNow,
  holdOk,
}: {
  p: DeployProgress | null;
  threads: Record<string, Thread>;
  conn: string;
  /** 44 px targets (touch) */
  phone?: boolean;
  /** V0.83: confirm, then stop the drain and switch now */
  onRestartNow?: () => void;
  /** V0.deploy-done-hold: the mock's ?okhold=1; a success stays until the page is left (the layout check) */
  holdOk?: boolean;
}) {
  const { line, onTop, dismiss } = useDeploy(p, threads, conn, holdOk);
  const [open, setOpen] = useState(false);
  const tone = line?.tone;
  useEffect(() => setOpen(false), [tone, line?.text]);
  if (!line || !onTop) return null; // V0.update-off-top: anything else is DeployMark's
  return (
    <div class={`dbn ${line.tone}${phone ? " m" : ""}${open ? " open" : ""}`} role="status" aria-live="polite">
      <button class="dbn-x" aria-expanded={open} title={open ? "Show less" : line.text} onClick={() => setOpen(!open)}>
        {line.tone === "busy" ? <span class="dbn-spin" aria-hidden="true" /> : <span class="dbn-dot" aria-hidden="true" />}
        <span class="dbn-t">{line.text}</span>
      </button>
      {onRestartNow && canRestartNow(p, conn) && (
        <button class="dbn-b dbn-now" title="Restart now. Running turns stop and pick up again after the restart." onClick={onRestartNow}>
          Restart now
        </button>
      )}
      {line.more && (
        <button class="dbn-b" onClick={() => setOpen(!open)}>
          {open ? "Hide" : "Details"}
        </button>
      )}
      {line.tone !== "busy" && (
        <button class="dbn-b" aria-label="Dismiss" title="Dismiss" onClick={dismiss}>
          ×
        </button>
      )}
      {open && line.more && <pre class="dbn-more">{line.more}</pre>}
    </div>
  );
}

/** V0.update-off-top: the quiet mark of a running update or a fresh success. It appears and goes by itself without
 *  taking the focus or moving anything the owner uses (U26): it is a small button in a place that keeps its size. The
 *  sentence is its title (the desktop's tooltip on hover) and its accessible name; a press shows it: a card beside
 *  the rail on the desktop, a bottom sheet on the phone (no hover there). */
export function DeployMark({ p, threads, conn, phone, holdOk }: { p: DeployProgress | null; threads: Record<string, Thread>; conn: string; phone?: boolean; holdOk?: boolean }) {
  const { line, shown, onTop } = useDeploy(p, threads, conn, holdOk);
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const on = !!line && shown && !onTop;
  useEffect(() => {
    if (!on) setOpen(false);
  }, [on]);
  usePopoverDismiss(open && !phone, [btn, pop], () => setOpen(false));
  if (!on || !line) return null;
  return (
    <>
      <button ref={btn} type="button" class={`umk ${line.tone}${phone ? " b44" : ""}`} title={line.text} aria-label={line.text} aria-expanded={open} onClick={() => setOpen(!open)}>
        {line.tone === "busy" ? <span class="dbn-spin" aria-hidden="true" /> : <span class="dbn-dot" aria-hidden="true" />}
      </button>
      {open && !phone && (
        <HoverCard at={() => btn.current?.getBoundingClientRect() ?? null} interactive popRef={pop} onGone={() => setOpen(false)}>
          <p class="umk-t">{line.text}</p>
        </HoverCard>
      )}
      {open && phone && (
        <BottomSheet onClose={() => setOpen(false)} label="Update" layer>
          <p class="umk-t m">{line.text}</p>
        </BottomSheet>
      )}
    </>
  );
}
