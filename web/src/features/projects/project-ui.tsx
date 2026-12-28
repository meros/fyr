// Project identity in the UI (SPEC 0.5 V0.23): icons, tags and lists, and the thread directory that started-by
// labels and cross-thread messages read (V0.22). The picker, the editor, linking and quiet hours are their own modules.

import { type ComponentChildren } from "preact";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { LINE_ICONS } from "../../ui/lucide.ts";
import { projectIconUrl, enterAction, exactProject, colorVar, matchProjects, newRowLabel, projectName, projectOf, projectSubtitle, resolveIcon } from "./projects.ts";
import { rowProjectName } from "../inbox/rows.ts";
import { DirectoryContext, ThreadsContext, ThreadTitlesContext, useDirectory, type Directory } from "../thread/thread-context.ts";
import { ThreadText } from "../thread/thread-links-ui.tsx";
import { CheckIcon, Chevron } from "../../ui/Glyphs.tsx";
import { Button } from "../../ui/index.ts";
import { firstLine } from "../../ui/format.ts";

export { DirectoryContext, ThreadsContext, ThreadTitlesContext, useDirectory, type Directory };

export function ProjectIcon({ project, name, size = 16 }: { project?: Project; name: string; size?: number }) {
  const nm = project?.name ?? name;
  // V0.116: the image icon where there is one; the glyph when there is none or it does not load.
  const url = projectIconUrl(project, size);
  const [broken, setBroken] = useState<string | null>(null);
  if (url && broken !== url)
    return (
      <span class="pi img" style={{ width: `${size}px`, height: `${size}px` }} aria-hidden="true">
        <img src={url} alt="" width={size} height={size} decoding="async" draggable={false} onError={() => setBroken(url)} />
      </span>
    );
  const icon = resolveIcon(project?.icon, nm);
  const color = colorVar(project?.color, nm);
  const style = { "--pc": color, width: `${size}px`, height: `${size}px`, fontSize: `${Math.round(size * (icon.kind === "emoji" ? 0.78 : icon.value.length > 1 ? 0.46 : 0.58))}px` };
  if (icon.kind === "line")
    return (
      <span class="pi line" style={style} aria-hidden="true">
        <svg viewBox="0 0 24 24" width={Math.round(size * 0.72)} height={Math.round(size * 0.72)} fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" dangerouslySetInnerHTML={{ __html: LINE_ICONS[icon.value] }} />
      </span>
    );
  return (
    <span class={`pi ${icon.kind}`} style={style} aria-hidden="true">
      {icon.value}
    </span>
  );
}

/** V0.116: the mark beside a field the setup agent filled; the owner's change makes it theirs. V0.208: a host's too. */
export function SetBy({ of = "project" }: { of?: "project" | "host" }) {
  return (
    <em class="setby" title={`Set by the ${of} setup agent. Change it and it is yours.`}>
      Set by agent
    </em>
  );
}

/** Icon and name in the project colour. */
export function ProjectTag({ project, name, onClick, title }: { project?: Project; name: string; onClick?: (e: MouseEvent) => void; title?: string }) {
  const nm = project?.name ?? name;
  const body = (
    <>
      <ProjectIcon project={project} name={nm} size={14} />
      <span class="ptn">{nm}</span>
    </>
  );
  const style = { "--pc": colorVar(project?.color, nm) };
  return onClick ? (
    <button class="ptag" style={style} onClick={onClick} title={title ?? nm}>
      {body}
    </button>
  ) : (
    <span class="ptag" style={style} title={title ?? nm}>
      {body}
    </span>
  );
}

/** V0.135: a row's project, the icon alone before the title; the name is its tooltip. */
export function RowProject({ t, size }: { t: Pick<Thread, "project" | "projectId">; size: number }) {
  const dir = useDirectory();
  const p = projectOf(t, dir.projects);
  const nm = p?.name ?? projectName(t, dir.projects);
  return (
    <span class="rpi" title={nm} role="img" aria-label={nm}>
      <ProjectIcon project={p} name={nm} size={size} />
    </span>
  );
}

/** V0.135: the project's name on a row's second line, only when its icon is not an image and no filter is on. */
export function RowProjectName({ t, sep }: { t: Pick<Thread, "project" | "projectId">; sep: boolean }) {
  const dir = useDirectory();
  const nm = rowProjectName(projectOf(t, dir.projects), projectName(t, dir.projects), dir.projectFilter ?? null);
  if (!nm) return null;
  return (
    <>
      <span class="rpn" title={nm.endsWith("…") ? projectName(t, dir.projects) : undefined}>
        {nm}
      </span>
      {sep ? " · " : ""}
    </>
  );
}

/** "from <parent title>" (V0.22), linked to the parent. V0.135: in an inbox row (mark) only a quiet "↳"; many rows
 *  share one parent, so the title is the mark's tooltip and stays in full in the open thread's header. */
export function StartedBy({ parentId, link = true, mark = false }: { parentId?: string | null; link?: boolean; mark?: boolean }) {
  const dir = useDirectory();
  const titles = useContext(ThreadTitlesContext);
  if (!parentId) return null;
  const title = titles[parentId] || "another thread";
  const text = mark ? "↳" : `from ${title}`;
  const cls = `from${mark ? " mark" : ""}`;
  if (!link) return <span class={cls} title={mark ? `from ${title}` : undefined} aria-label={mark ? `from ${title}` : undefined}>{text}</span>;
  return (
    <button
      class={`${cls} link`}
      title={mark ? `from ${title}` : `Started by “${title}”`}
      aria-label={mark ? `from ${title}` : undefined}
      onClick={(e) => {
        e.stopPropagation();
        dir.openThread(parentId);
      }}
    >
      {text}
    </button>
  );
}

/** A message another thread's agent sent (V0.22): from that thread, not the user's bubble. V0.owner-words: one line with
 *  who wrote and how it starts, since it is said to the agent; a press shows all of it. */
export function FromThreadMessage({ fromId, text, children }: { fromId: string; text: string; children?: preact.ComponentChildren }) {
  const dir = useDirectory();
  const t = useContext(ThreadsContext)[fromId];
  const p = t ? projectOf(t, dir.projects) : undefined;
  const [open, setOpen] = useState(false);
  const who = t?.title || "Another thread";
  const start = firstLine(text);
  return (
    <div class={`fromthread${open ? " open" : ""}`}>
      <button type="button" class="fth" data-keys="self" aria-expanded={open} onClick={() => setOpen(!open)} title={open ? "Show one line" : "Show the whole message"}>
        {t && <ProjectIcon project={p} name={t.project} size={16} />}
        <span class="ell ftn">{who}</span>
        <span class="ftw">wrote</span>
        {!open && <span class="ell fts">{start}</span>}
        <Chevron open={open} />
      </button>
      {open && (
        <>
          <div class="ftb prose">
            <ThreadText text={text} host={t?.hostId} />
          </div>
          {t && (
            <button type="button" class="fto" onClick={() => dir.openThread(fromId)}>
              Open that thread
            </button>
          )}
        </>
      )}
      {children}
    </div>
  );
}

/** The picker's first row (V0.30): New project, named by the search text when nothing matches. */
interface NewRow {
  /** from a thread: "New project from this thread" */
  fromThread: boolean;
  /** what it starts with, one line */
  sub: string;
  onNew(query: string): void;
}

/** A searchable project list: the picker (Project…), the new-thread picker and the filter. Rows with an empty search:
 *  New project, the null row (No project, All projects), the projects in the owner's order, then any extra rows.
 *  V0.dialogs-review (2): under typed text the matches come first and New project “text” after them, so the first row
 *  is what Enter takes (projects.ts `enterAction`). `initialQuery` is the search's text when the list opens (the name
 *  typed in the New project step, after Back from it). */
export interface StackPickItem {
  id: string;
  name: string;
  sub: string;
  selected?: boolean;
}

export function ProjectList({
  projects,
  selectedId,
  selectedIds,
  multi,
  stacks,
  onPickStack,
  onPick,
  onToggle,
  onDone,
  allLabel,
  autoFocus,
  newRow,
  extra,
  initialQuery = "",
}: {
  projects: Project[];
  selectedId?: string | null;
  /** V0.workspace-ux: ordered selected project IDs in multi-select mode */
  selectedIds?: readonly string[];
  multi?: boolean;
  /** V0.workspace-stacks-ui: saved Stacks shown at the top of the Workspace Projects picker */
  stacks?: readonly StackPickItem[];
  onPickStack?(id: string): void;
  onPick(p: Project | null): void;
  onToggle?(p: Project): void;
  onDone?(): void;
  allLabel?: string;
  autoFocus?: boolean;
  newRow?: NewRow;
  extra?: ComponentChildren;
  initialQuery?: string;
}) {
  const [q, setQ] = useState(initialQuery);
  const ref = useRef<HTMLInputElement>(null);
  const box = useRef<HTMLDivElement>(null);
  /* eslint-disable react-hooks/exhaustive-deps -- focus on mount only */
  useEffect(() => {
    if (autoFocus) ref.current?.focus();
    // V0.dialogs-review (22): the picked project is in view when the list opens, not below its fold.
    // Only the list's own box scrolls for it (scrollIntoView would move the dialog or the sheet around it too).
    const on = box.current?.querySelector<HTMLElement>(".pli.on");
    const under = on && box.current ? on.getBoundingClientRect().bottom - box.current.getBoundingClientRect().bottom : 0;
    if (under > 0) box.current!.scrollTop += under;
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */
  const list = matchProjects(projects, q);
  const typed = !!q.trim();
  const needle = q.trim().toLowerCase();
  const matchedStacks = (stacks ?? []).filter((s) => !needle || s.name.toLowerCase().includes(needle) || s.sub.toLowerCase().includes(needle));
  // The row Enter takes is marked (⏎), so the owner sees which project a typed part of a name means.
  const act = enterAction(list, q, !!newRow);
  const takes = (p: Project) => !!act && "pick" in act && act.pick === p;
  const newItem = newRow && (
    <button class={`pli new${act && "create" in act ? " ent" : ""}`} role="option" aria-selected={false} onClick={() => newRow.onNew(q)}>
      <span class="pi all">+</span>
      <span class="plt">
        <span class="ell pln">{newRowLabel(q, !!exactProject(projects, q), newRow.fromThread)}</span>
        <span class="ell pls2">{newRow.sub}</span>
      </span>
      {act && "create" in act && <kbd class="plk">⏎</kbd>}
    </button>
  );
  // Keyboard: Enter in the search takes the first row under typed text (a match, else New project); arrows walk the
  // rows and back to the search.
  const options = () => [...(box.current?.querySelectorAll<HTMLElement>("button") ?? [])];
  const pickedSet = multi ? new Set(selectedIds ?? []) : null;
  const isSelected = (p: Project) => (pickedSet ? !!p.id && pickedSet.has(p.id) : !!selectedId && p.id === selectedId);
  const pickRow = (p: Project) => (multi && onToggle ? onToggle(p) : onPick(p));
  const onSearchKey = (e: KeyboardEvent) => {
    if (e.key === "Enter" && act) {
      e.preventDefault();
      if ("pick" in act) pickRow(act.pick);
      else newRow?.onNew(act.create);
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      options()[0]?.focus();
    }
  };
  const onListKey = (e: KeyboardEvent) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    const items = options();
    const i = items.indexOf(document.activeElement as HTMLElement) + (e.key === "ArrowDown" ? 1 : -1);
    if (i < 0) ref.current?.focus();
    else items[Math.min(i, items.length - 1)]?.focus();
  };
  return (
    <div class="plist">
      <input ref={ref} class="pq" type="search" placeholder={newRow ? "Search, or name a new project" : "Search projects"} value={q} onInput={(e) => setQ((e.target as HTMLInputElement).value)} onKeyDown={onSearchKey} aria-label="Search projects" autocapitalize="off" />
      <div class="pls" role="listbox" aria-multiselectable={multi || undefined} ref={box} onKeyDown={onListKey}>
        {matchedStacks.length > 0 && onPickStack && (
          <>
            <div class="pl-sec">Stacks</div>
            {matchedStacks.map((st) => (
              <button key={`stk:${st.id}`} type="button" class={`pli pli-stk${st.selected ? " on" : ""}`} role="option" aria-selected={!!st.selected} data-stack-pick={st.id} onClick={() => onPickStack(st.id)}>
                <span class="pi all" aria-hidden="true">
                  ⊞
                </span>
                <span class="plt">
                  <span class="ell pln">{st.name}</span>
                  <span class="ell pls2">{st.sub || "Saved stack"}</span>
                </span>
                {st.selected && (
                  <span class="plc">
                    <CheckIcon />
                  </span>
                )}
              </button>
            ))}
            {list.length > 0 && <div class="pl-sec">Projects</div>}
          </>
        )}
        {!typed && newItem}
        {allLabel && !q && !multi && (
          <button class={`pli none${!selectedId ? " on" : ""}`} role="option" aria-selected={!selectedId} onClick={() => onPick(null)}>
            <span class="pi all" />
            <span class="plt">
              <span class="ell pln">{allLabel}</span>
            </span>
            {!selectedId && <span class="plc"><CheckIcon /></span>}
          </button>
        )}
        {list.map((p) => {
          const on = isSelected(p);
          return (
            <button key={p.id ?? p.name} class={`pli${on ? " on" : ""}${takes(p) ? " ent" : ""}`} role="option" aria-selected={on} style={{ "--pc": colorVar(p.color, p.name) }} onClick={() => pickRow(p)}>
              <ProjectIcon project={p} name={p.name} size={28} />
              <span class="plt">
                <span class="ell pln">{p.name}</span>
                <span class="ell pls2">{projectSubtitle(p)}</span>
              </span>
              {/* the count says what it counts (a bare number beside a keyboard-driven list reads as a key) */}
              {takes(p) && !multi ? <kbd class="plk">⏎</kbd> : on ? <span class="plc"><CheckIcon /></span> : p.threads ? <span class="plc">{p.threads} {p.threads === 1 ? "thread" : "threads"}</span> : null}
            </button>
          );
        })}
        {typed && newItem}
        {!list.length && !newRow && <div class="plempty">No project matches “{q}”.</div>}
        {extra}
      </div>
      {multi && onDone && (
        <div class="pl-foot">
          <span class="pl-foot-n">{pickedSet!.size ? `${pickedSet!.size} selected` : "None selected"}</span>
          <Button variant="primary" size="sm" onClick={onDone}>
            Done
          </Button>
        </div>
      )}
    </div>
  );
}







