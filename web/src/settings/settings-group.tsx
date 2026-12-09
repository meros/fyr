// Decision 0047 (PR 5), V0.project-groups-ui: Group sub-pages (`projects/group/new` and `projects/group/<id>`),
// shared by desktop Settings and the phone's Settings screens.
import { useEffect, useRef, useState } from "preact/hooks";
import type { HostInfo, HostProfiles } from "../hosts.ts";
import type { HostId } from "../hostid.ts";
import type { Project, ProjectGroup, ProviderPolicy, QuietHours } from "../types.ts";
import { activeTabId, type HostTabItem } from "../host-tabs.ts";
import { HostTabs } from "../host-tabs-ui.tsx";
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
} from "../projects.ts";
import { deleteGroupAsk, findGroup, groupMembers, groupMembersWord, groupNameError } from "../project-groups.ts";
import { policyPatch, type NormalizedPolicy } from "../provider-policy.ts";
import { ProviderPolicyEditor } from "../provider-policy-ui.tsx";
import { ProjectIcon } from "../project-ui.tsx";
import { cleanWindow, quietList, quietSaver } from "../quiet.ts";
import { QuietGroup } from "../quiet-ui.tsx";
import { useAsk } from "../confirm-ui.tsx";
import { Empty, Group, Row, SaveField, Seg, SetContext, useSet } from "./settings-rows.tsx";
import { isArchived } from "../archived.ts";

export interface GroupActions {
  saveGroup(args: Record<string, unknown>): Promise<{ error: string | null; id?: string }>;
  deleteGroup(id: string): Promise<string | null>;
  setGroupProviders(host: HostId, groupId: string, policy: Record<string, unknown> | null): Promise<string | null>;
  setProjectGroup(projectId: string, groupId: string | null): Promise<string | null>;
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
  const [name, setName] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);

  /* eslint-disable react-hooks/exhaustive-deps -- focus once on desktop mount only */
  useEffect(() => {
    if (!env.phone) inputRef.current?.focus();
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
            <button type="button" class="btn" onClick={onCancel}>
              Cancel
            </button>
            <button type="button" class="btn p" disabled={busy || env.readOnly} onClick={() => void submit()}>
              Create group
            </button>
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

  const [quiet, setQuiet] = useState<QuietHours[]>(() => quietList(group.quiet));
  const quietRef = useRef(group.id);
  useEffect(() => {
    if (quietRef.current !== group.id) {
      quietRef.current = group.id;
      setQuiet(quietList(group.quiet));
    }
  }, [group.id, group.quiet]);
  const saver = useRef(
    quietSaver<QuietHours[]>((q) => {
      void save("quiet", { quiet: q.length ? q.map(cleanWindow) : null });
    }),
  );
  useEffect(() => () => saver.current.flush(), []);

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

      <Group title="Members" label="Members" end={<span class="pgrp-cnt">{groupMembersWord(members.length)}</span>} foot="Projects in this group inherit the settings below unless they override a section.">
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
              desc={memberSubtitle(m)}
              end={
                <button
                  type="button"
                  class="btn sm"
                  disabled={env.readOnly || memberBusy === m.id}
                  onClick={() => void assignProject(m.id!, null)}
                >
                  Remove
                </button>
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
                <button type="button" class="btn sm" disabled={!addPick || !!memberBusy} onClick={() => addPick && void assignProject(addPick, group.id)}>
                  Add
                </button>
              </span>
            }
          />
        )}
      </Group>

      <Group
        title="Providers"
        label="Providers"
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

      <Group title="Without asking" label="Without asking">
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

      <Group title="Priority" label="Priority">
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
        value={quiet}
        onChange={(q) => {
          setQuiet(q);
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
            <button
              type="button"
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
            </button>
          }
        />
      </Group>
    </div>
  );
}
