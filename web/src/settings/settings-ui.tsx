// SPEC V0.119 (amends V0.50), V0.125, V0.settings-ia, Decision 0049 (Pillar 5): Settings is six pages behind one nav,
// in two groups. Only on this device: This device (Notifications, Appearance, Show tool details, hidden hosts/projects,
// front connection info). On your hosts: Sign-in, Hosts (list + hosts/add + 4-tab host detail view), Providers (with
// unified Fyr's own calls), Projects (groups, projects, repo Auto-merge, 4-tab ProjectEditor), Usage. Every change
// saves at once. The same pages on desktop (main pane) and phone (screens).

import { HostEnv, ProviderBadge, ProviderPage, HostParts, ProvidersPage } from "./settings-providers.tsx";
import { AddProvider } from "./settings-provider-add.tsx";
import { AddHostButton, HostPill, HostPage, HostsPage, HostsReorderButton } from "./settings-hosts.tsx";
import { projectsPage } from "./settings-projects.tsx";
import { GroupPage, NewGroupPage } from "./settings-group.tsx";
import { NewStackPage, StackPage, type StackActions } from "./settings-stack.tsx";
import { findGroup, groupMembers } from "../features/projects/project-groups.ts";
import { type HostTabItem } from "../features/hosts/host-tabs.ts";
import { HostTabs } from "../features/hosts/host-tabs-ui.tsx";
import { createContext } from "preact";
import { useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { Boundary } from "../app/boundary.tsx";
import { subKey, type Drafts, type PageUi, type PageView, type ProjectsView, type SettingsDevice, type SettingsProps } from "./settings-types.ts";
export { subKey, type PageUi, type PageView, type ProjectsView, type SettingsDevice, type SettingsProps };
import { howIn, type HostInfo } from "../features/hosts/hosts.ts";
import type { HostId } from "../state/hostid.ts";
import { resolveRef } from "../state/store.ts";
import { readOnlyNote } from "../features/hosts/host-settings.ts";
import type { Project, ProviderPolicy } from "../state/types/project.ts";
import { findProject, projectRecords, recordOf, settingsProjects } from "../features/projects/projects.ts";
import { FINISHED_DESC, QUOTA_RESET_DESC, pushRow } from "../pwa/push.ts";
import { isNativePush, openNativeNotificationSettings, quickKey, quickKeyDesc, type QuickKey } from "../pwa/pwa.ts";
import { onToolDetails, setToolDetails, toolDetails } from "../state/prefs.ts";
import { readProjectsView, storeProjectsView } from "./settings-projects.tsx";
import { DevicesPage, useAuthState } from "../features/hosts/devices-ui.tsx";
import { NewProjectStep } from "../features/projects/project-picker.tsx";
import { hiddenCount, hostIsHidden, lastShownHost, projectIsHidden, setHostShown, setProjectShown } from "../state/hidden.ts";
import { PeersPanel, usePeerState } from "../features/hosts/peers-ui.tsx";
import { configNote } from "../features/hosts/peers.ts";
import { devicesNeed, devicesSummary } from "../features/hosts/devices.ts";
import { NAV_GROUPS, deviceSummary, hostsSummary, projectsSummary, providersSummary, type PageId, type PageRef } from "./settings-nav.ts";
import { playbookWaitingTotal } from "../features/projects/playbook.ts";
import { Empty, Group, LoadError, Row, SavedMark, Seg, SetContext, Skeleton, Switch, useSaved, useSet } from "./settings-rows.tsx";
import { ProjectPageEditor, shownHereFor } from "../features/projects/project-editor.tsx";
export { shownHereFor };
import { type AllSettings, useSettingsData } from "./settings-load.ts";
import { countsFrom, noteSetup, publishCounts, settingsOpened, setupAge, useKnown } from "./settings-count.ts";
import { EMPTY_FORM } from "../features/providers/providers.ts";
import { accountOf } from "../features/providers/linked.ts";
import { hostWords, providerAccounts, providerCount } from "../features/providers/provider-links.ts";
import { AccountHosts, LinkedProviders, LinkProvider } from "./settings-provider-link.tsx";
import { UsagePage } from "./settings-usage.tsx";
import { ThemePicker } from "../ui/ThemePicker.tsx";
import { Button, CodeWell, cx } from "../ui/index.ts";
import { useFront } from "../app/front.ts";
import { Chevron } from "../ui/Glyphs.tsx";


const OFFLINE = () => `No connection to Fyr. Settings show what was last read and cannot be changed until it is back.`;

/** App-scoped storage for half-filled Settings forms so they survive phone screen switches without module globals. */
export const SettingsDraftsContext = createContext<Drafts | null>(null);

// ---- the shell ----

export function Settings(p: SettingsProps) {
  const { phone } = useFront();
  const sv = useSaved();
  const data = useSettingsData(p, sv.mark);
  const peers = usePeerState(p.api, p.at?.page === "hosts"); // V0.159: the installs panel of Hosts
  // V0.157: Sign-in, read by the page and by the nav's line: once when Settings opens, and every 5 s on its own page
  const auth = useAuthState(p.api, p.at?.page === "devices");
  // V0.settings-ia: the setup report of every host that can be asked (the nav's line and badge count them all). Each
  // read runs the checks live on the host, so Settings reads a host only on the nav or Setup page,
  // and not at all when its report is younger than a minute; after that the Setup page keeps the
  // report current (it notes each of its own reads, so a step fixed there leaves the badge and the gear at once).
  const known = useKnown(p.api);
  const setupReps = known.setup;
  const setupIds = (p.hosts ?? []).flatMap((h) => (h.online && h.id ? [h.id] : []));
  const needsSetup = !p.at || p.at.page === "hosts";
  /* eslint-disable react-hooks/exhaustive-deps -- reads when the Setup/nav page is open and the set of online hosts changes (its joined ids) */
  useEffect(() => {
    if (!needsSetup) return;
    const read = p.api.setup?.bind(p.api);
    if (!read) return;
    for (const id of setupIds) if (setupAge(p.api, id) > 60_000) void read(id).then((r) => r.ok && noteSetup(p.api, id, r.data));
  }, [p.api, needsSetup, setupIds.join(" ")]);
  /* eslint-enable react-hooks/exhaustive-deps */
  // V0.settings-ia: a form that is half filled (New project, Add provider) keeps what was typed while Settings stays
  // open: Esc and Back leave the form, and coming back finds the text (as New thread keeps its nested step). Cancel,
  // and adding, empty it; so does closing Settings. A pasted API key is never kept: it is a secret, and the draft
  // outlives the form. Provided via SettingsDraftsContext by the app shell (with a local ref fallback) so it survives
  // phone screen switches without a module-global singleton.
  const ctxDrafts = useContext(SettingsDraftsContext);
  const localDrafts = useRef<Drafts>({});
  const drafts = { current: ctxDrafts ?? localDrafts.current };
  // While Settings is open it publishes the count its pages show; when it closes the entry points read again, and the
  // half-filled forms are dropped (the desktop's dialog closed; the phone left Settings from its first screen).
  const atNow = useRef(p.at);
  atNow.current = p.at;
  const draftsStore = drafts.current;
  /* eslint-disable react-hooks/exhaustive-deps -- once per mount; the front does not change while it is mounted */
  useEffect(() => {
    const closed = settingsOpened(p.api);
    return () => {
      closed();
      if (!phone || atNow.current === null) for (const k of Object.keys(draftsStore) as (keyof Drafts)[]) delete draftsStore[k];
    };
  }, [p.api, draftsStore]);
  /* eslint-enable react-hooks/exhaustive-deps */
  const env = useMemo(() => ({ readOnly: !!p.offline, saved: sv.mark }), [p.offline, sv.mark]);
  // V0.127: the nav's lines count every host; an offline host Fyr has never read is left out.
  // A host with no install id (older than V0.124) cannot be addressed (decision 0031): nothing is read from it.
  const read = data.all.filter((d) => (d.host.online || d.providers !== null) && !d.host.noId);
  const provs = read.some((d) => d.providers === null) ? null : read.flatMap((d) => d.providers!);
  const blocked = data.all.reduce((n, d) => n + (d.sa?.jobs.filter((j) => j.error).length ?? 0), 0);
  // V0.settings-ia: the one count. The nav's badges, the host tabs on Providers, a host's page and Setup, and (through
  // publishCounts) the desktop's gear and the phone's More row all show these numbers.
  const projectsWaiting = playbookWaitingTotal(p.projects, p.hosts);
  const counts = countsFrom(
    p.hosts,
    data.all.map((d) => ({ host: d.host, providers: d.providers, blocked: d.sa?.jobs.filter((j) => j.error).length ?? 0, view: d.updates })),
    setupReps,
    devicesNeed(auth.s),
    !!p.offline,
    projectsWaiting,
  );
  const countsKey = JSON.stringify(counts);
  // Published once every host's providers are read or their read has failed (a failed read counts nothing, at the
  // door too); before that the number would shrink while the page loads.
  const settled = read.every((d) => d.providers !== null || !!d.provErr);
  /* eslint-disable react-hooks/exhaustive-deps -- publishes when the numbers change (their JSON), once the providers are read */
  useEffect(() => {
    if (settled) publishCounts(p.api, counts);
  }, [p.api, countsKey, settled]);
  /* eslint-enable react-hooks/exhaustive-deps */
  // A link from before V0.settings-ia that names a section and no host ("automation/leftovers") gets its host once the
  // list is known, so the URL, Esc and the crumb treat the page as the host's page it shows.
  const shownFirst = (p.hosts ?? []).at(0); // the page such a link shows (pageView does the same); no call is sent to it by this
  /* eslint-disable react-hooks/exhaustive-deps -- once per such link, when the first host is known */
  useEffect(() => {
    if (p.at?.page === "hosts" && !p.at.sub && p.at.focus && shownFirst) (p.replace ?? p.go)({ page: "hosts", sub: shownFirst.name, focus: p.at.focus });
  }, [p.at?.page, p.at?.sub, p.at?.focus, shownFirst?.name]);
  /* eslint-enable react-hooks/exhaustive-deps */
  const accounts = providerAccounts(read);
  const summaries: Record<PageId, string> = {
    device: deviceSummary(p.device.push, p.device.theme, hiddenCount(p.device.hidden)),
    devices: devicesSummary(auth.s),
    hosts: hostsSummary(p.hosts, counts.pages.hosts),
    providers: providersSummary(provs, blocked, read.some((d) => d.providers === null && !!d.provErr), providerCount(provs?.length ?? 0, accounts)),
    projects: projectsSummary(settingsProjects(p.projects).length, counts.pages.projects),
    usage: "Quotas, tokens and pace", // V0.usage-page, V0.usage-quota: read only when the page opens
  };
  const badges: Partial<Record<PageId, number>> = counts.pages;
  const [q, setQ] = useState("");
  const [reordering, setReordering] = useState(false);
  const [projView, setProjViewState] = useState<ProjectsView>(readProjectsView);
  const setProjView = (v: ProjectsView) => {
    setProjViewState(v);
    storeProjectsView(v);
    if (v !== "order") setReordering(false); // V0.multi-project-scope: the By setting view has no order to change
  };
  useEffect(() => (setReordering(false), setQ("")), [p.at?.page]);
  // V0.host-tabs: remember the picked host across Providers, Automation, Setup and Hosts so switching Settings pages
  // keeps working on the same host, and returning from a provider sub-page stays on its host tab.
  const [hostPick, setHostPick] = useState<string | null>(() => p.at?.host ?? (p.at?.page === "hosts" ? (p.at.sub ?? null) : null));
  useEffect(() => {
    if (p.at?.host) setHostPick(p.at.host);
    else if (p.at?.page === "hosts" && p.at.sub) setHostPick(p.at.sub);
  }, [p.at?.page, p.at?.host, p.at?.sub]);
  const ui: PageUi = { empty: settingsProjects(p.projects).length === 0, q, setQ, reordering, setReordering, projView, setProjView, hostPick, setHostPick, counts, setupReps, drafts: drafts.current };
  const view = p.at ? pageView(p.at, p, data, ui, auth, peers) : null;
  // No connection: nothing a host holds can be changed. This device's own page is kept in the browser, so it stays
  // usable and shows no banner (V0.settings-ia).
  const offBan = !!p.offline && p.at?.page !== "device";

  // Opening a page moves focus to its heading; coming back from a sub-page focuses the row it came from.
  const pane = useRef<HTMLDivElement>(null);
  const prev = useRef<PageRef | null>(p.at);
  const byKeys = useRef<PageId | null>(null);
  // V0.settings-calm: on open the focus starts on the page's heading, which draws no ring (base.css), so the nav shows
  // one active item: the page's. Without this the dialog's trap focused the first nav item (This device) whatever page
  // was open. This effect runs before the trap's (useLayoutEffect runs on commit, before useFocusTrap's useEffect), and
  // the trap leaves a focus that is already inside the panel. The phone has no heading in the page (the header carries
  // the title).
  /* eslint-disable react-hooks/exhaustive-deps -- once, when Settings opens; the front does not change while it is open */
  useLayoutEffect(() => {
    if (!phone) pane.current?.querySelector<HTMLElement>(".stp-h h2")?.focus({ preventScroll: true });
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */
  // V0.settings-focus-sync: focus moves on commit, never from a deferred rAF that can fire after a later ↓/↑ in the nav
  // and steal the focus onto the new page's heading. `byKeys` names the page picked from the keyboard so a stale flag
  // cannot apply to another page.
  /* eslint-disable react-hooks/exhaustive-deps -- moves the focus only when the page, sub-page or host changes; p.at and the front are read at that moment */
  useLayoutEffect(() => {
    const was = prev.current;
    prev.current = p.at;
    const keys = byKeys.current;
    byKeys.current = null;
    if (!p.at || (was && was.page === p.at.page && was.sub === p.at.sub && was.host === p.at.host)) return;
    if (pane.current && (was?.page !== p.at.page || was?.host !== p.at.host || p.at.sub)) pane.current.scrollTop = 0;
    if (keys === p.at.page && !p.at.sub) return;
    const el = pane.current ?? document;
    if (was?.sub && was.page === p.at.page && !p.at.sub) {
      const row = el.querySelector<HTMLElement>(`[data-sub="${CSS.escape(subKey(was))}"]`);
      if (row) return row.focus();
    }
    if (!phone) el.querySelector<HTMLElement>(".stp-h h2")?.focus();
  }, [p.at?.page, p.at?.sub, p.at?.host]);
  /* eslint-enable react-hooks/exhaustive-deps */

  const nav = (
    <SettingsNav
      active={p.at?.page ?? null}
      summaries={summaries}
      badges={badges}
      onPick={(id, keys) => {
        byKeys.current = keys ? id : null;
        p.go({ page: id });
      }}
    />
  );

  if (phone) {
    // Phone: the nav is the Settings screen and a page is the next screen (no room for two columns). The header
    // carries the title and Back, so the Saved mark sits at its right.
    return (
      <SetContext.Provider value={env}>
        {p.header?.(view ? view.title : "Settings", view ? <SavedMark shown={sv.shown} /> : undefined)}
        {offBan && <div class="m-ban">{OFFLINE()}</div>}
        <div class="m-nbody" ref={pane}>
          <div class={`set phone${offBan ? " ro" : ""}`}>
            {view ? (
              <div class="stp" data-page={pageKey(p.at!)}>
                {view.end && <div class="sbar">{view.end}</div>}
                {view.lede && <p class="stp-lede">{view.lede}</p>}
                <Boundary name="This page" resetKey={pageKey(p.at!)}>
                  {view.body}
                </Boundary>
              </div>
            ) : (
              nav
            )}
          </div>
        </div>
      </SetContext.Provider>
    );
  }
  const v = view ?? pageView({ page: "providers" }, p, data, ui, auth, peers);
  const at = p.at ?? { page: "providers" };
  return (
    <SetContext.Provider value={env}>
      <div class={`set stx${offBan ? " ro" : ""}`}>
        {nav}
        <div class="stp" ref={pane} data-page={pageKey(at)}>
          {offBan && <div class="m-ban d">{OFFLINE()}</div>}
          <div class="stp-h">
            {v.parent && (
              <>
                <button type="button" class="crumb" onClick={() => p.go({ page: at.page })}>
                  <Chevron back /> {v.parent}
                </button>
                <span class="sep">/</span>
              </>
            )}
            <h2 tabIndex={-1} class={at.sub ? "wrap" : ""}>
              {v.title}
            </h2>
            <span class="end">
              <SavedMark shown={sv.shown} />
              {v.end}
            </span>
          </div>
          {v.lede && <p class="stp-lede">{v.lede}</p>}
          {/* V0.24: a page that fails to render shows the crash card in the pane; the nav and Close keep working */}
          <Boundary name="This page" resetKey={pageKey(at)}>
            {v.body}
          </Boundary>
        </div>
      </div>
    </SetContext.Provider>
  );
}

const pageKey = (r: PageRef) => (r.sub ? `${r.page}/${subKey(r)}` : r.page);

/** The eight pages in their two captioned groups (V0.settings-ia): a title and a line of state each, and the amber
 *  count on a page that holds something that waits for the owner (settingsCounts). Desktop: the dialog's left column;
 *  ↑ and ↓ move between pages and the page follows the focus. Phone: the Settings screen; the chevron shows there
 *  only, because there the row leaves the screen. */
function SettingsNav({ active, summaries, badges, onPick }: { active: PageId | null; summaries: Record<PageId, string>; badges: Partial<Record<PageId, number>>; onPick(id: PageId, keys?: boolean): void }) {
  const { phone } = useFront();
  const ref = useRef<HTMLElement>(null);
  const onKey = (e: KeyboardEvent) => {
    if (phone || (e.key !== "ArrowDown" && e.key !== "ArrowUp" && e.key !== "Home" && e.key !== "End")) return;
    const items = [...(ref.current?.querySelectorAll<HTMLButtonElement>(".stn-i") ?? [])];
    const i = items.indexOf(document.activeElement as HTMLButtonElement);
    if (i < 0) return;
    e.preventDefault();
    e.stopPropagation();
    const j = e.key === "Home" ? 0 : e.key === "End" ? items.length - 1 : Math.max(0, Math.min(items.length - 1, i + (e.key === "ArrowDown" ? 1 : -1)));
    const next = items[j];
    if (!next) return;
    next.focus();
    const id = next.dataset.page as PageId | undefined;
    if (id) onPick(id, true);
  };
  return (
    <nav class="stn" aria-label="Settings" ref={ref} onKeyDown={onKey}>
      {NAV_GROUPS.map((g) => (
        <div class="stn-g" role="group" aria-label={g.caption} key={g.caption}>
          <div class="stn-cap" aria-hidden="true">
            {g.caption}
          </div>
          <div class="stn-c">
          {g.pages.map((x) => (
            <button type="button" class={`stn-i${x.id === active ? " on" : ""}`} aria-current={x.id === active ? "page" : undefined} data-page={x.id} onClick={() => onPick(x.id)}>
              <span class="stn-t">{x.title}</span>
              <span class="stn-s" title={phone ? undefined : summaries[x.id] /* the desktop cuts a long line with an ellipsis */}>{summaries[x.id]}</span>
              <span class="stn-a">
                {(badges[x.id] ?? 0) > 0 && <span class="pst stn-n">{badges[x.id]}</span>}
                {phone && <span class="chev"><Chevron /></span>}
              </span>
            </button>
          ))}
          </div>
        </div>
      ))}
    </nav>
  );
}

function pageView(at: PageRef, p: SettingsProps, s: AllSettings, ui: PageUi, auth: ReturnType<typeof useAuthState>, peers: ReturnType<typeof usePeerState>): PageView {
  const go = p.go;
  const policyUses = (pol: ProviderPolicy | undefined, id: string) =>
    !!pol && [...(pol.primary ?? []), ...(pol.fallback ?? [])].some((e) => e.profile === id);
  switch (at.page) {
    case "providers": {
      // V0.127: a host's provider and Add provider name the host; with several hosts the page says which one.
      // V0.settings-ia: "providers/new" with several hosts and no host named is Add provider on the first host.
      const d = at.sub ? (s.at(at.host) ?? (at.sub === "new" && !at.host ? s.all[0] : undefined)) : undefined;
      const on = d && s.grouped ? d.host.label : "";
      if (d && at.sub === "new")
        return {
          title: "Add provider",
          parent: "Providers",
          lede: on ? `This provider is on ${on}; a key you paste is kept there and never leaves it.` : undefined,
          body: (
            <HostEnv d={d}>
              {/* V0.settings-ia: after adding, the form lands on the new provider's page, where its next step is (Log in,
                  or the key); on the phone it takes the form's place in the history, so Back goes to the list. */}
              <AddProvider
                host={d.host.id}
                draft={ui.drafts.provider?.[d.host.name] ?? EMPTY_FORM}
                onDraft={(f) => (ui.drafts.provider = { ...ui.drafts.provider, [d.host.name]: { ...f, key: "" } })}
                onCancel={() => {
                  delete ui.drafts.provider?.[d.host.name];
                  go({ page: "providers" });
                }}
                onCreate={async (args) => {
                  const r = await d.createProvider(args);
                  if (r.error) return r.error;
                  delete ui.drafts.provider?.[d.host.name];
                  // the new provider's page takes the form's place (phone: Back then goes to the list); when its id
                  // cannot be told, the list, by going Back to it and not as a second Providers entry in the history
                  if (r.id) (p.replace ?? go)(d.ref(r.id));
                  else go({ page: "providers" });
                  return null;
                }}
              />
            </HostEnv>
          ),
        };
      if (d && at.sub) {
        const x = d.providers?.find((y) => y.id === at.sub);
        const note = readOnlyNote(d.host, d.readAt, p.now);
        const linked = x?.link ? providerAccounts(s.all).find((a) => a.link === x.link) : undefined;
        // another member takes this page's place, so Back still goes to the list
        const open = (r: PageRef) => (p.replace ?? go)(r);
        return {
          title: x?.name ?? "Provider",
          parent: "Providers",
          end: x && <ProviderBadge p={x} host={d.host.name} online={d.host.online} />,
          lede: linked?.same ? `On ${hostWords(linked.members.map((m) => m.host))}. The login, models and settings below are ${on}'s.` : on ? `On ${on}.` : undefined,
          body: (
            <HostEnv d={d}>
              {note && x && <div class="note hnote">{note}</div>}
              {x ? (
                <ProviderPage
                  key={`${d.host.name}/${x.id}`}
                  p={x}
                  host={d.host.name}
                  groups={(p.projectGroups ?? []).map((g) => ({
                    id: g.id,
                    name: g.name,
                    count: groupMembers(g.id, settingsProjects(p.projects)).length,
                    usesProvider: policyUses(d.host.id ? p.groupProvidersByHost?.[d.host.id]?.[g.id] : undefined, x.id),
                  }))}
                  projects={projectRecords(p.projects)
                    .filter((r) => r.hostId === d.host.id && (r.rid || r.id))
                    .map((r) => ({
                      id: r.id ?? r.rid!,
                      name: r.name,
                      usesProvider: r.profile === x.id || policyUses(r.providers, x.id),
                    }))}
                  run={d.runProvider}
                  refresh={() => d.refreshModels(x.id)}
                  now={p.now}
                  clockKnown={p.clockKnown ?? true}
                  go={go}
                  onRemoved={() => go({ page: "providers" })}
                  hosts={linked && <AccountHosts account={linked} here={d} s={s} open={open} />}
                  linkRow={s.grouped && <LinkProvider p={x} here={d} s={s} />}
                />
              ) : d.providers === null && !d.provErr ? (
                <Skeleton rows={4} />
              ) : d.provErr ? (
                <LoadError text={d.provErr} onRetry={() => void d.loadProviders()} />
              ) : (
                <Group>
                  <Empty text="This provider is not here anymore." />
                </Group>
              )}
            </HostEnv>
          ),
        };
      }
      // An unknown host shows the Providers page. Add provider is in the title line (the desktop) or first on the
      // page (the phone, whose header holds only the title and Back), as Hosts and Projects have theirs; with several
      // hosts it adds on the host whose tab is open.
      const tab = (s.grouped && s.all.find((x) => x.host.name === ui.hostPick)) || s.all[0];
      return {
        title: "Providers",
        end: (
          <Button variant={tab.providers?.length === 0 ? "primary" : "default"} class={cx("btn addp", tab.providers?.length === 0 && "p")} disabled={!!p.offline || !tab.host.online || !!tab.host.noId} data-sub={subKey(tab.ref("new"))} onClick={() => go(tab.ref("new"))}>
            Add provider
          </Button>
        ),
        lede: s.grouped ? "The logins and API endpoints threads run on, each host with its own." : "The logins and API endpoints threads run on.",
        body: (
          <>
            {s.grouped && <LinkedProviders s={s} go={go} />}
            <HostParts
              s={s}
              now={p.now}
              picked={ui.hostPick}
              onPick={ui.setHostPick}
              badge={(d) => ui.counts.tabs.providers[d.host.name] ?? 0}
              part={(d) => <ProvidersPage d={d} go={go} accountOn={(id) => (s.grouped ? accountOf(providerAccounts(s.all), d.host.id, id) : undefined)} />}
            />
          </>
        ),
      };
    }
    case "projects": {
      // Decision 0054, V0.workspace-stacks-ui: host-local Stack sub-pages (`projects/stack/new` and `projects/stack/<id>`).
      const stackActions: StackActions = {
        create: async (host, args) => {
          const r = await p.api.command(host, "stack.create", undefined, args);
          return r.ok ? { error: null, id: typeof r.result?.id === "string" ? r.result.id : undefined } : { error: r.error ?? "Could not create the stack." };
        },
        update: async (host, args) => {
          const r = await p.api.command(host, "stack.update", undefined, args);
          return r.ok ? null : (r.error ?? "Could not update the stack.");
        },
        delete: async (host, id) => {
          const r = await p.api.command(host, "stack.delete", undefined, { id });
          return r.ok ? null : (r.error ?? "Could not delete the stack.");
        },
      };
      if (at.sub === "stack/new") {
        return {
          title: "New stack",
          parent: "Projects",
          body: (
            <NewStackPage
              hosts={p.hosts ?? []}
              projects={p.projects}
              pickedHost={at.host ?? ui.hostPick}
              onPickHost={ui.setHostPick}
              actions={stackActions}
              onCancel={() => go({ page: "projects" })}
              onCreated={(id) => (p.replace ?? go)({ page: "projects", sub: `stack/${id}` })}
            />
          ),
        };
      }
      if (at.sub?.startsWith("stack/")) {
        const sid = at.sub.slice("stack/".length);
        const stacks = p.stacks ?? [];
        const stack = stacks.find((x) => x.id === sid || x.id.endsWith(`/${sid}`));
        const liveSlot = stack ? (p.liveSlots ?? []).find((l) => l.stackId === stack.id) : undefined;
        return {
          title: stack?.name ?? "Stack",
          parent: "Projects",
          body: stack ? (
            <StackPage
              key={stack.id}
              stack={stack}
              projects={p.projects}
              hosts={p.hosts ?? []}
              liveSlot={liveSlot}
              actions={stackActions}
              onDeleted={() => go({ page: "projects" })}
            />
          ) : (
            <Group>
              <Empty text="This stack is not here anymore." />
            </Group>
          ),
        };
      }
      // Decision 0047: project group sub-pages (`projects/group/new` and `projects/group/<id>`).
      if (at.sub === "group/new") {
        const saveGroup = p.projectActions.saveGroup ?? (async (args: Record<string, unknown>) => {
          const r = await p.api.frontCommand("front.projectGroupSave", args);
          return r.ok ? { error: null, id: typeof r.result?.id === "string" ? r.result.id : undefined } : { error: r.error ?? "Could not save the group." };
        });
        return {
          title: "New group",
          parent: "Projects",
          body: (
            <NewGroupPage
              onCancel={() => go({ page: "projects" })}
              onCreate={async (name) => {
                const r = await saveGroup({ name });
                if (r.error) return r.error;
                if (r.id) (p.replace ?? go)({ page: "projects", sub: `group/${r.id}` });
                else go({ page: "projects" });
                return null;
              }}
            />
          ),
        };
      }
      if (at.sub?.startsWith("group/")) {
        const gid = at.sub.slice("group/".length);
        const groups = p.projectGroups ?? [];
        const grp = findGroup(groups, gid);
        const saveGroup = p.projectActions.saveGroup ?? (async (args: Record<string, unknown>) => {
          const r = await p.api.frontCommand("front.projectGroupSave", args);
          return r.ok ? { error: null, id: typeof r.result?.id === "string" ? r.result.id : undefined } : { error: r.error ?? "Could not save the group." };
        });
        const deleteGroup = p.projectActions.deleteGroup ?? (async (id: string) => {
          const r = await p.api.frontCommand("front.projectGroupDelete", { id });
          return r.ok ? null : (r.error ?? "Could not delete the group.");
        });
        const setGroupProviders = p.projectActions.setGroupProviders ?? (async (host: HostId, groupId: string, policy: Record<string, unknown> | null) => {
          const r = await p.api.command(host, "projectGroup.setProviders", undefined, { groupId, policy });
          return r.ok ? null : (r.error ?? "Could not update the group's providers.");
        });
        return {
          title: grp?.name ?? "Group",
          parent: "Projects",
          body: grp ? (
            <GroupPage
              key={grp.id}
              group={grp}
              allGroups={groups}
              projects={p.projects}
              hosts={p.hosts ?? []}
              profilesByHost={p.profilesByHost}
              groupProvidersByHost={p.groupProvidersByHost ?? {}}
              pickedHost={ui.hostPick}
              onPickHost={ui.setHostPick}
              actions={{
                saveGroup,
                deleteGroup,
                setGroupProviders,
                setProjectGroup: (projectId, groupId) => p.projectActions.update(projectId, { groupId }),
                resetProject: (id, reset) => p.projectActions.update(id, { reset }),
              }}
              onOpenProject={(id) => go({ page: "projects", sub: id })}
              onDeleted={() => go({ page: "projects" })}
            />
          ) : groups.length ? (
            <Group>
              <Empty text="This group is not here anymore." />
            </Group>
          ) : (
            <Skeleton rows={4} label="Loading group" />
          ),
        };
      }
      // V0.settings-ia: New project is a sub-page, so Esc and Back go to the list (as from Add provider), not out of
      // Settings with the typed text dropped.
      if (at.sub === "new")
        return {
          title: "New project",
          parent: "Projects",
          body: (
            <Group title="Name and folder">
              <Row col>
                <NewProjectStep
                  initialName={ui.drafts.project?.name ?? ""}
                  initialFolder={ui.drafts.project?.folder ?? ""}
                  initialGroupId={ui.drafts.project?.groupId ?? ""}
                  groups={p.projectGroups ?? []}
                  fromThread={false}
                  cancelLabel="Cancel"
                  onDraft={(name, folder, groupId) => (ui.drafts.project = { name, folder, groupId })}
                  onCancel={() => {
                    delete ui.drafts.project;
                    go({ page: "projects" });
                  }}
                  onCreate={async (name, folder, host, groupId) => {
                    const e = await p.projectActions.create(name, folder, host, groupId);
                    if (e) return e;
                    delete ui.drafts.project;
                    go({ page: "projects" });
                    return null;
                  }}
                />
              </Row>
            </Group>
          ),
        };
      if (at.sub) {
        const rid = resolveRef(projectRecords(p.projects), at.sub!); // a link names the host's own id (C12)
        const pr = recordOf(p.projects, rid); // decision 0034: a member of a linked project has its own page
        const group = findProject(p.projects, rid);
        const hostSlice = pr ? (s.grouped ? s.all.find((x) => x.host.id === pr.hostId) : s.all[0]) : undefined;
        return {
          title: pr?.name ?? "Project",
          parent: "Projects",
          body: pr ? (
            <ProjectPageEditor
              project={pr}
              group={group}
              allProjects={p.projects}
              projectGroups={p.projectGroups}
              groupProvidersByHost={p.groupProvidersByHost}
              profilesByHost={p.profilesByHost}
              now={p.now}
              actions={p.projectActions}
              shownHere={{ hidden: p.device.hidden, set: p.device.setHidden }}
              focus={at.focus}
              onTabChange={(tab) => (p.replace ?? go)({ page: "projects", sub: at.sub!, focus: tab })}
              autoMerge={
                hostSlice && p.api.autoMerge
                  ? {
                      hostName: hostSlice.host.name,
                      label: hostSlice.host.label,
                      repos: hostSlice.repos,
                      reposErr: hostSlice.reposErr,
                      loadRepos: hostSlice.loadRepos,
                      runRepo: hostSlice.runRepo,
                    }
                  : undefined
              }
              onOpenGroup={(gid) => go({ page: "projects", sub: `group/${gid}` })}
              onNewGroup={() => go({ page: "projects", sub: "group/new" })}
              onOpenProject={(id) => (p.replace ?? go)({ page: "projects", sub: id, ...(at.focus ? { focus: at.focus } : {}) })}
              onOpenThread={(id) => p.onOpenThread?.(id)}
              onDeleted={() => go({ page: "projects" })}
            />
          ) : p.projects.length ? (
            <Group>
              <Empty text="This project is not here anymore." />
            </Group>
          ) : (
            <Skeleton rows={4} label="Loading project" />
          ),
        };
      }
      return { title: "Projects", lede: "A project is a folder on a host, with the defaults, policies and repo rules its threads use.", ...projectsPage(p, ui, s) };
    }
    case "hosts": {
      if (at.sub === "add") {
        return {
          title: "Add a host",
          parent: "Hosts",
          lede: "Pair another host running Fyr with an invite or join from a host on your LAN.",
          body: p.api.peerState && p.api.peerAct ? (
            <PeersPanel api={{ peerState: p.api.peerState, peerAct: p.api.peerAct }} st={peers} />
          ) : (
            <Group>
              <Empty text="Host pairing is not available on this host." />
            </Group>
          ),
        };
      }
      const rows = p.hosts ?? [];
      // An unknown name shows the Hosts page. A link to a section/tab that names no host (e.g. legacy `setup`,
      // `automation`, `automation/leftovers`) opens the first host; one that names a host this front does not
      // list opens the only host there is.
      const h = (at.sub ? rows.find((x) => x.name === at.sub) : undefined) ?? (at.focus && (!at.sub || rows.length === 1) ? rows[0] : undefined);
      if (h) {
        const d = s.grouped ? s.at(h.name) : s.all[0];
        // V0.host-ids: nothing is read from a host with no install id, nor from an offline one Fyr never read.
        const readable = !!d && !d.host.noId && (d.host.online || !!d.readAt || d.providers !== null || d.deploy !== null || d.repos !== null);
        const key = d?.host.name ?? h.name;
        const member = peers.s?.members.find((m) => m.id === h.id && !m.self);
        const peerAct = p.api.peerAct;
        const hostTabs: HostTabItem[] = rows.map((x) => ({
          id: x.name,
          name: x.name,
          label: x.name,
          offline: !x.online,
          badge: ui.counts.tabs.hosts[s.grouped ? x.name : ""] ?? 0,
        }));
        return {
          title: <span class="mono">{h.name}</span>,
          parent: "Hosts",
          end: <HostPill h={h} />,
          body: (
            <>
              <HostTabs
                items={hostTabs}
                active={h.name}
                label="Hosts"
                onPick={(name) => {
                  ui.setHostPick(name);
                  (p.replace ?? go)({ page: "hosts", sub: name, ...(at.focus ? { focus: at.focus } : {}) });
                }}
              />
              <HostPage
                key={h.name}
                h={h}
                api={p.api}
                now={p.now}
                stall={p.stalls?.find((x) => x.host === h.name)}
                part={d?.host ?? { name: h.name, label: h.name, online: h.online }}
                d={readable ? d : undefined}
                hasDeploy={!!p.api.autoDeploy}
                focus={at.focus}
                go={go}
                jump={(focus) => (p.replace ?? go)({ page: "hosts", sub: h.name, focus })}
                single={rows.length <= 1}
                unpair={
                  member && peerAct
                    ? async () => {
                        const r = await peerAct("remove", { id: member.id });
                        if (r.ok) peers.reload();
                        return r.ok ? null : String(r.error ?? "Could not remove the host.");
                      }
                    : undefined
                }
                setup={(h.id && ui.setupReps[h.id]) || null}
                setupNeeds={ui.counts.tabs.setup[key] ?? 0}
                shown={rows.length > 1 ? { on: !hostIsHidden(h, p.device.hidden), locked: lastShownHost(h, rows, p.device.hidden), set: (on) => p.device.setHidden(setHostShown(p.device.hidden, h, on)) } : undefined}
                onOpenThread={p.onOpenThread}
              />
            </>
          ),
        };
      }
      const runOrder = async (names: string[]) => {
        const r = await p.api.frontCommand("front.hostOrder", { ids: names.flatMap((n) => rows.find((x) => x.name === n)?.id ?? []) });
        return r.ok ? null : (r.error ?? "Could not save the host order.");
      };
      const cfg = peers.s ? configNote(peers.s) : null;
      return {
        title: "Hosts",
        lede: "A host is a machine that runs Fyr and its threads.",
        end: (
          <>
            <HostsReorderButton ui={ui} n={rows.length} />
            {p.api.peerState && p.api.peerAct && !ui.reordering && <AddHostButton onAdd={() => go({ page: "hosts", sub: "add" })} />}
          </>
        ),
        body: (
          <>
            {cfg && (
              <div class="note bad cfgchanged" role="status">
                <b>{cfg.title}.</b> {cfg.how}
              </div>
            )}
            <HostsPage
              rows={rows}
              now={p.now}
              go={go}
              ui={ui}
              run={runOrder}
              viewOf={(h) => (s.grouped ? s.at(h.name) : s.all[0])?.updates ?? null}
              setupNeedsOf={(h) => ui.counts.tabs.setup[s.grouped ? h.name : ""] ?? 0}
            />
          </>
        ),
      };
    }
    case "usage":
      return { title: "Usage", lede: "Live quotas, estimated tokens per quota, and where every host's tokens went.", body: <UsagePage api={p.api} now={p.now} onOpenThread={p.onOpenThread} /> };
    case "devices": {
      const lede = "The devices signed in to your hosts, one entry each, and how a new one gets in.";
      if (!p.api.authState || !p.api.authAct)
        return {
          title: "Sign-in",
          lede,
          body: (
            <Group title="Signed in">
              <Empty text="This host cannot list devices." />
            </Group>
          ),
        };
      return { title: "Sign-in", lede, body: <DevicesPage api={{ authState: p.api.authState, authAct: p.api.authAct }} now={p.now} st={auth} /> };
    }
    case "device":
      return {
        title: "This device",
        lede: "Kept on this device only, so each device has its own.",
        body: <DevicePage d={p.device} hosts={p.hosts ?? []} projects={p.projects} user={p.user ?? ""} front={p.front} />,
      };
  }
}

// ---- This device ----

function useToolDetailsPref(): boolean {
  const [on, setOn] = useState(toolDetails());
  useEffect(() => onToolDetails(setOn), []);
  return on;
}

/** V0.settings-ia: the per-device switch of one project, for its page: the same setting as its row in This device's
 *  list. */
/** V0.125, decision 0031 2.6 (1): how this device reaches this Fyr and through which host: the last group of Sign-in
 *  (V0.settings-ia: state about the sign-in, not a preference of this device; last, because what waits for the owner
 *  and what can be pressed come before a status block). */
function HowIn({ user, front }: { user: string; front: string }) {
  return (
    // titled by what it says: "This device" is the nav page of what is kept on this device
    <Group title="How this device gets in" label="How this device gets in">
      <Row class="howin" desc={howIn(typeof location === "undefined" ? "" : location.hostname, user)} />
      {front && <Row class="front" title="Connected through" desc={<span class="mono">{front}</span>} />}
    </Group>
  );
}

/** V0.207: which hosts and projects this device shows. One list on the desktop and the phone. V0.settings-ia: each
 *  host's and project's own page has the same switch, so the list is the overview: folded while everything shows,
 *  and open while something is hidden (a hidden thing shows nowhere else on this device, so the list that brings it
 *  back is not behind a press). */
function ShownHere({ d, hosts, projects }: { d: SettingsDevice; hosts: HostInfo[]; projects: Project[] }) {
  const list = settingsProjects(projects).filter((x) => x.id);
  if (hosts.length < 2 && !list.length) return null;
  const n = hiddenCount(d.hidden);
  return (
    <Group title="Shown on this device" label="Shown on this device" fold={{ id: "device:shown", open: n > 0, summary: n ? `${n} hidden` : "Everything shows" }} foot="What you turn off is hidden on this device only, and keeps running." how="It leaves this device's inbox, filters, Changes, pickers and notifications; your other devices still show it. The same switch is on each host's and project's page.">
      {hosts.length > 1 &&
        hosts.map((h) => {
          const label = `Show host ${h.name}`;
          return <Row key={h.name} label title={h.name} desc="Host" ell end={<Switch on={!hostIsHidden(h, d.hidden)} label={label} disabled={lastShownHost(h, hosts, d.hidden)} onChange={(on) => d.setHidden(setHostShown(d.hidden, h, on))} />} />;
        })}
      {list.map((x) => (
        <Row key={x.id} label title={x.name} desc={x.members ? `Project on ${x.members.length} hosts` : hosts.length > 1 && x.host ? `Project on ${x.host}` : "Project"} ell end={<Switch on={!projectIsHidden(x, d.hidden)} label={`Show project ${x.name}`} onChange={(on) => d.setHidden(setProjectShown(d.hidden, x, on))} />} />
      ))}
    </Group>
  );
}

/** V0.linux-quick-entry: quick entry's key, in the Linux app's window only (a phone has no keyboard to press it on,
 *  and a browser cannot hear a key outside its page). The desktop may ask in its own dialog when it is turned on. */
function QuickEntry() {
  const [k, setK] = useState<QuickKey | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    let gone = false;
    void quickKey("quick").then((r) => gone || setK(r));
    return () => void (gone = true);
  }, []);
  if (!k) return null;
  const toggle = async (on: boolean) => {
    setBusy(true);
    const r = await quickKey(on ? "quickOn" : "quickOff");
    setBusy(false);
    if (r) setK(r);
    setErr(on && r?.can && !r.on ? "The desktop did not give the key." : null);
  };
  return (
    <Group title="Quick entry" label="Quick entry" foot="Also in the tray menu: New thread….">
      {k.can ? (
        <Row label title="Key" desc={quickKeyDesc(k)} error={err} class="quickkey" end={<Switch on={k.on} label="Key for quick entry" disabled={busy} onChange={(on) => void toggle(on)} />} />
      ) : (
        <Row title="Key" desc={quickKeyDesc(k)} class="quickkey" col end={<CodeWell copy={k.line} copyLabel="Copy the line">{k.line}</CodeWell>} />
      )}
    </Group>
  );
}

/** Notifications (V0.15), Appearance (Theme, Show tool details, Install) and what this device shows: kept in this
 *  browser. Never read-only: none of it goes to the host except the push subscription, which says so when it fails. */
function DevicePage({ d, hosts, projects, user, front }: { d: SettingsDevice; hosts: HostInfo[]; projects: Project[]; user: string; front: string }) {
  const [tested, setTested] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const details = useToolDetailsPref();
  const native = isNativePush();
  const row = pushRow(d.push, d.pushReason, tested, native);
  useEffect(() => {
    if (!tested) return;
    const t = setTimeout(() => setTested(false), 5000);
    return () => clearTimeout(t);
  }, [tested]);
  const toggle = async (on: boolean) => {
    setBusy(true);
    setErr(await d.setPush(on));
    setBusy(false);
  };
  const test = async () => {
    setBusy(true);
    const e = await d.testPush();
    setBusy(false);
    setErr(e);
    setTested(!e);
  };
  return (
    <SetContext.Provider value={{ ...useSet(), readOnly: false }}>
      <Group title="Notifications" label="Notifications" foot="A project's Quiet hours (on its page) and what this device shows (below) also decide what notifies here.">
        <Row
          label={!row.disabled}
          title="Notifications"
          desc={row.error ? undefined : row.desc}
          error={err ?? (row.error ? row.desc : null)}
          class="push"
          end={
            <>
              {row.test && (
                <Button class="btn" disabled={busy} onClick={(e) => (e.preventDefault(), void test())}>
                  Send test
                </Button>
              )}
              {d.push === "denied" && native && (
                <Button class="btn" onClick={(e) => (e.preventDefault(), openNativeNotificationSettings())}>
                  Open System Settings
                </Button>
              )}
              <Switch on={row.on} label="Notifications" disabled={row.disabled || busy} onChange={(on) => void toggle(on)} />
            </>
          }
        />
        {/* V0.notification-polish, V0.settings-ia: what this device is told about. They show while notifications are off too, disabled and saying why (hidden, nobody could see what a device would be told before turning them on); a device that cannot notify at all has nothing to choose. */}
        {d.push !== "unsupported" && <Row label={row.on} class="push-finished" title="Finished threads" desc={row.on ? FINISHED_DESC : `${FINISHED_DESC} Applies once Notifications are on.`} end={<Switch on={d.pushPrefs.finished} label="Notify for finished threads" disabled={!row.on} onChange={(on) => d.setPushPrefs({ ...d.pushPrefs, finished: on })} />} />}
        {/* V0.quota-reset-wake: opt-in per device */}
        {d.push !== "unsupported" && <Row label={row.on} class="push-quota" title="Quota resets" desc={row.on ? QUOTA_RESET_DESC : `${QUOTA_RESET_DESC} Applies once Notifications are on.`} end={<Switch on={d.pushPrefs.quotaReset} label="Notify on quota resets" disabled={!row.on} onChange={(on) => d.setPushPrefs({ ...d.pushPrefs, quotaReset: on })} />} />}
      </Group>
      <QuickEntry />
      <Group title="Appearance" label="Appearance">
        <Row
          title="Theme"
          stack
          end={
            <Seg
              label="Theme"
              value={d.theme}
              options={[
                { value: "system", label: "Auto" },
                { value: "light", label: "Light" },
                { value: "dark", label: "Dark" },
              ]}
              onChange={d.setTheme}
            />
          }
        />
        <Row
          title="Style"
          desc="Changes the palette, surfaces and component feel on this device."
          col
          end={<ThemePicker value={d.skin} mode={d.theme} onChange={d.setSkin} />}
        />
        <Row label title="Show tool details" desc="Every tool group open, every machine line in full." end={<Switch on={details} label="Show tool details" onChange={setToolDetails} />} />
        {d.canInstall && (
          <Row
            title="Install as app"
            desc="Fyr in its own window on this device."
            end={
              <Button class="btn" onClick={d.onInstall}>
                Install
              </Button>
            }
          />
        )}
      </Group>
      <ShownHere d={d} hosts={hosts} projects={projects} />
      <HowIn user={user} front={front} />
    </SetContext.Provider>
  );
}
