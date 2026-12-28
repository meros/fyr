// The Projects settings page (split from settings-ui.tsx).

import type { PageView, PageUi, ProjectsView, SettingsProps } from "./settings-types.ts";
export type { ProjectsView };
import { Fragment } from "preact";
import { colorVar, projectSearchLine, projectSubtitle, searchProjects, settingsProjects } from "../features/projects/projects.ts";
import { quietNote } from "../features/snooze-quiet/quiet.ts";
import { ProjectIcon } from "../features/projects/project-ui.tsx";
import { Empty, Group, Row, useSet } from "./settings-rows.tsx";
import { bySetting, groupMembers, groupMembersWord, groupPolicySummary, membersLine, scopeParts, sourceWords, VIEW_KEYS, type ViewKey } from "../features/projects/project-groups.ts";
import { activeTabId, type HostTabItem } from "../features/hosts/host-tabs.ts";
import { stackSummary } from "../features/projects/stacks.ts";
import { storedGet, storedSet } from "../state/prefs.ts";
import { Grip, MoveControls, ReorderButton, useReorder } from "../features/inbox/reorder-ui.tsx";
import { archivedProjects, isArchived } from "../features/inbox/archived.ts";
import { type AllSettings } from "./settings-load.ts";
import { HostParts } from "./settings-providers.tsx";
import { AutoMergeGroup } from "./settings-automerge.tsx";
import { Button, Badge, cx } from "../ui/index.ts";
import { playbookHasBroken, playbookWaiting, playbookWaitingWords } from "../features/projects/playbook.ts";
import { useFront } from "../app/front.ts";
import { Chevron } from "../ui/Glyphs.tsx";

// ---- Projects ----

const VIEW_KEY = "fyr.projectsView";
export function readProjectsView(): ProjectsView {
  const v = storedGet(VIEW_KEY);
  return v && VIEW_KEYS.some((k) => k.key === v) ? (v as ViewKey) : "order";
}
export function storeProjectsView(v: ProjectsView) {
  storedSet(VIEW_KEY, v === "order" ? null : v);
}

/** V0.settings-ia: the number at the right of a project's row has its noun ("12 threads"); a bare number said nothing. */
const threadsWord = (n: number | undefined) => `${n ?? 0} ${n === 1 ? "thread" : "threads"}`;

/** V0.project-archive: the page lists the active projects; the archived ones follow under "Archived projects". */
function activeProjects(projects: SettingsProps["projects"]) {
  return settingsProjects(projects).filter((x) => !isArchived(x));
}

export function projectsPage(p: SettingsProps, ui: PageUi, s?: AllSettings): Omit<PageView, "title"> {
  return {
    end: <NewProjectButton ui={ui} n={activeProjects(p.projects).length} onNew={() => p.go({ page: "projects", sub: "new" })} />,
    body: <ProjectsPage p={p} ui={ui} s={s} />,
  };
}

/** V0.settings-ia: New project opens the sub-page projects/new (settings-ui.tsx), as Add provider does. */
function NewProjectButton({ ui, n, onNew }: { ui: PageUi; n: number; onNew(): void }) {
  const env = useSet();
  const { phone } = useFront();
  // The phone reorders in a mode (reorder-ui.tsx says why). The desktop drags the grip, so it has no button.
  if (phone && ui.reordering) return <ReorderButton on set={ui.setReordering} />;
  const ordered = ui.projView === "order";
  return (
    <>
      {phone && ordered && n > 1 && !ui.q.trim() && !env.readOnly && <ReorderButton on={false} set={ui.setReordering} />}
      <Button variant={ui.empty ? "primary" : "default"} class={cx("btn addp", ui.empty && "p")} disabled={env.readOnly} data-sub="new" onClick={onNew}>
        New project
      </Button>
    </>
  );
}

function ProjectsPage({ p, ui, s }: { p: SettingsProps; ui: PageUi; s?: AllSettings }) {
  const { q, setQ } = ui;
  const env = useSet();
  const { phone } = useFront();
  const all = activeProjects(p.projects);
  const archived = archivedProjects(p.projects);
  const allSaved = settingsProjects(p.projects);
  const groups = p.projectGroups ?? [];
  const stacks = p.stacks ?? [];
  const liveSlots = p.liveSlots ?? [];
  const addressableHosts = (p.hosts ?? []).filter((h) => !!h.id);
  const stackHostTabs: HostTabItem[] = addressableHosts.map((h) => ({ id: h.name, name: h.name, label: h.name, offline: !h.online }));
  const stackHostName = addressableHosts.length > 1 ? activeTabId(stackHostTabs, ui.hostPick) : addressableHosts[0]?.name;
  const stackHost = addressableHosts.find((h) => h.name === stackHostName) ?? addressableHosts[0];
  const visibleStacks = stackHost?.id ? stacks.filter((st) => st.hostId === stackHost.id) : stacks;
  const list = searchProjects(all, q);
  const ro = useReorder(
    all.map((x) => x.id!),
    async (next) => {
      // V0.project-archive: the archived keep their place after the active ones.
      const e = await p.projectActions.order([...next, ...archived.map((x) => x.id!)]);
      if (!e) env.saved();
      return e;
    },
  );
  const ids = ro.ids;
  const view = ui.projView;
  const mode = phone && ui.reordering && ids.length > 1 && view === "order";
  const grips = !phone && !q.trim() && ids.length > 1 && !env.readOnly && view === "order"; // while the search has text, reorder is off
  const multiHost = (p.hosts?.length ?? 0) > 1;
  // V0.multi-project-scope: what applies to the project comes first (its group, its host or hosts, how many settings
  // differ from its group), so a narrow row cuts the folder, not those. A linked project has a folder per host.
  const subtitleWithGroup = (x: SettingsProps["projects"][number]) => [...scopeParts(x, groups, multiHost), ...(x.members ? [] : [projectSubtitle(x)])].join(" · ");
  return (
    <>
      {!mode && (
        <Group
          title="Groups"
          label="Groups"
          class="pgcard"
          end={
            <Button
              size="sm"
              class="btn sm"
              disabled={env.readOnly}
              data-sub="group/new"
              onClick={() => p.go({ page: "projects", sub: "group/new" })}
            >
              New group
            </Button>
          }
        >
          {groups.length === 0 ? (
            <Row desc="Share quiet hours, priority, approvals and providers across projects." />
          ) : (
            groups.map((g) => {
              const count = groupMembers(g.id, allSaved).length;
              return (
                <Row
                  key={g.id}
                  class="pgrow"
                  onClick={() => p.go({ page: "projects", sub: `group/${g.id}` })}
                  data={{ sub: `group/${g.id}` }}
                  title={g.name}
                  ell
                  desc={
                    <>
                      <span class="pgsum">{groupPolicySummary(g)}</span>
                      <span class="pgmem">{membersLine(groupMembers(g.id, all))}</span>
                    </>
                  }
                  end={
                    <>
                      <span class="pgcnt">{groupMembersWord(count)}</span>
                      <span class="chev" aria-hidden="true"><Chevron /></span>
                    </>
                  }
                />
              );
            })
          )}
        </Group>
      )}
      {!mode && (
        <Group
          title="Stacks"
          label="Stacks"
          class="stkcard"
          end={
            <span class="stk-head-end">
              {addressableHosts.length > 1 && stackHost && (
                <select
                  class="stk-host-sel"
                  aria-label="Stacks host"
                  value={stackHost.name}
                  onChange={(e) => ui.setHostPick((e.target as HTMLSelectElement).value)}
                >
                  {addressableHosts.map((h) => (
                    <option key={h.id} value={h.name}>
                      {h.online ? h.name : `${h.name} (offline)`}
                    </option>
                  ))}
                </select>
              )}
              <Button
                size="sm"
                class="btn sm"
                disabled={env.readOnly || (!!stackHost && !stackHost.online)}
                data-sub="stack/new"
                onClick={() => p.go({ page: "projects", sub: "stack/new", ...(stackHost && addressableHosts.length > 1 ? { host: stackHost.name } : {}) })}
              >
                + New stack
              </Button>
            </span>
          }
        >
          {visibleStacks.length === 0 ? (
            <Row desc="Combine projects you build and ship together, with optional Try and Rollback commands." />
          ) : (
            visibleStacks.map((st) => {
              const live = liveSlots.find((l) => l.stackId === st.id);
              return (
                <Row
                  key={st.id}
                  class="stkrow"
                  onClick={() => p.go({ page: "projects", sub: `stack/${st.id}` })}
                  data={{ sub: `stack/${st.id}` }}
                  title={st.name}
                  ell
                  desc={stackSummary(st, p.projects, live)}
                  end={
                    <>
                      {live && <Badge tone="ok">Live</Badge>}
                      <span class="chev" aria-hidden="true"><Chevron /></span>
                    </>
                  }
                />
              );
            })
          )}
        </Group>
      )}
      {
        <section class="sg" aria-label="Projects">
          {(all.length > 1 || view !== "order") && !mode && (
            <label class="pview">
              <span>Show</span>
              <select aria-label="Show projects" value={view} onChange={(e) => ui.setProjView((e.target as HTMLSelectElement).value as ProjectsView)}>
                <option value="order">In your order</option>
                {VIEW_KEYS.map((k) => (
                  <option key={k.key} value={k.key}>
                    By {k.label.toLowerCase()}
                  </option>
                ))}
              </select>
            </label>
          )}
          {all.length >= 9 && !mode && <input class="pq" type="search" placeholder={`Search ${all.length} projects`} aria-label="Search projects" value={q} onInput={(e) => setQ((e.target as HTMLInputElement).value)} />}
          {ro.err && (
            <div class="seterr" role="alert">
              {ro.err}
            </div>
          )}
          {all.length === 0 ? (
            <div class="sg-c">
              <Empty title="No projects yet" text="A project gathers the threads of one folder. Fyr makes one when you start a thread in a new folder." />
            </div>
          ) : view !== "order" ? (
            <BySettingList p={p} list={list} groups={groups} view={view} q={q} />
          ) : (
            <div class="pls setpl">
              {ro.sort(list, (x) => x.id!).map((x) => {
                const quiet = quietNote(x, p.now);
                const i = ids.indexOf(x.id!);
                const body = (
                  <>
                    <ProjectIcon project={x} name={x.name} size={28} />
                    <span class="plt">
                      <span class="ell pln">{x.name}</span>
                      <span class="ell pls2">
                        {quiet ? `${quiet} · ` : ""}
                        {subtitleWithGroup(x)}
                      </span>
                    </span>
                  </>
                );
                const style = { "--pc": colorVar(x.color, x.name) };
                const r = ro.row(i);
                if (mode)
                  return (
                    <div key={x.id} class={`pli mvrow ${r.class}`} ref={r.ref} data-sub={x.id} style={style}>
                      {body}
                      <MoveControls ro={ro} i={i} name={x.name} />
                    </div>
                  );
                const go = () => p.go({ page: "projects", sub: x.id! });
                const pbWaits = playbookWaiting(x);
                const pbTitle = pbWaits > 0 ? playbookWaitingWords(x) : undefined;
                const open = (
                  <button type="button" data-sub={x.id} class={grips ? "plb" : "pli"} style={grips ? undefined : style} onClick={go}>
                    {body}
                    <span class="ple">
                      {pbWaits > 0 && (
                        <Badge tone={playbookHasBroken(x) ? "err" : "beam"} class="plpb" title={pbTitle}>
                          {pbWaits} playbook
                        </Badge>
                      )}
                      <span class="plc" title={`${x.threads ?? 0} threads`}>
                        {threadsWord(x.threads)}
                      </span>
                    </span>
                  </button>
                );
                if (!grips) return <Fragment key={x.id}>{open}</Fragment>;
                return (
                  // The whole row opens the project, as without a grip; the grip only moves it. The button opens it from the
                  // keyboard too (V0.composer-focus-reach (3)); the row's own padding around it opens it for the pointer.
                  <div key={x.id} class={`pli g ${r.class}`} ref={r.ref} style={style} onClick={(e) => e.target === e.currentTarget && go()}>
                    <Grip {...ro.grip(i, x.name)} />
                    {open}
                  </div>
                );
              })}
              {!list.length && <div class="plempty">No project matches “{q}”.</div>}
            </div>
          )}
          {q.trim() ? <div class="sg-f">{projectSearchLine(list.length, all.length)}</div> : all.length > 1 && view === "order" && <div class="sg-f">This order is used in New thread, the project chips and every list of projects, on all your devices.</div>}
        </section>
      }
      {!mode && archived.length > 0 && <ArchivedList p={p} list={archived} subtitleOf={subtitleWithGroup} />}
      {!mode && s && s.all.length > 0 && p.api.autoMerge && (
        <HostParts
          s={s}
          now={p.now}
          picked={ui.hostPick}
          onPick={ui.setHostPick}
          part={(d) => (
            <AutoMergeGroup
              hostName={d.host.name}
              label={d.host.label}
              repos={d.repos}
              reposErr={d.reposErr}
              loadRepos={d.loadRepos}
              runRepo={d.runRepo}
            />
          )}
        />
      )}
    </>
  );
}


/** V0.multi-project-scope: the By setting view. The projects under each value of the setting, in the order of the
 *  control on a project's page; each row says where its value comes from. The value headers and the rows are siblings
 *  in one keyed list, so a value pushed by a host moves a row's node to its new place rather than making a new one:
 *  a row the owner has focused keeps the focus (never interrupt). No grips: this view has no order to change. */
function BySettingList({ p, list, groups, view, q }: { p: SettingsProps; list: SettingsProps["projects"]; groups: NonNullable<SettingsProps["projectGroups"]>; view: ViewKey; q: string }) {
  const buckets = bySetting(list, groups, view, { profilesByHost: p.profilesByHost, groupProvidersByHost: p.groupProvidersByHost });
  return (
    <div class="pls setpl pbys" data-view={view}>
      {buckets.flatMap((b) => [
        <div key={`h:${b.value}`} class="pbh" role="heading" aria-level={3}>
          <span class="pbh-t">{b.label}</span>
          <span class="pbh-n">{groupMembersWord(b.rows.length)}</span>
        </div>,
        ...b.rows.map(({ project: x, v }) => {
          const pbWaits = playbookWaiting(x);
          return (
            <button key={x.id} type="button" data-sub={x.id} class="pli" style={{ "--pc": colorVar(x.color, x.name) }} onClick={() => p.go({ page: "projects", sub: x.id! })}>
              <ProjectIcon project={x} name={x.name} size={28} />
              <span class="plt">
                <span class="ell pln">{x.name}</span>
                <span class={`ell pls2 psrc-${v.source}`}>{v.note ?? (v.source === "alone" ? "No group" : capWord(sourceWords(v)))}</span>
              </span>
              {pbWaits > 0 && (
                <Badge tone={playbookHasBroken(x) ? "err" : "beam"} class="plpb" title={playbookWaitingWords(x)}>
                  {pbWaits} playbook
                </Badge>
              )}
            </button>
          );
        }),
      ])}
      {!list.length && <div class="plempty">No project matches “{q}”.</div>}
    </div>
  );
}

const capWord = (s: string) => (s ? s[0].toUpperCase() + s.slice(1) : s);

/** V0.project-archive: the archived projects, the same on both fronts; a row opens the project's page, which has
 *  Unarchive and the project's threads. */
function ArchivedList({ p, list, subtitleOf }: { p: SettingsProps; list: SettingsProps["projects"]; subtitleOf(x: SettingsProps["projects"][number]): string }) {
  return (
    <section class="sg parchl" aria-label="Archived projects">
      <div class="sg-h">
        <span class="sg-t">Archived projects</span>
      </div>
      <div class="pls setpl">
        {list.map((x) => (
          <button key={x.id} type="button" data-sub={x.id} class="pli" style={{ "--pc": colorVar(x.color, x.name) }} onClick={() => p.go({ page: "projects", sub: x.id! })}>
            <ProjectIcon project={x} name={x.name} size={28} />
            <span class="plt">
              <span class="ell pln">{x.name}</span>
              <span class="ell pls2">{subtitleOf(x)}</span>
            </span>
            <span class="plc" title={`${x.threads ?? 0} threads`}>
              {threadsWord(x.threads)}
            </span>
          </button>
        ))}
      </div>
      <div class="sg-f">Their threads are out of the inbox and the pickers until a new message brings one back.</div>
    </section>
  );
}
