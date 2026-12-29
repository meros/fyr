// V0.runs-on-sheet, decision 0055: "What runs this thread", the one control for the provider, the model, the effort and
// the host. A model or effort change on the thread's provider applies in place; another provider or host moves the
// thread (V0.45, V0.trans-host-handover), and Fyr picks how the conversation goes over. One form in the desktop's dialog
// and the phone's sheet; it opens only from the owner's own press.
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import type { Profile, Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { effectivePlan, gitLimitationNote, planGuess, suggestTargetFolder, type CrossHostHandoverArgs, type HandoverPlan } from "./handover.ts";
import { awayPick, choosePick, contextLine, modelArgs, moveWaits, ownPick, runsOnButton, runsOnChange, runsOnChoices, sameProviderOn, type RunsOnPick, type RunsOnStart } from "./runs-on.ts";
import { handoverPick, mappingLine, modelName } from "../providers/model-choice.ts";
import { EffortSelect, ModelSelect } from "../providers/model-choice-ui.tsx";
import { useLinkedAccounts } from "../providers/quota-ui.tsx";
import { effortsFor } from "../providers/providers.ts";
import { Button } from "../../ui/index.ts";
import { Overlay } from "../../ui/Overlay.tsx";
import { useApi } from "../../api/api-context.ts";
import { HostField, ProfilesContext, useHosts } from "../hosts/host-pick-ui.tsx";
import { hostChoices, hostOfflineNote, profilesOf } from "../hosts/hosts.ts";
import { useFolderPick } from "../projects/folder-picker.tsx";
import { useDirectory } from "../projects/project-ui.tsx";
import { findGroup } from "../projects/project-groups.ts";
import { SCRATCH_LABEL, projectRecords, recordOf } from "../projects/projects.ts";
import { strictEmptyError } from "../providers/provider-policy.ts";
import { tildePath } from "../projects/paths.ts";
import type { HostId } from "../../state/hostid.ts";
import { useFront } from "../../app/front.ts";

interface RunsOnProps {
  t: Thread;
  /** the profiles of the thread's host (fallback when ProfilesContext is empty in isolated tests) */
  profiles: Profile[];
  /** all known projects (for linked-project / matching-repo target folder suggestions across hosts) */
  projects?: Project[];
  onClose(): void;
  /** where it starts; the thread's own provider and model unless a quota wait opened it */
  start?: RunsOnStart;
  /** runs thread.setModel: the model or effort on the thread's own provider; resolves to an error text, or null */
  onModel(args: { model?: string; effort?: string }): Promise<string | null>;
  /** runs thread.handover on the same host; resolves to an error text, or null */
  onConfirm(profile: string, model: string, effort: string): Promise<string | null>;
  /** runs front.threadHandover across hosts (decision 0039); resolves to an error text, or null */
  onConfirmHost?(args: CrossHostHandoverArgs): Promise<string | null>;
  /** V0.quota-account-out: the other threads waiting on the same account's quota; one press can hand them over too */
  also?: Thread[];
  /** runs threads.handover for this thread and `also` in one press; resolves to an error text, or null */
  onConfirmMany?(profile: string, moves: { id: string; title: string; model: string; effort: string }[]): Promise<string | null>;
}

async function fetchPlan(api: ReturnType<typeof useApi>, t: Thread, profile: string): Promise<HandoverPlan> {
  // The mock client and old hosts have no plan: a guess stands in.
  const r = await api.handoverPlan?.(t.hostId, t.id, profile);
  return r?.ok ? r.data : planGuess(t);
}

export function RunsOnForm(p: RunsOnProps) {
  const { phone } = useFront();
  const api = useApi();
  const { hosts, now } = useHosts();
  const allProfiles = useContext(ProfilesContext);
  const accounts = useLinkedAccounts();
  const directory = useDirectory();
  const folderPicker = useFolderPick();
  const hostOpts = hostChoices(hosts);
  const canPickHost = !!p.onConfirmHost && hostOpts.length > 1;

  const [targetHost, setTargetHost] = useState<HostId>(p.t.hostId);
  const [projectId, setProjectId] = useState("");
  const crossHost = targetHost !== p.t.hostId;
  const hostProfiles = crossHost ? profilesOf({ hostId: targetHost }, allProfiles) : p.profiles;
  const srcProject = p.t.projectId ? recordOf(p.projects ?? [], p.t.projectId) : undefined;
  const activeProject = crossHost
    ? (projectId ? projectRecords(p.projects ?? []).find((x) => x.hostId === targetHost && (x.id === projectId || x.rid === projectId)) : undefined)
    : srcProject;
  const activeGroup = findGroup(directory.projectGroups, activeProject?.groupId);
  const activeGroupProv = activeProject?.groupId ? directory.groupProvidersByHost?.[targetHost]?.[activeProject.groupId] : undefined;
  const targets = runsOnChoices(p.t, targetHost, hostProfiles, activeProject, activeGroup, activeGroupProv);
  const fromProf = p.profiles.find((x) => x.id === p.t.profile);

  // What is picked: the owner's pick, else where the form starts. A pick is for the provider and host it was made on: when
  // the thread moves meanwhile (another front, the quota fallback), the form goes back to what the thread runs on, so a
  // press never moves it somewhere the owner did not choose.
  const own = ownPick(p.t, fromProf);
  const firstOther = () => targets.find((x) => !x.unavailable && (crossHost || x.id !== p.t.profile));
  const [picked, setPicked] = useState<(RunsOnPick & { host: HostId; was: string }) | null>(() => {
    const to = p.start === "away" || p.start === "all" ? awayPick(p.t, fromProf, firstOther()) : null;
    return to && { ...to, host: p.t.hostId, was: p.t.profile };
  });
  const live = picked && picked.host === targetHost && picked.was === p.t.profile && targets.some((x) => x.id === picked.profile && (!x.unavailable || x.id === fromProf?.id)) ? picked : null;
  // On another host the same account or provider is the best default, then the first that can run there.
  const start = !crossHost && fromProf ? own : awayPick(p.t, fromProf, (crossHost ? sameProviderOn(p.t, targetHost, targets, accounts) : undefined) ?? firstOther());
  const pick: RunsOnPick = live ?? start ?? { profile: "", model: "", effort: "" };
  const { profile, model, effort } = pick;
  const prof = targets.find((x) => x.id === profile);
  const change = runsOnChange(p.t, own, pick, targetHost);
  const moves = change === "provider" || change === "host";
  const setPick = (x: RunsOnPick) => {
    setErr(null);
    setPicked({ ...x, host: targetHost, was: p.t.profile });
  };

  const [plan, setPlan] = useState<HandoverPlan | null>(null);
  const [folder, setFolder] = useState("");
  const [folderReason, setFolderReason] = useState("");
  const [folderManual, setFolderManual] = useState(false);
  const [useWorktree, setUseWorktree] = useState(true);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const also = p.onConfirmMany ? (p.also ?? []) : [];
  const [withAlso, setWithAlso] = useState(p.start === "all");
  const root = useRef<HTMLDivElement>(null);
  /** a select's list may be open (see onKey) */
  const listOpen = useRef(false);
  // V0.dialogs-review (10): on the desktop the focus starts on the choice this dialog is for, not
  // on the header's ×. Not on the phone: its sheet takes the focus itself (motion-ui.tsx), with no field focused.
  /* eslint-disable react-hooks/exhaustive-deps -- the first focus, once, when the form opens */
  useEffect(() => {
    if (!phone) root.current?.querySelector<HTMLElement>('select[aria-label="Provider and model"]')?.focus();
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */

  const pickHost = (h: HostId) => {
    setErr(null);
    setFolderManual(false);
    setTargetHost(h);
  };

  // Fetch how the conversation would go over (same host: to the picked provider; across hosts: the source session and its git facts). A change in place needs no plan.
  /* eslint-disable react-hooks/exhaustive-deps -- fetches the plan again only when the thread, the cross-host choice or (on the same host) the profile changes; api is fixed for the app's life */
  useEffect(() => {
    let on = true;
    setPlan(null);
    const qProf = crossHost ? "" : profile;
    if (moves && (crossHost || profile)) {
      void fetchPlan(api, p.t, qProf).then((x) => on && setPlan(x));
    }
    return () => {
      on = false;
    };
  }, [p.t.id, moves, crossHost, crossHost ? "" : profile]);
  /* eslint-enable react-hooks/exhaustive-deps */

  // Auto-suggest target folder from linked project or matching git remote once plan (with git.repo) loads, unless the owner picked one.
  /* eslint-disable react-hooks/exhaustive-deps -- the folder suggestion follows these inputs; the thread and the project list are read at that moment */
  useEffect(() => {
    if (!crossHost || folderManual) return;
    const s = suggestTargetFolder(p.t, targetHost, p.projects ?? [], plan?.git?.repo);
    setFolder(s.cwd);
    setProjectId(s.projectId);
    setFolderReason(s.reason);
  }, [crossHost, targetHost, plan?.git?.repo, folderManual]);
  /* eslint-enable react-hooks/exhaustive-deps */

  const waits = moveWaits(p.t, p.profiles, canPickHost);
  const blocked = moves ? waits : change === "model" ? (p.t.unavailable["thread.setModel"] ?? null) : null;
  const hostDown = crossHost ? hostOfflineNote(targetHost, hosts, now) : null;
  const from = fromProf?.name ?? p.t.profile;
  const fromHostName = hosts.find((h) => h.id === p.t.hostId)?.name || p.t.host || "";
  const toHostName = hosts.find((h) => h.id === targetHost)?.name || "";
  // V0.120 (5): the thread's model, marked off when the owner turned it off (it keeps running until handed over).
  const fromModel = p.t.model ? (fromProf && !fromProf.models.includes(p.t.model) ? `${modelName(fromProf, p.t.model)} (off)` : modelName(fromProf, p.t.model)) : "";
  const shownPlan = plan ? effectivePlan(plan, p.t.hostId, targetHost, prof) : null;
  const hasFeatureBranch = !!(plan?.git?.branch && plan.git.branch !== plan.git.default);

  const choose = (id: string, m: string) => setPick(choosePick(p.t, fromProf, targets.find((x) => x.id === id), pick, m, !crossHost));

  const pickFolder = async () => {
    const picked = await folderPicker.pick({ host: targetHost, title: toHostName ? `Folder on ${toHostName}` : "Folder for this thread" });
    if (picked) {
      setFolder(picked);
      setProjectId("");
      setFolderReason("Picked on " + (toHostName || "target host"));
      setFolderManual(true);
    }
  };

  const useScratch = () => {
    setFolder("");
    setProjectId("");
    setFolderReason(`${SCRATCH_LABEL} on ${toHostName || "the target host"}.`);
    setFolderManual(true);
  };

  const confirm = async () => {
    if (busy || blocked || hostDown || !profile || change === "none") return;
    setBusy(true);
    setErr(null);
    if (change === "provider" && withAlso && also.length) {
      // V0.quota-account-out: one press, one command; each other thread gets the handover it would get alone: the
      // same provider, the model and effort nearest its own. The host keeps one already on that provider where it is.
      const all = [{ id: p.t.id, title: p.t.title, model, effort }, ...also.map((o) => ({ id: o.id, title: o.title, ...handoverPick(o, p.profiles.find((x) => x.id === o.profile), prof) }))];
      const me = await p.onConfirmMany!(profile, all);
      setBusy(false);
      if (me) return setErr(me);
      return p.onClose();
    }
    const e = crossHost
      ? await p.onConfirmHost!({
          toHost: targetHost,
          profile,
          model,
          effort,
          ...(folder ? { cwd: folder } : {}),
          ...(projectId ? { projectId } : {}),
          ...(hasFeatureBranch && folder && useWorktree ? { useWorktree: true } : {}),
        })
      : change === "provider"
        ? await p.onConfirm(profile, model, effort)
        : await p.onModel(modelArgs(own, pick, prof));
    setBusy(false);
    if (e) setErr(e);
    else p.onClose();
  };

  const strictMsg = strictEmptyError(activeProject, activeGroup, activeGroupProv);
  const emptyReason = strictMsg
    ? `${strictMsg}.`
    : crossHost
      ? activeProject
        ? `No allowed providers for ${activeProject.name} on ${toHostName || "that host"}.`
        : `No providers are configured on ${toHostName || "that host"}.`
      : activeProject
        ? `There is no other allowed provider for ${activeProject.name}.`
        : "There is no other provider on this host.";

  if (!canPickHost && !targets.length) return <div class="db ho-b">{emptyReason}</div>;

  // V0.dialogs-review (16): Enter confirms, as in the confirmation and New thread, unless a control that uses Enter
  // itself has the focus. Desktop only: the phone has no keyboard, so its buttons carry no key hints either.
  const onKey = (e: KeyboardEvent) => {
    if (phone || e.isComposing || e.defaultPrevented) return;
    const el = e.target as HTMLElement | null;
    // A select whose list the owner opened (Space, F4, Alt+arrow, a click) uses Enter to take a choice, and some
    // browsers report that key to the page: that Enter must never hand the thread over.
    if (el?.tagName === "SELECT" && (e.key === " " || e.key === "F4" || (e.altKey && (e.key === "ArrowDown" || e.key === "ArrowUp")))) listOpen.current = true;
    if (e.key !== "Enter") return;
    if (el && ["BUTTON", "A", "TEXTAREA"].includes(el.tagName)) return;
    if (listOpen.current) return void (listOpen.current = false);
    e.preventDefault();
    void confirm();
  };
  const listShut = () => (listOpen.current = false);
  const others = targets.some((x) => crossHost || x.id !== p.t.profile);
  const label = runsOnButton(change, { effortOnly: model === own.model, toHost: toHostName, hostDown: !!hostDown, count: withAlso ? also.length + 1 : 1 });
  const context = contextLine(change, shownPlan?.rung, p.t.running);

  return (
    <div class="ho-form" ref={root} onKeyDown={onKey} onMouseDown={(e) => (listOpen.current = (e.target as HTMLElement | null)?.tagName === "SELECT")} onChange={listShut} onFocusOut={listShut}>
      <div class={`db ho-b${phone ? " ho-ph" : ""}`}>
        <div class="ho-from">
          Now <b>{from}</b>
          {fromModel && <span class="ho-model"> · {fromModel}</span>}
          {own.effort && <span class="ho-model"> · {own.effort}</span>}
          {fromHostName && canPickHost && <span class="ho-model"> on {fromHostName}</span>}.
          {crossHost && !hostDown && (
            <>
              {" "}
              Continues in a linked thread on {toHostName || "the other host"}, <span class="ho-settle">and this one settles</span>.
            </>
          )}
        </div>
        {canPickHost && (
          <HostField
            value={targetHost}
            here={p.t.hostId}
            onPick={pickHost}
            what={crossHost ? "The thread goes on there, with that host's providers and folders." : "Pick another host to move the thread there."}
          />
        )}
        {/* A host that is down takes nothing: no provider to pick, no mapping and no plan are shown for it. The
            reason stands once, under Host (HostField's note), right above the buttons of the form that is left. */}
        {hostDown ? null : !targets.length ? (
          <div class="err prose">{emptyReason}</div>
        ) : (
          <>
            <div class={effortsFor(prof, model).length > 0 ? "row2" : "row1"}>
              <label class="fld">
                <span>Provider and model</span>
                <ModelSelect profiles={targets} profile={profile} model={model} onPick={choose} label="Provider and model" host={hosts.find((h) => h.id === targetHost)?.name} />
              </label>
              {effortsFor(prof, model).length > 0 && (
                <label class="fld">
                  <span>Effort</span>
                  <EffortSelect efforts={effortsFor(prof, model)} effort={effort} onPick={(x) => setPick({ profile, model, effort: x })} />
                </label>
              )}
            </div>
            {/* What changes; nothing when nothing does: the line above says what it runs on now. */}
            {change !== "none" && <div class="ho-map srcl">{mappingLine(p.t, fromProf, prof, pick)}</div>}
            {!others && <div class="srcl">{emptyReason}</div>}
          </>
        )}
        {crossHost && !hostDown && (
          <>
            <div class="fld">
              <span>Folder on {toHostName || "target"}</span>
              <div class="ho-dir">
                <span class={folder ? "mono ell" : "ell"} title={folder || undefined}>
                  {folder ? tildePath(folder) : SCRATCH_LABEL}
                </span>
                <Button size="sm" class="btn sm" onClick={() => void pickFolder()}>
                  Change…
                </Button>
                {folder && (
                  <Button size="sm" class="btn sm" onClick={useScratch}>
                    Scratch folder
                  </Button>
                )}
              </div>
              {folderReason && <span class="srcl">{folderReason}</span>}
            </div>
            {hasFeatureBranch && folder && (
              <label class="ho-wt">
                <input type="checkbox" checked={useWorktree} onChange={(e) => setUseWorktree((e.target as HTMLInputElement).checked)} />
                <span>
                  Check out <span class="mono">{plan!.git!.branch}</span> in a worktree if present on origin
                </span>
              </label>
            )}
            <div class="ho-note" role="note">
              {gitLimitationNote(plan?.git, fromHostName, toHostName)}
            </div>
          </>
        )}
        {also.length > 0 && change === "provider" && (
          <label class="ho-wt">
            <input type="checkbox" checked={withAlso} onChange={(e) => setWithAlso((e.target as HTMLInputElement).checked)} />
            <span>
              Also hand over the {also.length === 1 ? "other thread" : `${also.length} other threads`} waiting on this account's quota
            </span>
          </label>
        )}
        {/* While a run is live or a question is open: why another provider or host waits, before it is picked too. */}
        {/* It is a wait, not a fault: ink once it holds the pick, never red (docs/INFORMATION.md 6). */}
        {(blocked || (waits && !hostDown)) && (
          <div class={`srcl ho-waits${blocked ? " on" : ""}`} role="status">
            {blocked ?? waits}
          </div>
        )}
        {err && (
          <div class="err prose" role="alert">
            {err}
          </div>
        )}
      </div>
      {/* V0.dialogs-review (16): what happens to the conversation stands between the form and the buttons, outside the part
          that scrolls, so it is in view when the button is pressed. */}
      <div class="ho-foot">
        {!hostDown && (
          <div class={`ho-plan${phone ? " ho-ph" : ""}`}>
            {/* plain text with its label: it is what will happen, not a control */}
            <div class="ho-rung" aria-live="polite">
              {/* why the conversation cannot move whole is on hover here, and behind Details on the divider afterwards */}
              {context ? <span title={moves ? shownPlan?.note : undefined}>{context}</span> : <span class="ho-wait">Checking how the conversation goes over…</span>}
            </div>
          </div>
        )}
        <div class={`df${phone ? " ho-ph" : ""}`}>
          <Button class="btn" kbd={!phone ? "Esc" : undefined} onClick={p.onClose}>
            Cancel
          </Button>
          <Button variant="primary" class="btn p" kbd={!phone && !busy ? "⏎" : undefined} disabled={busy || !!blocked || !!hostDown || !profile || change === "none"} onClick={() => void confirm()}>
            {busy ? (moves ? "Handing over…" : "Changing…") : label}
          </Button>
        </div>
      </div>
    </div>
  );
}

/** The one control in one overlay on both fronts. `onDismiss` is the overlay's own close (scrim, drag, Back, Esc) when it
 *  is not the form's: the phone's form goes on to the new thread after a move to another host, its sheet only back. */
export function RunsOnOverlay({ onDismiss, ...p }: RunsOnProps & { onDismiss?: () => void }) {
  return (
    <Overlay title="What runs this thread" onClose={onDismiss ?? p.onClose} wide>
      <RunsOnForm {...p} />
    </Overlay>
  );
}
