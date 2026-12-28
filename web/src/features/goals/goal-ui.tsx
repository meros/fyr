// V0.goals-client, V0.workspace-ux (decisions 0050, 0054; SPEC 3.19, 13.6b, U26): the 3-tab phone-first Workspace
// page (Overview | Changes | Details), the sheet that makes/adds threads, and the offer, each one component for both
// fronts. The phone differs in touch sizes (goals.css `.phone`) and names no keys. Every word about the work is a fact
// the host worked out, except the lead's own last message, which says whose it is; no model is asked for text here.
// Nothing on the page moves by itself (U26): rows keep their places while open, newly arriving items wait behind a
// press, and the Lead composer never unmounts or repurposes mid-keystroke.

import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { useGoals, goalMenuEntries, type GoalAct } from "../../app/app-goals.tsx";
import { useInbox } from "../../app/shell-context.tsx";
import { useApi } from "../../api/api-context.ts";
import { Composer, PhoneComposer } from "../thread/composer.tsx";
import type { ThreadCommands } from "../../state/commands.ts";
import { whenLabel } from "../../ui/format.ts";
import { GoalBar } from "./goal-bar-ui.tsx";
import { GoalActs, GoalRules } from "./goal-rules-ui.tsx";
import {
  ACT_WORDS,
  FOLD_OVER,
  GOAL_LOOK_KEY,
  actsUpTo,
  donePointsToFold,
  finishPlan,
  finishText,
  goalCandidates,
  goalDoneText,
  goalDraftLine,
  goalLine,
  goalThreads,
  looksWith,
  workspaceCandidates,
  workspacePrimaryAction,
  workspaceProjectNames,
  type Goal,
  type GoalPoint,
} from "./goals.ts";
import { goalNews, newsLines } from "./goal-news.ts";
import { leadSays, pointLine, pointRunProofs, pointThreads, threadLine } from "./goal-lines.ts";
import { lookWindow } from "../inbox/home.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { parseJson } from "../../api/decode.ts";
import type { MenuEntry } from "../../ui/menu.ts";
import { MoreMenu } from "../../ui/menu-ui.tsx";
import { storedGet, storedSet } from "../../state/prefs.ts";
import { findProject, projectOf, projectRecords, recordOf } from "../projects/projects.ts";
import { ProjectIcon, ProjectList } from "../projects/project-ui.tsx";
import { stateLine } from "../inbox/rows.ts";
import { NeedButton } from "../inbox/row-ui.tsx";
import { rowNeed } from "../thread/offers.ts";
import { ChangeCard } from "../thread/offers-ui.tsx";
import { boardItems, greenMerges, mergeAllGreen, type BoardItem } from "../changes/board.ts";
import { stagesOf } from "../projects/playbook.ts";
import { shortHead } from "../changes/pr.ts";
import { baseName } from "../projects/paths.ts";
import { useAsk } from "../../ui/confirm-ui.tsx";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { AnchoredOverlay, Button, Input, NoticeBar, SegmentedControl, cx } from "../../ui/index.ts";
import { Disclosure } from "../../ui/Disclosure.tsx";
import { Overlay } from "../../ui/Overlay.tsx";
import { useFront } from "../../app/front.ts";
import { Chevron, CloseIcon } from "../../ui/Glyphs.tsx";

export interface GoalPageProps {
  g: Goal;
  threads: Record<string, Thread>;
  projects: Project[];
  now: number;
  commands: ThreadCommands;
}

type WorkspaceTab = "overview" | "changes" | "details";

/** Runs one press at a time: the button it came from waits, and a second press sends nothing. */
function usePress(): [boolean, (fn: () => Promise<unknown>) => void] {
  const [busy, setBusy] = useState(false);
  const on = useRef(false);
  return [
    busy,
    (fn) => {
      if (on.current) return;
      on.current = true;
      setBusy(true);
      void fn().finally(() => {
        on.current = false;
        setBusy(false);
      });
    },
  ];
}

const STATE_WORDS: Record<GoalPoint["state"], string> = { open: "Not started", moving: "Moving", yours: "Your move", done: "Done" };

function PointMark({ p }: { p: GoalPoint }) {
  const word = p.begun ? "Worked on, not done" : STATE_WORDS.open;
  if (p.state === "open") return <span class={cx("gp-o", p.begun && "begun")} role="img" aria-label={word} title={word} />;
  return (
    <span class="gp-i" title={STATE_WORDS[p.state]}>
      <StateIcon state={p.state === "done" ? "settled" : p.state === "moving" ? "working" : "asking"} size={16} />
    </span>
  );
}

/** A point's words in a field of their own. It keeps what the owner typed whatever the lead does to the list meanwhile;
 *  `gone`: the point left the list, so even unchanged words are saved as a new one. */
function PointField({ first, label, action, gone, autoFocus, onSave, onCancel }: { first: string; label: string; action: string; gone?: boolean; autoFocus?: boolean; onSave(text: string): Promise<boolean>; onCancel?(): void }) {
  // the phone's buttons keep their touch size; the desktop's are small
  const { phone } = useFront();
  const [text, setText] = useState(first);
  const [busy, press] = usePress();
  const field = useRef<HTMLInputElement>(null);
  const editing = !!onCancel;
  useEffect(() => {
    if (editing || autoFocus) field.current?.focus(); // the owner's own press opened it
  }, [editing, autoFocus]);
  const save = () => {
    const t = text.trim();
    if (!t) return;
    if (editing && !gone && t === first.trim()) return onCancel!();
    press(async () => {
      if (await onSave(t)) setText((now) => (editing || now.trim() !== t ? now : ""));
    });
  };
  return (
    <form
      class="gp-f"
      onSubmit={(e) => {
        e.preventDefault();
        save();
      }}
    >
      <Input
        ref={field}
        value={text}
        aria-label={label}
        placeholder={label}
        enterKeyHint="done"
        onInput={(e) => setText((e.currentTarget as HTMLInputElement).value)}
        onKeyDown={(e) => {
          if (e.key !== "Escape" || !onCancel) return;
          e.preventDefault();
          e.stopPropagation();
          onCancel();
        }}
      />
      <Button type="submit" size={phone ? undefined : "sm"} loading={busy} disabled={!text.trim() || busy}>
        {action}
      </Button>
      {onCancel && (
        <Button variant="ghost" size={phone ? undefined : "sm"} onClick={onCancel}>
          Cancel
        </Button>
      )}
    </form>
  );
}

function pointMenu(p: GoalPoint, finished: boolean): MenuEntry[] {
  if (finished) return [];
  return [
    // A point whose work ended with no merge Fyr could see: only the owner's word closes it.
    ...(p.state === "open" && p.begun && !p.check ? [{ id: "done", label: "It is done", hint: "Your word; Fyr saw no merge for it" }] : []),
    { id: "edit", label: "Edit" },
    p.check ? { id: "work", label: "Let its threads decide", hint: "It is done when their changes land" } : { id: "check", label: "Only I can tell", hint: "You tick it; Fyr does not" },
    { sep: true },
    { id: "remove", label: "Remove" },
  ];
}

/** One thread of the workspace, in the page's list and under a point. */
function ThreadButton({ g, t, projects }: { g: Goal; t: Thread; projects?: Project[] }) {
  const goals = useGoals();
  const multiProj = g.projects.length > 1;
  const proj = multiProj && projects ? projectOf(t, projects)?.name : undefined;
  const status = t.id === g.lead ? `Lead · ${threadLine({ ...t, said: undefined })}` : threadLine(t);
  return (
    <button type="button" class="gt-b" onClick={() => goals.openThread(g, t.id)}>
      <StateIcon state={t.attention.state} size={16} />
      <span class="gt-t">
        <b class="ell">{t.title || "Untitled"}</b>
        <span class="ell">{proj ? `${proj} · ${status}` : status}</span>
      </span>
    </button>
  );
}

const RUN_STATUS_WORDS = { ok: "Succeeded", running: "Running", failed: "Failed", waiting: "Waiting for approval" } as const;

/** A point's words, its status line, and any linked Run card proof (why + command inline). */
function PointText({ g, p, threads, now, projects }: { g: Goal; p: GoalPoint } & Pick<GoalPageProps, "threads" | "now" | "projects">) {
  const goals = useGoals();
  const [open, setOpen] = useState(false);
  const behind = pointThreads(g, p, threads);
  const proofs = pointRunProofs(p, threads);
  const [far, at] = pointLine(g, p, threads, now);
  const text = (
    <>
      <b>{p.text}</b>
      <span class="gp-l">
        {far}
        {behind.length > 1 && (
          <>
            {far && " · "}
            <span class="gp-more">
              {behind.length} threads <Chevron open={open} />
            </span>
          </>
        )}
        {(far || behind.length > 1) && at ? ` · ${at}` : at}
      </span>
      {proofs.map((r) => (
        <span key={`${r.thread}:${r.action}`} class={cx("gp-run", r.status)}>
          <span class="gp-run-w">
            {r.why} · {RUN_STATUS_WORDS[r.status]}
          </span>
          {r.command && <code class="gp-run-cmd">{r.command}</code>}
        </span>
      ))}
    </>
  );
  const one = behind.length === 1 ? behind[0] : undefined;
  if (!behind.length) return <div class="gp-t">{text}</div>;
  if (one)
    return (
      <button type="button" class="gp-t" onClick={() => goals.openThread(g, one.id, p.state === "done" && p.changes.some((c) => c.landedAt) ? "changes" : undefined)}>
        {text}
      </button>
    );
  return (
    <div class="gp-m">
      <button type="button" class="gp-t" aria-expanded={open} onClick={() => setOpen(!open)}>
        {text}
      </button>
      {open && (
        <ul class="gt">
          {behind.map((t) => (
            <li key={t.id}>
              <ThreadButton g={g} t={t} projects={projects} />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function DoneWhen({ g, threads, now, projects, adding, onDoneAdding }: Pick<GoalPageProps, "g" | "threads" | "now" | "projects"> & { adding: boolean; onDoneAdding(): void }) {
  const goals = useGoals();
  // Folded as the page opened: a point that gets done meanwhile keeps its place (U26); one that is open again comes back.
  const [folded] = useState(() => new Set(donePointsToFold(g)));
  const [editing, setEditing] = useState<{ point: GoalPoint; at: number } | null>(null);
  const finished = !!g.finishedAt;
  const draft = goalDraftLine(g);
  // A point the lead removed while the owner edits it stays in its place in the list, the same field with the same words.
  const lost = !!editing && !g.points.some((p) => p.id === editing.point.id);
  const points = lost ? [...g.points.slice(0, editing.at), editing.point, ...g.points.slice(editing.at)] : g.points;
  const inFold = (p: GoalPoint) => folded.has(p.id) && p.state === "done" && editing?.point.id !== p.id;
  const done = points.filter(inFold);
  if (!points.length && !adding) return null;
  const line = (p: GoalPoint, at: number) =>
    editing?.point.id === p.id ? (
      <li key={p.id} class="gp-e">
        {lost && <p key="lost" class="gs-n">The lead took this point out of the list while you wrote. Save puts your words back as a new one.</p>}
        <PointField key="field" first={editing.point.text} gone={lost} label="Done when" action="Save" onCancel={() => setEditing(null)} onSave={async (text) => ((await (lost ? goals.addPoint(g, text) : goals.editPoint(g, p, { text }))) ? (setEditing(null), true) : false)} />
      </li>
    ) : (
      <li key={p.id} class={cx("gp-r", p.state)} data-point={p.id}>
        {p.check ? (
          <label class="gp-c" title={p.state === "done" ? "Ticked by you" : "Tick it when it is done"}>
            <input type="checkbox" checked={p.state === "done"} disabled={finished} aria-label={`Done: ${p.text}`} onChange={(e) => void goals.tick(g, p, (e.currentTarget as HTMLInputElement).checked)} />
          </label>
        ) : (
          <PointMark p={p} />
        )}
        <PointText g={g} p={p} threads={threads} now={now} projects={projects} />
        {!finished && (
          <MoreMenu
            label={`Change “${p.text}”`}
            items={pointMenu(p, finished)}
            onPick={(id) => {
              if (id === "edit") setEditing({ point: p, at });
              else if (id === "done") void goals.markDone(g, p);
              else if (id === "remove") void goals.removePoint(g, p);
              else void goals.editPoint(g, p, { check: id === "check" });
            }}
          />
        )}
      </li>
    );
  return (
    <section class="gs" aria-label="Done when">
      <h2>Done when</h2>
      {draft && <p class="gs-n">{draft}</p>}
      {points.length > 0 && <ul class="gp">{points.map((p, at) => (inFold(p) ? null : line(p, at)))}</ul>}
      {done.length > 0 && (
        <Disclosure class="gfold" summary={<span>{done.length} done</span>}>
          <ul class="gp">{points.map((p, at) => (inFold(p) ? line(p, at) : null))}</ul>
        </Disclosure>
      )}
      {!finished && (
        <PointField
          first=""
          label="Add a point"
          action="Add"
          autoFocus={adding && !points.length}
          onCancel={adding && !points.length ? onDoneAdding : undefined}
          onSave={async (text) => {
            const ok = await goals.addPoint(g, text);
            if (ok && adding) onDoneAdding();
            return ok;
          }}
        />
      )}
    </section>
  );
}

/** When this device last looked at a workspace's page, as the page finds it when it opens; leaving the page is the next look.
 *  Opening a thread from it is not leaving: the rest of the list must be there on the way back. */
function useLastLook(id: string, away: (id: string) => boolean): number {
  const read = () => parseJson(storedGet(GOAL_LOOK_KEY), (v) => v as Record<string, number>, {});
  const [since] = useState(() => lookWindow(read()[id] ?? null, Date.now()));
  useEffect(() => {
    const write = () => storedSet(GOAL_LOOK_KEY, JSON.stringify(looksWith(read(), id, Date.now())));
    window.addEventListener("pagehide", write);
    return () => {
      window.removeEventListener("pagehide", write);
      if (!away(id)) write();
    };
  }, [id, away]);
  return since;
}

const NEWS_FIRST = 6;

/** Collapsed `Since you last looked` Disclosure on Overview, folding recent thread news AND `Without you` rule acts
 *  with inline Undo so Overview stays concise above the fold on 390px phone while keeping Undo one tap away. */
function NewsFold({ g, threads, projects, now }: GoalPageProps) {
  const { phone } = useFront();
  const goals = useGoals();
  const since = useLastLook(g.id, goals.away);
  const [upTo, setUpTo] = useState(now);
  const [actsUpToAt, setActsUpToAt] = useState(g.acts[0]?.at ?? "");
  const [whole, setWhole] = useState(false);
  const allNews = useMemo(() => goalNews(g, threads, projects, since, now), [g, threads, projects, since, now]);
  const seenNews = allNews.filter((n) => Date.parse(n.at) <= upTo);
  const list = newsLines(seenNews);
  const recentActs = actsUpTo(g.acts, actsUpToAt).filter((a) => Date.parse(a.at) >= since || a.undo);
  const later = allNews.length - seenNews.length + Math.max(0, g.acts.length - actsUpTo(g.acts, actsUpToAt).length);
  if (g.finishedAt && !allNews.length && !recentActs.length) return null;

  // Build concise summary line: e.g. "Since you last looked · 2 landed" or "Since you last looked · 3 updates".
  const landed = list.filter((n) => n.kind === "merged").length;
  const total = list.length + recentActs.length;
  const summaryNote = landed > 0 ? `${landed} landed` : total > 0 ? `${total} ${total === 1 ? "update" : "updates"}` : "";

  return (
    <Disclosure
      class="gfold ws-news-fold"
      summary={
        <span>
          Since you last looked{summaryNote ? ` · ${summaryNote}` : ""}
        </span>
      }
    >
      <div class="ws-news-body">
        {later > 0 && (
          <Button
            variant="ghost"
            size={phone ? undefined : "sm"}
            onClick={() => {
              if (allNews[0]) setUpTo(Math.max(now, Date.parse(allNews[0].at)));
              if (g.acts[0]) setActsUpToAt(g.acts[0].at);
            }}
          >
            Show {later} new
          </Button>
        )}
        {list.length === 0 && recentActs.length === 0 ? (
          <p class="gs-n">Nothing landed, settled or failed.</p>
        ) : (
          <ul class="gn ga">
            {recentActs.map((a) => (
              <li key={`act:${a.thread}:${a.rule}:${a.at}`}>
                <button type="button" onClick={() => goals.openThread(g, a.thread)}>
                  <b class="st-k">{ACT_WORDS[a.rule]}</b>
                  <span class="ell">{threads[a.thread]?.title || "A thread that is not here anymore"}</span>
                  <span class="gn-w tnum">{whenLabel(a.at, now)}</span>
                </button>
                {a.undo && (
                  <Button
                    variant="ghost"
                    size={phone ? undefined : "sm"}
                    aria-label={`Undo: bring back “${threads[a.thread]?.title || "Untitled"}”`}
                    onClick={() => goals.unsettle(a.thread)}
                  >
                    Undo
                  </Button>
                )}
              </li>
            ))}
            {(whole ? list : list.slice(0, NEWS_FIRST)).map((n) => (
              <li key={`${n.kind}:${n.thread}:${n.at}:${n.text}`}>
                <button type="button" onClick={() => goals.openThread(g, n.thread, n.kind === "merged" ? "changes" : undefined)}>
                  <b class={`st-k ${n.kind}`}>{n.word}</b>
                  <span class="ell">{n.text}</span>
                  <span class="gn-w tnum">{whenLabel(n.at, now)}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
        {!whole && list.length > NEWS_FIRST && (
          <Button variant="ghost" size="sm" onClick={() => setWhole(true)}>
            Show all {list.length}
          </Button>
        )}
      </div>
    </Disclosure>
  );
}

/** The threads in the order the page opened with; one that joins goes last. A state that changes never moves a row
 *  under the pointer (SPEC U26). */
function useStill(list: Thread[]): Thread[] {
  const order = useRef<string[]>([]);
  const known = new Set(order.current);
  order.current = [...order.current, ...list.filter((t) => !known.has(t.id)).map((t) => t.id)];
  const by = new Map(list.map((t) => [t.id, t]));
  return order.current.flatMap((id) => by.get(id) ?? []);
}

function threadRowMenu(g: Goal, t: Thread, canWs: boolean): MenuEntry[] {
  if (g.finishedAt) return [];
  const isLead = t.id === g.lead;
  if (isLead) {
    const items: MenuEntry[] = [];
    if (canWs) items.push({ id: "stepDown", label: "Step down as lead", hint: "Keep the thread; make this workspace owner-led" });
    if (!t.settledAt) items.push({ id: "settle", label: "Settle" });
    if (canWs) {
      if (items.length) items.push({ sep: true });
      items.push({ id: "leave", label: "Take out of workspace", hint: "The thread stays as it is" });
    }
    return items;
  }
  return [
    ...(canWs ? [{ id: "makeLead", label: "Make lead", hint: "Bottom composer writes to this thread" }] : []),
    ...(canWs ? [{ sep: true } as MenuEntry] : []),
    { id: "leave", label: "Take out of workspace", hint: "The thread stays as it is" },
  ];
}

function GoalThreads({ g, threads, projects, commands }: Pick<GoalPageProps, "g" | "threads" | "projects" | "commands">) {
  // the phone's buttons keep their touch size; the desktop's are small
  const { phone } = useFront();
  const goals = useGoals();
  const canWs = goals.canWorkspaces(g.hostId);
  const list = useStill(goalThreads(g, threads));
  // A thread that was settled when the page first got it folds (settled ones may load after the page opens). One that
  // settles meanwhile keeps its place, and one that comes back leaves the fold.
  const first = useRef(new Map<string, boolean>());
  const isOver = (t: Thread) => !!(t.settledAt || t.archivedAt);
  for (const t of list) if (!first.current.has(t.id)) first.current.set(t.id, isOver(t));
  const settled = list.filter((t) => first.current.get(t.id) && isOver(t));
  const inFold = (t: Thread) => settled.length > FOLD_OVER && settled.includes(t);
  const over = list.filter(inFold);
  const line = (t: Thread) => {
    const need = t.attention.section === "needs" ? rowNeed(t) : null;
    const items = threadRowMenu(g, t, canWs);
    return (
      <li key={t.id} data-id={t.id}>
        <ThreadButton g={g} t={t} projects={projects} />
        {need && (
          <span class="gt-need" onClick={() => goals.openThread(g, t.id)}>
            <NeedButton t={t} {...need} />
          </span>
        )}
        {items.length > 0 && (
          <MoreMenu
            label={`Change “${t.title || "Untitled"}”`}
            items={items}
            onPick={(id) => {
              if (id === "stepDown") void goals.setLead(g, null);
              else if (id === "makeLead") void goals.setLead(g, t.id);
              else if (id === "settle") void commands.run("thread.settle", [t.id]);
              else if (id === "leave") void goals.leave(g, t.id);
            }}
          />
        )}
      </li>
    );
  };
  const gone = g.threads.length - list.length;
  return (
    <section class="gs" aria-label="Threads">
      <h2>
        <span>Threads</span>
        {!g.finishedAt && (
          <span class="gs-acts">
            <Button variant="ghost" size={phone ? undefined : "sm"} onClick={() => goals.newThread(g)}>
              + New thread
            </Button>
            <Button variant="ghost" size={phone ? undefined : "sm"} onClick={() => goals.addThreads(g)}>
              Add…
            </Button>
          </span>
        )}
      </h2>
      {list.length === 0 ? (
        <p class="gs-n">No threads yet. Start one below or add an existing thread.</p>
      ) : (
        <ul class="gt">{list.filter((t) => !inFold(t)).map(line)}</ul>
      )}
      {over.length > 0 && (
        <Disclosure class="gfold" summary={<span>{over.length} settled</span>}>
          <ul class="gt">{over.map(line)}</ul>
        </Disclosure>
      )}
      {gone > 0 && <p class="gs-n">{gone === 1 ? "1 thread is not here anymore." : `${gone} threads are not here anymore.`}</p>}
    </section>
  );
}

/** Collect deduplicated active changes across a workspace's threads, grouped by project in workspace project order. */
function workspaceChanges(g: Goal, threads: Record<string, Thread>, projects: Project[]): BoardItem[] {
  const mine: Record<string, Thread> = {};
  for (const id of g.threads) if (threads[id]) mine[id] = threads[id];
  return boardItems(mine, projects, { settled: true });
}

function WorkspaceChanges({ g, items, projects, commands }: { g: Goal; items: BoardItem[]; projects: Project[]; commands: ThreadCommands }) {
  const { phone } = useFront();
  const goals = useGoals();
  const api = useApi();
  const ask = useAsk();
  const ready = useMemo(() => greenMerges(items), [items]);
  const [merging, setMerging] = useState(false);
  const [mergeErrs, setMergeErrs] = useState<Record<string, string>>({});

  const groups = useMemo(() => {
    const order = new Map<string, number>();
    g.projects.forEach((pid, idx) => {
      const p = findProject(projects, pid) ?? recordOf(projects, pid);
      if (p?.id) order.set(p.id, idx);
    });
    const map = new Map<string, { key: string; project?: Project; name: string; items: BoardItem[] }>();
    for (const i of items) {
      const key = i.project?.id ?? "__other";
      const name = i.project?.name ?? "Other";
      let grp = map.get(key);
      if (!grp) {
        grp = { key, project: i.project, name, items: [] };
        map.set(key, grp);
      }
      grp.items.push(i);
    }
    return [...map.values()].sort((a, b) => {
      const oa = order.get(a.key) ?? 1e6;
      const ob = order.get(b.key) ?? 1e6;
      return oa - ob || a.name.localeCompare(b.name);
    });
  }, [g.projects, items, projects]);

  const mergeAll = async () => {
    const names = ready.map((m) => `#${baseName(m.pr)} at ${shortHead(m.args.head)}`).join(", ");
    if (
      !(await ask({
        title: `Merge ${ready.length} ready PR${ready.length === 1 ? "" : "s"}?`,
        text: `Fyr merges ${names} on GitHub, one after another. A PR whose head moved is left as it is.`,
        confirm: "Merge all ready",
      }))
    )
      return;
    setMerging(true);
    setMergeErrs({});
    try {
      setMergeErrs(await mergeAllGreen(ready, (m) => api.command(m.host, "action.run", m.thread, m.args)));
    } finally {
      setMerging(false);
    }
  };

  if (!items.length) {
    return (
      <section class="gs" aria-label="Changes">
        <p class="gs-n">No local branches or pull requests in this workspace yet.</p>
      </section>
    );
  }

  return (
    <div class="ws-chg-tab">
      {ready.length >= 2 && (
        <div class="ws-chg-bar">
          <Button variant="primary" size={phone ? undefined : "sm"} loading={merging} disabled={merging} onClick={() => void mergeAll()}>
            {merging ? "Merging…" : `Merge all ready (${ready.length})`}
          </Button>
        </div>
      )}
      {groups.map((grp) => (
        <section key={grp.key} class="gs ws-chg-grp" aria-label={grp.name}>
          <h2 class="ws-chg-h">
            <span class="ws-chg-ht">
              {grp.project && <ProjectIcon project={grp.project} name={grp.name} size={16} />}
              <span class="ell">{grp.name}</span>
            </span>
            <span class="gs-n tnum">{grp.items.length}</span>
          </h2>
          <div class="ws-chg-list">
            {grp.items.map((i) => {
              const err = mergeErrs[`${i.thread.id}/${i.change.id}`];
              const from = (
                <button type="button" class="bdfrom" onClick={() => goals.openThread(g, i.thread.id, "changes")} title="Open the thread">
                  <span class="ell">{i.thread.title || "Untitled thread"}</span>
                  <span aria-hidden="true">
                    <Chevron />
                  </span>
                </button>
              );
              const card = (
                <ChangeCard
                  key={`${i.thread.id}/${i.change.id}`}
                  c={i.change}
                  cwd={i.thread.cwd}
                  from={from}
                  thread={i.thread}
                  stages={stagesOf(i.project)}
                  project={i.project}
                  onRun={(a, args) => void commands.run(a, [i.thread.id], args)}
                />
              );
              if (!err) return card;
              return (
                <div key={`${i.thread.id}/${i.change.id}`} class="bdmerged">
                  {card}
                  <div class="bderr" role="alert">
                    Not merged: {err}
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      ))}
    </div>
  );
}

/** Projects management inside the Details tab (add/remove projects on this workspace's host). */
function WorkspaceProjects({ g, projects }: { g: Goal; projects: Project[] }) {
  const { phone } = useFront();
  const goals = useGoals();
  const canWs = goals.canWorkspaces(g.hostId);
  const [picking, setPicking] = useState(false);
  const [busy, press] = usePress();
  const btnRef = useRef<HTMLButtonElement>(null);
  const hostProjects = useMemo(() => projectRecords(projects).filter((p) => p.hostId === g.hostId && !!p.id), [projects, g.hostId]);
  const selected = useMemo(
    () =>
      g.projects.map((pid) => {
        const p = recordOf(projects, pid) ?? findProject(projects, pid);
        return { id: pid, project: p, name: p?.name ?? pid };
      }),
    [g.projects, projects],
  );
  const available = useMemo(() => hostProjects.filter((p) => p.id && !g.projects.includes(p.id)), [hostProjects, g.projects]);

  return (
    <section class="gs" aria-label="Projects">
      <h2>
        <span>Projects</span>
        {!g.finishedAt && canWs && available.length > 0 && (
          <Button ref={btnRef} variant="ghost" size={phone ? undefined : "sm"} disabled={busy} onClick={() => setPicking(true)}>
            + Add project…
          </Button>
        )}
      </h2>
      {selected.length === 0 ? (
        <p class="gs-n">No projects assigned to this workspace yet.</p>
      ) : (
        <ul class="ws-projs">
          {selected.map((s) => (
            <li key={s.id} class="ws-proj-r">
              <ProjectIcon project={s.project} name={s.name} size={18} />
              <span class="ell">{s.name}</span>
              {!g.finishedAt && canWs && (
                <Button
                  variant="ghost"
                  size={phone ? undefined : "sm"}
                  disabled={busy}
                  aria-label={`Remove ${s.name}`}
                  onClick={() => press(() => goals.setProjects(g, g.projects.filter((id) => id !== s.id)))}
                >
                  Remove
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      <AnchoredOverlay
        open={picking}
        onClose={() => setPicking(false)}
        anchor={!phone ? btnRef : undefined}
        place="below"
        label="Add project"
        title="Add project"
        sheetClass="m-psheet"
        portal={phone}
      >
        <div class={phone ? "m-pform" : "nt-pop"}>
          <ProjectList
            projects={available}
            autoFocus={!phone}
            onPick={(pr) => {
              setPicking(false);
              if (pr?.id) press(() => goals.setProjects(g, [...g.projects, pr.id!]));
            }}
          />
        </div>
      </AnchoredOverlay>
    </section>
  );
}

/** The workspace's title, and a field for it once the owner asks to rename it. */
function GoalTitle({ g, renaming, done }: { g: Goal; renaming: boolean; done(): void }) {
  const goals = useGoals();
  if (!renaming) return <h1 class="gh-t">{g.title || "Untitled"}</h1>;
  return <PointField first={g.title} label="Workspace name" action="Save" onCancel={done} onSave={async (t) => ((await goals.rename(g, t)) ? (done(), true) : false)} />;
}

/** The workspace's ⋯ menu, in the header of both fronts. */
export function GoalMenu({ g, onRename, onAddPoint }: { g: Goal; onRename(): void; onAddPoint?(): void }) {
  const goals = useGoals();
  const items: MenuEntry[] = [
    { id: "rename", label: "Rename…" },
    ...(!g.finishedAt && !g.points.length && onAddPoint ? [{ id: "addPoint", label: "Add point", hint: "Track a “done when” checklist" }] : []),
    ...goalMenuEntries(g, "page"),
  ];
  return (
    <MoreMenu
      label="Workspace actions"
      items={items}
      onPick={(id) => {
        if (id === "rename") onRename();
        else if (id === "addPoint") onAddPoint?.();
        else goals.act(id as GoalAct, g);
      }}
    />
  );
}

/** V0.workspace-ux: single-line ellipsized project list (`acme-wm · acme-bar`), never wrapping chips. */
export function goalKicker(g: Goal, threads: Record<string, Thread>, projects: Project[]): string {
  const names = workspaceProjectNames(g, threads, projects);
  return names.length ? names.join(" · ") : "Workspace";
}

/** The start of the lead's last message, marked as its words; a press opens the thread, where all of it stands. While
 *  it runs the box keeps its height, so a new message moves nothing (U26). */
function LeadWords({ g, lead, now }: { g: Goal; lead: Thread | undefined; now: number }) {
  const goals = useGoals();
  const says = leadSays(lead);
  if (!g.lead || !lead || !says) return null;
  return (
    <button type="button" class={cx("gl-say", lead.running && "live")} title="Open the lead thread" onClick={() => goals.openThread(g, g.lead)}>
      <span class="gl-say-k">
        <span>Lead says · {lead.running ? "working now" : whenLabel(lead.runEndedAt ?? lead.activityAt ?? lead.updatedAt, now)}</span>
        <Chevron />
      </span>
      <span class="gl-say-t">{says}</span>
    </button>
  );
}

/** The 3-tab phone-first Workspace page under its header: Overview | Changes (N) | Details, with single-purpose footer. */
export function GoalBody({
  renaming,
  onRenamed,
  addingPoint = false,
  onDoneAddingPoint,
  ...p
}: GoalPageProps & { renaming: boolean; onRenamed(): void; addingPoint?: boolean; onDoneAddingPoint?(): void }) {
  const { g, threads, projects, now, commands } = p;
  // the phone's buttons keep their touch size; the desktop's are small
  const { phone } = useFront();
  const goals = useGoals();
  const { round } = useInbox();
  const canWs = goals.canWorkspaces(g.hostId);
  const [busy, press] = usePress();
  const [tab, setTab] = useState<WorkspaceTab>("overview");
  useEffect(() => {
    if (addingPoint) setTab("overview");
  }, [addingPoint]);

  const lead = g.lead ? threads[g.lead] : undefined;
  const plan = finishPlan(g, threads);
  const line = goalLine(g, threads);
  const cta = workspacePrimaryAction(g, threads);
  const wsChanges = useMemo(() => workspaceChanges(g, threads, projects), [g, threads, projects]);
  const activeRules = Object.keys(g.rules).length;

  const tabs: readonly { value: WorkspaceTab; label: string }[] = [
    { value: "overview", label: "Overview" },
    { value: "changes", label: wsChanges.length ? `Changes (${wsChanges.length})` : "Changes" },
    { value: "details", label: activeRules ? `Details · ${activeRules}` : "Details" },
  ];

  const cmd = (action: string, args?: Record<string, unknown>) => void commands.run(action, [g.lead], args);
  const composer = lead && {
    t: lead,
    now,
    onSend: (a: Parameters<ThreadCommands["send"]>[1]) => commands.send(g.lead, a),
    onRestart: () => cmd("thread.restart"),
    onCancelWait: (rule: string) => cmd("thread.cancelWait", { rule }),
    onCancelWake: (rule: string) => cmd("thread.cancelWake", { rule }),
    onCancelSettle: () => cmd("thread.unsettle"),
  };

  const statusText = g.finishedAt
    ? [`Closed ${whenLabel(g.finishedAt, now)}`, goalDoneText(g)].filter(Boolean).join(" · ")
    : [line, goalDoneText(g)].filter(Boolean).join(" · ");

  return (
    <div class={cx("gl", phone && "phone")}>
      <div class="gl-b">
        <header class="gh">
          <GoalTitle g={g} renaming={renaming} done={onRenamed} />
          {g.points.length > 0 && <GoalBar g={g} />}
          {/* Fixed-height status strip (subject FIRST + 1 specific primary CTA). */}
          <div class="gh-s">
            <span class="gh-w ell" role="status">
              {statusText || (g.threads.length ? `${g.threads.length} ${g.threads.length === 1 ? "thread" : "threads"}` : "No threads yet")}
            </span>
            {cta?.kind === "reopen" && (
              <Button size={phone ? undefined : "sm"} loading={busy} onClick={() => press(() => goals.reopen(g))}>
                Reopen
              </Button>
            )}
            {cta?.kind === "close" && (
              <>
                {cta.offer && (
                  <Button variant="ghost" size={phone ? undefined : "sm"} disabled={busy} title="Asked again only after something changed" onClick={() => press(() => goals.notYet(g))}>
                    Not yet
                  </Button>
                )}
                <Button variant="primary" size={phone ? undefined : "sm"} loading={busy} title={finishText(plan)} onClick={() => press(() => goals.finish(g))}>
                  Close
                </Button>
              </>
            )}
            {cta?.kind === "round" && (
              <Button variant="primary" size={phone ? undefined : "sm"} onClick={() => round.start(g.id)}>
                Round {cta.count}
              </Button>
            )}
            {cta?.kind === "thread" && (
              <Button variant="primary" size={phone ? undefined : "sm"} title={cta.thread.title} onClick={() => goals.openThread(g, cta.thread.id, cta.tab)}>
                {cta.label}
              </Button>
            )}
            {cta?.kind === "check" && (
              <Button variant="primary" size={phone ? undefined : "sm"} loading={busy} onClick={() => press(() => goals.tick(g, cta.point, true))}>
                Check
              </Button>
            )}
          </div>
        </header>
        <div class="gl-tabs">
          <SegmentedControl options={tabs} value={tab} onChange={setTab} label="Workspace sections" />
        </div>
        {tab === "overview" && (
          <>
            <LeadWords g={g} lead={lead} now={now} />
            <DoneWhen g={g} threads={threads} now={now} projects={projects} adding={addingPoint} onDoneAdding={() => onDoneAddingPoint?.()} />
            <GoalThreads g={g} threads={threads} projects={projects} commands={commands} />
            <NewsFold {...p} />
          </>
        )}
        {tab === "changes" && <WorkspaceChanges g={g} items={wsChanges} projects={projects} commands={commands} />}
        {tab === "details" && (
          <>
            <WorkspaceProjects g={g} projects={projects} />
            <GoalRules g={g} />
            <GoalActs g={g} threads={threads} now={now} />
          </>
        )}
      </div>
      {/* Single-purpose bottom footer (NO dual-mode composer; SPEC U26 safe). */}
      {g.lead ? (
        composer ? (
          <div class="gl-c">
            <div class="gl-to-row">
              <button type="button" class="gl-to" title="Open the lead thread" onClick={() => goals.openThread(g, g.lead)}>
                <span class="ell">
                  To lead, {lead.title || "Untitled"}
                  {lead.settledAt && " · Lead settled · Send wakes lead"}
                </span>
                <span aria-hidden="true">
                  <Chevron />
                </span>
              </button>
              {lead.settledAt && !g.finishedAt && canWs && (
                <Button variant="ghost" size="sm" onClick={() => void goals.setLead(g, null)}>
                  Step down
                </Button>
              )}
            </div>
            {phone ? (
              <PhoneComposer key={lead.id} {...composer} onStop={() => cmd("thread.interrupt", { via: "phone" })} />
            ) : (
              <Composer key={lead.id} {...composer} answer={null} onInterrupt={(via) => cmd("thread.interrupt", { via })} />
            )}
          </div>
        ) : (
          <div class="gl-n">
            <span>The lead thread is not here, so it cannot be written to.</span>
            {!g.finishedAt && canWs && (
              <Button variant="ghost" size="sm" onClick={() => void goals.setLead(g, null)}>
                Step down
              </Button>
            )}
          </div>
        )
      ) : (
        !g.finishedAt && (
          <div class="gl-foot">
            <Button variant="primary" size={phone ? undefined : "sm"} onClick={() => goals.newThread(g)}>
              + New thread
            </Button>
            {canWs && (
              <Button variant="ghost" size={phone ? undefined : "sm"} onClick={() => goals.newThread(g, true)}>
                Start lead…
              </Button>
            )}
          </div>
        )
      )}
    </div>
  );
}

/** The desktop's pane. */
export function GoalPane(p: Omit<GoalPageProps, "phone"> & { onClose(): void }) {
  const [renaming, setRenaming] = useState(false);
  const [addingPoint, setAddingPoint] = useState(false);
  return (
    <section class="th glpane" aria-label="Workspace">
      <header class="glh">
        <span class="glh-k ell">{goalKicker(p.g, p.threads, p.projects)}</span>
        <GoalMenu g={p.g} onRename={() => setRenaming(true)} onAddPoint={() => setAddingPoint(true)} />
        <button type="button" class="x" onClick={p.onClose} aria-label="Close workspace pane" title="Close (Esc)">
          <CloseIcon />
        </button>
      </header>
      <GoalBody {...p} renaming={renaming} onRenamed={() => setRenaming(false)} addingPoint={addingPoint} onDoneAddingPoint={() => setAddingPoint(false)} />
    </section>
  );
}

/** The sheet (phone) or dialog (desktop) that makes a workspace of a thread, or puts more threads in an open workspace.
 *  Nothing is ticked for the owner: a thread that started another does not say they belong together. */
export function GoalPicker({ lead, goal, threads, onDone }: { lead?: Thread; goal?: Goal; threads: Record<string, Thread>; /** closed; `goal` is the page to open */ onDone(goal?: string): void }) {
  // the phone's buttons keep their touch size; the desktop's are small
  const { phone } = useFront();
  const goals = useGoals();
  const at = goal ?? (lead ? goals.of.get(lead.id) : undefined);
  const into = at && !at.finishedAt ? at : undefined;
  const [title, setTitle] = useState("");
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set());
  const [busy, press] = usePress();
  // As it was when the owner opened it: a thread that starts or finishes meanwhile moves no row under the pointer.
  const [{ related, project, other }] = useState(() =>
    into
      ? workspaceCandidates(into, threads, goals.of)
      : lead
        ? goalCandidates(lead, threads, goals.of)
        : { related: [], project: [], other: [] },
  );
  const others = into || !lead ? [] : goals.goals.filter((g) => !g.finishedAt && g.hostId === lead.hostId).slice(0, 5);
  const ids = [...ticked];
  const flip = (id: string) =>
    setTicked((s) => {
      const n = new Set(s);
      if (!n.delete(id)) n.add(id);
      return n;
    });
  const rows = (label: string, list: Thread[]) =>
    list.length > 0 && (
      <fieldset class="gk-g">
        <legend>{label}</legend>
        {list.map((t) => (
          <label key={t.id} class="gk-r">
            <input type="checkbox" checked={ticked.has(t.id)} onChange={() => flip(t.id)} />
            <span class="gt-t">
              <b class="ell">{t.title || "Untitled"}</b>
              <span class="ell">{stateLine(t)}</span>
            </span>
          </label>
        ))}
      </fieldset>
    );
  return (
    <div class={cx("gk", phone && "phone")} data-fyr-busy="">
      {into ? (
        <p class="gk-h">More threads for “{into.title}”.</p>
      ) : (
        <>
          <p class="gk-h">Which threads belong to it? All of them stay ordinary threads. The ones you leave out stay on their own in the inbox.</p>
          <Input value={title} aria-label="Workspace name" placeholder={`Workspace name (else “${lead?.title || "Untitled"}”)`} onInput={(e) => setTitle((e.currentTarget as HTMLInputElement).value)} />
        </>
      )}
      <div class="gk-l">
        {!into && lead && (
          <label class="gk-r">
            <input type="checkbox" checked disabled />
            <span class="gt-t">
              <b class="ell">{lead.title || "Untitled"}</b>
              <span class="ell">Leads this workspace: you can write to it from the workspace page</span>
            </span>
          </label>
        )}
        {rows("Started from it", related)}
        {rows("In the workspace's projects", project)}
        {rows("Other open threads", other)}
        {!related.length && !project.length && !other.length && <p class="gs-n">No other thread here is free to join.</p>}
      </div>
      <div class="gk-f">
        {into ? (
          <Button variant="primary" loading={busy} disabled={!ids.length || busy} onClick={() => press(async () => ((await goals.join(into, ids)) ? onDone() : undefined))}>
            {ids.length ? `Add ${ids.length === 1 ? "1 thread" : `${ids.length} threads`}` : "Add threads"}
          </Button>
        ) : (
          lead && (
            <Button
              variant="primary"
              loading={busy}
              onClick={() =>
                press(async () => {
                  const id = await goals.create(lead, ids, title);
                  if (id) onDone(id);
                })
              }
            >
              {ids.length ? `Make a workspace of ${ids.length + 1} threads` : "Make a workspace"}
            </Button>
          )
        )}
      </div>
      {others.length > 0 && lead && (
        <div class="gk-o">
          <span>Or put it in</span>
          {others.map((g) => (
            <Button key={g.id} size={phone ? undefined : "sm"} disabled={busy} title={`Put this thread${ids.length ? " and the ticked ones" : ""} in “${g.title}”`} onClick={() => press(async () => ((await goals.join(g, [lead.id, ...ids])) ? onDone() : undefined))}>
              <span class="ell">{g.title}</span>
            </Button>
          ))}
        </div>
      )}
    </div>
  );
}

/** The quiet offer under a thread's header, once it has started a third thread. "No" ends it for that thread. */
export function GoalOfferBar({ t, n }: { t: Thread; n: number }) {
  // the phone's buttons keep their touch size; the desktop's are small
  const { phone } = useFront();
  const goals = useGoals();
  return (
    <NoticeBar
      tone="neutral"
      role="note"
      class="goffer"
      summary={`This thread has started ${n} others. Follow them as one workspace?`}
      actions={
        <>
          <Button size={phone ? undefined : "sm"} variant="ghost" onClick={() => goals.noOffer(t.id)}>
            No
          </Button>
          <Button size={phone ? undefined : "sm"} onClick={() => goals.make(t.id)}>
            Make it a workspace…
          </Button>
        </>
      }
    />
  );
}

/** Make a thread a workspace, or add threads to an open workspace, in one overlay on both fronts. */
export function GoalOverlay({ lead, goal, threads, onClose, onDone }: { lead?: Thread; goal?: Goal; threads: Record<string, Thread>; onClose(): void; /** closed; `goal` is the page to open */ onDone(goal?: string): void }) {
  const { phone } = useFront();
  const goals = useGoals();
  const at = goal ?? (lead ? goals.of.get(lead.id) : undefined);
  const picker = <GoalPicker lead={lead} goal={goal} threads={threads} onDone={onDone} />;
  return (
    <Overlay title={at && !at.finishedAt ? "Add threads" : "Make a workspace"} sheetLabel="Workspace" onClose={onClose} wide>
      {/* the desktop's dialog pads its body (db); the phone's sheet pads its own edges */}
      {phone ? picker : <div class="db">{picker}</div>}
    </Overlay>
  );
}
