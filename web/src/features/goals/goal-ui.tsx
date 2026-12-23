// V0.goals-client (decision 0050, SPEC 3.19): a goal's page, the sheet that makes one and the offer, each one component
// for both fronts. The phone differs in touch sizes (goals.css `.phone`) and names no keys. Every word about the work is
// a fact the host worked out, but for the lead's own last message, which says whose it is (V0.goal-progress); no model is
// asked for a text here. Nothing on the page moves by itself (U26): its rows
// keep their places while it is open, and what happened since it was opened waits behind a press.

import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { useGoals, goalMenuEntries, type GoalAct } from "../../app/app-goals.tsx";
import { Composer, PhoneComposer } from "../thread/composer.tsx";
import type { ThreadCommands } from "../../state/commands.ts";
import { whenLabel } from "../../ui/format.ts";
import { GoalBar } from "./goal-bar-ui.tsx";
import { GoalActs, GoalRules } from "./goal-rules-ui.tsx";
import { FOLD_OVER, GOAL_LOOK_KEY, donePointsToFold, finishPlan, finishText, goalCandidates, goalDoneText, goalDraftLine, goalFirstNeed, goalLine, goalThreads, looksWith, type Goal, type GoalPoint } from "./goals.ts";
import { goalNews, newsLines } from "./goal-news.ts";
import { leadSays, pointLine, pointThreads, threadLine } from "./goal-lines.ts";
import { lookWindow } from "../inbox/home.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { parseJson } from "../../api/decode.ts";
import type { MenuEntry } from "../../ui/menu.ts";
import { MoreMenu } from "../../ui/menu-ui.tsx";
import { storedGet, storedSet } from "../../state/prefs.ts";
import { projectName } from "../projects/projects.ts";
import { stateLine } from "../inbox/rows.ts";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { Button, Input, NoticeBar, cx } from "../../ui/index.ts";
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
function PointField({ first, label, action, gone, onSave, onCancel }: { first: string; label: string; action: string; gone?: boolean; onSave(text: string): Promise<boolean>; onCancel?(): void }) {
// the phone's buttons keep their touch size; the desktop's are small
  const { phone } = useFront();
  const [text, setText] = useState(first);
  const [busy, press] = usePress();
  const field = useRef<HTMLInputElement>(null);
  const editing = !!onCancel;
  useEffect(() => {
    if (editing) field.current?.focus(); // the owner's own press on Edit opened it
  }, [editing]);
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

/** One thread of the goal, in the page's list and under a point. */
function ThreadButton({ g, t }: { g: Goal; t: Thread }) {
  const goals = useGoals();
  return (
    <button type="button" class="gt-b" onClick={() => goals.openThread(g, t.id)}>
      <StateIcon state={t.attention.state} size={16} />
      <span class="gt-t">
        <b class="ell">{t.title || "Untitled"}</b>
        <span class="ell">{t.id === g.lead ? `Lead · ${threadLine({ ...t, said: undefined })}` : threadLine(t)}</span>
      </span>
    </button>
  );
}

/** A point's words and its line. One thread behind it opens; several show under the point, so none is picked for the owner. */
function PointText({ g, p, threads, now }: { g: Goal; p: GoalPoint } & Pick<GoalPageProps, "threads" | "now">) {
  const goals = useGoals();
  const [open, setOpen] = useState(false);
  const behind = pointThreads(g, p, threads);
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
              <ThreadButton g={g} t={t} />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function DoneWhen({ g, threads, now }: Pick<GoalPageProps, "g" | "threads" | "now">) {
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
        <PointText g={g} p={p} threads={threads} now={now} />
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
      <ul class="gp">{points.map((p, at) => (inFold(p) ? null : line(p, at)))}</ul>
      {done.length > 0 && (
        <Disclosure class="gfold" summary={<span>{done.length} done</span>}>
          <ul class="gp">{points.map((p, at) => (inFold(p) ? line(p, at) : null))}</ul>
        </Disclosure>
      )}
      {!finished && <PointField first="" label="Add a point" action="Add" onSave={(text) => goals.addPoint(g, text)} />}
    </section>
  );
}

/** When this device last looked at a goal's page, as the page finds it when it opens; leaving the page is the next look.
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

function News({ g, threads, projects, now }: GoalPageProps) {
  const goals = useGoals();
  const since = useLastLook(g.id, goals.away);
  const [upTo, setUpTo] = useState(now);
  const [whole, setWhole] = useState(false);
  const all = useMemo(() => goalNews(g, threads, projects, since, now), [g, threads, projects, since, now]);
  const seen = all.filter((n) => Date.parse(n.at) <= upTo);
  const list = newsLines(seen);
  const later = all.length - seen.length;
  if (g.finishedAt && !all.length) return null;
  return (
    <section class="gs" aria-label="Since you last looked">
      <h2>
        Since you last looked
        {later > 0 && (
          <Button variant="ghost" size="sm" onClick={() => setUpTo(Math.max(now, Date.parse(all[0].at)))}>
            Show {later} new
          </Button>
        )}
      </h2>
      {list.length === 0 ? (
        <p class="gs-n">Nothing landed, settled or failed.</p>
      ) : (
        <ul class="gn">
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
    </section>
  );
}

/** The threads in the order the page opened with; one that joins goes last. A state that changes never moves a row
 *  under the pointer. */
function useStill(list: Thread[]): Thread[] {
  const order = useRef<string[]>([]);
  const known = new Set(order.current);
  order.current = [...order.current, ...list.filter((t) => !known.has(t.id)).map((t) => t.id)];
  const by = new Map(list.map((t) => [t.id, t]));
  return order.current.flatMap((id) => by.get(id) ?? []);
}

function GoalThreads({ g, threads }: Pick<GoalPageProps, "g" | "threads">) {
// the phone's buttons keep their touch size; the desktop's are small
  const { phone } = useFront();
  const goals = useGoals();
  const list = useStill(goalThreads(g, threads));
  // A thread that was settled when the page first got it folds (settled ones may load after the page opens). One that
  // settles meanwhile keeps its place, and one that comes back leaves the fold.
  const first = useRef(new Map<string, boolean>());
  const isOver = (t: Thread) => !!(t.settledAt || t.archivedAt);
  for (const t of list) if (!first.current.has(t.id)) first.current.set(t.id, isOver(t));
  const settled = list.filter((t) => first.current.get(t.id) && isOver(t));
  const inFold = (t: Thread) => settled.length > FOLD_OVER && settled.includes(t);
  const over = list.filter(inFold);
  const line = (t: Thread) => (
    <li key={t.id} data-id={t.id}>
      <ThreadButton g={g} t={t} />
      {t.id !== g.lead && !g.finishedAt && <MoreMenu label={`Change “${t.title || "Untitled"}”`} items={[{ id: "leave", label: "Take out of the goal", hint: "The thread stays as it is" }]} onPick={() => void goals.leave(g, t.id)} />}
    </li>
  );
  const gone = g.threads.length - list.length;
  return (
    <section class="gs" aria-label="Threads">
      <h2>
        Threads
        {!g.finishedAt && (
          <Button variant="ghost" size={phone ? undefined : "sm"} onClick={() => goals.make(g.lead)}>
            Add threads…
          </Button>
        )}
      </h2>
      <ul class="gt">{list.filter((t) => !inFold(t)).map(line)}</ul>
      {over.length > 0 && (
        <Disclosure class="gfold" summary={<span>{over.length} settled</span>}>
          <ul class="gt">{over.map(line)}</ul>
        </Disclosure>
      )}
      {gone > 0 && <p class="gs-n">{gone === 1 ? "1 thread is not here anymore." : `${gone} threads are not here anymore.`}</p>}
    </section>
  );
}

/** The goal's title, and a field for it once the owner asks to rename it. */
function GoalTitle({ g, renaming, done }: { g: Goal; renaming: boolean; done(): void }) {
  const goals = useGoals();
  if (!renaming) return <h1 class="gh-t">{g.title || "Untitled"}</h1>;
  return <PointField first={g.title} label="The goal's name" action="Save" onCancel={done} onSave={async (t) => ((await goals.rename(g, t)) ? (done(), true) : false)} />;
}

/** The goal's ⋯ menu, in the header of both fronts. */
export function GoalMenu({ g, onRename }: { g: Goal; onRename(): void }) {
  const goals = useGoals();
  return <MoreMenu label="Goal actions" items={[{ id: "rename", label: "Rename…" }, ...goalMenuEntries(g, "page")]} onPick={(id) => (id === "rename" ? onRename() : goals.act(id as GoalAct, g))} />;
}

/** V0.goal-progress: "Goal in Shop", over the page on both fronts. */
export function goalKicker(g: Goal, threads: Record<string, Thread>, projects: Project[]): string {
  const lead = threads[g.lead];
  return lead ? `Goal in ${projectName(lead, projects)}` : "Goal";
}

/** The start of the lead's last message, marked as its words; a press opens the thread, where all of it stands. While
 *  it runs the box keeps its height, so a new message moves nothing (U26). */
function LeadWords({ g, lead, now }: { g: Goal; lead: Thread | undefined; now: number }) {
  const goals = useGoals();
  const says = leadSays(lead);
  if (!lead || !says) return null;
  return (
    <button type="button" class={cx("gl-say", lead.running && "live")} title="Open the lead thread" onClick={() => goals.openThread(g, g.lead)}>
      <span class="gl-say-k">
        <span>The lead says · {lead.running ? "working now" : whenLabel(lead.runEndedAt ?? lead.activityAt ?? lead.updatedAt, now)}</span>
        <Chevron />
      </span>
      <span class="gl-say-t">{says}</span>
    </button>
  );
}

/** The goal's page under its header: what it needs, the lead's last words, its list, what happened, its threads, and a
 *  message to its lead. */
export function GoalBody({ renaming, onRenamed, ...p }: GoalPageProps & { renaming: boolean; onRenamed(): void }) {
  const { g, threads, now, commands } = p;
// the phone's buttons keep their touch size; the desktop's are small
  const { phone } = useFront();
  const goals = useGoals();
  const [busy, press] = usePress();
  const lead = threads[g.lead];
  const plan = finishPlan(g, threads);
  const line = goalLine(g, threads);
  const first = g.offer || g.finishedAt ? undefined : goalFirstNeed(g, threads);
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
  return (
    <div class={cx("gl", phone && "phone")}>
      <div class="gl-b">
        <header class="gh">
          <GoalTitle g={g} renaming={renaming} done={onRenamed} />
          <GoalBar g={g} />
          {/* One line of a fixed height, so what it says and offers changes in place. */}
          <div class="gh-s">
            <span class="gh-w" role="status">
              {[g.finishedAt ? `Finished ${whenLabel(g.finishedAt, now)}` : "", goalDoneText(g), g.finishedAt ? "" : line].filter(Boolean).join(" · ")}
            </span>
            {first && (
              <Button size={phone ? undefined : "sm"} title={first.title} onClick={() => goals.openThread(g, first.id)}>
                Open
              </Button>
            )}
            {g.finishedAt ? (
              <Button size={phone ? undefined : "sm"} loading={busy} onClick={() => press(() => goals.reopen(g))}>
                Reopen
              </Button>
            ) : (
              g.ready && (
                <>
                  {g.offer && (
                    <Button variant="ghost" size={phone ? undefined : "sm"} disabled={busy} title="Asked again only after something changed" onClick={() => press(() => goals.notYet(g))}>
                      Not yet
                    </Button>
                  )}
                  <Button variant="primary" size={phone ? undefined : "sm"} loading={busy} title={finishText(plan)} onClick={() => press(() => goals.finish(g))}>
                    Finish
                  </Button>
                </>
              )
            )}
          </div>
          <LeadWords g={g} lead={lead} now={now} />
        </header>
        <DoneWhen g={g} threads={threads} now={now} />
        <News {...p} />
        <GoalThreads g={g} threads={threads} />
        <GoalRules g={g} />
        <GoalActs g={g} threads={threads} now={now} />
      </div>
      {!composer ? (
        <p class="gl-n">The lead thread is not here, so the goal cannot be written to.</p>
      ) : (
        <div class="gl-c">
          <button type="button" class="gl-to" title="Open the lead thread" onClick={() => goals.openThread(g, g.lead)}>
            <span class="ell">
              To the lead, {lead.title || "Untitled"}
              {lead.settledAt && " · settled, a message brings it back"}
            </span>
            <span aria-hidden="true"><Chevron /></span>
          </button>
          {phone ? <PhoneComposer key={lead.id} {...composer} onStop={() => cmd("thread.interrupt", { via: "phone" })} /> : <Composer key={lead.id} {...composer} answer={null} onInterrupt={(via) => cmd("thread.interrupt", { via })} />}
        </div>
      )}
    </div>
  );
}

/** The desktop's pane. */
export function GoalPane(p: Omit<GoalPageProps, "phone"> & { onClose(): void }) {
  const [renaming, setRenaming] = useState(false);
  return (
    <section class="th glpane" aria-label="Goal">
      <header class="glh">
        <span class="glh-k ell">{goalKicker(p.g, p.threads, p.projects)}</span>
        <GoalMenu g={p.g} onRename={() => setRenaming(true)} />
        <button type="button" class="x" onClick={p.onClose} aria-label="Close the goal" title="Close the goal (Esc)">
          <CloseIcon />
        </button>
      </header>
      <GoalBody {...p} renaming={renaming} onRenamed={() => setRenaming(false)} />
    </section>
  );
}

/** The sheet (phone) or dialog (desktop) that makes a goal of a thread, or puts more threads in the goal it is in.
 *  Nothing is ticked for the owner: a thread that started another does not say they belong together. */
export function GoalPicker({ lead, threads, onDone }: { lead: Thread; threads: Record<string, Thread>; /** closed; `goal` is the page to open */ onDone(goal?: string): void }) {
// the phone's buttons keep their touch size; the desktop's are small
  const { phone } = useFront();
  const goals = useGoals();
  const at = goals.of.get(lead.id);
  const into = at && !at.finishedAt ? at : undefined;
  const [title, setTitle] = useState("");
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set());
  const [busy, press] = usePress();
  // As it was when the owner opened it: a thread that starts or finishes meanwhile moves no row under the pointer.
  const [{ related, project }] = useState(() => goalCandidates(into ? { ...lead, id: into.lead } : lead, threads, goals.of));
  const others = into ? [] : goals.goals.filter((g) => !g.finishedAt && g.hostId === lead.hostId).slice(0, 5);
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
          <Input value={title} aria-label="The goal's name" placeholder={`The goal's name (else “${lead.title || "Untitled"}”)`} onInput={(e) => setTitle((e.currentTarget as HTMLInputElement).value)} />
        </>
      )}
      <div class="gk-l">
        {!into && (
          <label class="gk-r">
            <input type="checkbox" checked disabled />
            <span class="gt-t">
              <b class="ell">{lead.title || "Untitled"}</b>
              <span class="ell">Leads the goal: you write to it, and it keeps the list</span>
            </span>
          </label>
        )}
        {rows("Started from it", related)}
        {rows("In the same project", project)}
        {!related.length && !project.length && <p class="gs-n">No other thread here is free to join.</p>}
      </div>
      <div class="gk-f">
        {into ? (
          <Button variant="primary" loading={busy} disabled={!ids.length || busy} onClick={() => press(async () => ((await goals.join(into, ids)) ? onDone() : undefined))}>
            {ids.length ? `Add ${ids.length === 1 ? "1 thread" : `${ids.length} threads`}` : "Add threads"}
          </Button>
        ) : (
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
            {ids.length ? `Make a goal of ${ids.length + 1} threads` : "Make it a goal"}
          </Button>
        )}
      </div>
      {others.length > 0 && (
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
      summary={`This thread has started ${n} others. Follow them as one goal?`}
      actions={
        <>
          <Button size={phone ? undefined : "sm"} variant="ghost" onClick={() => goals.noOffer(t.id)}>
            No
          </Button>
          <Button size={phone ? undefined : "sm"} onClick={() => goals.make(t.id)}>
            Make it a goal…
          </Button>
        </>
      }
    />
  );
}

/** Make a thread a goal, or add threads to its goal, in one overlay on both fronts. */
export function GoalOverlay({ lead, threads, onClose, onDone }: { lead: Thread; threads: Record<string, Thread>; onClose(): void; /** closed; `goal` is the page to open */ onDone(goal?: string): void }) {
  const { phone } = useFront();
  const at = useGoals().of.get(lead.id);
  const picker = <GoalPicker lead={lead} threads={threads} onDone={onDone} />;
  return (
    <Overlay title={at && !at.finishedAt ? "Add threads" : "Make it a goal"} sheetLabel="Goal" onClose={onClose} wide>
      {/* the desktop's dialog pads its body (db); the phone's sheet pads its own edges */}
      {phone ? picker : <div class="db">{picker}</div>}
    </Overlay>
  );
}
