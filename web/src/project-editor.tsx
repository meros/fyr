// A project's page (V0.55, V0.58, V0.116, V0.139): the editor shared by the desktop Settings and the phone's project screen.
import { type ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import type { HostInfo } from "./hosts.ts";
import type { Profile, Project, ProjectGroup, ProjectOverrides, ProviderPolicy, QuietHours, Thread } from "./types.ts";
import type { ArchiveInfo } from "./archived.ts";
import { quietNote, quietSaver } from "./quiet.ts";
import { LINE_ICONS } from "./lucide.ts";
import { FOLDER_LINE, NO_FOLDER_LINE, PALETTE_NAMES, iconFileError, nameError, patchFor, priorityLine, type ProjectPriority, agentSettleLine, type AgentSettle, toolApprovalLine, type ToolApproval, APPROVAL_RULES_LINE, approvalRulesError, setByAgent, setupLine, colorName, colorVar, monogram, resolveIcon } from "./projects.ts";
import { tildePath } from "./paths.ts";
import { Group, Row, SaveField, Seg, SetContext, Switch, useSet } from "./settings/settings-rows.tsx";
import { useFolderPick } from "./folder-picker.tsx";
import { HostChip, useHosts } from "./host-pick-ui.tsx";
import { orderedMembers, type HostTabItem } from "./host-tabs.ts";
import { HostTabs } from "./host-tabs-ui.tsx";
import { hostChip } from "./hosts.ts";
import { deleteProjectAsk } from "./confirm.ts";
import { useAsk } from "./confirm-ui.tsx";
import { useApi } from "./api-context.ts";
import { LinkRows, type ProjectLinking } from "./project-linking.tsx";
import { SetBy, ProjectIcon } from "./project-ui.tsx";
import { QuietGroup, QuietNowRow } from "./quiet-ui.tsx";
import {
  findGroup,
  inheritedPrioritySummary,
  inheritedProvidersSummary,
  inheritedQuietSummary,
  inheritedWithoutAskingSummary,
  overrideCount,
  resolveProjectPolicy,
  sectionOverridden,
  type InheritableSection,
} from "./project-groups.ts";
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
 *  is changed often to what is set once: the header; Identity; New threads (Folder, defaults); Without asking (Agent
 *  says done, Tool approvals); Priority; Quiet hours; Show on this device; Other hosts (folded); Archive; Delete.
 *  Each change saves at once with only its own field (V0.116 (2)); quiet hours 600 ms after the last change and at
 *  once when the page closes. The same page in the desktop Settings and on the phone's project screen. */
type EditorProps = { project: Project; profiles: Profile[]; /** Decision 0047: replicated groups and this host's local group provider policy */ projectGroups?: ProjectGroup[]; groupProviders?: ProviderPolicy; onOpenGroup?(groupId: string): void; /** the host's clock (V0.46) */ now: number; onSave(patch: ProjectPatch): Promise<string | null>; onSetFolder(path: string): Promise<string | null>; /** V0.58: after the one question; the error, or null */ onDelete?(): Promise<string | null>; /** V0.project-archive */ archive?: ProjectArchive; /** V0.207, V0.settings-ia: whether this device shows the project: the same setting as its row in Settings → This device */ shownHere?: { on: boolean; set(on: boolean): void } };

/** V0.project-archive: the project's Archive group, the same on the desktop (Settings → Projects → a project) and the
 *  phone (the project screen). */
/** The Archive group of project `id`, from the app's project actions; `open` opens a thread. */
export function archiveFor(id: string, a: { archive(id: string, on: boolean): Promise<string | null>; archiveInfo(id: string): ArchiveInfo }, open: (id: string) => void): ProjectArchive {
  return { ...a.archiveInfo(id), set: (on) => a.archive(id, on), open };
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
  return (
    <SetContext.Provider value={{ ...env, readOnly: env.readOnly || !!chip?.offline }}>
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
        hostManage={
          chip || (linked && p.linking) ? (
            <Group title="Other hosts" label="Other hosts" fold={{ id: `project:${p.linking?.group.id ?? p.project.id}:hosts`, open: false, summary: linked ? `Linked on ${members.length} hosts` : chip ? `Only on ${chip.name}` : undefined }}>
              {chip && !linked && <Row title={`Lives on ${chip.name}`} desc="Its folder, its threads and its providers are this host's. A project does not move to another host." />}
              {p.linking && <LinkRows project={p.project} linking={p.linking} tabbed={linked} />}
            </Group>
          ) : undefined
        }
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

function ProjectEditorBody({ project, profiles, projectGroups = [], groupProviders, onOpenGroup, now, onSave, onSetFolder, onDelete, archive, shownHere, host, hostManage, linked, shown, imageTargets }: EditorProps & { /** V0.139, V0.host-tabs: HostTabs (linked) and the offline note, under the header */ host?: ComponentChildren; /** V0.settings-ia: the folded Other hosts group */ hostManage?: ComponentChildren; /** decision 0034: other hosts have this project too */ linked?: boolean; /** decision 0034: the linked project, whose shared values this page shows */ shown?: Project; /** V0.linked-values-sync: the record an image goes to; the front copies it to the other members */ imageTargets: Project[] }) {
  // Decision 0034, 0047: name, colour, icon, quiet hours, priority, agentSettle, toolApproval, approvalRules, groupId and own are the link's; the rest of the page is this host's record.
  if (shown) project = { ...project, name: shown.name, color: shown.color, icon: shown.icon, quiet: shown.quiet, quietNow: shown.quietNow, quietLift: shown.quietLift, priority: shown.priority, agentSettle: shown.agentSettle, toolApproval: shown.toolApproval, approvalRules: shown.approvalRules, groupId: shown.groupId, own: shown.own, groupAt: shown.groupAt, image: shown.image, imageFrom: shown.imageFrom, playbook: shown.playbook, playbookAt: shown.playbookAt };
  const activeGroup = findGroup(projectGroups, project.groupId);
  const resolved = resolveProjectPolicy(project, activeGroup, groupProviders);
  const diffCount = activeGroup ? overrideCount(project) : 0;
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
  // Decision 0047: locally expanded override sections on a grouped project.
  const [openOverride, setOpenOverride] = useState<Partial<Record<InheritableSection, boolean>>>({});
  useEffect(() => {
    setOpenOverride({});
  }, [project.id, project.groupId]);
  const isOverridden = (s: InheritableSection) => !activeGroup || sectionOverridden(project, s) || !!openOverride[s];
  const startOverride = (s: InheritableSection) => {
    if (s === "quiet") setQuiet(resolved.quiet);
    setOpenOverride((o) => ({ ...o, [s]: true }));
  };
  const resetSection = async (s: InheritableSection, fields: string | string[]) => {
    setOpenOverride((o) => ({ ...o, [s]: false }));
    if (sectionOverridden(project, s)) {
      await save(s, { reset: fields });
    }
  };
  const resetAll = async () => {
    setOpenOverride({});
    await save("reset", { reset: "all" });
  };
  // What the owner just picked shows at once; the host's answer replaces it (a refusal puts it back).
  const [color, setColor] = useState<string | null>(null);
  useEffect(() => setColor(null), [project.color]);
  const shownColor = color ?? colorName(project.color, project.name);
  const icon0 = resolveIcon(project.icon, project.name);
  const [tab, setTab] = useState<IconTab>(project.image ? "image" : icon0.kind);
  const [quiet, setQuiet] = useState<QuietHours[]>(() => resolved.quiet);
  const quietKeyRef = useRef(`${project.id ?? ""}:${project.groupId ?? ""}:${project.own?.quiet ? 1 : 0}`);
  const curQuietKey = `${project.id ?? ""}:${project.groupId ?? ""}:${project.own?.quiet ? 1 : 0}`;
  useEffect(() => {
    if (quietKeyRef.current !== curQuietKey) {
      quietKeyRef.current = curQuietKey;
      setQuiet(resolved.quiet);
    }
  }, [curQuietKey, resolved.quiet]);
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
  const saver = useRef(quietSaver<QuietHours[]>((q) => void save("quiet", patchFor("quiet", q))));
  useEffect(() => () => saver.current.flush(), []);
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
      <Group title="Identity" label="Identity">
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
                  if (t === "monogram" && (project.icon?.kind ?? "monogram") !== "monogram") void save("icon", patchFor("icon", { kind: "monogram", value: "" }));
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
          title="Group"
          error={errs.groupId}
          stack
          desc={
            activeGroup ? (
              <>
                Inherits shared settings from {activeGroup.name}.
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
              "Ungrouped: uses its own settings."
            ) : (
              "No groups yet. Create one in Settings → Projects."
            )
          }
          end={
            <select
              aria-label="Group"
              value={pendingGroup ?? project.groupId ?? ""}
              disabled={env.readOnly || !!saving.groupId || (!projectGroups.length && !project.groupId)}
              onChange={async (e) => {
                const v = (e.target as HTMLSelectElement).value;
                setPendingGroup(v);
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
          }
        />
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
      {activeGroup && diffCount > 0 && (
        <div class="pgrp-ban" role="status">
          <span>
            {diffCount === 1 ? `1 setting differs from ${activeGroup.name}` : `${diffCount} settings differ from ${activeGroup.name}`}
          </span>
          <button type="button" class="btn sm" disabled={env.readOnly} onClick={() => void resetAll()}>
            Use group settings
          </button>
        </div>
      )}
      {errs.reset && (
        <div class="seterr" role="alert">
          {errs.reset}
        </div>
      )}
      <Group title="New threads" label="New threads">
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
        {activeGroup && !isOverridden("providers") ? (
          <Row
            class="pgrp-inh"
            title="Providers"
            desc={inheritedProvidersSummary(activeGroup, resolved.providers, profiles)}
            error={errs.defaults}
            end={
              <button type="button" class="btn sm" disabled={env.readOnly} onClick={() => startOverride("providers")}>
                Override
              </button>
            }
          />
        ) : (
          <>
            {activeGroup && (
              <div class="sg-sub pgrp-sub">
                <span>Providers (overrides {activeGroup.name})</span>
                <button type="button" class="lnk pgrp-rst" disabled={env.readOnly} onClick={() => void resetSection("providers", "providers")}>
                  Use {activeGroup.name}'s
                </button>
              </div>
            )}
            <ProjectProvidersEditor project={project} profiles={profiles} initialPolicy={resolved.providers} error={errs.defaults} onSave={(patch) => save("defaults", patch)} />
          </>
        )}
      </Group>
      {/* V0.settings-ia: the two things Fyr does here without asking, named as Settings → Automation names them */}
      {activeGroup && !isOverridden("withoutAsking") ? (
        <Group label="Without asking">
          <Row
            class="pgrp-inh"
            title="Without asking"
            desc={inheritedWithoutAskingSummary(activeGroup)}
            error={errs.withoutAsking}
            end={
              <button type="button" class="btn sm" disabled={env.readOnly} onClick={() => startOverride("withoutAsking")}>
                Override
              </button>
            }
          />
          {rulesRow}
        </Group>
      ) : (
        <Group
          title="Without asking"
          label="Without asking"
          end={
            activeGroup ? (
              <button type="button" class="lnk pgrp-rst" disabled={env.readOnly} onClick={() => void resetSection("withoutAsking", ["agentSettle", "toolApproval"])}>
                Use {activeGroup.name}'s
              </button>
            ) : undefined
          }
        >
          <Row
            title="Agent says done"
            desc={agentSettleLine(shownAgs)}
            error={errs.agentSettle}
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
            desc={toolApprovalLine(shownTapp)}
            error={errs.toolApproval}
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
      )}
      {/* V0.project-playbook: what agents learned about the project; a change goes to one record, as an image does */}
      <PlaybookGroup project={project} target={imageTargets[0]} />
      {activeGroup && !isOverridden("priority") ? (
        <Group label="Priority">
          <Row
            class="pgrp-inh"
            title="Priority"
            desc={inheritedPrioritySummary(activeGroup)}
            error={errs.priority}
            end={
              <button type="button" class="btn sm" disabled={env.readOnly} onClick={() => startOverride("priority")}>
                Override
              </button>
            }
          />
        </Group>
      ) : (
        <Group
          title="Priority"
          label="Priority"
          end={
            activeGroup ? (
              <button type="button" class="lnk pgrp-rst" disabled={env.readOnly} onClick={() => void resetSection("priority", "priority")}>
                Use {activeGroup.name}'s
              </button>
            ) : undefined
          }
        >
          <Row
            title="When hosts are busy"
            desc={priorityLine(shownPrio)}
            error={errs.priority}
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
      )}
      {activeGroup && !isOverridden("quiet") ? (
        <Group title="Quiet hours" end={quietNote(project, now) ?? undefined} class="qfld" label="Quiet hours">
          <Row
            class="pgrp-inh"
            title="Schedule"
            desc={inheritedQuietSummary(activeGroup)}
            end={
              <button type="button" class="btn sm" disabled={env.readOnly} onClick={() => startOverride("quiet")}>
                Override
              </button>
            }
          />
          <QuietNowRow
            manual={project.quietNow}
            lift={project.quietLift}
            quietEnd={project.quietUntil ? Date.parse(project.quietUntil) || 0 : 0}
            now={now}
            onManual={(end) => void save("quiet", patchFor("quietNow", end))}
            onLift={(end) => void save("quiet", patchFor("quietLift", end))}
          />
        </Group>
      ) : (
        <QuietGroup
          value={quiet}
          note={quietNote(project, now)}
          headerEnd={
            activeGroup ? (
              <button type="button" class="lnk pgrp-rst" disabled={env.readOnly} onClick={() => void resetSection("quiet", "quiet")}>
                Use {activeGroup.name}'s
              </button>
            ) : undefined
          }
          now={now}
          manual={project.quietNow}
          onManual={(end) => void save("quiet", patchFor("quietNow", end))}
          lift={project.quietLift}
          quietEnd={project.quietUntil ? Date.parse(project.quietUntil) || 0 : 0}
          onLift={(end) => void save("quiet", patchFor("quietLift", end))}
          onChange={(q) => {
            setQuiet(q);
            saver.current.push(q);
          }}
        />
      )}
      {errs.quiet && (
        <div class="seterr" role="alert">
          {errs.quiet}
        </div>
      )}
      {shownHere && (
        // V0.207, V0.settings-ia: kept in this browser, so it works with no connection and on an offline host's project
        <SetContext.Provider value={{ ...env, readOnly: false }}>
          <Group title="Show on this device" label="Show on this device" foot="A project you turn off is hidden on this device only, and keeps running." how="It leaves this device's inbox, filters, Changes, pickers and notifications; your other devices still show it.">
            <Row label title={`Show ${project.name}`} end={<Switch on={shownHere.on} label={`Show project ${project.name}`} onChange={shownHere.set} />} />
          </Group>
        </SetContext.Provider>
      )}
      {hostManage}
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
    <Group title="Archive" label="Archive" class="parch">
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
