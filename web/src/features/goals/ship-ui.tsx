// Decision 0054, V0.workspace-stacks-ui: Selective per-branch `Ship local changes…` Overlay (modal on desktop,
// bottom sheet on phone). Never combines branches into 1 PR; shows per-branch checkboxes, disables running/dirty
// branches (with 1-tap `Ask to commit` on dirty worktrees), offers `Merge in stack order (<p1> → <p2>)`, and calls
// `workspace.ship`.

import { useMemo, useState } from "preact/hooks";
import type { Project } from "../../state/types/project.ts";
import type { Stack } from "../projects/stacks.ts";
import type { Goal } from "./goal-decode.ts";
import { shipOrderLabel, shipOrderNames, type ShipCandidate } from "./ship.ts";
import { ProjectIcon } from "../projects/project-ui.tsx";
import { Button, cx } from "../../ui/index.ts";
import { Overlay } from "../../ui/Overlay.tsx";
import { useFront } from "../../app/front.ts";

export interface ShipSheetProps {
  g: Goal;
  candidates: ShipCandidate[];
  projects: Project[];
  stack?: Stack;
  onClose(): void;
  onAskCommit(c: ShipCandidate): Promise<boolean>;
  onShip(branches: { thread: string; change: string }[], ordered: boolean): Promise<string | null>;
}

export function ShipSheetOverlay({ g, candidates, projects, stack, onClose, onAskCommit, onShip }: ShipSheetProps) {
  const { phone } = useFront();
  const [picked, setPicked] = useState<ReadonlySet<string>>(() => new Set(candidates.filter((c) => c.selectable).map((c) => c.key)));
  const orderNames = useMemo(() => shipOrderNames(g, projects, stack), [g, projects, stack]);
  const [ordered, setOrdered] = useState(() => orderNames.length >= 2);
  const [asked, setAsked] = useState<ReadonlySet<string>>(() => new Set());
  const [askingKey, setAskingKey] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const selected = candidates.filter((c) => c.selectable && picked.has(c.key));
  const toggle = (key: string) => {
    setErr(null);
    setPicked((cur) => {
      const next = new Set(cur);
      if (!next.delete(key)) next.add(key);
      return next;
    });
  };

  const askCommit = async (c: ShipCandidate) => {
    if (askingKey) return;
    setAskingKey(c.key);
    setErr(null);
    const ok = await onAskCommit(c);
    setAskingKey(null);
    if (ok) setAsked((cur) => new Set(cur).add(c.key));
  };

  const submit = async () => {
    if (busy || !selected.length) return;
    setBusy(true);
    setErr(null);
    const e = await onShip(
      selected.map((c) => ({ thread: c.thread.id, change: c.change.id })),
      orderNames.length >= 2 && ordered,
    );
    setBusy(false);
    if (e) return setErr(e);
    onClose();
  };

  const body = (
    <div class={cx("gk ws-ship", phone && "phone")} data-fyr-busy="">
      <p class="gk-h">Choose which local branches to push and open or update PRs for. Each branch ships as its own PR.</p>
      <div class="gk-l">
        {candidates.map((c) => {
          const on = c.selectable && picked.has(c.key);
          const wasAsked = asked.has(c.key);
          return (
            <div key={c.key} class={cx("ws-ship-r", !c.selectable && "dis")} data-ship-branch={c.branch}>
              <label class="gk-r ws-ship-lbl">
                <input
                  type="checkbox"
                  checked={on}
                  disabled={!c.selectable || busy}
                  aria-label={`${c.projectName}: ${c.branch}`}
                  onChange={() => toggle(c.key)}
                />
                <span class="gt-t">
                  <span class="ws-ship-h">
                    <ProjectIcon project={c.project} name={c.projectName} size={16} />
                    <b class="ell">{c.branch}</b>
                    <span class="ws-ship-proj">{c.projectName}</span>
                  </span>
                  <span class={cx("ell", c.disabledReason && "ws-ship-why")}>
                    {c.disabledReason ? `${c.disabledReason} · ${c.actionLabel}` : c.actionLabel}
                  </span>
                </span>
              </label>
              {c.dirty && !c.running && (
                <Button
                  size={phone ? undefined : "xs"}
                  variant="ghost"
                  loading={askingKey === c.key}
                  disabled={askingKey !== null || wasAsked}
                  onClick={() => void askCommit(c)}
                >
                  {wasAsked ? "Asked" : "Ask to commit"}
                </Button>
              )}
            </div>
          );
        })}
      </div>
      {orderNames.length >= 2 && (
        <label class="gk-r ws-ship-ord">
          <input type="checkbox" checked={ordered} disabled={busy} onChange={(e) => setOrdered((e.target as HTMLInputElement).checked)} />
          <span class="gt-t">
            <b>{shipOrderLabel(orderNames)}</b>
            <span>Enforces cross-repo merge dependencies in stack order</span>
          </span>
        </label>
      )}
      {err && (
        <div class="ws-err" role="alert">
          {err}
        </div>
      )}
      <div class="gk-f">
        <Button variant="ghost" disabled={busy} onClick={onClose}>
          Cancel
        </Button>
        <Button variant="primary" loading={busy} disabled={!selected.length || busy} onClick={() => void submit()}>
          {selected.length === 1 ? "Ship 1 branch" : `Ship ${selected.length} branches`}
        </Button>
      </div>
    </div>
  );

  return (
    <Overlay title="Ship local changes" sheetLabel="Ship local changes" onClose={onClose} wide>
      {phone ? body : <div class="db">{body}</div>}
    </Overlay>
  );
}
