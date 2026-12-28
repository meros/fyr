// Decision 0054, V0.workspace-stacks-ui: Settings → Projects → Stacks sub-pages (`projects/stack/new` and
// `projects/stack/<id>`), shared by desktop Settings and phone Settings screens.
// Stacks are strictly owner-only and host-local: ordered Projects (canonical stack & default ship order) with
// validated EnvSlugs (^[A-Z][A-Z0-9_]*$, exporting FYR_WS_DIR_<SLUG>), TryCmd + explicit Allow switch (reset on
// any edit), RollbackCmd + explicit Allow switch (reset on any edit), optional Notes (<=500 chars), and Delete.

import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { HostInfo } from "../features/hosts/hosts.ts";
import type { HostId } from "../state/hostid.ts";
import type { Project } from "../state/types/project.ts";
import { activeTabId, type HostTabItem } from "../features/hosts/host-tabs.ts";
import { HostTabs } from "../features/hosts/host-tabs-ui.tsx";
import { ProjectIcon } from "../features/projects/project-ui.tsx";
import { findProject, projectRecords, recordOf } from "../features/projects/projects.ts";
import { isArchived } from "../features/inbox/archived.ts";
import {
  MAX_STACK_CMD,
  MAX_STACK_NAME,
  MAX_STACK_NOTES,
  deleteStackAsk,
  envVarName,
  hostDisplayName,
  stackCmdError,
  stackNameError,
  stackNotesError,
  stackProjectsError,
  suggestEnvSlug,
  validEnvSlug,
  type HostLiveSlot,
  type Stack,
  type StackProject,
} from "../features/projects/stacks.ts";
import { useAsk } from "../ui/confirm-ui.tsx";
import { Button, Callout, cx } from "../ui/index.ts";
import { Empty, Group, Row, SaveField, Switch, useSet } from "./settings-rows.tsx";
import { useFront } from "../app/front.ts";

export interface StackActions {
  create(host: HostId, args: Record<string, unknown>): Promise<{ error: string | null; id?: string }>;
  update(host: HostId, args: Record<string, unknown>): Promise<string | null>;
  delete(host: HostId, id: string): Promise<string | null>;
}

/** Editable ordered list of StackProjects with ↑/↓ reordering, EnvSlug validation, and FYR_WS_DIR_<SLUG> preview. */
function StackProjectsEditor({
  items,
  hostProjects,
  allProjects,
  disabled,
  onChange,
}: {
  items: StackProject[];
  hostProjects: Project[];
  allProjects: Project[];
  disabled?: boolean;
  onChange(next: StackProject[]): void;
}) {
  const { phone } = useFront();
  const [addId, setAddId] = useState("");
  const candidates = useMemo(() => hostProjects.filter((p) => p.id && !isArchived(p) && !items.some((x) => x.projectId === p.id)), [hostProjects, items]);

  const move = (idx: number, dir: -1 | 1) => {
    const to = idx + dir;
    if (to < 0 || to >= items.length) return;
    const next = [...items];
    const [picked] = next.splice(idx, 1);
    next.splice(to, 0, picked);
    onChange(next);
  };

  const updateSlug = (idx: number, raw: string) => {
    const val = raw.toUpperCase().replace(/[^A-Z0-9_]/g, "");
    onChange(items.map((it, i) => (i === idx ? { ...it, envSlug: val } : it)));
  };

  const removeAt = (idx: number) => onChange(items.filter((_, i) => i !== idx));

  const addProject = () => {
    if (!addId) return;
    const pr = hostProjects.find((p) => p.id === addId);
    const used = new Set(items.map((x) => x.envSlug).filter(Boolean));
    const slug = suggestEnvSlug(pr?.name || addId, used);
    onChange([...items, { projectId: addId, envSlug: slug }]);
    setAddId("");
  };

  const slugCounts = useMemo(() => {
    const m = new Map<string, number>();
    for (const it of items) {
      const s = it.envSlug.trim();
      if (s) m.set(s, (m.get(s) ?? 0) + 1);
    }
    return m;
  }, [items]);

  return (
    <div class="stk-projs">
      {items.length === 0 ? (
        <Empty text="Add at least one project on this host. Order sets the canonical stack and default ship order." />
      ) : (
        items.map((it, idx) => {
          const pr = recordOf(allProjects, it.projectId) ?? findProject(allProjects, it.projectId);
          const name = pr?.name ?? it.projectId;
          const slug = it.envSlug.trim();
          const badSlug = !validEnvSlug(slug) ? "Use A–Z, 0–9, _ starting with a letter." : (slugCounts.get(slug) ?? 0) > 1 ? `Duplicate slug “${slug}”.` : null;
          return (
            <div key={it.projectId} class={cx("sr stk-pr", badSlug && "bad")} data-stack-project={it.projectId}>
              <div class="stk-pr-top">
                <span class="stk-ord tnum" aria-label={`Position ${idx + 1}`}>
                  {idx + 1}
                </span>
                <ProjectIcon project={pr} name={name} size={22} />
                <span class="sr-t ell">{name}</span>
                <span class="stk-mv">
                  <Button
                    size={phone ? undefined : "xs"}
                    variant="ghost"
                    disabled={disabled || idx === 0}
                    aria-label={`Move ${name} up`}
                    title="Move up"
                    onClick={() => move(idx, -1)}
                  >
                    ↑
                  </Button>
                  <Button
                    size={phone ? undefined : "xs"}
                    variant="ghost"
                    disabled={disabled || idx === items.length - 1}
                    aria-label={`Move ${name} down`}
                    title="Move down"
                    onClick={() => move(idx, 1)}
                  >
                    ↓
                  </Button>
                  <Button
                    size={phone ? undefined : "xs"}
                    variant="ghost"
                    disabled={disabled}
                    aria-label={`Remove ${name} from stack`}
                    onClick={() => removeAt(idx)}
                  >
                    Remove
                  </Button>
                </span>
              </div>
              <div class="stk-slug-row">
                <label class="stk-slug-fld">
                  <span class="setd">Env slug</span>
                  <input
                    class="mono stk-slug-in"
                    value={it.envSlug}
                    maxLength={64}
                    disabled={disabled}
                    aria-label={`Env slug for ${name}`}
                    aria-invalid={!!badSlug}
                    placeholder="ACME_WM"
                    onInput={(e) => updateSlug(idx, (e.target as HTMLInputElement).value)}
                  />
                </label>
                <span class="stk-env-prev mono" title="Environment variable exported to Try and Rollback commands">
                  {envVarName(slug)}
                </span>
              </div>
              {badSlug && (
                <div class="seterr" role="alert">
                  {badSlug}
                </div>
              )}
            </div>
          );
        })
      )}
      {candidates.length > 0 && !disabled && (
        <Row
          title="Add project"
          stack
          class="pgrp-add"
          end={
            <span class="inl">
              <select aria-label="Add project to stack" value={addId} onChange={(e) => setAddId((e.target as HTMLSelectElement).value)}>
                <option value="">Choose a project…</option>
                {candidates.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
              <Button size="sm" class="btn sm" disabled={!addId} onClick={addProject}>
                Add
              </Button>
            </span>
          }
        />
      )}
    </div>
  );
}

/** `projects/stack/new`: create a host-local Stack and land on its editor page. */
export function NewStackPage({
  hosts,
  projects,
  pickedHost,
  onPickHost,
  actions,
  onCancel,
  onCreated,
}: {
  hosts: HostInfo[];
  projects: Project[];
  pickedHost: string | null;
  onPickHost(name: string): void;
  actions: StackActions;
  onCancel(): void;
  onCreated(id: string): void;
}) {
  const env = useSet();
  const { phone } = useFront();
  const addressable = useMemo(() => hosts.filter((h): h is HostInfo & { id: HostId } => !!h.id), [hosts]);
  const multi = addressable.length > 1;
  const hostTabs: HostTabItem[] = addressable.map((h) => ({ id: h.name, name: h.name, label: h.name, offline: !h.online }));
  const activeName = multi ? activeTabId(hostTabs, pickedHost) : addressable[0]?.name;
  const activeHost = addressable.find((h) => h.name === activeName) ?? addressable[0];
  const hostOnline = activeHost?.online !== false;
  const hostProjects = useMemo(() => projectRecords(projects).filter((p) => p.hostId === activeHost?.id && !!p.id), [projects, activeHost?.id]);

  const [name, setName] = useState("");
  const [items, setItems] = useState<StackProject[]>([]);
  const [tryCmd, setTryCmd] = useState("");
  const [rollbackCmd, setRollbackCmd] = useState("");
  const [notes, setNotes] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const nameRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    setItems([]);
  }, [activeHost?.id]);

  /* eslint-disable react-hooks/exhaustive-deps -- focus once on desktop mount only */
  useEffect(() => {
    if (!phone) nameRef.current?.focus();
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */

  const ro = env.readOnly || !hostOnline;

  const submit = async () => {
    if (busy || ro || !activeHost?.id) return;
    const bad =
      stackNameError(name) ??
      stackProjectsError(items) ??
      stackCmdError(tryCmd, "Try command") ??
      stackCmdError(rollbackCmd, "Rollback command") ??
      stackNotesError(notes);
    if (bad) return setErr(bad);
    setBusy(true);
    setErr(null);
    const r = await actions.create(activeHost.id, {
      name: name.trim(),
      projects: items.map((x) => ({ projectId: x.projectId, envSlug: x.envSlug.trim() })),
      ...(tryCmd.trim() ? { tryCmd: tryCmd.trim() } : {}),
      ...(rollbackCmd.trim() ? { rollbackCmd: rollbackCmd.trim() } : {}),
      ...(notes.trim() ? { notes: notes.trim() } : {}),
    });
    setBusy(false);
    if (r.error) return setErr(r.error);
    env.saved();
    if (r.id) onCreated(r.id);
    else onCancel();
  };

  return (
    <div class="pedit">
      {multi && activeHost && (
        <HostTabs items={hostTabs} active={activeHost.name} onPick={onPickHost} label="Stack host" />
      )}
      {activeHost && !hostOnline && (
        <div class="note hnote">
          {activeHost.name} is offline. Stacks live on their host and cannot be created until it is back.
        </div>
      )}
      <Group title="Stack" foot="Stacks are host-local and owner-only. Commands start unapproved; allow them after creating the stack.">
        <Row col>
          <div class="pform">
            <label class="fld">
              <span>Name</span>
              <input
                ref={nameRef}
                value={name}
                maxLength={MAX_STACK_NAME}
                placeholder="acme-wm + acme-bar"
                disabled={ro}
                onInput={(e) => {
                  setName((e.target as HTMLInputElement).value);
                  setErr(null);
                }}
              />
            </label>
          </div>
        </Row>
      </Group>

      <Group title="Projects (in build & ship order)" foot="Order sets the canonical stack order and default ship order. Each project exports FYR_WS_DIR_<SLUG> to Try and Rollback commands.">
        <StackProjectsEditor items={items} hostProjects={hostProjects} allProjects={projects} disabled={ro} onChange={(next) => (setItems(next), setErr(null))} />
      </Group>

      <Group title="Local integration (optional)" foot="Paths are passed exclusively via environment variables: FYR_WS_DIR_<SLUG>, FYR_WS_CACHE_DIR, FYR_WS_MANIFEST, FYR_WS_ID, and FYR_WS_TITLE.">
        <Row col>
          <label class="fld">
            <span>Try command</span>
            <textarea
              class="stk-cmd mono"
              rows={3}
              value={tryCmd}
              maxLength={MAX_STACK_CMD}
              disabled={ro}
              placeholder="CARGO_TARGET_DIR=$FYR_WS_CACHE_DIR/cargo ./scripts/try.sh"
              onInput={(e) => {
                setTryCmd((e.target as HTMLTextAreaElement).value);
                setErr(null);
              }}
            />
          </label>
          <label class="fld">
            <span>Rollback command</span>
            <textarea
              class="stk-cmd mono"
              rows={2}
              value={rollbackCmd}
              maxLength={MAX_STACK_CMD}
              disabled={ro}
              placeholder="./scripts/rollback.sh"
              onInput={(e) => {
                setRollbackCmd((e.target as HTMLTextAreaElement).value);
                setErr(null);
              }}
            />
          </label>
          <label class="fld">
            <span>
              Notes <span class="setd tnum">({[...notes.trim()].length}/{MAX_STACK_NOTES})</span>
            </span>
            <textarea
              class="stk-notes"
              rows={2}
              value={notes}
              maxLength={MAX_STACK_NOTES}
              disabled={ro}
              placeholder="Optional short note shown in workspace agent context (≤500 chars)"
              onInput={(e) => {
                setNotes((e.target as HTMLTextAreaElement).value);
                setErr(null);
              }}
            />
          </label>
        </Row>
      </Group>

      {err && (
        <div class="seterr" role="alert">
          {err}
        </div>
      )}
      <div class="pformb">
        <Button class="btn" onClick={onCancel}>
          Cancel
        </Button>
        <Button variant="primary" class="btn p" loading={busy} disabled={busy || ro} onClick={() => void submit()}>
          Create stack
        </Button>
      </div>
    </div>
  );
}

/** `projects/stack/<id>`: edit a host-local Stack's name, ordered projects & EnvSlugs, Try/Rollback commands + switches, notes, and delete. */
export function StackPage({
  stack,
  projects,
  hosts,
  liveSlot,
  actions,
  onDeleted,
}: {
  stack: Stack;
  projects: Project[];
  hosts: HostInfo[];
  liveSlot?: HostLiveSlot;
  actions: StackActions;
  onDeleted(): void;
}) {
  const env = useSet();
  const ask = useAsk();
  const host = hosts.find((h) => h.id === stack.hostId);
  const hostName = hostDisplayName(stack.hostId, hosts);
  const hostOnline = host?.online !== false;
  const ro = env.readOnly || !hostOnline;
  const hostProjects = useMemo(() => projectRecords(projects).filter((p) => p.hostId === stack.hostId && !!p.id), [projects, stack.hostId]);

  const [errs, setErrs] = useState<Record<string, string | null>>({});
  const setErr = (k: string, e: string | null) => setErrs((x) => ({ ...x, [k]: e }));

  const [items, setItems] = useState<StackProject[]>(() => stack.projects.map((x) => ({ ...x })));
  const [tryCmd, setTryCmd] = useState(stack.tryCmd ?? "");
  const [rollbackCmd, setRollbackCmd] = useState(stack.rollbackCmd ?? "");
  const [notes, setNotes] = useState(stack.notes ?? "");
  const [busyKey, setBusyKey] = useState<string | null>(null);

  const serverProjSig = JSON.stringify(stack.projects);
  useEffect(() => {
    setItems(stack.projects.map((x) => ({ ...x })));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- sync when host stack projects change
  }, [stack.id, serverProjSig]);

  useEffect(() => setTryCmd(stack.tryCmd ?? ""), [stack.id, stack.tryCmd]);
  useEffect(() => setRollbackCmd(stack.rollbackCmd ?? ""), [stack.id, stack.rollbackCmd]);
  useEffect(() => setNotes(stack.notes ?? ""), [stack.id, stack.notes]);

  const projDirty = JSON.stringify(items) !== serverProjSig;
  const tryDirty = tryCmd.trim() !== (stack.tryCmd ?? "").trim();
  const rbDirty = rollbackCmd.trim() !== (stack.rollbackCmd ?? "").trim();
  const notesDirty = notes.trim() !== (stack.notes ?? "").trim();

  const update = async (key: string, patch: Record<string, unknown>): Promise<string | null> => {
    setBusyKey(key);
    const e = await actions.update(stack.hostId, { id: stack.id, ...patch });
    setBusyKey(null);
    setErr(key, e);
    if (!e) env.saved();
    return e;
  };

  const saveProjects = async () => {
    const bad = stackProjectsError(items);
    if (bad) return setErr("projects", bad);
    await update("projects", { projects: items.map((x) => ({ projectId: x.projectId, envSlug: x.envSlug.trim() })) });
  };

  const saveTryCmd = async () => {
    const bad = stackCmdError(tryCmd, "Try command");
    if (bad) return setErr("tryCmd", bad);
    await update("tryCmd", { tryCmd: tryCmd.trim() });
  };

  const saveRollbackCmd = async () => {
    const bad = stackCmdError(rollbackCmd, "Rollback command");
    if (bad) return setErr("rollbackCmd", bad);
    await update("rollbackCmd", { rollbackCmd: rollbackCmd.trim() });
  };

  const saveNotes = async () => {
    const bad = stackNotesError(notes);
    if (bad) return setErr("notes", bad);
    await update("notes", { notes: notes.trim() });
  };

  const tryAllowedShown = !tryDirty && !!stack.tryAllowed;
  const rbAllowedShown = !rbDirty && !!stack.rollbackAllowed;
  const showTryWarn = (!!tryCmd.trim() && !tryAllowedShown) || tryDirty;
  const showRbWarn = (!!rollbackCmd.trim() && !rbAllowedShown) || rbDirty;

  return (
    <div class="pedit">
      {!hostOnline && (
        <div class="note hnote">
          {hostName} is offline. This stack shows as last read and cannot be changed until it is back.
        </div>
      )}
      <Group title="Stack">
        {hosts.length > 1 && <Row title="Host" desc={hostName} />}
        <Row
          title="Name"
          error={errs.name}
          stack
          wide
          class="pname"
          end={
            <SaveField
              value={stack.name}
              label="Stack name"
              check={stackNameError}
              onError={(e) => setErr("name", e)}
              onSave={(v) => update("name", { name: v.trim() })}
            />
          }
        />
        {liveSlot && (
          <Row title="Live slot" desc={`Currently live on ${hostName}.`} />
        )}
      </Group>

      <Group
        title="Projects (canonical stack & ship order)"
        foot="Order sets the canonical stack order and default ship order. Each project exports FYR_WS_DIR_<SLUG> to Try and Rollback commands."
      >
        <StackProjectsEditor items={items} hostProjects={hostProjects} allProjects={projects} disabled={ro} onChange={(next) => (setItems(next), setErr("projects", null))} />
        {errs.projects && (
          <div class="sr seterr" role="alert">
            {errs.projects}
          </div>
        )}
        {projDirty && !ro && (
          <div class="sr stk-savebar">
            <Button size="sm" variant="ghost" disabled={busyKey === "projects"} onClick={() => setItems(stack.projects.map((x) => ({ ...x })))}>
              Reset
            </Button>
            <Button size="sm" variant="primary" loading={busyKey === "projects"} onClick={() => void saveProjects()}>
              Save projects
            </Button>
          </div>
        )}
      </Group>

      <Group
        title="Try command"
        foot="Runs on this host with FYR_WS_DIR_<SLUG>, FYR_WS_CACHE_DIR, FYR_WS_MANIFEST, FYR_WS_ID, and FYR_WS_TITLE in the environment. Editing the command automatically turns off approval."
      >
        <Row col error={errs.tryCmd}>
          <textarea
            class="stk-cmd mono"
            rows={3}
            value={tryCmd}
            maxLength={MAX_STACK_CMD}
            disabled={ro}
            aria-label="Try command"
            placeholder="CARGO_TARGET_DIR=$FYR_WS_CACHE_DIR/cargo ./scripts/try.sh"
            onInput={(e) => {
              setTryCmd((e.target as HTMLTextAreaElement).value);
              setErr("tryCmd", null);
            }}
          />
          {tryDirty && !ro && (
            <div class="stk-savebar">
              <Button size="sm" variant="ghost" disabled={busyKey === "tryCmd"} onClick={() => setTryCmd(stack.tryCmd ?? "")}>
                Cancel
              </Button>
              <Button size="sm" variant="primary" loading={busyKey === "tryCmd"} onClick={() => void saveTryCmd()}>
                Save try command
              </Button>
            </div>
          )}
        </Row>
        {showTryWarn && (
          <div class="sr stk-warn">
            <Callout inline tone="beam" role="status">
              {tryDirty
                ? "Command edited — saving resets Allow try command to off until you approve it again."
                : "Try command is not allowed yet. Review the command above and turn on Allow try command to enable 1-tap Try."}
            </Callout>
          </div>
        )}
        <Row
          label
          title="Allow try command"
          desc={
            !stack.tryCmd && !tryCmd.trim()
              ? "Add a Try command first."
              : tryAllowedShown
                ? `Allowed for this exact command on ${hostName}. Editing resets this switch.`
                : "Off until you explicitly approve the saved command."
          }
          error={errs.tryAllowed}
          end={
            <Switch
              on={tryAllowedShown}
              label="Allow try command"
              disabled={ro || tryDirty || !stack.tryCmd || busyKey === "tryAllowed"}
              onChange={(on) => void update("tryAllowed", { tryAllowed: on })}
            />
          }
        />
      </Group>

      <Group
        title="Rollback command"
        foot="Optional command to undo a live Try build on this host. Editing the command automatically turns off approval."
      >
        <Row col error={errs.rollbackCmd}>
          <textarea
            class="stk-cmd mono"
            rows={2}
            value={rollbackCmd}
            maxLength={MAX_STACK_CMD}
            disabled={ro}
            aria-label="Rollback command"
            placeholder="./scripts/rollback.sh"
            onInput={(e) => {
              setRollbackCmd((e.target as HTMLTextAreaElement).value);
              setErr("rollbackCmd", null);
            }}
          />
          {rbDirty && !ro && (
            <div class="stk-savebar">
              <Button size="sm" variant="ghost" disabled={busyKey === "rollbackCmd"} onClick={() => setRollbackCmd(stack.rollbackCmd ?? "")}>
                Cancel
              </Button>
              <Button size="sm" variant="primary" loading={busyKey === "rollbackCmd"} onClick={() => void saveRollbackCmd()}>
                Save rollback command
              </Button>
            </div>
          )}
        </Row>
        {showRbWarn && (
          <div class="sr stk-warn">
            <Callout inline tone="beam" role="status">
              {rbDirty
                ? "Command edited — saving resets Allow rollback command to off until you approve it again."
                : "Rollback command is not allowed yet. Review the command above and turn on Allow rollback command."}
            </Callout>
          </div>
        )}
        <Row
          label
          title="Allow rollback command"
          desc={
            !stack.rollbackCmd && !rollbackCmd.trim()
              ? "Add a Rollback command first."
              : rbAllowedShown
                ? `Allowed for this exact command on ${hostName}. Editing resets this switch.`
                : "Off until you explicitly approve the saved command."
          }
          error={errs.rollbackAllowed}
          end={
            <Switch
              on={rbAllowedShown}
              label="Allow rollback command"
              disabled={ro || rbDirty || !stack.rollbackCmd || busyKey === "rollbackAllowed"}
              onChange={(on) => void update("rollbackAllowed", { rollbackAllowed: on })}
            />
          }
        />
      </Group>

      <Group title="Notes" foot={`Optional short static note included in workspace context (${[...notes.trim()].length}/${MAX_STACK_NOTES} characters).`}>
        <Row col error={errs.notes}>
          <textarea
            class="stk-notes"
            rows={3}
            value={notes}
            maxLength={MAX_STACK_NOTES}
            disabled={ro}
            aria-label="Stack notes"
            placeholder="Optional short note (≤500 chars)"
            onInput={(e) => {
              setNotes((e.target as HTMLTextAreaElement).value);
              setErr("notes", null);
            }}
          />
          {notesDirty && !ro && (
            <div class="stk-savebar">
              <Button size="sm" variant="ghost" disabled={busyKey === "notes"} onClick={() => setNotes(stack.notes ?? "")}>
                Cancel
              </Button>
              <Button size="sm" variant="primary" loading={busyKey === "notes"} onClick={() => void saveNotes()}>
                Save notes
              </Button>
            </div>
          )}
        </Row>
      </Group>

      <Group danger class="pdel" title="Delete">
        <Row
          title="Delete stack"
          desc={liveSlot ? `Currently live on ${hostName}. Deleting removes the stack and clears its live slot.` : "Workspaces that used this stack keep their projects."}
          error={errs.delete}
          end={
            <Button
              variant="danger"
              class="btn danger"
              disabled={ro || busyKey === "delete"}
              onClick={async () => {
                if (!(await ask(deleteStackAsk(stack, liveSlot, hostName)))) return;
                setBusyKey("delete");
                const e = await actions.delete(stack.hostId, stack.id);
                setBusyKey(null);
                setErr("delete", e);
                if (!e) onDeleted();
              }}
            >
              Delete stack…
            </Button>
          }
        />
      </Group>
    </div>
  );
}
