// A project's page (V0.55, V0.58, V0.116, V0.139): the editor shared by the desktop Settings and the phone's project screen.
import { type ComponentChildren } from "preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { type HostInfo, profilesOf, type HostProfiles } from "./hosts.ts";
import type { HostId } from "./hostid.ts";
import { projectIsHidden, setProjectShown, type Hidden } from "./hidden.ts";
import type { Profile, Project, ProjectGroup, ProjectOverrides, ProviderPolicy, QuietHours, Thread } from "./types.ts";
import type { ArchiveInfo } from "./archived.ts";
import { quietKey, quietNote, quietSaver } from "./quiet.ts";
import { LINE_ICONS } from "./lucide.ts";
import { FOLDER_LINE, NO_FOLDER_LINE, PALETTE_NAMES, iconFileError, nameError, patchFor, priorityLine, type ProjectPriority, agentSettleLine, type AgentSettle, toolApprovalLine, type ToolApproval, APPROVAL_RULES_LINE, approvalRulesError, setByAgent, setupLine, colorName, colorVar, monogram, resolveIcon } from "./projects.ts";
import { tildePath } from "./paths.ts";
import { Group, Row, SaveField, Seg, SetContext, Switch, useSet, type Fold } from "./settings/settings-rows.tsx";
import { useFolderPick } from "./folder-picker.tsx";
import { HostChip, useHosts } from "./host-pick-ui.tsx";
import { orderedMembers, type HostTabItem } from "./host-tabs.ts";
import { HostTabs } from "./host-tabs-ui.tsx";
import { hostChip } from "./hosts.ts";
import { deleteProjectAsk } from "./confirm.ts";
import { useAsk } from "./confirm-ui.tsx";
import { useApi } from "./api-context.ts";
import { LinkRows, linkingFor, type ProjectLinking } from "./project-linking.tsx";
import { SetBy, ProjectIcon } from "./project-ui.tsx";
import { QuietGroup } from "./quiet-ui.tsx";
import { differWords, findGroup, inheritedProvidersSummary, overrideCount, quietWords, resetTargets, resolveProjectPolicy, SETTING_KEYS, type SettingKey } from "./project-groups.ts";
import { ProjectProvidersEditor } from "./provider-policy-ui.tsx";
import { PlaybookGroup, SaveArea } from "./playbook-ui.tsx";

const ICON_GRID = Object.keys(LINE_ICONS);

export interface ProjectPatch {
  name?: string;
  color?: string;
  icon?: { kind: string; value: string };
  profile?: string;
  model?: string;
  effort?: string;
  /** Decision 0046, V0.provider-policy: host-local provider policy; null clears it */
  providers?: ProviderPolicy | null;
  /** V0.46: quiet hours, a list of windows (decision 0014 addendum); null turns them off */
  quiet?: QuietHours[] | null;
  /** V0.quiet-now: the end of a quiet stretch started by hand (RFC 3339); null ends it */
  quietNow?: string | null;
  /** V0.quiet-lift: the end of a lift of the quiet (RFC 3339); null ends it */
  quietLift?: string | null;
  /** V0.project-priority: null is normal */
  priority?: "high" | "low" | null;
  /** V0.settle-request: null is ask */
  agentSettle?: "auto" | null;
  /** V0.tool-approval-judge: null is ask */
  toolApproval?: "auto" | null;
  approvalRules?: string | null;
  /** Decision 0047: group membership, explicit overrides, and resets */
  groupId?: string | null;
  own?: Partial<ProjectOverrides> | null;
  ownProviders?: boolean;
  reset?: string | string[];
}

type IconTab = "image" | "monogram" | "emoji" | "line";

/** A project's page (V0.55, V0.58, V0.116; V0.119 amends the Save button away). V0.settings-ia: in this order, from what
 *  is changed often to what is set once: the header; Identity; Group and hosts (V0.multi-project-scope: where its
 *  settings come from); New threads (Folder, defaults); Without asking (Agent says done, Tool approvals); Playbook;
 *  Priority; Quiet hours; Show on this device; Archive; Delete.
 *  Each change saves at once with only its own field (V0.116 (2)); quiet hours 600 ms after the last change and at
 *  once when the page closes. The same page in the desktop Settings and on the phone's project screen. */
type EditorProps = {
  project: Project;
  profiles: Profile[];
  /** Decision 0047: replicated groups and this host's local group provider policy */ projectGroups?: ProjectGroup[];
  groupProviders?: ProviderPolicy;
  onOpenGroup?(groupId: string): void;
  /** V0.multi-project-scope: New group, from the Group row when there is none yet (the owner's press opens it) */ onNewGroup?(): void;
  /** V0.multi-project-scope: a change to one record of a linked project (a reset goes to the member that leads) */ onSaveRecord?(id: string, patch: ProjectPatch): Promise<string | null>;
  /** the host's clock (V0.46) */ now: number;
  onSave(patch: ProjectPatch): Promise<string | null>;
  onSetFolder(path: string): Promise<string | null>;
  /** V0.58: after the one question; the error, or null */ onDelete?(): Promise<string | null>;
  /** V0.project-archive */ archive?: ProjectArchive;
  /** V0.207, V0.settings-ia: whether this device shows the project: the same setting as its row in Settings → This device */ shownHere?: { on: boolean; set(on: boolean): void };
};

/** V0.project-archive: the project's Archive group, the same on the desktop (Settings → Projects → a project) and the
 *  phone (the project screen). */
/** The Archive group of project `id`, from the app's project actions; `open` opens a thread. */
export function archiveFor(id: string, a: { archive(id: string, on: boolean): Promise<string | null>; archiveInfo(id: string): ArchiveInfo }, open: (id: string) => void): ProjectArchive {
  return { ...a.archiveInfo(id), set: (on) => a.archive(id, on), open };
}

/** V0.207, V0.settings-ia: whether this device shows a project, for both desktop Settings and the phone's project screen. */
export function shownHereFor(project: Project, hidden: Hidden, setHidden: (h: Hidden) => void): { on: boolean; set(on: boolean): void } {
  return { on: !projectIsHidden(project, hidden), set: (on) => setHidden(setProjectShown(hidden, project, on)) };
}

export interface ProjectPageActions {
  update(id: string, patch: ProjectPatch): Promise<string | null>;
  setFolder(id: string, path: string): Promise<string | null>;
  delete(id: string): Promise<string | null>;
  link(id: string, other: string): Promise<string | null>;
  unlink(id: string): Promise<string | null>;
  add(id: string, host: HostId, folder: string): Promise<string | null | { error: string | null; id?: string }>;
  archive(id: string, on: boolean): Promise<string | null>;
  archiveInfo(id: string): ArchiveInfo;
}

export interface ProjectPageEditorProps {
  project: Project;
  group?: Project;
  allProjects: Project[];
  projectGroups?: ProjectGroup[];
  groupProvidersByHost?: Record<string, Record<string, ProviderPolicy>>;
  profilesByHost: HostProfiles;
  now: number;
  actions: ProjectPageActions;
  shownHere?: { hidden: Hidden; set(h: Hidden): void };
  onOpenGroup(gid: string): void;
  onNewGroup(): void;
  onOpenProject(id: string): void;
  onOpenThread(id: string): void;
  onDeleted(): void;
}

/** Shared project-page wrapper around `ProjectEditor`, used by both desktop Settings and the phone project screen. */
export function ProjectPageEditor(p: ProjectPageEditorProps) {
  const pr = p.project;
  const effGroupId = p.group?.groupId ?? pr.groupId;
  const hostGroupProv = pr.hostId && effGroupId ? p.groupProvidersByHost?.[pr.hostId]?.[effGroupId] : undefined;
  const linkActions = {
    link: p.actions.link,
    unlink: p.actions.unlink,
    add: async (id: string, host: HostId, folder: string) => {
      const r = await p.actions.add(id, host, folder);
      return typeof r === "string" || r === null ? r : r.error;
    },
  };
  return (
    <ProjectEditor
      key={pr.id} // a switch to another host's record starts a fresh page, so no save of the last one lands here
      project={pr}
      projectGroups={p.projectGroups ?? []}
      groupProviders={hostGroupProv}
      onOpenGroup={p.onOpenGroup}
      onNewGroup={p.onNewGroup}
      onSaveRecord={(id, patch) => p.actions.update(id, patch)}
      linking={p.group && linkingFor(p.group, p.allProjects, linkActions, p.onOpenProject)}
      profiles={profilesOf(pr, p.profilesByHost)}
      now={p.now}
      onSave={(patch) => p.actions.update(pr.id!, patch)}
      onSetFolder={(v) => p.actions.setFolder(pr.id!, v)}
      archive={archiveFor(pr.id!, p.actions, p.onOpenThread)}
      shownHere={p.shownHere && shownHereFor(p.group ?? pr, p.shownHere.hidden, p.shownHere.set)}
      onDelete={async () => {
        const e = await p.actions.delete(pr.id!);
        if (!e) p.onDeleted();
        return e;
      }}
    />
  );
}

export interface ProjectArchive {
  archived: boolean;
  /** why Archive is off now (a thread works or asks), shown in the row's text as well as on the button: the phone has
   *  no hover, so a tooltip alone would hide it there */
  block: string | null;
  /** the project's threads, which an archived project's page lists to open (the inbox leaves them out) */
  threads: Thread[];
  /** Archive (true) or Unarchive; the error, or null */
  set(on: boolean): Promise<string | null>;
  open(id: string): void;
}

/** V0.139, V0.host-tabs: a project lives on one host, or on several when linked (decision 0034). Linked projects show
 *  HostTabs directly under the header to switch between host records in the owner's host order. V0.settings-ia: what
 *  links a project to other hosts is one folded group, Other hosts, in the same place whether it is linked or not; it also names the host the
 *  project lives on. While the shown host is offline the screen is read-only and says so under the header.
 *  The same on the desktop (Settings → Projects → a project) and the phone (the project screen). */
export function ProjectEditor(p: EditorProps & { linking?: ProjectLinking }) {
  const hs = useHosts();
  const env = useSet();
  const chip = hostChip(p.project.hostId, hs.hosts, hs.now);
  const profiles = p.profiles; // V0.139: the caller hands its host's (store.ts profilesOn)
  const rawMembers = p.linking?.group.members ?? [];
  const linked = rawMembers.length > 1;
  const members = linked ? orderedMembers(rawMembers, hs.hosts ?? []) : [];
  // A member's tab is its host, with its folder on hover. A member without an id cannot be opened or named: it is left
  // out of the strip (V0.host-tabs: every other tab names a host a call can reach).
  const memberTabs: HostTabItem[] = members
    .filter((m) => m.id)
    .map((m) => {
      const mc = hostChip(m.hostId, hs.hosts, hs.now);
      const name = mc?.name ?? m.host ?? "";
      return { id: m.id!, name, label: name, offline: !!mc?.offline, title: m.folder ? `${name} · ${tildePath(m.folder)}` : name };
    });
  const offline = !!chip?.offline;
  const setEnv = useMemo(() => ({ ...env, readOnly: env.readOnly || offline }), [env, offline]);
  return (
    <SetContext.Provider value={setEnv}>
      <ProjectEditorBody
        {...p}
        profiles={profiles}
        linked={linked}
        shown={linked ? p.linking!.group : undefined}
        // V0.linked-values-sync: an image goes to this host's record (else the first online member); the front copies it,
        // or its removal, to the other members, also to one that is offline now once it is back.
        imageTargets={imageTarget(linked ? rawMembers : [p.project], p.project, hs.hosts)}
        host={
          <>
            {linked && p.linking && <HostTabs items={memberTabs} active={p.project.id!} onPick={(id) => id !== p.project.id && p.linking!.open(id)} label="Project hosts" />}
            {/* V0.139: the host an unlinked project lives on stays under the header (a linked one's tabs say it). */}
            {!linked && chip && (
              <div class="hostrow phost">
                {/* the word: a bare dot and a name did not say what the name is */}
                <span class="hchip-l">On host</span>
                <HostChip chip={chip} />
              </div>
            )}
            {chip?.offline && (
              <div class="note hnote hostrow">
                {chip.name} is {chip.line.replace(" · read-only", "")}. This project shows as last read and cannot be changed until it is back.
              </div>
            )}
          </>
        }
        // V0.multi-project-scope: the host rows sit in Group and hosts, unfolded: with several hosts, which hosts have the
        // project decides as much as its group does what applies where. A front with one host has none (hostChip is null).
        linkRows={
          p.linking && (chip || linked) ? <LinkRows project={p.project} linking={p.linking} tabbed={linked} /> : undefined
        }
        entry={p.linking?.group ?? p.project}
        online={(m) => hs.hosts?.find((h) => h.id === m.hostId)?.online !== false}
      />
    </SetContext.Provider>
  );
}

/** V0.linked-values-sync: the one record an upload or Remove image goes to: this one when its host is online, else the
 *  first online member; none while every host is offline. */
function imageTarget(members: Project[], own: Project, hosts: readonly HostInfo[] | undefined): Project[] {
  const on = (m: Project) => hosts?.find((h) => h.id === m.hostId)?.online !== false;
  const t = on(own) ? own : members.find(on);
  return t ? [t] : [];
}

function ProjectEditorBody({ project, profiles, projectGroups = [], groupProviders, onOpenGroup, onNewGroup, onSaveRecord, now, onSave, onSetFolder, onDelete, archive, shownHere, host, linkRows, entry, online, linked, shown, imageTargets }: EditorProps & { /** V0.139, V0.host-tabs: HostTabs (linked) and the offline note, under the header */ host?: ComponentChildren; /** V0.multi-project-scope: the host and link rows of Group and hosts */ linkRows?: ComponentChildren; /** the project as the lists show it (all members of a linked one) */ entry: Project; online(m: Project): boolean; /** decision 0034: other hosts have this project too */ linked?: boolean; /** decision 0034: the linked project, whose shared values this page shows */ shown?: Project; /** V0.linked-values-sync: the record an image goes to; the front copies it to the other members */ imageTargets: Project[] }) {
  // Decision 0034, 0047: name, colour, icon, quiet hours, priority, agentSettle, toolApproval, approvalRules, groupId and own are the link's; the rest of the page is this host's record.
  if (shown) project = { ...project, name: shown.name, color: shown.color, icon: shown.icon, quiet: shown.quiet, quietNow: shown.quietNow, quietLift: shown.quietLift, priority: shown.priority, agentSettle: shown.agentSettle, toolApproval: shown.toolApproval, approvalRules: shown.approvalRules, groupId: shown.groupId, own: shown.own, groupAt: shown.groupAt, image: shown.image, imageFrom: shown.imageFrom, playbook: shown.playbook, playbookAt: shown.playbookAt };
  const activeGroup = findGroup(projectGroups, project.groupId);
  const resolved = resolveProjectPolicy(project, activeGroup, groupProviders);
  // V0.multi-project-scope: a linked project counts Providers as differing when any host sets its own.
  const diffCount = activeGroup ? overrideCount({ ...project, members: entry.members }) : 0;
  const env = useSet();
  const api = useApi();
  const ask = useAsk();
  const picker = useFolderPick();
  const [errs, setErrs] = useState<Record<string, string | null>>({});
  const [saving, setSaving] = useState<Record<string, boolean>>({});
  const err = (k: string, e: string | null) => setErrs((x) => ({ ...x, [k]: e }));
  const save = async (k: string, patch: ProjectPatch): Promise<string | null> => {
    setSaving((x) => ({ ...x, [k]: true }));
    try {
      const e = await onSave(patch);
      err(k, e);
      if (!e) env.saved();
      return e;
    } finally {
      setSaving((x) => ({ ...x, [k]: false }));
    }
  };
  // V0.multi-project-scope: one way to inherit. A setting of a grouped project shows its value with the control, and
  // its row says where the value comes from: "From Personal." or "Set here. Use Personal's". Changing it makes it the
  // project's (the host marks a field own when a patch touches it); there is no Override step. Providers alone keep a
  // summary row while inherited, because their editor is a whole tiered list.
  const [provOpen, setProvOpen] = useState(false);
  useEffect(() => setProvOpen(false), [project.id, project.groupId]);
  const providersHere = !activeGroup || !!project.ownProviders || provOpen;
  const own = (k: SettingKey) => !activeGroup || !!project.own?.[k];
  // Quiet hours: while the owner has not edited them, the editor draws the value the host sends (the group's, while
  // inherited), so a change made elsewhere shows at once. From the first edit it draws the owner's windows, and keeps
  // them while the host marks the field own and answers: the own flag flipping must not put back what the owner is
  // changing (never interrupt). The owner's windows give way to the host's when the host sends what was saved last,
  // with no edit waiting, or on the owner's own press (Use Personal's, Use all, another group).
  const [quietEdit, setQuietEdit] = useState<QuietHours[] | null>(null);
  const hostQuiet = quietKey(resolved.quiet);
  const hostQuietRef = useRef(hostQuiet);
  hostQuietRef.current = hostQuiet;
  const sentQuiet = useRef<string | null>(null);
  const inflight = useRef<Promise<unknown> | null>(null); // a quiet save on its way: a reset or a group change waits for it
  const saveRef = useRef(save);
  saveRef.current = save; // the saver below is made once: it calls the newest save, not the first render's
  const saver = useRef(
    quietSaver<QuietHours[]>((q) => {
      const key = quietKey(q);
      // Back to what the host has (a day turned on and off again): nothing to send, and on a grouped project nothing
      // to fork from its group.
      if (key === hostQuietRef.current) return setQuietEdit(null);
      sentQuiet.current = key;
      const pr = saveRef.current("quiet", patchFor("quiet", q)).finally(() => {
        if (inflight.current !== pr) return;
        inflight.current = null;
        if (hostQuietRef.current === sentQuiet.current && !saver.current.pending()) setQuietEdit(null);
      });
      inflight.current = pr;
    }),
  );
  useEffect(() => () => saver.current.flush(), []);
  useEffect(() => {
    // The host sent a schedule while no save of the owner's waits or travels: theirs (the echo of the last save, or a
    // change from elsewhere) is what applies now, so the editor draws it again.
    if (quietEdit && !saver.current.pending() && !inflight.current) setQuietEdit(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only an answer from the host clears the edit
  }, [hostQuiet]);
  const shownQuiet = quietEdit ?? resolved.quiet;
  /** Before a reset or a change of group: drop a quiet edit that waits, and let one already sent land first, so it
   *  cannot mark the schedule the project's again after the owner's press. */
  const settleQuiet = async () => {
    saver.current.cancel();
    await inflight.current?.catch(() => undefined);
    sentQuiet.current = null;
    setQuietEdit(null);
  };
  /** Use <group>'s: a reset of shared settings goes to one record (resetTargets says which, for a linked project). */
  const reset = async (k: string, what: "all" | SettingKey[]) => {
    const ts = resetTargets(entry, online, what);
    if (!ts.length) return err(k, "The host that holds this project's group settings is offline. Try again when it is back.");
    if (what === "all" || what.includes("quiet")) await settleQuiet();
    if (what === "all") setProvOpen(false);
    setSaving((x) => ({ ...x, [k]: true }));
    try {
      const es = await Promise.all(ts.map((t) => (onSaveRecord && t.id !== project.id ? onSaveRecord(t.id, { reset: t.reset }) : onSave({ reset: t.reset }))));
      const e = es.find((x) => x) ?? null;
      err(k, e);
      if (!e) env.saved();
    } finally {
      setSaving((x) => ({ ...x, [k]: false }));
    }
  };
  /** Providers are this host's: their Use <group>'s resets this record only. */
  const resetProviders = async () => {
    setProvOpen(false);
    if (project.ownProviders) await save("defaults", { reset: "providers" });
  };
  /** The end of a grouped setting's row: where its value comes from, and the way back to the group's. */
  const source = (k: SettingKey) =>
    !activeGroup ? null : own(k) ? (
      <span class="psrc here">
        Set here.{" "}
        <button type="button" class="lnk pgrp-rst" disabled={env.readOnly || !!saving[`reset:${k}`]} onClick={() => void reset(`reset:${k}`, [k])}>
          Use {activeGroup.name}'s
        </button>
      </span>
    ) : (
      <span class="psrc">From {activeGroup.name}.</span>
    );
  // V0.project-settings-summary: shut, each section is one row of the settings at a glance: what applies, and where it
  // comes from. The device remembers which sections the owner keeps open, for every project alike.
  const fold = (id: string, value: ComponentChildren, src?: string | null, more: { open?: boolean; bad?: boolean } = {}): Fold => ({ id: `project-section:${id}`, open: !!more.open, bad: more.bad, row: { value, ...(src ? { source: src } : {}) } });
  const srcWords = (k: SettingKey) => (!activeGroup ? null : own(k) ? "Set here" : `From ${activeGroup.name}`);
  const sameSrc = (ks: SettingKey[]) => {
    const w = ks.map(srcWords);
    if (!activeGroup) return null;
    if (w.every((x) => x === w[0])) return w[0];
    return ks.filter(own).map((k) => SETTING_KEYS.find((x) => x.key === k)!.label).join(", ") + ` set here, the rest from ${activeGroup.name}`;
  };
  const provNames = (() => {
    const names: string[] = [];
    for (const e of [...resolved.providers.primary, ...resolved.providers.fallback]) {
      const n = profiles.find((x) => x.id === e.profile)?.name ?? e.profile;
      if (n && !names.includes(n)) names.push(n);
    }
    return names.length ? names.join(", ") : "the host's default";
  })();
  const rulesN = (project.approvalRules ?? "").split("\n").filter((l) => l.trim()).length;
  const qNote = quietNote(project, now);
  // What the owner just picked shows at once; the host's answer replaces it (a refusal puts it back).
  const [color, setColor] = useState<string | null>(null);
  useEffect(() => setColor(null), [project.color]);
  const shownColor = color ?? colorName(project.color, project.name);
  const icon0 = resolveIcon(project.icon, project.name);
  const [tab, setTab] = useState<IconTab>(project.image ? "image" : icon0.kind);
  // V0.project-priority: the pick shows at once; the host's answer replaces it.
  const [prio, setPrio] = useState<ProjectPriority | null>(null);
  useEffect(() => setPrio(null), [project.priority, project.groupId, project.own?.priority]);
  const shownPrio = prio ?? resolved.priority;
  // V0.settle-request: the same, for what an agent's settle_request does.
  const [ags, setAgs] = useState<AgentSettle | null>(null);
  useEffect(() => setAgs(null), [project.agentSettle, project.groupId, project.own?.agentSettle]);
  const shownAgs = ags ?? resolved.agentSettle;
  // V0.tool-approval-judge: the same, for agent tool approvals.
  const [tapp, setTapp] = useState<ToolApproval | null>(null);
  useEffect(() => setTapp(null), [project.toolApproval, project.groupId, project.own?.toolApproval]);
  const shownTapp = tapp ?? resolved.toolApproval;
  // V0.approval-rules: the owner's rules for the judge; this project's own, never a group's. They show while the judge
  // is on, and while rules are kept from before so they can still be read and cleared.
  const rulesRow =
    shownTapp === "auto" || project.approvalRules ? (
      <Row title="Approval rules" desc={APPROVAL_RULES_LINE} error={errs.approvalRules} col>
        <SaveArea
          value={project.approvalRules ?? ""}
          label="Approval rules"
          placeholder={"scripts/review-status.sh only marks review state; allow it.\nAllow gh api graphql calls that read deploy status."}
          onSave={async (v) => {
            const bad = approvalRulesError(v);
            if (bad) {
              err("approvalRules", bad);
              return bad;
            }
            return save("approvalRules", patchFor("approvalRules", v));
          }}
        />
      </Row>
    ) : null;
  const [pendingGroup, setPendingGroup] = useState<string | null>(null);
  useEffect(() => setPendingGroup(null), [project.groupId]);
  const [deleting, setDeleting] = useState(false);
  const [busy, setBusy] = useState<"upload" | "remove" | "setup" | null>(null);
  const file = useRef<HTMLInputElement>(null);
  const preview: Project = { ...project, color: shownColor };

  const upload = async (f: File | undefined) => {
    if (!f || !project.id) return;
    const bad = iconFileError(f);
    if (bad) return err("icon", bad);
    setBusy("upload");
    try {
      const rs = await Promise.all(imageTargets.map((m) => (m.hostId ? api.uploadProjectIcon(m.hostId, m.id!, f) : Promise.resolve({ ok: false, error: "This host reports no ID." }))));
      const bad2 = rs.find((r) => !r.ok);
      err("icon", bad2 ? (bad2.error ?? "The image could not be uploaded.") : null);
      if (!bad2) env.saved();
    } finally {
      setBusy(null);
    }
  };
  const removeImage = async () => {
    setBusy("remove");
    try {
      const rs = await Promise.all(imageTargets.map((m) => (m.hostId ? api.command(m.hostId, "project.update", undefined, { id: m.id, image: "" }) : Promise.resolve({ ok: false, error: "This host reports no ID." }))));
      const bad2 = rs.find((r) => !r.ok);
      err("icon", bad2 ? (bad2.error ?? "The image could not be removed.") : null);
      if (!bad2) env.saved();
    } finally {
      setBusy(null);
    }
  };
  const setup = async () => {
    if (!project.hostId) return err("setup", "This host reports no ID.");
    setBusy("setup");
    try {
      const r = await api.command(project.hostId, "project.setupRun", undefined, { id: project.id });
      err("setup", r.ok ? null : (r.error ?? "Could not start automatic fill-in."));
    } finally {
      setBusy(null);
    }
  };
  const setup0 = setupLine(project);
  const n = project.threads ?? 0;
  const iconBy = setByAgent(project, "image") && !!project.image;
  return (
    <div class="pedit" style={{ "--pc": colorVar(shownColor, project.name) }}>
      <div class="phead">
        <ProjectIcon project={preview} name={project.name} size={44} />
        <div class="plt">
          <span class="pln big">{project.name}</span>
          <span class="pls2">
            {project.folder ? tildePath(project.folder) : "No folder"} · {n === 1 ? "1 thread" : `${n} threads`}
          </span>
        </div>
      </div>
      {host}
      <Group title="Identity" label="Identity" fold={fold("identity", `${project.name} · ${shownColor} · ${project.image ? "image" : { monogram: "letters", emoji: "emoji", line: "symbol" }[icon0.kind as string] ?? "letters"}`, setup0?.error ? setup0.text : null, { bad: !!setup0?.error })}>
        <Row
          title={<>Name{setByAgent(project, "name") && <SetBy />}</>}
          error={errs.name}
          stack
          wide
          class="pname"
          end={<SaveField value={project.name} label="Name" check={nameError} onError={(e) => err("name", e)} onSave={(v) => save("name", patchFor("name", v))} />}
        />
        <Row
          title={<>Colour{setByAgent(project, "color") && <SetBy />}</>}
          error={errs.color}
          stack
          end={
            <div class="swatches" role="radiogroup" aria-label="Colour">
              {PALETTE_NAMES.map((c) => (
                <button
                  type="button"
                  class={`sw${c === shownColor ? " on" : ""}`}
                  role="radio"
                  aria-checked={c === shownColor}
                  aria-label={c}
                  title={c}
                  style={{ "--pc": `var(--p-${c})` }}
                  disabled={env.readOnly || !!saving.color}
                  onClick={async () => {
                    if (c === shownColor) return;
                    setColor(c);
                    if (await save("color", patchFor("color", c))) setColor(null);
                  }}
                />
              ))}
            </div>
          }
        />
        <div class={`sr col picon${errs.icon ? " bad" : ""}`}>
          <div class="sbar">
            <span class="sr-t">Icon{iconBy && <SetBy />}</span>
            <span class="end">
              <Seg
                label="Icon"
                value={tab}
                options={[
                  { value: "image", label: "Image" },
                  { value: "monogram", label: "Letters" },
                  { value: "emoji", label: "Emoji" },
                  { value: "line", label: "Symbol" },
                ]}
                onChange={(t) => {
                  setTab(t);
                  // Letters has nothing more to pick: the tab is the pick.
                  // A refusal puts the tab back, so a second press retries (the Seg sends nothing for the tab already on).
                  if (t === "monogram" && (project.icon?.kind ?? "monogram") !== "monogram") void save("icon", patchFor("icon", { kind: "monogram", value: "" })).then((e) => e && setTab(tab));
                }}
              />
            </span>
          </div>
          {tab === "image" ? (
            <div class="pimg">
              {project.image && <ProjectIcon project={project} name={project.name} size={44} />}
              <button type="button" class="btn" disabled={busy !== null || !project.id || env.readOnly} onClick={() => file.current?.click()}>
                {busy === "upload" ? "Uploading…" : project.image ? "Replace…" : "Upload…"}
              </button>
              {project.image && (
                <button type="button" class="btn" disabled={busy !== null || env.readOnly} onClick={() => void removeImage()}>
                  {busy === "remove" ? "Removing…" : "Remove"}
                </button>
              )}
              <span class="sr-d">PNG, JPEG or GIF, at most 2 MB.</span>
              <input ref={file} type="file" accept="image/png,image/jpeg,image/gif" hidden onChange={(e) => (void upload((e.target as HTMLInputElement).files?.[0]), ((e.target as HTMLInputElement).value = ""))} />
            </div>
          ) : (
            project.image && <span class="sr-d">Used when the image is removed or cannot load.</span>
          )}
          {tab === "monogram" && <span class="sr-d">{monogram(project.name)} · the first letters of the name.</span>}
          {tab === "emoji" && (
            <span class="pemoji">
              <SaveField value={project.icon?.kind === "emoji" ? (project.icon.value ?? "") : ""} label="Emoji" placeholder="🏡" onError={(e) => err("icon", e)} onSave={(v) => save("icon", patchFor("icon", { kind: "emoji", value: v.trim() }))} />
            </span>
          )}
          {tab === "line" && (
            <div class="igrid" role="radiogroup" aria-label="Symbol">
              {ICON_GRID.map((nm) => {
                const on = icon0.kind === "line" && icon0.value === nm;
                return (
                  <button type="button" class={`ig${on ? " on" : ""}`} role="radio" aria-checked={on} title={nm} aria-label={nm} disabled={env.readOnly || !!saving.icon} onClick={() => !on && void save("icon", patchFor("icon", { kind: "line", value: nm }))}>
                    <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" dangerouslySetInnerHTML={{ __html: LINE_ICONS[nm] }} />
                  </button>
                );
              })}
            </div>
          )}
          {errs.icon && (
            <span class="sr-d err" role="alert">
              {errs.icon}
            </span>
          )}
        </div>
        <Row
          title="Fill in automatically"
          class="psetup"
          desc={
            !errs.setup && !setup0?.error ? (
              <>
                An agent finds the logo and the real name and fills in what you have not set.
                {!project.folder ? " Needs a folder." : setup0 ? ` ${setup0.text}` : ""}
              </>
            ) : undefined
          }
          error={errs.setup ?? (setup0?.error ? setup0.text : null)}
          end={
            <button type="button" class="btn" disabled={busy !== null || !project.folder || env.readOnly} onClick={() => void setup()}>
              {busy === "setup" ? "Running…" : project.setup ? "Run again" : "Run"}
            </button>
          }
        />
      </Group>
      {/* V0.multi-project-scope: where this project's settings come from, next to what it is: its group, and the hosts
          that have it. The Group row is always here, so a project joins a group from its own page on both fronts. */}
      <Group
        title={linkRows ? "Group and hosts" : "Group"}
        label="Group and hosts"
        class="pscope"
        fold={fold("scope", [activeGroup?.name ?? "No group", ...(linked ? [`on ${entry.members?.length ?? 2} hosts`] : [])].join(" · "), activeGroup ? (diffCount ? `${differWords(diffCount)} from ${activeGroup.name}` : `Follows ${activeGroup.name}`) : projectGroups.length ? "Its own settings" : null)}
        foot={linked ? "Folder and providers are each host's. Everything else is the same on every host." : undefined}
      >
        <Row
          title="Group"
          class="pgrp-row"
          error={errs.groupId ?? errs.reset}
          stack
          desc={
            activeGroup ? (
              <>
                {diffCount > 0 ? (
                  <>
                    <span class="pgrp-diff">
                      {differWords(diffCount)} from {activeGroup.name}.
                    </span>{" "}
                    <button type="button" class="lnk pgrp-rstall" disabled={env.readOnly || !!saving.reset} onClick={() => void reset("reset", "all")}>
                      Use all of {activeGroup.name}'s
                    </button>
                  </>
                ) : (
                  `Its settings below follow ${activeGroup.name} unless you change them here.`
                )}
                {onOpenGroup && (
                  <>
                    {" "}
                    <button type="button" class="lnk pgrp-edit" onClick={() => onOpenGroup(activeGroup.id)}>
                      Edit {activeGroup.name} ›
                    </button>
                  </>
                )}
              </>
            ) : projectGroups.length ? (
              "None: the settings below are this project's alone."
            ) : (
              "A group shares quiet hours, priority, approvals and providers across projects."
            )
          }
          end={
            !projectGroups.length && !project.groupId ? (
              onNewGroup && (
                <button type="button" class="btn pgrp-new" disabled={env.readOnly} onClick={onNewGroup}>
                  New group…
                </button>
              )
            ) : (
              <select
                aria-label="Group"
                value={pendingGroup ?? project.groupId ?? ""}
                disabled={env.readOnly || !!saving.groupId}
                onChange={async (e) => {
                  const v = (e.target as HTMLSelectElement).value;
                  setPendingGroup(v);
                  await settleQuiet(); // the owner's press: a quiet edit still waiting or travelling must not land in the new group
                  if (await save("groupId", { groupId: v || null })) setPendingGroup(null);
                }}
              >
                <option value="">None</option>
                {project.groupId && !activeGroup && <option value={project.groupId}>{project.groupId}</option>}
                {projectGroups.map((g) => (
                  <option key={g.id} value={g.id}>
                    {g.name}
                  </option>
                ))}
              </select>
            )
          }
        />
        {linkRows}
      </Group>
      <Group title="New threads" label="New threads" fold={fold("new", project.folder ? tildePath(project.folder) : "No folder", `Providers: ${provNames}${activeGroup ? (providersHere ? " (set here)" : ` (from ${activeGroup.name})`) : ""}`)}>
        <Row
          title="Folder"
          error={errs.folder}
          desc={
            project.folder ? (
              <span class="pfolder">
                <span class="ell mono" title={project.folder}>
                  {tildePath(project.folder)}
                </span>{" "}
                · <span class="srcl">{FOLDER_LINE}</span>
              </span>
            ) : (
              `${NO_FOLDER_LINE}.`
            )
          }
          end={
            <button
              type="button"
              class="btn pfchg"
              disabled={env.readOnly}
              onClick={async () => {
                const path = await picker.pick({ title: `Folder for ${project.name}`, ...(project.hostId ? { host: project.hostId } : {}) }); // V0.132: on its host
                if (!path) return;
                const e = await onSetFolder(path);
                err("folder", e);
                if (!e) env.saved();
              }}
            >
              {project.folder ? "Change…" : "Choose…"}
            </button>
          }
        />
        {!providersHere && activeGroup ? (
          <Row
            class="pgrp-inh"
            title="Providers"
            desc={inheritedProvidersSummary(activeGroup, resolved.providers, profiles)}
            error={errs.defaults}
            end={
              <button type="button" class="btn sm pgrp-set" disabled={env.readOnly} onClick={() => setProvOpen(true)}>
                Set for this project
              </button>
            }
          />
        ) : (
          <>
            {activeGroup && (
              <div class="sg-sub pgrp-sub">
                <span>Providers · set here</span>
                <button type="button" class="lnk pgrp-rst" disabled={env.readOnly} onClick={() => void resetProviders()}>
                  Use {activeGroup.name}'s
                </button>
              </div>
            )}
            <ProjectProvidersEditor project={project} profiles={profiles} initialPolicy={resolved.providers} error={errs.defaults} onSave={(patch) => save("defaults", patch)} />
          </>
        )}
      </Group>
      {/* V0.settings-ia: the two things Fyr does here without asking, named as Settings → Automation names them */}
      <Group title="Without asking" label="Without asking" fold={fold("auto", `Agent says done: ${shownAgs === "auto" ? "Settle" : "Ask me"} · Tool approvals: ${shownTapp === "auto" ? "Auto-judge" : "Ask me"}${rulesN ? ` · ${rulesN === 1 ? "1 approval rule" : `${rulesN} approval rules`}` : ""}`, sameSrc(["agentSettle", "toolApproval"]))}>
        <Row
          title="Agent says done"
          desc={
            <>
              {agentSettleLine(shownAgs)} {source("agentSettle")}
            </>
          }
          error={errs.agentSettle ?? errs["reset:agentSettle"]}
          stack
          end={
            <Seg
              label="Agent says done"
              value={shownAgs}
              disabled={env.readOnly || !!saving.agentSettle}
              options={[
                { value: "ask", label: "Ask me" },
                { value: "auto", label: "Settle" },
              ]}
              onChange={async (v) => {
                setAgs(v);
                if (await save("agentSettle", patchFor("agentSettle", v))) setAgs(null);
              }}
            />
          }
        />
        <Row
          title="Tool approvals"
          desc={
            <>
              {toolApprovalLine(shownTapp)} {source("toolApproval")}
            </>
          }
          error={errs.toolApproval ?? errs["reset:toolApproval"]}
          stack
          end={
            <Seg
              label="Tool approvals"
              value={shownTapp}
              disabled={env.readOnly || !!saving.toolApproval}
              options={[
                { value: "ask", label: "Ask me" },
                { value: "auto", label: "Auto-judge" },
              ]}
              onChange={async (v) => {
                setTapp(v);
                if (await save("toolApproval", patchFor("toolApproval", v))) setTapp(null);
              }}
            />
          }
        />
        {rulesRow}
      </Group>
      {/* V0.project-playbook: what agents learned about the project; a change goes to one record, as an image does */}
      <PlaybookGroup project={project} target={imageTargets[0]} />
      <Group title="Priority" label="Priority" fold={fold("priority", shownPrio[0].toUpperCase() + shownPrio.slice(1), srcWords("priority"))}>
        <Row
          title="When hosts are busy"
          desc={
            <>
              {priorityLine(shownPrio)} {source("priority")}
            </>
          }
          error={errs.priority ?? errs["reset:priority"]}
          stack
          end={
            <Seg
              label="Priority"
              value={shownPrio}
              disabled={env.readOnly || !!saving.priority}
              options={[
                { value: "low", label: "Low" },
                { value: "normal", label: "Normal" },
                { value: "high", label: "High" },
              ]}
              onChange={async (v) => {
                setPrio(v);
                if (await save("priority", patchFor("priority", v))) setPrio(null);
              }}
            />
          }
        />
      </Group>
      <QuietGroup
        fold={fold("quiet", qNote ? `${quietWords(shownQuiet)} · ${qNote}` : quietWords(shownQuiet), srcWords("quiet"))}
        value={shownQuiet}
        note={quietNote(project, now)}
        headerEnd={source("quiet") ?? undefined}
        now={now}
        manual={project.quietNow}
        onManual={(end) => void save("quietNow", patchFor("quietNow", end))}
        lift={project.quietLift}
        quietEnd={project.quietUntil ? Date.parse(project.quietUntil) || 0 : 0}
        onLift={(end) => void save("quietNow", patchFor("quietLift", end))}
        onChange={(q) => {
          setQuietEdit(q);
          saver.current.push(q);
        }}
      />
      {(errs.quiet || errs.quietNow || errs["reset:quiet"]) && (
        <div class="seterr" role="alert">
          {errs.quiet ?? errs.quietNow ?? errs["reset:quiet"]}
        </div>
      )}
      {shownHere && (
        // V0.207, V0.settings-ia: kept in this browser, so it works with no connection and on an offline host's project
        <SetContext.Provider value={{ ...env, readOnly: false }}>
          <Group title="Show on this device" label="Show on this device" fold={fold("device", shownHere.on ? "Shown" : "Hidden on this device")} foot="A project you turn off is hidden on this device only, and keeps running." how="It leaves this device's inbox, filters, Changes, pickers and notifications; your other devices still show it.">
            <Row label title={`Show ${project.name}`} end={<Switch on={shownHere.on} label={`Show project ${project.name}`} onChange={shownHere.set} />} />
          </Group>
        </SetContext.Provider>
      )}
      {archive && <ArchiveGroup a={archive} linked={!!linked} err={errs.archive} setErr={(e) => err("archive", e)} />}
      {onDelete && (
        <Group danger class="pdel" title="Delete">
          <Row
            title={linked ? `Delete from ${project.host}` : "Delete project"}
            desc={`${n ? `Its ${n === 1 ? "thread stays" : `${n} threads stay`}, without a project.` : "It has no threads."}${linked ? " The other hosts keep theirs." : ""}`}
            error={errs.delete}
            end={
              <button
                type="button"
                class="btn danger"
                disabled={deleting || env.readOnly}
                onClick={async () => {
                  if (!(await ask(deleteProjectAsk(project)))) return;
                  setDeleting(true);
                  try {
                    err("delete", await onDelete());
                  } finally {
                    setDeleting(false);
                  }
                }}
              >
                {deleting ? "Deleting…" : "Delete…"}
              </button>
            }
          />
        </Group>
      )}
    </div>
  );
}

/** V0.project-archive: Archive or Unarchive, and an archived project's threads to open. */
function ArchiveGroup({ a, linked, err, setErr }: { a: ProjectArchive; linked: boolean; err?: string | null; setErr(e: string | null): void }) {
  const env = useSet();
  const [busy, setBusy] = useState(false);
  const off = !a.archived && !!a.block;
  const run = async () => {
    setBusy(true);
    const e = await a.set(!a.archived);
    setBusy(false);
    setErr(e);
  };
  const where = linked ? " on every host" : "";
  const desc = a.archived
    ? `Its threads are out of the inbox, the filter and the pickers${where}. A new message or question brings that thread back; the project stays archived.`
    : (a.block ?? `When its work is done: the project and its threads leave the inbox, the filter and the pickers${where}. Nothing is deleted, and a new message brings a thread back.`);
  return (
    <Group title="Archive" label="Archive" class="parch" fold={{ id: "project-section:archive", open: a.archived, row: { value: a.archived ? "Archived" : "Active" } }}>
      <Row
        title={a.archived ? "Archived" : "Archive project"}
        desc={desc}
        error={err}
        end={
          <button type="button" class="btn parchb" disabled={busy || env.readOnly || off} title={off ? a.block! : undefined} onClick={() => void run()}>
            {busy ? (a.archived ? "Unarchiving…" : "Archiving…") : a.archived ? "Unarchive" : "Archive"}
          </button>
        }
      />
      {a.archived &&
        a.threads.map((t) => (
          <Row key={t.id} class="parth" onClick={() => a.open(t.id)} data={{ thread: t.id }} title={t.title || "Untitled"} ell desc={t.shelvedAt ? "Put away with the project" : "Back in the inbox"} end={<span aria-hidden="true">›</span>} />
        ))}
    </Group>
  );
}
