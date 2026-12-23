// Decision 0049 (Pillar 5.2): One shared flat NewThreadFormView for both Desktop (Modal/DialogScrim) and Phone
// (m-screen). Only the outer container and attachment picker differ (documented inline per CLAUDE.md). Project
// selection and New project open in a standard AnchoredOverlay/modal step (eliminating competing inline "Create
// project" vs "Create project and start" buttons), and the Folder override tucks into More when a project is chosen.

import { useEffect, useRef, useState } from "preact/hooks";
import type { Project, ProjectGroup, ProviderPolicy } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import type { HostInfo, HostProfiles } from "../hosts/hosts.ts";
import type { HostId } from "../../state/hostid.ts";
import { colorVar } from "../projects/projects.ts";
import { favoriteTitle } from "../projects/favorites.ts";
import { folderNote, folderValue, GOAL_HELP, LIVE_VIEW_HELP, moreSummary, promptPlaceholder, type NewThreadArgs } from "./new-thread.ts";
import { useNewThreadForm, type NewThreadFormOptions } from "./new-thread-form.ts";
import { DraftLine, StartNote } from "./new-thread-ui.tsx";
import { HostField } from "../hosts/host-pick-ui.tsx";
import { ProjectIcon, ProjectList } from "../projects/project-ui.tsx";
import { NewProjectStep } from "../projects/project-picker.tsx";
import { QuietHidden } from "../snooze-quiet/quiet-ui.tsx";
import { AgentPill, newThreadAgent } from "../thread/agent-ui.tsx";
import { ChipStrip, ClipPicker, PhonePickers } from "../thread/attach-ui.tsx";
import { ProfileQuota, QuotaList } from "../providers/quota-ui.tsx";
import { SkillsButton, SlashList, useSlash } from "../thread/slash-ui.tsx";
import { useAsk } from "../../ui/confirm-ui.tsx";
import { useGrow } from "../thread/grow-ui.ts";
import { useBackLayer } from "../../app/back-layer.ts";
import { DialogScrim } from "../../ui/motion-ui.tsx";
import { AnchoredOverlay, Button, SegmentedControl } from "../../ui/index.ts";
import { MHeader } from "../../phone/phone-header.tsx";
import { I } from "../../phone/phone-icons.tsx";
import { useFront } from "../../app/front.ts";
import { CloseIcon } from "../../ui/Glyphs.tsx";

export interface NewThreadFormViewProps {
  onAddProject?: NewThreadFormOptions["onAddProject"];
  profiles: HostProfiles;
  hosts?: HostInfo[];
  projects: Project[];
  threads?: Thread[];
  projectGroups?: ProjectGroup[];
  groupProviders?: Record<string, Record<string, ProviderPolicy>>;
  projectFilter: string | null;
  clockOffset?: number;
  onClose(): void;
  onCreate(a: NewThreadArgs): Promise<string | null>;
  onNewProject(name: string, folder: string, host: HostId, groupId?: string): Promise<{ error: string | null; id?: string }>;
}

export function NewThreadFormView(p: NewThreadFormViewProps) {
  const { phone } = useFront();
  const n = useNewThreadForm(p);
  const { form: f, cur, chip, folder, profiles, att } = n;
  const promptRef = useRef<HTMLTextAreaElement>(null);
  const pickRef = useRef<HTMLButtonElement>(null);
  const bodyRef = useRef<HTMLDivElement>(null);
  const ask = useAsk();
  const slash = useSlash(n.commandSource, f.text, (text) => n.set({ text }), promptRef);
  useGrow(promptRef, f.text);

  // Decision 0049 (Pillar 5.2): tuck Folder override into More when a project is already chosen.
  const folderInMore = !!cur;
  const [more, setMore] = useState(() => !!f.title || f.liveView || (folderInMore && !!f.picked));
  useEffect(() => {
    if (folderInMore && f.picked) setMore(true);
  }, [folderInMore, f.picked]);

  // Desktop only: focus prompt on open and after picks; phone does not auto-focus to avoid raising the touch keyboard.
  const toPrompt = () => {
    if (!phone) promptRef.current?.focus();
  };
  useEffect(() => {
    if (!phone) promptRef.current?.focus();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- focus once on desktop mount only
  }, []);

  const pickerOpen = f.picking || f.creating !== null;
  // On phone, Back returns from New project to Project list before closing the BottomSheet.
  useBackLayer(phone && f.creating !== null, n.cancelCreating);

  const changeFolder = async () => {
    await n.changeFolder();
    toPrompt();
  };

  const start = async (by?: "enter") => {
    const at = await n.submit(by);
    if (at === "prompt") toPrompt();
  };

  const close = async () => {
    const q = n.closeQuestion;
    if (!q || (await ask({ title: "Close New thread?", text: q, confirm: "Close", danger: true }))) p.onClose();
  };

  const onDesktopKey = (e: KeyboardEvent) => {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && !e.isComposing && !e.defaultPrevented) {
      e.preventDefault();
      e.stopPropagation();
      return void start();
    }
    if (e.key !== "Escape" || e.defaultPrevented) return;
    if (pickerOpen) {
      e.preventDefault();
      e.stopPropagation();
      if (f.creating !== null) n.cancelCreating();
      else {
        n.closePicker();
        pickRef.current?.focus();
      }
      return;
    }
    if (n.closeQuestion) {
      e.preventDefault();
      e.stopPropagation();
      void close();
    }
  };

  const onPromptEnter = (e: KeyboardEvent) => {
    if (phone) return; // Phone Enter inserts a newline (no modifier key on touch keyboards).
    if (e.key === "Enter" && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.isComposing) {
      e.preventDefault();
      if (e.repeat) return;
      void start("enter");
    }
  };

  const onTitleEnter = (e: KeyboardEvent) => {
    if (e.key === "Enter" && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.isComposing) {
      e.preventDefault();
      if (e.repeat) return;
      void start("enter");
    }
  };

  // Phone only: clipboard paste button (touch has no drag-and-drop and pasting images requires a tap).
  const pasteImage = async () => {
    n.setErr(null);
    try {
      const items = await navigator.clipboard.read();
      const files: File[] = [];
      for (const it of items) {
        const type = it.types.find((x) => x.startsWith("image/"));
        if (type) files.push(new File([await it.getType(type)], "pasted", { type }));
      }
      if (!files.length) return n.setErr("The clipboard has no image.");
      att.add(files);
    } catch {
      promptRef.current?.focus();
      n.setErr("Paste into the text field: press and hold it, then Paste.");
    }
  };

  const fv = folderValue(cur, folder);
  const hostName = p.hosts?.find((h) => h.id === n.host)?.name;
  const quotaHost = (p.hosts?.length ?? 0) > 1 ? hostName : undefined;
  const now = Date.now() + (p.clockOffset ?? 0);

  // V0.thread-favorites: shared learned favorites strip on both fronts. Phone uses a single-row horizontal scroll
  // with 44 px touch targets so favorites never push the prompt off a 390 px screen.
  const favoriteChips = n.favorites.length > 0 && (
    <div class={phone ? "ntf-list m-ntf" : "ntf-list"} role="group" aria-label="Favorite project and model combinations">
      {n.favorites.map((fav) => {
        const active = n.isFavoriteActive(fav);
        const modelText = fav.showProfile && fav.model ? `${fav.profileName} · ${fav.modelLabel}` : fav.showProfile ? fav.profileName : fav.modelLabel;
        return (
          <button
            key={fav.key}
            type="button"
            class={`ntf-chip${active ? " on" : ""}`}
            aria-pressed={active}
            title={favoriteTitle(fav, now)}
            onClick={() => {
              n.pickFavorite(fav);
              toPrompt();
            }}
          >
            {fav.project ? <ProjectIcon project={fav.project} name={fav.projectName} size={16} /> : <span class="pi all" aria-hidden="true" />}
            <span class="ntf-p ell">{fav.projectName}</span>
            <span class="ntf-sep" aria-hidden="true" />
            <span class="pdot" style={fav.profileColor ? { background: fav.profileColor } : undefined} aria-hidden="true" />
            <span class="ntf-m ell">{modelText}</span>
            {fav.showEffort && <span class="ntf-tag">{fav.effort}</span>}
            {fav.showHost && fav.hostName && <span class="ntf-host">{fav.hostName}</span>}
          </button>
        );
      })}
    </div>
  );

  const folderField = phone ? (
    <>
      <div class="m-dl">Folder</div>
      <div class={`m-dchip m-fline${fv.plain ? " scratch" : ""}`}>
        <span class="ell" title={folder.cwd}>
          {fv.label}
        </span>
        <button type="button" class="m-fchg" onClick={() => void changeFolder()}>
          Change…
        </button>
      </div>
      {folderNote(cur, folder) && <div class="m-fhint">{folderNote(cur, folder)}</div>}
    </>
  ) : (
    <div class="fld">
      <span>Folder</span>
      <div class={`fline${fv.plain ? " scratch" : ""}`}>
        <span class="ell" title={folder.cwd}>
          {fv.label}
        </span>
        <Button size="sm" class="btn sm" onClick={() => void changeFolder()}>
          Change…
        </Button>
      </div>
      {folderNote(cur, folder) && <span class="srcl">{folderNote(cur, folder)}</span>}
    </div>
  );

  const projectOverlay = (
    <AnchoredOverlay
      open={pickerOpen}
      onClose={() => {
        if (f.creating !== null) n.cancelCreating();
        else {
          n.closePicker();
          if (!phone) pickRef.current?.focus();
        }
      }}
      // On desktop, ProjectList opens as a popover anchored to the Project button; NewProjectStep opens as a modal
      // step (unanchored DialogScrim) so FolderPicker can layer cleanly above it without triggering outside-click dismiss.
      anchor={!phone && f.creating === null ? pickRef : undefined}
      place="below"
      label={f.creating !== null ? "New project" : "Project"}
      title={f.creating !== null ? "New project" : "Project"}
      dialogClass="wide"
      sheetClass="m-psheet"
      portal={phone}
      onKeyDown={(e) => {
        if (e.key === "Escape" && f.creating !== null && !e.defaultPrevented) {
          e.preventDefault();
          e.stopPropagation();
          n.cancelCreating();
        }
      }}
    >
      <div class={phone ? "m-pform" : f.creating !== null ? "db" : "nt-pop"}>
        {f.creating === null ? (
          <ProjectList
            projects={n.projects}
            selectedId={f.projectId ?? null}
            autoFocus={!phone}
            allLabel="No project"
            initialQuery={n.listQuery}
            newRow={{ fromThread: false, sub: "A name, and a folder if you like", onNew: n.startCreating }}
            onPick={(pr) => {
              n.choose(pr);
              toPrompt();
            }}
            extra={<QuietHidden count={n.quiet.count} />}
          />
        ) : (
          <NewProjectStep
            initialName={f.creating}
            initialFolder={f.draft?.folder ?? ""}
            initialGroupId={f.draft?.groupId ?? ""}
            groups={p.projectGroups}
            fromThread={false}
            host={n.host}
            onDraft={n.setDraft}
            onCancel={n.cancelCreating}
            onCreate={async (name, dir, host, groupId) => {
              const e = await n.createProject(name, dir, host, groupId);
              if (!e) toPrompt();
              return e;
            }}
          />
        )}
      </div>
    </AnchoredOverlay>
  );

  const projectButton = (
    <button
      ref={pickRef}
      type="button"
      class={phone ? "m-dchip m-ppick" : "ppick"}
      onClick={n.togglePicking}
      aria-expanded={pickerOpen}
      aria-haspopup="dialog"
      style={cur && !chip.isNew ? { "--pc": colorVar(cur.color, cur.name) } : undefined}
    >
      {cur ? <ProjectIcon project={cur} name={cur.name} size={28} /> : <span class="pi all" />}
      <span class="plt">
        <span class="ell pln">{cur ? chip.name : "No project"}</span>
        <span class="ell pls2">{cur ? chip.sub : "Scratch folder · no project defaults"}</span>
      </span>
      <span class="chev">{pickerOpen ? I.up : I.down}</span>
    </button>
  );

  const missingButton = n.missing && (
    // Phone uses .btn (44 px touch target) vs desktop .btn.sm.
    <Button size={phone ? undefined : "sm"} class={phone ? "btn" : "btn sm"} onClick={() => void n.addHere().then(toPrompt)}>
      Add {n.missing.name} on {n.hostName}…
    </Button>
  );

  const moreBlock = (
    <details class="ntmore" open={more} onToggle={(e) => setMore((e.currentTarget as HTMLDetailsElement).open)}>
      <summary>{moreSummary(f, ["all quotas"], folderInMore)}</summary>
      {folderInMore && folderField}
      {phone ? (
        <>
          <div class="m-dl">Title</div>
          <input class="m-dchip m-title" value={f.title} onInput={(e) => n.set({ title: (e.target as HTMLInputElement).value })} onKeyDown={onTitleEnter} placeholder="From the prompt when empty" aria-label="Title" enterkeyhint="go" />
          <label class="m-dchip m-lvc">
            <input type="checkbox" checked={f.liveView} onChange={(e) => n.set({ liveView: (e.target as HTMLInputElement).checked })} />
            <span>
              Live view
              <span class="srcl">{LIVE_VIEW_HELP}</span>
            </span>
          </label>
        </>
      ) : (
        <>
          <label class="fld">
            <span>Title</span>
            <input value={f.title} onInput={(e) => n.set({ title: (e.target as HTMLInputElement).value })} onKeyDown={onTitleEnter} placeholder="From the prompt when empty" />
          </label>
          <label class="lvc">
            <input type="checkbox" checked={f.liveView} onChange={(e) => n.set({ liveView: (e.target as HTMLInputElement).checked })} />
            <span>
              Live view
              <span class="srcl">{LIVE_VIEW_HELP}</span>
            </span>
          </label>
        </>
      )}
      <QuotaList profiles={p.profiles} host={quotaHost} />
    </details>
  );

  // V0.goals-client: one thread, as always, or a goal that this thread leads. In the header on both fronts, where it
  // takes no height: on a small phone the Skills tile must stay above the Start bar.
  const kindField = (
    <SegmentedControl
      class="nt-kind"
      options={[
        { value: "thread", label: "One thread" },
        { value: "goal", label: "Goal" },
      ]}
      value={f.goal ? "goal" : "thread"}
      onChange={(v) => n.set({ goal: v === "goal" })}
      label="What to start"
    />
  );
  const goalHelp = f.goal && <p class="srcl nt-goal">{GOAL_HELP}</p>;

  if (phone) {
    return (
      <div class="m-screen m-new" data-fyr-busy="">
        <MHeader onBack={() => void close()} title={f.goal ? "New goal" : "New thread"} close right={kindField} />
        <div class="m-nbody" ref={bodyRef} onDrop={att.onDrop} onDragOver={att.onDragOver}>
          {goalHelp}
          <div class="m-defs">
            {favoriteChips && (
              <>
                <div class="m-dl">Favorites</div>
                {favoriteChips}
              </>
            )}
            <HostField value={n.host} onPick={n.chooseHost} quiet what="The thread runs there. The projects, folders and providers below are that host's." />
            {f.reset && (
              <div class="m-mnote" role="status">
                {f.reset}
              </div>
            )}
            <div class="m-dl">Project</div>
            {projectButton}
            {missingButton}
          </div>
          <DraftLine n={n} />
          <SlashList s={slash} />
          <textarea
            ref={promptRef}
            class="m-ta"
            rows={3}
            value={f.text}
            aria-label="Prompt"
            placeholder={promptPlaceholder(att.chips.length > 0, f.goal)}
            onInput={(e) => n.set({ text: (e.target as HTMLTextAreaElement).value })}
            onKeyDown={(e) => void slash.onKeyDown(e)}
            onPaste={att.onPaste}
          />
          {/* Phone attachment tiles: touch has no drag-and-drop and camera/photo library/paste need explicit taps. */}
          <div class="m-capr">
            <SkillsButton s={slash} big />
            <button type="button" class="m-capb" onClick={() => void pasteImage()}>
              {I.paste}
              Paste
            </button>
            <PhonePickers onFiles={att.add} big />
          </div>
          <ChipStrip chips={att.chips} onRemove={att.remove} />
          <div class="m-defs">
            {!folderInMore && folderField}
            <div class="m-dl">Agent</div>
            <AgentPill size="field" segs={newThreadAgent({ ...f, effort: n.effort, efforts: n.efforts }, profiles, n.pickModel, n.pickEffort)} />
            {n.note && (
              <div class="m-mnote" role="status">
                {n.note}
              </div>
            )}
            <ProfileQuota profile={f.profile} profiles={profiles} host={hostName} />
            {moreBlock}
          </div>
        </div>
        <div class="m-abar">
          <StartNote n={n} />
          <Button variant="primary" class="m-bt p" disabled={n.busy || !!n.block} onClick={() => void start()}>
            {n.startLabel}
          </Button>
        </div>
        {projectOverlay}
      </div>
    );
  }

  return (
    <>
      <DialogScrim onClose={() => void close()} onBack={() => void close()} label="New thread" cls="wide" onKeyDown={onDesktopKey}>
        <div class="dh">
          <b>{f.goal ? "New goal" : "New thread"}</b>
          {kindField}
          <button type="button" class="x" data-close onClick={() => void close()} aria-label="Close" title="Close (Esc)">
            <CloseIcon />
          </button>
        </div>
        <div class="db nt" ref={bodyRef} data-fyr-busy="">
          {goalHelp}
          {favoriteChips && (
            <div class="fld ntf-fld">
              <span title="Learned from your recent and frequent threads">Favorites</span>
              {favoriteChips}
            </div>
          )}
          <HostField value={n.host} onPick={n.chooseHost} quiet what="The thread runs there. The projects, folders and providers below are that host's." />
          {f.reset && (
            <span class="srcl mnote" role="status">
              {f.reset}
            </span>
          )}
          <div class="fld">
            <span>Project</span>
            {projectButton}
            {missingButton}
          </div>
          <div class="fld ntp">
            <DraftLine n={n} />
            <SlashList s={slash} />
            <textarea
              ref={promptRef}
              class="ntta"
              rows={5}
              value={f.text}
              aria-label="Prompt"
              placeholder={promptPlaceholder(att.chips.length > 0, f.goal)}
              onInput={(e) => n.set({ text: (e.target as HTMLTextAreaElement).value })}
              onPaste={att.onPaste}
              onDrop={att.onDrop}
              onDragOver={att.onDragOver}
              onKeyDown={(e) => {
                if (slash.onKeyDown(e)) return;
                onPromptEnter(e);
              }}
            />
          </div>
          <div class="att-row">
            <ClipPicker onFiles={att.add} />
            <ChipStrip chips={att.chips} onRemove={att.remove} />
            {!att.chips.length && <span class="srcl atth">Paste or drop files</span>}
            <SkillsButton s={slash} after={toPrompt} />
          </div>
          {!folderInMore && folderField}
          <div class="fld">
            <span>Agent</span>
            <AgentPill size="field" segs={newThreadAgent({ ...f, effort: n.effort, efforts: n.efforts }, profiles, n.pickModel, n.pickEffort)} />
          </div>
          {n.note && (
            <span class="srcl mnote" role="status">
              {n.note}
            </span>
          )}
          <ProfileQuota profile={f.profile} profiles={profiles} host={hostName} />
          {moreBlock}
        </div>
        <div class="df">
          <StartNote n={n} />
          <Button class="btn" kbd="Esc" onClick={() => void close()}>
            Close
          </Button>
          <Button variant="primary" class="btn p" kbd="⏎" disabled={n.busy || !!n.block} onClick={() => void start()}>
            {n.startLabel}
          </Button>
        </div>
      </DialogScrim>
      {projectOverlay}
    </>
  );
}
