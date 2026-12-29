// The Changes board (SPEC 0.5 V0.64, Decision 0049 Pillar 2.3): every open change of every thread, by stage, with its
// actions. Shares ScopeFilterBar (Search + ProjectFilter + Host toggle pills) with Inbox so host & project filtering
// work identically across threads and changes, keeping Show ended / Show settled as compact view toggles.

import { useHosts } from "../hosts/host-pick-ui.tsx";
import { useEffect, useMemo, useState } from "preact/hooks";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import type { Goal } from "../goals/goals.ts";
import { boardFilterView, boardItems, columns, finishedSince, greenMerges, mergeAllGreen, untouchedItems, type BoardItem, cardHost } from "./board.ts";
import { useApi } from "../../api/api-context.ts";
import { useAsk } from "../../ui/confirm-ui.tsx";
import { shortHead } from "./pr.ts";
import { ChangeCard } from "../thread/offers-ui.tsx";
import { stagesOf } from "../projects/playbook.ts";
import { doneArgs, doneText, heldText, openConditions, phaseText } from "../thread/offers.ts";
import { ProjectIcon } from "../projects/project-ui.tsx";
import { boardSettledPref, setBoardSettledPref } from "../../state/prefs.ts";
import { baseName } from "../projects/paths.ts";
import { TrainBlocks } from "./train-ui.tsx";
import type { TrainInfo } from "./train.ts";
import { clockTime, shortWeekday } from "../../ui/format.ts";
import { clickHost, type FilterView } from "../inbox/filters.ts";
import { ScopeFilterBar } from "../inbox/scope-filter-ui.tsx";
import { Button } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";
import { Chevron } from "../../ui/Glyphs.tsx";

interface BoardProps {
  threads: Record<string, Thread>;
  projects: Project[];
  /** V0.workspace-ux: workspaces for the Workspace filter in ScopeFilterBar. */
  goals?: readonly Goal[];
  /** Shared host & project filter from the shell (Inbox + ChangesBoard stay in sync). */
  filter?: FilterView;
  /** a thread command, for example action.run */
  onRun(threadId: string, action: string, args?: Record<string, unknown>): void;
  onOpenThread(id: string): void;
  /** V0.98 (3): a visit of the board; the host stores it and returns the visit before (null at the first) */
  visit?(): Promise<string | null>;
  /** the clock (tests); Date.now by default */
  now?: number;
  /** V0.train-home: every host's merge trains, shown above the columns */
  trains?: TrainInfo[];
}

/** V0.98 (3): the hour:minute of a done mark, in the owner's own time. */
const hhmm = (iso: string) => clockTime(iso);

export function ChangesBoard(p: BoardProps) {
  const { phone } = useFront();
  const [localProject, setLocalProject] = useState<string | null>(null);
  const [localHostsOff, setLocalHostsOff] = useState<string[]>([]);
  const [workspaceId, setWorkspaceId] = useState<string | null>(null);
  const [q, setQ] = useState("");
  const [showEnded, setShowEnded] = useState(false);
  const [showSettled, setShowSettled] = useState(boardSettledPref); // V0.78 (#54): remembered per device
  // V0.98 (3): opening the board is a visit; what finished since the one before folds into its own group.
  const [seenAt, setSeenAt] = useState<string | null | undefined>(undefined);
  /* eslint-disable react-hooks/exhaustive-deps -- the last visit is read once, when the board opens, so what is new stays put while it is open */
  useEffect(() => {
    if (!p.visit) return setSeenAt(null);
    let live = true;
    p.visit().then((s) => live && setSeenAt(s), () => live && setSeenAt(null));
    return () => {
      live = false;
    };
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */
  const now = p.now ?? Date.now();
  const hosts = useHosts().hosts;
  // When mounted inside the app shell, use the shared FilterView; when mounted standalone, fall back to local state.
  const fallbackBase = useMemo<FilterView>(
    () => ({
      hosts: [],
      projects: [],
      sel: { hostsOff: localHostsOff, project: localProject },
      toggleHost: (key) => setLocalHostsOff((off) => clickHost(off, [], key)),
      setProject: setLocalProject,
      clear: () => (setLocalHostsOff([]), setLocalProject(null)),
      empty: null,
    }),
    [localHostsOff, localProject],
  );
  const baseFilter = p.filter ?? fallbackBase;
  const scopeFilter = useMemo(
    () => boardFilterView(p.threads, p.projects, hosts, baseFilter, { ended: showEnded, settled: showSettled, goals: p.goals, workspaceId, setWorkspace: setWorkspaceId }),
    [p.threads, p.projects, hosts, baseFilter, showEnded, showSettled, p.goals, workspaceId],
  );
  const projectId = baseFilter.sel.project;
  const hostsOff = baseFilter.sel.hostsOff;
  const filter = { projectId, workspaceId, goals: p.goals, hostsOff, q, ended: showEnded, settled: showSettled };
  const items = boardItems(p.threads, p.projects, filter);
  const cols = columns(items, showEnded, now);
  const stale = untouchedItems(items, now);
  const finished = seenAt === undefined ? [] : finishedSince(p.threads, p.projects, seenAt, filter);
  const total = items.length;
  const hasScopeFilter = !!projectId || !!workspaceId || hostsOff.length > 0;
  // V0.97: Merge all green: one merge per ready PR, one after another, each bound to the head shown here.
  const api = useApi();
  const ask = useAsk();
  const greens = greenMerges(items);
  const [merging, setMerging] = useState(false);
  const [mergeErrs, setMergeErrs] = useState<Record<string, string>>({});
  const mergeAll = async () => {
    const list = greens;
    const names = list.map((m) => `#${baseName(m.pr)} at ${shortHead(m.args.head)}`).join(", ");
    if (!(await ask({ title: `Merge ${list.length} green PR${list.length === 1 ? "" : "s"}?`, text: `Fyr merges ${names} on GitHub, one after another. A PR whose head moved is left as it is.`, confirm: "Merge all" }))) return;
    setMerging(true);
    setMergeErrs({});
    try {
      setMergeErrs(await mergeAllGreen(list, (m) => api.command(m.host, "action.run", m.thread, m.args)));
    } finally {
      setMerging(false);
    }
  };
  return (
    <div class={`board${phone ? " phone" : ""}`}>
      <div class="bdf">
        <ScopeFilterBar
          filter={scopeFilter}
          now={now}
          unit="change"
          rowClass="sfb-row bdf-row"
          search={{
            value: q,
            onInput: setQ,
            placeholder: "Search changes, targets, threads",
            label: "Search changes",
            type: "search",
          }}
          trailing={
            <span class="bdend bdends">
              <label class="bdchk">
                <input type="checkbox" checked={showEnded} onChange={(e) => setShowEnded((e.target as HTMLInputElement).checked)} />
                <span>Show ended</span>
              </label>
              <label class="bdchk">
                <input
                  type="checkbox"
                  checked={showSettled}
                  onChange={(e) => {
                    const on = (e.target as HTMLInputElement).checked;
                    setShowSettled(on);
                    setBoardSettledPref(on);
                  }}
                />
                <span>Show settled</span>
              </label>
            </span>
          }
        />
      </div>
      <TrainBlocks trains={p.trains ?? []} threads={p.threads} multiHost={hosts.length > 1} onOpenThread={p.onOpenThread} />
      {total === 0 ? (
        <div class="bdempty">
          <span>{q || hasScopeFilter ? "No change matches." : "No changes in flight. Fyr tracks git branches, pull requests and changes agents open."}</span>
          {hasScopeFilter && (
            <Button size="sm" class="btn bdclear" onClick={scopeFilter.clear}>
              Clear filter
            </Button>
          )}
        </div>
      ) : total === stale.length ? null : (
        <div class="bdcols">
          {cols.filter((c) => c.count > 0).map((col) => {
            const needs = col.key === "needs";
            return (
              <section key={col.key} class={`bdcol ${col.key}${needs ? "" : " quiet"}`} aria-label={col.label}>
                <div class="bdch">
                  <h3>
                    {col.label} <span class="bdn">{col.count}</span>
                  </h3>
                  {/* V0.board-view: a secondary button beside the cards it merges, not a primary one above them */}
                  {needs && greens.length > 0 && (
                    <Button size="sm" class="btn sm bdgreen" disabled={merging} onClick={() => void mergeAll()}>
                      {merging ? "Merging…" : `Merge all green (${greens.length})`}
                    </Button>
                  )}
                </div>
                {col.entries.map((e) =>
                  e.kind === "one" ? (
                    <Item key={e.item.change.id + e.item.thread.id} i={e.item} p={p} full={needs} err={mergeErrs[`${e.item.thread.id}/${e.item.change.id}`]} />
                  ) : (
                    <div key={`g-${e.group}`} class="bdgroup">
                      <div class="bdgh">
                        Group <b>{e.group}</b> · {e.items.length}
                      </div>
                      {e.items.map((i) => (
                        <Item key={i.change.id + i.thread.id} i={i} p={p} full={needs} err={mergeErrs[`${i.thread.id}/${i.change.id}`]} />
                      ))}
                    </div>
                  ),
                )}
              </section>
            );
          })}
        </div>
      )}
      {stale.length > 0 && (
        <details class="bdfold" open>
          <summary>
            Untouched for 3 days <span class="bdn">{stale.length}</span>
          </summary>
          {stale.map((i) => (
            <div key={i.change.id + i.thread.id} class="bdrow">
              <span class="ell">{i.change.title}</span>
              <button class="bdfrom" onClick={() => p.onOpenThread(i.thread.id)} title="Open the thread">
                <span class="ell">{i.thread.title || "Untitled thread"}</span>
                <BoardHost i={i} />
              </button>
              <span class="setd">{i.left ? ["thread settled", heldText(i.change), ""].filter((x, n) => x || n === 2).join(" · ") : ""}since {shortWeekday(i.change.touchedAt ?? i.change.updatedAt)}</span>
              <Button size="sm" class="btn sm" title="Mark this change done: it leaves the board" onClick={() => p.onRun(i.thread.id, "change.done", doneArgs(i.change))}>
                Done
              </Button>
            </div>
          ))}
        </details>
      )}
      {finished.length > 0 && (
        <details class="bdfold">
          <summary>
            Finished since your last visit <span class="bdn">{finished.length}</span>
          </summary>
          {finished.map((i) => (
            <div key={i.change.id + i.thread.id} class="bdrow done">
              <span class="ell">{i.change.title}</span>
              <button class="bdfrom" onClick={() => p.onOpenThread(i.thread.id)} title="Open the thread">
                <span class="ell">{i.thread.title || "Untitled thread"}</span>
                <BoardHost i={i} />
              </button>
              <span class="ok">{doneText(i.change, hhmm)}</span>
            </div>
          ))}
        </details>
      )}
    </div>
  );
}

/** V0.140: with several hosts, the host a change is made on, after its thread's title (cards and the folded rows). */
function BoardHost({ i }: { i: BoardItem }) {
  const host = cardHost(i, useHosts().hosts);
  return host ? <span class="bdhost mono">{host}</span> : null;
}

/** The thread a card is of, with its project and host; a press opens the thread. */
function From({ i, p }: { i: BoardItem; p: BoardProps }) {
  return (
    <button class="bdfrom" onClick={() => p.onOpenThread(i.thread.id)} title="Open the thread">
      {i.project && <ProjectIcon project={i.project} name={i.project.name} size={14} />}
      <span class="ell">{i.thread.title || "Untitled thread"}</span>
      <BoardHost i={i} />
      <span aria-hidden="true"><Chevron /></span>
    </button>
  );
}

/** V0.board-view: a card that needs the owner is shown whole; any other is one quiet row (its title, its thread and
 *  its phase) that opens to the whole card in place: the detail is one press away. */
function Item({ i, p, err, full }: { i: BoardItem; p: BoardProps; err?: string; full: boolean }) {
  const [open, setOpen] = useState(false);
  if (full || open) return <Card i={i} p={p} err={err} onClose={full ? undefined : () => setOpen(false)} />;
  const fail = openConditions(i.change).some((k) => k.status === "fail");
  return (
    <div class="bdq">
      <button type="button" class="bdqt" aria-expanded={false} title="Show the change" onClick={() => setOpen(true)}>
        <span class="ell">{i.change.title}</span>
      </button>
      <From i={i} p={p} />
      <span class={`bdqp${fail ? " fail" : ""}`}>{i.left ? heldText(i.change) || (i.change.phase === "working" ? "open" : phaseText(i.change)) : phaseText(i.change)}</span>
    </div>
  );
}

function Card({ i, p, err, onClose }: { i: BoardItem; p: BoardProps; err?: string; onClose?(): void }) {
  const from = (
    <>
      <From i={i} p={p} />
      {onClose && (
        <button type="button" class="bdqx" aria-expanded={true} title="Fold the change to its row" onClick={onClose}>
          Fold
        </button>
      )}
    </>
  );
  const card = <ChangeCard c={i.change} cwd={i.thread.cwd} from={from} thread={i.thread} stages={stagesOf(i.project)} project={i.project} left={i.left} onRun={(a, args) => p.onRun(i.thread.id, a, args)} />;
  if (!err) return card;
  return (
    <div class="bdmerged">
      {card}
      <div class="bderr" role="alert">
        Not merged: {err}
      </div>
    </div>
  );
}
