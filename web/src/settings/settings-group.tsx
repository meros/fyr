// Decision 0047 (PR 5), V0.project-groups-ui: Group sub-pages (`projects/group/new` and `projects/group/<id>`),
// shared by desktop Settings and the phone's Settings screens.
import { useEffect, useRef, useState } from "preact/hooks";
import type { HostInfo, HostProfiles } from "../features/hosts/hosts.ts";
import type { HostId } from "../state/hostid.ts";
import type { Project, ProjectGroup, ProviderPolicy, QuietHours } from "../state/types/project.ts";
import { activeTabId, type HostTabItem } from "../features/hosts/host-tabs.ts";
import { HostTabs } from "../features/hosts/host-tabs-ui.tsx";
import {
  agentSettleLine,
  agentSettleOf,
  colorVar,
  priorityLine,
  priorityOf,
  projectSubtitle,
  settingsProjects,
  toolApprovalLine,
  toolApprovalOf,
  type AgentSettle,
  type ProjectPriority,
  type ToolApproval,
} from "../features/projects/projects.ts";
import { deleteGroupAsk, differences, findGroup, groupMembers, groupMembersWord, groupNameError, quietWords, resetTargets } from "../features/projects/project-groups.ts";
import { policyPatch, type NormalizedPolicy } from "../features/providers/provider-policy.ts";
import { ProviderPolicyEditor } from "../features/providers/provider-policy-ui.tsx";
import { Button } from "../ui/index.ts";
import { ProjectIcon } from "../features/projects/project-ui.tsx";
import { cleanWindow, quietKey, quietList, quietSaver } from "../features/snooze-quiet/quiet.ts";
import { QuietGroup } from "../features/snooze-quiet/quiet-ui.tsx";
import { useAsk } from "../ui/confirm-ui.tsx";
import { Empty, Group, Row, SaveField, Seg, SetContext, useSet, type Fold } from "./settings-rows.tsx";
import { isArchived } from "../features/inbox/archived.ts";
import { useFront } from "../app/front.ts";

export interface GroupActions {
  saveGroup(args: Record<string, unknown>): Promise<{ error: string | null; id?: string }>;
  deleteGroup(id: string): Promise<string | null>;
  setGroupProviders(host: HostId, groupId: string, policy: Record<string, unknown> | null): Promise<string | null>;
  setProjectGroup(projectId: string, groupId: string | null): Promise<string | null>;
  /** V0.multi-project-scope: a member's Use <group>'s: a reset on one of its records */
  resetProject?(recordId: string, reset: "all" | "providers" | string[]): Promise<string | null>;
}

/** `projects/group/new`: create a new project group and land on its page. */
export function NewGroupPage({
  onCancel,
  onCreate,
}: {
  onCancel(): void;
  onCreate(name: string): Promise<string | null>;
}) {
  const env = useSet();
  const { phone } = useFront();
  const [name, setName] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);

  /* eslint-disable react-hooks/exhaustive-deps -- focus once on desktop mount only */
  useEffect(() => {
    if (!phone) inputRef.current?.focus();
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */

  const submit = async () => {
    if (busy || env.readOnly) return;
    const bad = groupNameError(name);
    if (bad) {
      inputRef.current?.focus();
      return setErr(bad);
    }
    setBusy(true);
    setErr(null);
    const e = await onCreate(name.trim());
    setBusy(false);
    if (e) setErr(e);
  };

  return (
    <Group title="New group" foot="Groups share quiet hours, priority, approvals and provider rules across projects. Projects stay ungrouped until you add them.">
      <Row col>
        <div class="pform">
          <label class="fld">
            <span>Name</span>
            <input
              ref={inputRef}
              value={name}
              placeholder="Personal, Acme, Beta…"
              disabled={env.readOnly}
              autocapitalize="sentences"
              onInput={(e) => {
                setName((e.target as HTMLInputElement).value);
                setErr(null);
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.isComposing && !e.metaKey && !e.ctrlKey) {
                  e.preventDefault();
                  void submit();
                }
              }}
            />
          </label>
          {err && (
            <div class="err prose" role="alert">
              {err}
            </div>
          )}
          <div class="pformb">
            <Button class="btn" onClick={onCancel}>
              Cancel
            </Button>
            <Button variant="primary" class="btn p" disabled={busy || env.readOnly} onClick={() => void submit()}>
              Create group
            </Button>
          </div>
        </div>
      </Row>
    </Group>
  );
}

export interface GroupPageProps {
  group: ProjectGroup;
  allGroups: ProjectGroup[];
  projects: Project[];
  hosts: HostInfo[];
  profilesByHost: HostProfiles;
  groupProvidersByHost: Record<string, Record<string, ProviderPolicy>>;
  pickedHost: string | null;
  onPickHost(name: string): void;
  actions: GroupActions;
  onOpenProject(id: string): void;
  onDeleted(): void;
}

/** `projects/group/<id>`: edit a replicated project group's name, members, host-local providers, and shared policies. */
export function GroupPage(p: GroupPageProps) {
  const { group, allGroups, projects, hosts, profilesByHost, groupProvidersByHost, pickedHost, onPickHost, actions, onOpenProject, onDeleted } = p;
  const env = useSet();
  const ask = useAsk();
  const [errs, setErrs] = useState<Record<string, string | null>>({});
  const err = (k: string, e: string | null) => setErrs((x) => ({ ...x, [k]: e }));

  const save = async (k: string, patch: Record<string, unknown>): Promise<string | null> => {
    const r = await actions.saveGroup({ id: group.id, ...patch });
    err(k, r.error);
    if (!r.error) env.saved();
    return r.error;
  };

  // Optimistic controls matching ProjectEditor.
  const [prio, setPrio] = useState<ProjectPriority | null>(null);
  useEffect(() => setPrio(null), [group.priority]);
  const shownPrio = prio ?? priorityOf(group);

  const [ags, setAgs] = useState<AgentSettle | null>(null);
  useEffect(() => setAgs(null), [group.agentSettle]);
  const shownAgs = ags ?? agentSettleOf(group);

  const [tapp, setTapp] = useState<ToolApproval | null>(null);
  useEffect(() => setTapp(null), [group.toolApproval]);
  const shownTapp = tapp ?? toolApprovalOf(group);

  const [strict, setStrict] = useState<boolean | null>(null);
  useEffect(() => setStrict(null), [group.strictProviders]);
  const shownStrict = strict ?? !!group.strictProviders;

  // V0.multi-project-scope: the schedule shows the group as the host sends it, so a change made on another device shows
  // at once; from the owner's first edit it shows theirs until the host sends back what was saved last (as on a
  // project's page). It was read once per group, so an edit elsewhere left stale windows here to be saved back.
  const [quietEdit, setQuietEdit] = useState<QuietHours[] | null>(null);
  const hostQuiet = quietKey(quietList(group.quiet));
  const hostQuietRef = useRef(hostQuiet);
  hostQuietRef.current = hostQuiet;
  const sentQuiet = useRef<string | null>(null);
  const inflight = useRef<Promise<unknown> | null>(null);
  const saveRef = useRef(save);
  saveRef.current = save;
  const saver = useRef(
    quietSaver<QuietHours[]>((q) => {
      const key = quietKey(q);
      if (key === hostQuietRef.current) return setQuietEdit(null); // back to what the group has: nothing to send
      sentQuiet.current = key;
      const pr = saveRef.current("quiet", { quiet: q.length ? q.map(cleanWindow) : null }).finally(() => {
        if (inflight.current !== pr) return;
        inflight.current = null;
        if (hostQuietRef.current === sentQuiet.current && !saver.current.pending()) setQuietEdit(null);
      });
      inflight.current = pr;
    }),
  );
  useEffect(() => () => saver.current.flush(), []);
  useEffect(() => {
    if (quietEdit && !saver.current.pending() && !inflight.current) setQuietEdit(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only an answer from the host clears the edit
  }, [hostQuiet]);
  const quiet = quietEdit ?? quietList(group.quiet);

  // Members and quick-add candidates (active projects across hosts; archived members still count for delete).
  const allSaved = settingsProjects(projects);
  const members = groupMembers(group.id, allSaved);
  const candidates = allSaved.filter((x) => !isArchived(x) && x.groupId !== group.id);
  const [addPick, setAddPick] = useState("");
  const [memberBusy, setMemberBusy] = useState<string | null>(null);

  const assignProject = async (projectId: string, nextGroupId: string | null) => {
    setMemberBusy(projectId);
    const e = await actions.setProjectGroup(projectId, nextGroupId);
    setMemberBusy(null);
    err("members", e);
    if (!e) {
      env.saved();
      if (nextGroupId) setAddPick("");
    }
  };

  // V0.multi-project-scope: what a member sets itself, and its way back to the group's (resetTargets says which records
  // of a linked member get which reset). A member on an offline host waits for it.
  const onlineRec = (m: Project) => hosts.find((h) => h.id === m.hostId)?.online !== false;
  const resetMember = async (m: Project) => {
    if (!actions.resetProject) return;
    const ts = resetTargets(m, onlineRec, "all");
    if (!ts.length) return err("members", `The host that holds ${m.name}'s group settings is offline. Try again when it is back.`);
    setMemberBusy(m.id!);
    const es = await Promise.all(ts.map((t) => actions.resetProject!(t.id, t.reset)));
    setMemberBusy(null);
    const e = es.find((x) => x) ?? null;
    err("members", e);
    if (!e) env.saved();
  };

  // Host tabs for host-local group provider policies (Decision 0047 §1, §4).
  const addressableHosts = hosts.filter((h): h is HostInfo & { id: HostId } => !!h.id);
  const multi = addressableHosts.length > 1;
  const hostTabItems: HostTabItem[] = addressableHosts.map((h) => ({
    id: h.name,
    name: h.name,
    label: h.name,
    offline: !h.online,
  }));
  const activeHostName = multi ? activeTabId(hostTabItems, pickedHost) : addressableHosts[0]?.name;
  const activeHost = addressableHosts.find((h) => h.name === activeHostName) ?? addressableHosts[0];
  const activeProfiles = (activeHost?.id && profilesByHost[activeHost.id]) || [];
  const rawHostPolicy = (activeHost?.id && groupProvidersByHost[activeHost.id]?.[group.id]) || undefined;
  const normalizedPolicy: NormalizedPolicy = {
    ...(rawHostPolicy ?? {}),
    primary: rawHostPolicy?.primary ?? [],
    fallback: rawHostPolicy?.fallback ?? [],
  };

  const saveHostPolicy = async (next: ProviderPolicy): Promise<string | null> => {
    if (!activeHost?.id) return "No host selected";
    const cleaned = policyPatch({ ...next, strict: undefined });
    const e = await actions.setGroupProviders(activeHost.id, group.id, cleaned ? (cleaned as Record<string, unknown>) : null);
    err("providers", e);
    if (!e) env.saved();
    return e;
  };

  const toggleStrict = async (on: boolean) => {
    setStrict(on);
    const e = await save("strict", { strictProviders: on });
    if (e) setStrict(null);
  };

  const multiHostList = hosts.length > 1;
  const memberSubtitle = (x: Project) => {
    const sub = projectSubtitle(x);
    return multiHostList && !x.members && x.host ? `${x.host} · ${sub}` : sub;
  };

  // V0.project-settings-summary: each shared setting shuts to one row: what the group sets, and which members set their
  // own instead. The device remembers which the owner keeps open, for every group alike (not the project page's).
  const setOwn = (has: (m: Project) => boolean) => {
    const own = members.filter(has).map((m) => m.name);
    if (!own.length) return members.length ? "Every member follows it" : null;
    return own.length === 1 ? `${own[0]} sets its own` : `${own.length} members set their own`;
  };
  const gfold = (id: string, value: string, src: string | null): Fold => ({ id: `group-section:${id}`, open: false, row: { value, ...(src ? { source: src } : {}) } });
  const provWords = (() => {
    const names: string[] = [];
    for (const e of [...normalizedPolicy.primary, ...normalizedPolicy.fallback]) {
      const n = activeProfiles.find((x) => x.id === e.profile)?.name ?? e.profile;
      if (n && !names.includes(n)) names.push(n);
    }
    return `${names.length ? names.join(", ") : "None listed"}${multi && activeHost ? ` on ${activeHost.name}` : ""}${shownStrict ? " · listed providers only" : ""}`;
  })();

  return (
    <div class="pedit">
      <Group title="Group" label="Group">
        <Row
          title="Name"
          error={errs.name}
          stack
          wide
          class="pname"
          end={<SaveField value={group.name} label="Group name" check={groupNameError} onError={(e) => err("name", e)} onSave={(v) => save("name", { name: v.trim() })} />}
        />
      </Group>

      <Group title="Members" label="Members" end={<span class="pgrp-cnt">{groupMembersWord(members.length)}</span>} foot="Projects in this group follow the settings below, except where a project sets its own.">
        {errs.members && (
          <div class="seterr" role="alert">
            {errs.members}
          </div>
        )}
        {members.length === 0 ? (
          <Empty text="No projects in this group yet." />
        ) : (
          members.map((m) => (
            <Row
              key={m.id}
              class="pgrp-mem"
              lead={<ProjectIcon project={m} name={m.name} size={24} />}
              title={
                <button type="button" class="lnk pgrp-plink" style={{ "--pc": colorVar(m.color, m.name) }} onClick={() => onOpenProject(m.id!)}>
                  {m.name}
                </button>
              }
              desc={<MemberDesc m={m} sub={memberSubtitle(m)} diffs={differences(m, allGroups, multiHostList)} group={group.name} offline={!resetTargets(m, onlineRec, "all").length} busy={memberBusy === m.id} onReset={actions.resetProject ? () => void resetMember(m) : undefined} />}
              end={
                <Button
                  size="sm"
                  class="btn sm"
                  disabled={env.readOnly || memberBusy === m.id}
                  onClick={() => void assignProject(m.id!, null)}
                >
                  Remove
                </Button>
              }
            />
          ))
        )}
        {candidates.length > 0 && !env.readOnly && (
          <Row
            title="Add project"
            stack
            class="pgrp-add"
            end={
              <span class="inl">
                <select aria-label="Add project to group" value={addPick} onChange={(e) => setAddPick((e.target as HTMLSelectElement).value)}>
                  <option value="">Choose a project…</option>
                  {candidates.map((c) => {
                    const other = findGroup(allGroups, c.groupId);
                    const where = multiHostList && !c.members && c.host ? ` · ${c.host}` : "";
                    const cur = other ? ` (in ${other.name})` : "";
                    return (
                      <option key={c.id} value={c.id}>
                        {c.name}
                        {where}
                        {cur}
                      </option>
                    );
                  })}
                </select>
                <Button size="sm" class="btn sm" disabled={!addPick || !!memberBusy} onClick={() => addPick && void assignProject(addPick, group.id)}>
                  Add
                </Button>
              </span>
            }
          />
        )}
      </Group>

      <Group
        title="Providers"
        label="Providers"
        fold={gfold("providers", provWords, setOwn((m) => (m.members ?? [m]).some((r) => r.ownProviders)))}
        foot={
          multi
            ? "Primary and Fallback providers are stored per host. Only allow listed providers applies on every host."
            : "Shared provider policy for projects in this group."
        }
      >
        {multi && activeHost && (
          <div class="pgrp-htabs">
            <HostTabs items={hostTabItems} active={activeHost.name} onPick={onPickHost} label="Group provider hosts" />
          </div>
        )}
        {activeHost && !activeHost.online && (
          <div class="note hnote pgrp-off">
            {activeHost.name} is offline. Its provider list shows as last read and cannot be changed until it is back.
          </div>
        )}
        <SetContext.Provider value={{ ...env, readOnly: env.readOnly || (!!activeHost && !activeHost.online) }}>
          <ProviderPolicyEditor
            policy={normalizedPolicy}
            profiles={activeProfiles}
            error={errs.providers}
            resetKey={`${group.id}:${activeHost?.id ?? ""}`}
            onSave={saveHostPolicy}
            strictControl={{
              on: shownStrict,
              crossHost: true,
              disabled: env.readOnly,
              error: errs.strict,
              onChange: (on) => void toggleStrict(on),
            }}
          />
        </SetContext.Provider>
      </Group>

      <Group title="Without asking" label="Without asking" fold={gfold("auto", `Agent says done: ${shownAgs === "auto" ? "Settle" : "Ask me"} · Tool approvals: ${shownTapp === "auto" ? "Auto-judge" : "Ask me"}`, setOwn((m) => !!m.own?.agentSettle || !!m.own?.toolApproval))}>
        <Row
          title="Agent says done"
          desc={agentSettleLine(shownAgs)}
          error={errs.agentSettle}
          stack
          end={
            <Seg
              label="Agent says done"
              value={shownAgs}
              disabled={env.readOnly}
              options={[
                { value: "ask", label: "Ask me" },
                { value: "auto", label: "Settle" },
              ]}
              onChange={async (v) => {
                setAgs(v);
                if (await save("agentSettle", { agentSettle: v === "auto" ? "auto" : null })) setAgs(null);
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
              disabled={env.readOnly}
              options={[
                { value: "ask", label: "Ask me" },
                { value: "auto", label: "Auto-judge" },
              ]}
              onChange={async (v) => {
                setTapp(v);
                if (await save("toolApproval", { toolApproval: v === "auto" ? "auto" : null })) setTapp(null);
              }}
            />
          }
        />
      </Group>

      <Group title="Priority" label="Priority" fold={gfold("priority", shownPrio[0].toUpperCase() + shownPrio.slice(1), setOwn((m) => !!m.own?.priority))}>
        <Row
          title="When hosts are busy"
          desc={priorityLine(shownPrio)}
          error={errs.priority}
          stack
          end={
            <Seg
              label="Priority"
              value={shownPrio}
              disabled={env.readOnly}
              options={[
                { value: "low", label: "Low" },
                { value: "normal", label: "Normal" },
                { value: "high", label: "High" },
              ]}
              onChange={async (v) => {
                setPrio(v);
                if (await save("priority", { priority: v === "normal" ? null : v })) setPrio(null);
              }}
            />
          }
        />
      </Group>

      {/* Standing schedule windows ONLY on groups (no QuietNow/QuietLift: Decision 0047 §1, §4) */}
      <QuietGroup
        fold={gfold("quiet", quietWords(quiet), setOwn((m) => !!m.own?.quiet))}
        value={quiet}
        onChange={(q) => {
          setQuietEdit(q);
          saver.current.push(q);
        }}
      />
      {errs.quiet && (
        <div class="seterr" role="alert">
          {errs.quiet}
        </div>
      )}

      <Group danger class="pdel" title="Delete">
        <Row
          title="Delete group"
          desc={
            members.length === 0
              ? "No projects are in this group."
              : `Its ${groupMembersWord(members.length)} ${members.length === 1 ? "keeps its" : "keep their"} current settings independently.`
          }
          error={errs.delete}
          end={
            <Button
              variant="danger"
              class="btn danger"
              disabled={env.readOnly}
              onClick={async () => {
                if (!(await ask(deleteGroupAsk(group, members.length)))) return;
                const e = await actions.deleteGroup(group.id);
                err("delete", e);
                if (!e) onDeleted();
              }}
            >
              Delete…
            </Button>
          }
        />
      </Group>
    </div>
  );
}

/** A member row's text (V0.multi-project-scope): where it lives, then what it sets itself with the way back to the
 *  group's, as a link at the end of the line: the row's end already holds Remove, and two buttons do not fit 360 px. */
function MemberDesc({ m, sub, diffs, group, offline, busy, onReset }: { m: Project; sub: string; diffs: string[]; group: string; offline: boolean; busy: boolean; onReset?(): void }) {
  const env = useSet();
  if (!diffs.length) return <>{sub}</>;
  return (
    <>
      {sub}
      <span class="pgrp-mdiff" data-project={m.id}>
        {" "}
        · Differs: {diffs.join(", ")}.
        {onReset && (
          <>
            {" "}
            <button type="button" class="lnk pgrp-mrst" disabled={env.readOnly || busy || offline} title={offline ? "The host that holds its group settings is offline." : undefined} onClick={onReset}>
              Use {group}'s
            </button>
          </>
        )}
      </span>
    </>
  );
}
