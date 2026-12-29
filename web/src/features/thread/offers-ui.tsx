// The change list and the action buttons (SPEC 0.5 V0.59 (8), V0.60 (7), Decision 0049 Pillar 4).
// ChangeCard embeds ui/ActionRow for NeedLine & OfferBar, ui/StageTrack for playbook stages, and
// SensitiveCallout + MergeBrief for the unified Merge confirmation flow.

import { useContext, useRef, useState } from "preact/hooks";
import { type ComponentChildren } from "preact";
import type { Change, Offer, OfferRun } from "../../state/types/change.ts";
import type { Decision, Thread } from "../../state/types/thread.ts";
import type { PlaybookEntry, Project } from "../../state/types/project.ts";
import { targetLabel } from "../changes/targets.ts";
import { MenuRows, MoreMenu } from "../../ui/menu-ui.tsx";
import type { MenuItem } from "../../ui/menu.ts";
import { stageText, stageTrail, stagesOf, type StageStep as PlaybookStageStep } from "../projects/playbook.ts";
import { projectOf } from "../projects/projects.ts";
import { useDirectory } from "../projects/project-ui.tsx";
import { afterCondition, leftOpen, allowArgs, askYes, barOffers, stripMerge, canDone, canEnd, canPark, canRefresh, checkedText, declineArgs, doneArgs, doneText, openAndDone, endArgs, endChangeAsk, lastRun, needLook, offerDetail, offerLook, openConditions, parkArgs, parkedLine, phaseText, pressArgs, rail, shownOffers, unavailable } from "./offers.ts";
import { press } from "../../ui/confirm.ts";
import { findMergeDecision, mergeMethod, shortHead, type MergeAsk } from "../changes/pr.ts";
import { useAsk } from "../../ui/confirm-ui.tsx";
import { autoMergeLine } from "../changes/automerge.ts";
import { changeSensitive, decisionDone, mergeAfterAsk } from "../changes/sensitive.ts";
import { ciStaleLine } from "../../app/effects.ts";
import { CHANGE, CHANGE_DESC, NOT_YET, NOT_YET_DESC, declinesWithReason } from "./decline.ts";
import { SensitiveCallout, useMerge } from "../changes/merge-ui.tsx";
import { RoundPlaceContext } from "./decision-ui.tsx";
import { MergeBrief } from "../changes/merge-brief-ui.tsx";
import { useApi } from "../../api/api-context.ts";
import {
  ActionRow,
  AnchoredOverlay,
  Badge,
  Button,
  Callout,
  Card,
  CardBody,
  CardHeader,
  CodeWell,
  Disclosure,
  IconButton,
  StageTrack,
  StatusDot,
  cx,
  type ActionButtonKind,
  type ActionItem,
  type StageStep,
} from "../../ui/index.ts";
import { changeGitHubMerge } from "../changes/workflow-scope.ts";
import { clockTime } from "../../ui/format.ts";
import { useFront } from "../../app/front.ts";


type Run = (action: string, args?: Record<string, unknown>) => unknown;
/** A command whose refusal the Merge dialog shows: resolves to the host's error, or null when the host took it. */
type Send = (action: string, args?: Record<string, unknown>) => Promise<string | null>;

/** V0.dialogs-review, Decision 0049 Pillar 4: unified MergeAsk builder for a change's merge (carrying brief, done precondition,
 *  and hostId when a matching merge decision exists). The method is the change's own here (`action.run` and `thread.answer`
 *  take none), so the dialog offers no choice of it. */
const changeMerge = (
  c: Change | undefined,
  sha: string | undefined,
  run: () => Promise<string | null>,
  opts?: { decision?: Decision; thread?: Pick<Thread, "id" | "hostId"> },
): MergeAsk => {
  const args = (opts?.decision?.effect?.args ?? {}) as Record<string, unknown>;
  return {
    number: c?.pr?.number,
    title: c?.pr?.title ?? c?.title,
    repo: c?.pr?.repo,
    sha,
    sensitive: changeSensitive(c) || undefined,
    done: opts?.decision ? decisionDone(opts.decision) || undefined : undefined,
    method: mergeMethod(args.method),
    decision: opts?.decision,
    hostId: opts?.thread?.hostId,
    run,
  };
};

function offerKind(cls: string): ActionButtonKind {
  if (cls.includes("bad")) return "danger";
  if (cls.includes("p")) return "primary";
  if (cls.includes("used")) return "ghost";
  return "secondary";
}

/** V0.101 (decision 0024 sections 5 and 9), Decision 0049 Pillar 4: why the change waits on the owner, inline on its card,
 *  powered by ui/ActionRow (unified primary/secondary/danger buttons, Merge on GitHub + Check now, and ChangeLine).
 *  V0.round: a change ready to merge with no ask behind it shows this line in a round too. */
export function NeedLine({ c, onRun, send, mergeDecision, thread }: { c: Change; onRun: Run; send: Send; mergeDecision?: Decision; thread?: Pick<Thread, "id" | "hostId"> }) {
  const n = c.need!;
  const look = needLook(n);
  const merge = stripMerge(c);
  const askMerge = useMerge();
  const inRound = !!useContext(RoundPlaceContext);
  const [busy, setBusy] = useState<null | "yes" | "decline" | "change" | "park">(null);
  const runBusy = (kind: "yes" | "decline" | "change" | "park", fn: () => unknown) => {
    if (busy !== null) return;
    setBusy(kind);
    void Promise.resolve(fn()).finally(() => setBusy(null));
  };
  let yes: { label: string; title?: string; cls?: string; busy?: boolean; off?: string; run: () => unknown } | null = null;
  if (n.cause === "ask") {
    const args = allowArgs(n);
    // V0.sensitive-pr: a sensitive merge asks first, with its reason and brief in MergeDialog.
    const run =
      n.action === "pr.merge"
        ? () => mergeAfterAsk(changeMerge(c, n.head, () => send("thread.answer", args), { decision: mergeDecision, thread }), askMerge, () => (onRun("thread.answer", args), true))
        : () => onRun("thread.answer", args);
    yes = { ...askYes(n), run };
  } else if (n.cause === "ready" && merge && n.head) {
    const args = pressArgs(c.id, merge, n.head);
    const st = offerLook(merge, c.runs, hhmm);
    const off = unavailable(merge, c.runs, c) ?? undefined;
    // the mark says what the time after the label is: the merge ran then (✓), or failed (✕)
    yes = {
      label: `${st.mark}${look.button}${st.word}`,
      cls: st.cls,
      busy: st.state === "running",
      off,
      run: () => mergeAfterAsk(changeMerge(c, n.head, () => send("action.run", args), { decision: mergeDecision, thread }), askMerge, () => (onRun("action.run", args), true)),
    };
  }
  // V0.decline-reason: a merge ask's no is Not yet, or Change… with one line
  const [chg, setChg] = useState<string | null>(null);
  const withReason = n.cause === "ask" && declinesWithReason(n.action);
  // V0.workflow-scope: Fyr cannot merge this PR; Merge on GitHub stands where Merge stood, with why
  const gh = (n.cause === "ask" && n.action === "pr.merge") || n.cause === "ready" ? changeGitHubMerge(c) : null;
  if (gh) yes = null;

  const actions: ActionItem[] = [];
  if (yes) {
    const yesAction = yes;
    const yesKind: ActionButtonKind = yesAction.cls?.includes("bad") ? "danger" : yesAction.cls?.includes("used") ? "ghost" : "primary";
    actions.push({
      id: "yes",
      kind: yesKind,
      label: yesAction.label,
      loading: yesAction.busy || busy === "yes",
      disabled: !!yesAction.off,
      class: cx("p", yesAction.cls && yesAction.cls !== " p" && yesAction.cls.trim()),
      title: yesAction.off ?? yesAction.title,
      ...(inRound ? { kbd: "1", dataKey: "1" } : {}),
      onClick: () => runBusy("yes", yesAction.run),
    });
  }
  if (n.cause === "ask") {
    actions.push({
      id: "decline",
      kind: "secondary",
      label: withReason ? NOT_YET : "Not now",
      loading: busy === "decline",
      class: "chdecl",
      title: withReason ? NOT_YET_DESC : "Decline the ask",
      onClick: () => runBusy("decline", () => onRun("thread.answer", declineArgs(n))),
    });
  }
  if (withReason) {
    actions.push({
      id: "change",
      kind: "secondary",
      label: CHANGE,
      class: cx("chdecl chchg", chg !== null && "on"),
      title: CHANGE_DESC,
      expanded: chg !== null,
      onClick: () => setChg(chg === null ? "" : null),
    });
  }
  if (canPark(c)) {
    actions.push({
      id: "park",
      kind: "secondary",
      label: inRound ? "Not until it changes" : "Not now",
      loading: busy === "park",
      ...(inRound ? { kbd: "2", dataKey: "2" } : {}),
      class: "chpark",
      title: "Out of Your move until the head changes",
      onClick: () => runBusy("park", () => onRun("change.park", parkArgs(c))),
    });
  }

  return (
    <Callout inline tone={n.muted ? "neutral" : "beam"} role={n.muted ? "" : "status"} class={cx("chneed", n.cause, n.muted && "muted")}>
      <ActionRow
        inline
        busy={busy !== null}
        leading={
          <>
            {look.beam && <StatusDot tone="beam" pulse={!n.muted} class="beamdot" />}
            <span class="chnq">{look.line}</span>
          </>
        }
        githubMerge={gh}
        onRefresh={(change) => onRun("change.refresh", { change })}
        actions={actions}
        changeLine={
          withReason && chg !== null
            ? {
                value: chg,
                busy: busy === "change",
                onInput: setChg,
                onSend: () => runBusy("change", () => onRun("thread.answer", declineArgs(n, chg))),
                onCancel: () => setChg(null),
              }
            : null
        }
      />
    </Callout>
  );
}

/** V0.75 (1), #62: the hour:minute of a run, in the owner's own time. */
const hhmm = (iso: string) => clockTime(iso);

/** Buttons for the actions of one holder, routed through ui/ActionRow with optional newest run output drawer. */
function OfferBar({
  on,
  offers,
  runs,
  change,
  cwd,
  onRun,
  send,
  mergeDecision,
  thread,
}: {
  on: string;
  offers?: Offer[];
  runs?: OfferRun[];
  change?: Change;
  cwd?: string;
  onRun: Run;
  send?: Send;
  mergeDecision?: Decision;
  thread?: Pick<Thread, "id" | "hostId">;
}) {
  // V0.dialogs-review: a merge the need strip already offers has no second button here; its newest output stays one
  // press away (the ▤ reads every shown offer's runs).
  const list = barOffers(change, offers);
  const [open, setOpen] = useState<string | null>(null);
  const [starting, setStarting] = useState<string | null>(null);
  const ask = useAsk();
  const askMerge = useMerge();
  const withOut = [...shownOffers(offers, change)].reverse().find((o) => lastRun(runs, o.id)?.output);
  if (!list.length && !withOut) return null;
  // V0.97: Merge names and sends the head this card shows.
  const headOf = (o: Offer) => (o.run === "fyr" && o.effect === "pr.merge" ? change?.pr?.head : undefined);
  const onPress = (o: Offer) => {
    if (starting !== null) return;
    setStarting(o.id);
    const p =
      o.run !== "fyr" || o.effect !== "pr.merge"
        ? press(on, o, cwd, ask, onRun, headOf(o))
        : askMerge(
            changeMerge(
              change,
              headOf(o),
              send ? () => send("action.run", pressArgs(on, o, headOf(o))) : async () => (onRun("action.run", pressArgs(on, o, headOf(o))), null),
              { decision: mergeDecision, thread },
            ),
          );
    void Promise.resolve(p).finally(() => setStarting((s) => (s === o.id ? null : s)));
  };

  const actions: ActionItem[] = list.map((o) => {
    const why = unavailable(o, runs, change);
    // V0.75 (1), #62: a used action carries its result on the button and turns quiet; a failure keeps its weight.
    const { state: st, last, cls, mark, word } = offerLook(o, runs, hhmm);
    const head = headOf(o); // V0.97, V0.owner-words: the commit the press is fixed to, on the button's title
    const title = st === "fresh" ? (why ?? `${offerDetail(o, cwd)}${head ? ` · commit ${shortHead(head)}` : ""}`) : `${offerDetail(o, cwd)} · the last run ${last?.running ? "is running" : last?.ok ? "succeeded" : "failed"}`;
    return {
      id: o.id,
      kind: offerKind(cls),
      label: `${mark}${o.label}${word}`,
      loading: st === "running" || starting === o.id,
      disabled: !!why,
      class: cls.trim() || undefined,
      title,
      onClick: () => onPress(o),
    };
  });

  return (
    <div class="offers">
      <ActionRow
        actions={actions}
        busy={starting !== null}
        rowClass="offb"
        trailing={
          /* the newest run's output, one press away, on a control of its own: a button cannot hold a button */
          withOut && (
            <IconButton
              size="xs"
              variant={open === withOut.id ? "default" : "ghost"}
              pressed={open === withOut.id}
              aria-expanded={open === withOut.id}
              label={`${withOut.label}: the last run's output`}
              class={cx("offout-b", open === withOut.id && "on")}
              onClick={() => setOpen(open === withOut.id ? null : withOut.id)}
            >
              ▤
            </IconButton>
          )
        }
      />
      {open !== null && <CodeWell class="offout">{lastRun(runs, open)?.output}</CodeWell>}
    </div>
  );
}

/** The view's actions run through its page (fyr.run, data-action); the owner confirms a script or a fyr action
 *  first, as on a button (V0.68 (8)), so a page cannot run one by itself. */
export function useViewAction(onRun: Run, cwd?: string) {
  const ask = useAsk();
  return (o: Offer) => press("view", o, cwd, ask, onRun);
}

/** V0.project-playbook, Decision 0049 Pillar 4: playbook stage trail backed directly by ui/StageTrack. */
function StageTrail({ steps, inline }: { steps: PlaybookStageStep[]; inline?: boolean }) {
  if (!steps.length) return null;
  const trackSteps: StageStep[] = steps.map((s) => ({
    id: s.name,
    label: s.state === "reached" ? `on ${s.name}` : s.state === "failed" ? `${s.name} failed` : `${s.name} next`,
    state: s.state === "reached" ? "done" : s.state === "failed" ? "fail" : "pending",
    url: s.url,
    class: cx("chst", s.state),
  }));
  return (
    <StageTrack
      steps={trackSteps}
      inline={inline}
      showMark={false}
      class={inline ? undefined : "chstages"}
      ariaLabel={inline ? undefined : `Stages: ${stageText(steps)}`}
      title={inline ? stageText(steps) : undefined}
    />
  );
}

const KIND: Record<string, string> = { code: "⌥", infra: "☁", host: "▣", data: "⛁", doc: "▤", design: "◇", other: "•" };

/** Phone equivalent of MoreMenu on a ChangeCard: opens an AnchoredOverlay BottomSheet integrated with Back layers. */
export function ChangeMoreSheet({ items, busy, onPick, label, title }: { items: MenuItem[]; busy?: boolean; onPick(id: string): void; label: string; title: string }) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  return (
    <div class="tmenu mmenu">
      <Button ref={btn} class="btn mmenu-b" disabled={busy} aria-busy={busy || undefined} aria-haspopup="dialog" aria-expanded={open} aria-label={label} title={label} onClick={() => !busy && setOpen(true)}>
        ⋯
      </Button>
      <AnchoredOverlay
        open={open}
        anchor={btn}
        label={label}
        sheetClass="lensm phone"
        sheetHeader={<div class="m-shh ell">{title}</div>}
        layer
        escapeOnPhone
        onClose={() => setOpen(false)}
      >
        <div class="m-lens-list" role="menu" aria-label={label}>
          <MenuRows items={items} onPick={(it) => (setOpen(false), onPick(it.id))} />
        </div>
      </AnchoredOverlay>
    </div>
  );
}

/** The Changes tab's list (V0.59 (8)): the open changes, newest first, above the branch diff; V0.98 (3): then the
 *  done ones, folded under "Done here", each with why it finished. */
export function ChangeList({ t, onRun }: { t: Thread; onRun: Run }) {
  const { open, done } = openAndDone(t);
  // V0.project-playbook: where a merged change is among the project's stages.
  const project = projectOf(t, useDirectory().projects);
  const stages = stagesOf(project);
  if (!open.length && !done.length) return null;
  return (
    <section class="chl" aria-label="Changes">
      {open.map((c) => (
        <ChangeCard key={c.id} c={c} cwd={t.cwd} onRun={onRun} thread={t} stages={stages} project={project} />
      ))}
      {done.length > 0 && (
        <Disclosure
          variant="row"
          chevronAt="start"
          keepMounted
          class="chdone"
          summary={
            <>
              Done here <Badge tone="neutral" mono class="bdn">{done.length}</Badge>
            </>
          }
        >
          {done.map((c) => (
            <div key={c.id} class="chdrow" title={c.key}>
              <span class="ell">{c.title}</span>
              <span class="ok">
                {doneText(c, hhmm)}
                <StageTrail steps={stageTrail(c, stages)} inline />
              </span>
            </div>
          ))}
        </Disclosure>
      )}
    </section>
  );
}

/** One change: rail, conditions, targets, proof and its actions. `from` is a line above the title (the board names
 *  the thread there). */
export function ChangeCard({
  c,
  cwd,
  onRun,
  from,
  thread,
  stages,
  project,
  left = leftOpen(c, thread),
}: {
  c: Change;
  cwd?: string;
  onRun: Run;
  from?: ComponentChildren;
  /** the thread the change is of: its merge reports host refusals and surfaces any open merge brief in MergeDialog */
  thread?: Pick<Thread, "id" | "hostId"> & Partial<Pick<Thread, "decisions" | "settledAt">>;
  /** V0.settled-open-changes: open in a settled thread; a list that knows every thread says so for a host record */
  left?: boolean;
  /** V0.project-playbook: the stages of the change's project */
  stages?: PlaybookEntry[];
  /** V0.board-view: the change's project, so a repo target reads as its name */
  project?: Pick<Project, "name" | "repo">;
}) {
  const { phone } = useFront();
  const api = useApi();
  const send: Send = async (action, args) => {
    if (!thread) return (onRun(action, args), null);
    const r = await api.command(thread.hostId, action, thread.id, args);
    return r.ok ? null : (r.error ?? "The merge did not start.");
  };
  const r = rail(c);
  const conds = openConditions(c);
  const dep = afterCondition(c);
  const otherConds = dep ? conds.filter((k) => k.type !== "after") : conds;
  const hasFail = conds.some((k) => k.status === "fail");
  const rev = c.revisions?.at(-1);
  const ask = useAsk();
  const parked = parkedLine(c, hhmm);
  const [menuBusy, setMenuBusy] = useState(false);
  const [unparking, setUnparking] = useState(false);
  const mergeDecision = findMergeDecision(thread?.decisions, { changeId: c.id, prUrl: c.pr?.url });
  // V0.72: the owner ends any change that has not ended, through Fyr's own confirmation.
  const end = async () => {
    const a = endChangeAsk(c);
    if (await ask(a)) await Promise.resolve(onRun("change.end", endArgs(c, a)));
  };
  // V0.board-view: the owner's corrections are one step away, behind the card's ⋯, not a footer on every card.
  const menu: MenuItem[] = [
    ...(canRefresh(c) ? [{ id: "refresh", label: "Refresh now", hint: "Read GitHub and git now", ...(c.pr?.checkedAt ? { sub: checkedText(c.pr.checkedAt, Date.now()) } : {}) }] : []),
    ...(canDone(c) ? [{ id: "done", label: "Done", hint: "Mark this change done: it leaves the board" }] : []),
    ...(canEnd(c) ? [{ id: "end", label: "End change…" }] : []),
  ];
  const pick = (id: string) => {
    if (menuBusy) return;
    setMenuBusy(true);
    const p =
      id === "refresh"
        ? onRun("change.refresh", { change: c.id }) // V0.101: reads GitHub and git now
        : id === "done"
          ? onRun("change.done", doneArgs(c)) // V0.98 (4): the host sends it to a host record when the card is one
          : id === "end"
            ? end()
            : undefined;
    void Promise.resolve(p).finally(() => setMenuBusy(false));
  };
  const cardTone = hasFail ? "err" : c.need && !c.need.muted ? "beam" : c.done ? "ok" : "neutral";
  const phaseTone = hasFail ? "err" : c.done ? "ok" : c.need && !c.need.muted ? "beam" : "neutral";
  return (
    <Card as="article" tone={cardTone} class={cx("chc", r.end && "end", hasFail && "fail")}>
      {from && <div class="chfrom">{from}</div>}
      <CardHeader
        raw
        class="chh"
        end={
          <>
            <Badge tone={phaseTone} class="chp" title={phaseText(c, left)}>
              {phaseText(c, left)}
            </Badge>
            {menu.length > 0 && (phone ? <ChangeMoreSheet items={menu} busy={menuBusy} onPick={pick} label={`Actions for ${c.title}`} title={c.title} /> : <MoreMenu items={menu} busy={menuBusy} onPick={pick} label={`Actions for ${c.title}`} />)}
          </>
        }
      >
        <span class="chk" title={c.kind} aria-hidden="true">
          {KIND[c.kind] ?? "•"}
        </span>
        <span class="cht ell" title={c.key}>
          {c.title}
        </span>
      </CardHeader>
      <CardBody class="chc-b">
        {r.steps.length > 0 && (
          <ol class="chrail" aria-label={`Phase: ${phaseText(c, left)}`}>
            {r.steps.map((s) => (
              <li key={s.phase} class={s.state}>
                {left && s.phase === "working" ? "open" : s.phase}
              </li>
            ))}
          </ol>
        )}
        <StageTrail steps={stageTrail(c, stages ?? [])} />
        {dep && (
          <div class="chdep-row" role={dep.status === "fail" ? "alert" : "status"}>
            <Badge tone={dep.status === "fail" ? "err" : "neutral"} class={cx("chdep", dep.status)}>
              {dep.text}
            </Badge>
          </div>
        )}
        {otherConds.length > 0 && (
          <ul class="chcond">
            {otherConds.map((k) => (
              <li key={k.type} class={k.status}>
                <b>{k.type}</b> {k.reason || k.status}
                {k.source === "agent" ? <span class="setd"> · reported</span> : null}
              </li>
            ))}
          </ul>
        )}
        {/* Decision 0049 Pillar 4: unified SensitiveCallout (Callout tone="err") across ActionCard, ChangeCard, PrView & MergeDialog. */}
        <SensitiveCallout sensitive={c.sensitive} done={mergeDecision ? decisionDone(mergeDecision) || undefined : undefined} />
        {c.ciStale && (
          <Callout tone={c.need ? "beam" : "neutral"} role="note" class="chstale">
            {ciStaleLine(c.ciStale)}
          </Callout>
        )}
        {mergeDecision && <MergeBrief d={mergeDecision} hostId={thread?.hostId} />}
        {c.need && <NeedLine c={c} onRun={onRun} send={send} mergeDecision={mergeDecision} thread={thread} />}
        {autoMergeLine(c) && <div class="chauto setd">{autoMergeLine(c)}</div>}
        {parked && (
          <div class="chparked setd" title="It comes back to Your move when something on it changes">
            {parked}
            <Button
              variant="ghost"
              size="xs"
              loading={unparking}
              disabled={unparking}
              class="chundo"
              onClick={() => {
                if (unparking) return;
                setUnparking(true);
                void Promise.resolve(onRun("change.unpark", parkArgs(c))).finally(() => setUnparking(false));
              }}
            >
              Undo
            </Button>
          </div>
        )}
        <div class="chmeta setd">
          {[c.branch && `branch ${c.branch}`, ...(c.targets ?? []).map((t) => targetLabel(t, project)), c.group && `group ${c.group}`, rev && `rev ${rev.id.slice(0, 12)}${rev.summary ? `: ${rev.summary}` : ""}`].filter(Boolean).join(" · ")}
        </div>
        {(c.evidence?.length ?? 0) > 0 && (
          <div class="chevid">
            {c.evidence!.map((e) =>
              e.url ? (
                <a key={e.url} href={e.url} target="_blank" rel="noreferrer">
                  {e.title || e.kind}
                </a>
              ) : (
                <span key={e.attachment}>{e.title || e.kind}</span>
              ),
            )}
          </div>
        )}
        <OfferBar on={c.id} offers={c.offers} runs={c.runs} change={c} cwd={cwd} onRun={onRun} send={send} mergeDecision={mergeDecision} thread={thread} />
        {c.done && <div class="chdonel setd">{doneText(c, hhmm)}</div>}
      </CardBody>
    </Card>
  );
}
