// V0.quiet-header: the thread's details, one component for the desktop's popover and the phone's Details sheet via
// AnchoredOverlay. The header shows the title, the state, at most one chip that needs the owner, and one quiet line
// ("Opus 5.5 · acme/api ›") that opens these details. They hold what is normally true and rarely news: the project,
// who started it, the host, the folder and its branch, the agent (provider, model, effort, changed in the one sheet it opens), the
// tokens, the quota with its wake-ups, the wake-up and the settle line (with Cancel), every PR, the issues, the change
// without a PR, and the hidden previews.
//
// What differs between the fronts, each for a reason: the phone's rows are 44 px tall and its agent pill is a field
// (touch size); the desktop opens the details as a popover under the line, the phone as a bottom sheet (a card under a
// chip in a row on a 390 px screen had no place to stay, as V0.popover-place says of the folder card).

import { useEffect, useRef, useState } from "preact/hooks";
import type { ComponentChildren } from "preact";
import type { FyrEvent } from "../../state/types/events.ts";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { ThreadAgent } from "./agent-ui.tsx";
import { layers } from "../../app/back-layer.ts";
import { CardView } from "../../ui/card-ui.tsx";
import { detailsSummary } from "./header-attention.ts";
import { rowDelivery } from "./delivery.ts";
import { DeliveryText } from "./delivery-ui.tsx";
import { HostMark } from "../hosts/host-mark-ui.tsx";
import { offlineLine, profilesOf, threadProvider, type HostProfiles } from "../hosts/hosts.ts";
import { issueChip, issuePrefix, issuesNeedRepo, threadIssues } from "../changes/issues.ts";
import { modelName } from "../providers/model-choice.ts";
import { changeChip, settleLine, threadPrs, wakeChip } from "./offers.ts";
import { tildePath } from "../projects/paths.ts";
import { agentsSummary } from "./tasks.ts";
import { hasMultipleRepos, prChip, shortRepo } from "../changes/pr.ts";
import { PreviewsChip, useHiddenPreviews } from "./preview-ui.tsx";
import { ProjectTag, StartedBy } from "../projects/project-ui.tsx";
import { projectOf } from "../projects/projects.ts";
import { QuotaWakeActions, useThreadQuota, useThreadQuotaCard, useThreadWakeQuota } from "../providers/quota-ui.tsx";
import { busiestFigure } from "../providers/quota.ts";
import { stateLine } from "../inbox/rows.ts";
import { threadFolder } from "../projects/folder.ts";
import { unavailableReason } from "../../state/store.ts";
import { usageLabel, usageTitle } from "../providers/usage.ts";
import { useLoad } from "../hosts/load-ui.tsx";
import { threadRow } from "./thread-load.ts";
import { ThreadMeters } from "./thread-load-ui.tsx";
import { AnchoredOverlay, Button, CopyButton } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";
import { Chevron } from "../../ui/Glyphs.tsx";

export interface ThreadDetailsProps {
  t: Thread;
  profiles: HostProfiles;
  projects: Project[];
  /** the host shows when the front has more than one (V0.54), or when it is offline */
  multiHost: boolean;
  events: FyrEvent[] | undefined;
  now: number;
  run(action: string, args?: Record<string, unknown>): void;
  /** Project… : the picker */
  onProject(): void;
  /** the agent's row: the sheet of what runs this thread (V0.runs-on-sheet) */
  onAgent(): void;
  /** a PR's row: the PR tab on that PR */
  onOpenPr(url: string): void;
  /** the change's row: the Changes tab */
  onChanges(): void;
  /** the hidden previews' row: the conversation, where the strip shows again */
  onShowPreviews(): void;
}

/** The thread's details as label and value rows. */
export function ThreadDetails(p: ThreadDetailsProps) {
  const { t } = p;
  // the phone's sheet: 44 px rows and the agent pill as a field (touch size)
  const { phone } = useFront();
  const rowCls = phone ? "m-kvrow" : "tdrow";
  const row = (k: string, v: ComponentChildren, cls = "") => (
    <div class={`${rowCls}${cls ? ` ${cls}` : ""}`}>
      <span class="k">{k}</span>
      <span class="v prose">{v}</span>
    </div>
  );
  const reason = (a: string) => unavailableReason(t, a) ?? undefined;
  const prof = profilesOf(t, p.profiles).find((x) => x.id === t.profile); // V0.139: its host's
  const provider = threadProvider(t, p.profiles);
  const project = projectOf(t, p.projects);
  const folder = threadFolder(t);
  const tokens = usageLabel(t.usage);
  const wake = wakeChip(t, p.now);
  const settle = settleLine(t);
  const delivered = rowDelivery(t); // V0.delivery-row
  const change = changeChip(t);
  const prs = threadPrs(t);
  const multiRepo = hasMultipleRepos(prs);
  const issues = threadIssues(t);
  const need = issuesNeedRepo(issues, prs);
  const previews = useHiddenPreviews(t.id, t.hostId, p.events);
  const cancelSettleReason = reason("thread.unsettle");
  return (
    <div class={phone ? "m-kvs" : "tdk"}>
      {row("State", stateLine(t))}
      {row(
        "Project",
        <span class="tdpj">
          <button type="button" class={phone ? "m-plink" : "tdlink"} onClick={p.onProject} aria-label={`Project: ${project?.name ?? "No project"}. Change`}>
            {project ? <ProjectTag project={project} name={project.name} /> : <span>No project</span>}
            <span class={phone ? "m-plc" : "tdact"}>Change</span>
          </button>
        </span>,
      )}
      {t.parent && row("Started by", <StartedBy parentId={t.parent} />)}
      {(p.multiHost || t.hostOffline) &&
        t.host &&
        row(
          "Host",
          <span class="tdhost">
            <HostMark name={t.host} />
            <span>{t.hostOffline ? offlineLine(t) : t.host}</span>
          </span>,
        )}
      {/* V0.dialogs-review (29): the folder short ("~/…"), as every other surface; the full path on hover and in Copy path */}
      {row("Folder", <FolderValue path={folder.path} />)}
      {folder.branch && row("Branch", <span class="tdmono">{folder.branch}</span>)}
      {/* V0.folder-chip: a worktree Fyr made names its repo and the change it is for; the thread's own folder when it differs */}
      {folder.worktree && row("Worktree", <span title={`Fyr made it for “${folder.worktree.change}”`}>{folder.worktree.repo}</span>)}
      {folder.started && row("Started in", <span class="tdmono" title={folder.started}>{tildePath(folder.started)}</span>)}
      {/* V0.agent-pill: provider, model and effort; a press opens the one sheet that changes them. Full width in the phone's
          rows so they never squeeze. */}
      <div class={`${rowCls} ${phone ? "m-agrow" : "tdag"}`}>
        <span class="k">Agent</span>
        <ThreadAgent t={t} profile={prof} provider={provider} reason={reason("thread.setModel")} onOpen={p.onAgent} />
      </div>
      {/* V0.usage-ledger, SPEC U17: the tokens only where the owner asks for them, here or on hover */}
      {tokens && row("Tokens", <span title={usageTitle(t.usage)}>{tokens}</span>)}
      <ResourcesRow t={t} />
      <QuotaRow t={t} name={provider.name} run={p.run} wakeDisabled={reason("thread.wakeOnQuota")} />
      {wake &&
        row(
          "Wakes",
          <span class="tdwake">
            <span title={wake.title}>{wake.text.replace(/^wakes /, "")}</span>
            <Button size="xs" variant={phone ? "ghost" : "default"} class={phone ? "m-plc tdcancel" : "btn sm tdcancel"} onClick={() => p.run("thread.cancelWake", { rule: wake.rule })}>
              Cancel
            </Button>
          </span>,
        )}
      {/* V0.owner-words: the strip above the composer shows helpers only while one runs */}
      {t.tasks.length > 0 && row("Helpers", agentsSummary(t.tasks))}
      {/* V0.delivery-row: what it delivered and where, linked on both fronts */}
      {delivered && row("Delivered", <span class="tdlv"><DeliveryText t={t} d={delivered} /></span>)}
      {settle &&
        row(
          "Settles",
          t.settleWhenDone ? (
            <span class="tdwake">
              <span>{settle.replace(/^settles /, "")}</span>
              <Button
                size="xs"
                variant={phone ? "ghost" : "default"}
                class={phone ? "m-plc tdcancel" : "btn sm tdcancel"}
                disabled={!!cancelSettleReason}
                title={cancelSettleReason ?? "Cancel settle when done"}
                aria-label="Cancel settle when done"
                onClick={() => p.run("thread.unsettle")}
              >
                Cancel
              </Button>
            </span>
          ) : (
            settle.replace(/^settles /, "")
          ),
        )}
      {change &&
        row(
          "Change",
          <button type="button" class={phone ? "m-plink" : "tdlink"} title={change.title} onClick={p.onChanges}>
            <span class={change.cls ? `tdst ${change.cls}` : undefined}>{change.text}</span>
          </button>,
        )}
      {prs.length > 0 &&
        row(
          prs.length > 1 ? "PRs" : "PR",
          <span class="tdlist">
            {prs.map((pr) => {
              const c = prChip(pr);
              const label = multiRepo && pr.repo ? `${shortRepo(pr.repo)} ${c.text}` : c.text;
              return (
                <button key={pr.url} type="button" class={phone ? "m-plink tdpr" : "tdlink tdpr"} title={c.title} onClick={() => p.onOpenPr(pr.url)}>
                  <span class={c.cls ? `tdst ${c.cls}` : undefined}>{label}</span>
                </button>
              );
            })}
          </span>,
        )}
      {issues.length > 0 &&
        row(
          issues.length > 1 ? "Issues" : "Issue",
          <span class="tdlist">
            {issues.map((i) => {
              const l = issueChip(i, issuePrefix(i, need));
              return (
                <a key={i.url} href={i.url} target="_blank" rel="noopener noreferrer" title={l.title} class={l.cls ? `tdst ${l.cls}` : undefined}>
                  {l.text}
                </a>
              );
            })}
          </span>,
        )}
      {previews > 0 && row("Previews", <PreviewsChip threadRef={t.id} host={t.hostId} events={p.events} onShow={p.onShowPreviews} />)}
    </div>
  );
}

function FolderValue({ path }: { path: string }) {
  const { phone } = useFront();
  return (
    <span class="tdfold">
      <span class="tdmono" title={path}>
        {tildePath(path)}
      </span>
      <CopyButton
        text={path}
        label="Copy path"
        size="sm"
        resetMs={2000}
        class={phone ? "m-plc fldcopy" : "btn sm fldcopy"}
        fallbackError="The browser did not copy it: select the path above."
        errorClass="fldfail"
      />
    </span>
  );
}

/** V0.calm-5x: CPU & memory sparklines and process breakdown live in Details on demand (the thread header shows them
 *  only while abnormal). */
function ResourcesRow({ t }: { t: Thread }) {
  const { phone } = useFront();
  const has = !!threadRow(useLoad(), t.id);
  if (!has) return null;
  return (
    <div class={phone ? "m-kvrow m-resrow" : "tdrow tdres"}>
      <span class="k">Resources</span>
      <span class="v">
        <ThreadMeters t={t} inDetails />
      </span>
    </div>
  );
}

/** V0.quota-in-thread, V0.quota-reset-wake: the quota of the thread's provider, every window as text, with its wake-on-reset buttons. */
function QuotaRow(p: { t: Thread; name: string; wakeDisabled?: string; run: ThreadDetailsProps["run"] }) {
  const { phone } = useFront();
  const c = useThreadQuotaCard(p.t.profile, p.t.host, p.name);
  const q = useThreadWakeQuota(p.t.profile, p.t.host);
  if (!c) return null;
  return (
    <div class={phone ? "m-kvrow m-qrow" : "tdrow tdq"}>
      <span class="k">Quota</span>
      <span class="v">
        <CardView c={c} head={false} />
        {q && <QuotaWakeActions q={q} wakes={p.t.wakes} wakeDisabled={p.wakeDisabled} onWake={(window) => p.run("thread.wakeOnQuota", { window })} onCancelWake={(rule) => p.run("thread.cancelWake", { rule })} />}
      </span>
    </div>
  );
}

/** The quiet line's words: the model (else the provider), the project (else the folder) and the host with several. */
export function useDetailsLine(t: Thread, profiles: HostProfiles, projects: Project[], multiHost: boolean): { text: string; hot: string } {
  const prof = profilesOf(t, profiles).find((x) => x.id === t.profile);
  const provider = threadProvider(t, profiles);
  const q = useThreadQuota(t.profile, t.host);
  const f = q && busiestFigure(q);
  const text = detailsSummary({ model: t.model ? modelName(prof, t.model) : provider.name, where: projectOf(t, projects)?.name ?? threadFolder(t).name, host: multiHost ? t.host : undefined });
  // A quota window that is nearly spent is news: it shows on the line, in ink and strong (V0.calm-chrome), until it resets.
  return { text, hot: f?.hot ? [f.window, f.text].filter(Boolean).join(" ") : "" };
}

/** The quiet line itself, the same words on both fronts; the phone's stands in a 44 px button (touch size). */
export function DetailsLine({ line }: { line: { text: string; hot: string } }) {
  const { phone } = useFront();
  const body = (
    <>
      <span class="tdtxt">{line.text}</span>
      {line.hot && <span class="tdhot">{line.hot}</span>}
      <span class="tdchev" aria-hidden="true"><Chevron /></span>
    </>
  );
  return phone ? <span class="m-chip tdc">{body}</span> : body;
}

/** Shared thread details trigger + AnchoredOverlay for both desktop (popover below) and phone (portaled BottomSheet
 *  with Back layer). A click outside, Escape, Back, or an action that navigates away closes it cleanly. */
export function DeskDetails(p: ThreadDetailsProps) {
  const { phone } = useFront();
  const [open, setOpen] = useState(false);
  const btnRef = useRef<HTMLButtonElement>(null);
  useEffect(() => setOpen(false), [p.t.id]);
  const line = useDetailsLine(p.t, p.profiles, p.projects, p.multiHost);
  const close = <A extends unknown[]>(f: (...a: A) => void) => (...a: A) => {
    setOpen(false);
    if (phone) {
      const ls = layers();
      if (ls) return ls.settled(() => f(...a));
    }
    f(...a);
  };
  const body = (
    <ThreadDetails
      {...p}
      onProject={close(p.onProject)}
      onAgent={close(p.onAgent)}
      onOpenPr={close(p.onOpenPr)}
      onChanges={close(p.onChanges)}
      onShowPreviews={close(p.onShowPreviews)}
    />
  );
  return (
    <>
      <button
        ref={btnRef}
        type="button"
        class={phone ? "m-chipsd" : "chip m tdc"}
        aria-expanded={open}
        aria-label={`${phone ? "Thread details" : "Details"}: ${line.text}${line.hot ? `, quota ${line.hot}` : ""}`}
        title={phone ? undefined : "Details: project, folder, agent, tokens, quota, PRs"}
        onClick={() => setOpen((o) => !o)}
      >
        <DetailsLine line={line} />
      </button>
      <AnchoredOverlay
        open={open}
        anchor={btnRef}
        place="below"
        label="Details"
        sheetHeader={<div class="m-shh prose">{p.t.title}</div>}
        layer
        onClose={() => setOpen(false)}
      >
        {phone ? body : <div class="tdpop">{body}</div>}
      </AnchoredOverlay>
    </>
  );
}
