// Decision 0054, V0.workspace-stacks-ui: 1-press `Save as stack…` compact Overlay (modal on desktop, bottom sheet on
// phone) opened from Workspace Details tab or `⋯` menu whenever a workspace has >=2 projects and no stackId.
// Pre-fills ws.Projects with auto-suggested EnvSlugs and optional TryCmd, creates the Stack, and attaches it to the
// workspace in one step. V0.stack-explains-itself: says what a stack is for first; the folder names are folded.

import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { Project } from "../../state/types/project.ts";
import type { Goal } from "./goal-decode.ts";
import { findProject, recordOf } from "../projects/projects.ts";
import { ProjectIcon } from "../projects/project-ui.tsx";
import {
  MAX_STACK_CMD,
  MAX_STACK_NAME,
  STACK_INTRO,
  buildStackProjects,
  stackCmdError,
  stackNameError,
  stackProjectsError,
  stackSampleCommand,
  tryCommandHelp,
  type StackProject,
} from "../projects/stacks.ts";
import { StackNames } from "../projects/stack-names-ui.tsx";
import { Button, Input, cx } from "../../ui/index.ts";
import { Overlay } from "../../ui/Overlay.tsx";
import { useFront } from "../../app/front.ts";

export interface SaveStackOverlayProps {
  g: Goal;
  projects: Project[];
  onClose(): void;
  /** Creates the stack (and optionally allows tryCmd if owner checked allowTry), then attaches stackId to g. Returns error or null. */
  onSave(args: { name: string; projects: StackProject[]; tryCmd: string; allowTry: boolean }): Promise<string | null>;
}

export function SaveStackOverlay({ g, projects, onClose, onSave }: SaveStackOverlayProps) {
  const { phone } = useFront();
  const defaultItems = useMemo(() => buildStackProjects(g.projects, projects), [g.projects, projects]);
  const defaultName = useMemo(() => {
    const names = defaultItems.map((it) => (recordOf(projects, it.projectId) ?? findProject(projects, it.projectId))?.name ?? it.projectId);
    return names.join(" + ").slice(0, MAX_STACK_NAME);
  }, [defaultItems, projects]);

  const [name, setName] = useState(defaultName);
  const [items, setItems] = useState<StackProject[]>(defaultItems);
  const [tryCmd, setTryCmd] = useState("");
  const [allowTry, setAllowTry] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const nameRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!phone) nameRef.current?.focus();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- focus once on desktop open
  }, []);

  const sample = stackSampleCommand(items, "./scripts/try.sh");

  const submit = async () => {
    if (busy) return;
    const bad = stackNameError(name) ?? stackProjectsError(items) ?? stackCmdError(tryCmd, "Try command");
    if (bad) return setErr(bad);
    setBusy(true);
    setErr(null);
    const e = await onSave({
      name: name.trim(),
      projects: items.map((x) => ({ projectId: x.projectId, envSlug: x.envSlug.trim() })),
      tryCmd: tryCmd.trim(),
      allowTry: !!tryCmd.trim() && allowTry,
    });
    setBusy(false);
    if (e) return setErr(e);
    onClose();
  };

  const body = (
    <div class={cx("gk ws-savestk", phone && "phone")} data-fyr-busy="">
      <p class="gk-h">{STACK_INTRO}</p>
      <label class="ws-fld">
        <span>Stack name</span>
        <Input
          ref={nameRef}
          value={name}
          maxLength={MAX_STACK_NAME}
          aria-label="Stack name"
          placeholder="acme-wm + acme-bar"
          onInput={(e) => {
            setName((e.currentTarget as HTMLInputElement).value);
            setErr(null);
          }}
        />
      </label>
      <div class="ws-fld">
        <span>Projects, in order</span>
        <ol class="ws-stk-list">
          {items.map((it, idx) => {
            const pr = recordOf(projects, it.projectId) ?? findProject(projects, it.projectId);
            const pname = pr?.name ?? it.projectId;
            return (
              <li key={it.projectId} class="ws-stk-row">
                <span class="tnum">{idx + 1}</span>
                <ProjectIcon project={pr} name={pname} size={18} />
                <b class="ell">{pname}</b>
              </li>
            );
          })}
        </ol>
      </div>
      <label class="ws-fld">
        <span>Try command (optional)</span>
        <span class="ws-fld-d">{tryCommandHelp(items, projects)}</span>
        <textarea
          class="ws-stk-cmd mono"
          rows={sample.length > 50 ? 4 : 2} // the whole sample shows on a 320 px phone
          aria-label="Try command"
          value={tryCmd}
          maxLength={MAX_STACK_CMD}
          placeholder={sample}
          onInput={(e) => {
            const v = (e.target as HTMLTextAreaElement).value;
            setTryCmd(v);
            if (!v.trim()) setAllowTry(false);
            setErr(null);
          }}
        />
      </label>
      {tryCmd.trim() && (
        <label class="gk-r">
          <input type="checkbox" checked={allowTry} onChange={(e) => setAllowTry((e.target as HTMLInputElement).checked)} />
          <span class="gt-t">
            <b>Allow try command now</b>
            <span>For exactly this text. An edit takes the permission away.</span>
          </span>
        </label>
      )}
      <StackNames
        items={items}
        projects={projects}
        hasCommand={!!tryCmd.trim()}
        onChange={(next) => {
          setItems(next);
          setErr(null);
        }}
      />
      {err && (
        <div class="ws-err" role="alert">
          {err}
        </div>
      )}
      <div class="gk-f">
        <Button variant="ghost" disabled={busy} onClick={onClose}>
          Cancel
        </Button>
        <Button variant="primary" loading={busy} disabled={busy} onClick={() => void submit()}>
          Save &amp; attach stack
        </Button>
      </div>
    </div>
  );

  return (
    <Overlay title="Save as stack" sheetLabel="Save as stack" onClose={onClose} wide>
      {phone ? body : <div class="db">{body}</div>}
    </Overlay>
  );
}
