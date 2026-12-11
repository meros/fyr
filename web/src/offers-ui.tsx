// The change list and the action buttons (SPEC 0.5 V0.59 (8), V0.60 (7)). One button bar for every holder: a
// change, the thread, the live view (its page runs them through the bridge).

import { useEffect, useRef, useState } from "preact/hooks";
import { createPortal } from "preact/compat";
import { Fragment, type ComponentChildren } from "preact";
import type { Change, Offer, OfferRun, PlaybookEntry, Project, Thread } from "./types.ts";
import { targetLabel } from "./targets.ts";
import { MenuRows, MoreMenu } from "./menu-ui.tsx";
import { BottomSheet } from "./motion-ui.tsx";
import type { MenuItem } from "./menu.ts";
import { stageText, stageTrail, stagesOf, type StageStep } from "./playbook.ts";
import { projectOf } from "./projects.ts";
import { useDirectory } from "./project-ui.tsx";
import { allowArgs, askYes, barOffers, stripMerge, canDone, canEnd, canPark, canRefresh, checkedText, declineArgs, doneArgs, doneText, openAndDone, endArgs, endChangeAsk, lastRun, needLook, offerDetail, offerLook, openConditions, parkArgs, parkedLine, phaseText, pressArgs, rail, shownOffers, unavailable } from "./offers.ts";
import { press } from "./confirm.ts";
import { headLabel, type MergeAsk } from "./pr.ts";
import { useAsk } from "./confirm-ui.tsx";
import { autoMergeLine } from "./automerge.ts";
import { changeSensitive, mergeAfterAsk, sensitiveLine } from "./sensitive.ts";
import { ciStaleLine } from "./effects.ts";
import { CHANGE, CHANGE_DESC, NOT_YET, NOT_YET_DESC, declinesWithReason } from "./decline.ts";
import { ChangeLine } from "./decline-ui.tsx";
import { useMerge } from "./merge-ui.tsx";
import { useApi } from "./api-context.ts";
import { Badge, Button, Callout, Card, CardBody, CardHeader, CodeWell, IconButton, StatusDot, cx, type ButtonVariant } from "./ui/index.ts";
import { GITHUB_CHECK, GITHUB_CHECK_DESC, GITHUB_CHECKING, GITHUB_MERGE, changeGitHubMerge } from "./workflow-scope.ts";
import { useGitHubMergeRefresh } from "./workflow-scope-ui.tsx";
import { clockTime } from "./format.ts";


type Run = (action: string, args?: Record<string, unknown>) => unknown;
/** A command whose refusal the Merge dialog shows: resolves to the host's error, or null when the host took it. */
type Send = (action: string, args?: Record<string, unknown>) => Promise<string | null>;

/** V0.dialogs-review: what the Merge dialog asks about a change's merge. The method is the change's own here
 *  (`action.run` and `thread.answer` take none), so the dialog offers no choice of it. */
const changeMerge = (c: Change | undefined, sha: string | undefined, run: () => Promise<string | null>): MergeAsk => ({ number: c?.pr?.number, title: c?.pr?.title ?? c?.title, repo: c?.pr?.repo, sha, sensitive: changeSensitive(c) || undefined, run });

function offerVariant(cls: string): ButtonVariant {
  if (cls.includes("bad")) return "danger";
  if (cls.includes("p")) return "primary";
  if (cls.includes("used")) return "ghost";
  return "default";
}

/** V0.101 (decision 0024 sections 5 and 9): why the change waits on the owner, inline on its card. An ask shows its
 *  answer (a merge ask bound to its head) and Not now, which declines it; Ready shows Merge bound to the head and Not
 *  now; a failure the agent stopped on shows Not now; a failure while the agent runs is muted, without the beam.
 *  V0.dialogs-review: its Merge is the card's one Merge button (offers.ts `stripMerge`): it carries the state of the
 *  merge it runs (running, failed), and a sensitive one asks in the Merge dialog, as every merge that asks. */
function NeedLine({ c, onRun, send }: { c: Change; onRun: Run; send: Send }) {
  const n = c.need!;
  const look = needLook(n);
  const merge = stripMerge(c);
  const askMerge = useMerge();
  const [busy, setBusy] = useState<null | "yes" | "decline" | "change" | "park">(null);
  const runBusy = (kind: "yes" | "decline" | "change" | "park", fn: () => unknown) => {
    if (busy !== null) return;
    setBusy(kind);
    void Promise.resolve(fn()).finally(() => setBusy(null));
  };
  let yes: { label: string; title?: string; cls?: string; busy?: boolean; off?: string; run: () => unknown } | null = null;
  if (n.cause === "ask") {
    const args = allowArgs(n);
    // V0.sensitive-pr: a sensitive merge asks first, with its reason.
    const run = n.action === "pr.merge" ? () => mergeAfterAsk(changeMerge(c, n.head, () => send("thread.answer", args)), askMerge, () => (onRun("thread.answer", args), true)) : () => onRun("thread.answer", args);
    yes = { ...askYes(n), run };
  } else if (n.cause === "ready" && merge && n.head) {
    const args = pressArgs(c.id, merge, n.head);
    const st = offerLook(merge, c.runs, hhmm);
    const off = unavailable(merge, c.runs, c) ?? undefined;
    // the mark says what the time after the label is: the merge ran then (✓), or failed (✕)
    yes = { label: `${st.mark}${look.button}${st.word}`, cls: st.cls, busy: st.state === "running", off, run: () => mergeAfterAsk(changeMerge(c, n.head, () => send("action.run", args)), askMerge, () => (onRun("action.run", args), true)) };
  }
  // V0.decline-reason: a merge ask's no is Not yet, or Change… with one line
  const [chg, setChg] = useState<string | null>(null);
  const withReason = n.cause === "ask" && declinesWithReason(n.action);
  // V0.workflow-scope: Fyr cannot merge this PR; Merge on GitHub stands where Merge stood, with why
  const gh = (n.cause === "ask" && n.action === "pr.merge") || n.cause === "ready" ? changeGitHubMerge(c) : null;
  if (gh) yes = null;
  // V0.github-merge-recheck: arm return-to-Fyr refresh on click, and offer Check now beside Merge on GitHub
  const { checking, onOpenGitHub, onCheckNow } = useGitHubMergeRefresh(gh, (change) => onRun("change.refresh", { change }));
  const yesVariant: ButtonVariant = yes?.cls?.includes("bad") ? "danger" : yes?.cls?.includes("used") ? "ghost" : "primary";
  return (
    <Callout inline tone={n.muted ? "neutral" : "beam"} role={n.muted ? "" : "status"} class={cx("chneed", n.cause, n.muted && "muted")}>
      {look.beam && <StatusDot tone="beam" pulse={!n.muted} class="beamdot" />}
      <span class="chnq">{look.line}</span>
      {yes && (
        <Button variant={yesVariant} size="sm" loading={yes.busy || busy === "yes"} class={cx("btn p sm", yes.cls && yes.cls !== " p" && yes.cls.trim())} title={yes.off ?? yes.title} disabled={!!yes.off || busy !== null} onClick={() => runBusy("yes", yes!.run)}>
          {yes.label}
        </Button>
      )}
      {gh && (
        <a
          class="ui-btn primary sm btn p sm ghm"
          href={gh.url}
          target="_blank"
          rel="noreferrer"
          title={gh.why}
          onClick={onOpenGitHub}
          onAuxClick={(e) => {
            if (e.button === 1) onOpenGitHub();
          }}
        >
          {GITHUB_MERGE}
        </a>
      )}
      {gh && (
        <Button size="sm" loading={checking} class="btn sm ghchk" data-action="check-github" title={GITHUB_CHECK_DESC} onClick={onCheckNow}>
          {checking ? GITHUB_CHECKING : GITHUB_CHECK}
        </Button>
      )}
      {gh && <span class="chnq ghwhy">{gh.why}</span>}
      {n.cause === "ask" && (
        <Button size="sm" loading={busy === "decline"} disabled={busy !== null} class="btn sm chdecl" title={withReason ? NOT_YET_DESC : "Decline the ask"} onClick={() => runBusy("decline", () => onRun("thread.answer", declineArgs(n)))}>
          {withReason ? NOT_YET : "Not now"}
        </Button>
      )}
      {withReason && (
        <Button size="sm" disabled={busy !== null} class={cx("btn sm chdecl chchg", chg !== null && "on")} title={CHANGE_DESC} aria-expanded={chg !== null} onClick={() => setChg(chg === null ? "" : null)}>
          {CHANGE}
        </Button>
      )}
      {withReason && chg !== null && <ChangeLine class="chchgf" value={chg} busy={busy === "change"} onInput={setChg} onSend={() => runBusy("change", () => onRun("thread.answer", declineArgs(n, chg)))} onCancel={() => setChg(null)} />}
      {canPark(c) && (
        <Button size="sm" loading={busy === "park"} disabled={busy !== null} class="btn sm chpark" title="Out of Needs you until the head changes" onClick={() => runBusy("park", () => onRun("change.park", parkArgs(c)))}>
          Not now
        </Button>
      )}
    </Callout>
  );
}

/** Buttons for the actions of one holder, primary first, with what each runs and the newest result. */
/** V0.75 (1), #62: the hour:minute of a run, in the owner's own time. */
const hhmm = (iso: string) => clockTime(iso);

function OfferBar({ on, offers, runs, change, cwd, onRun, send }: { on: string; offers?: Offer[]; runs?: OfferRun[]; change?: Change; cwd?: string; onRun: Run; send?: Send }) {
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
        : askMerge(changeMerge(change, headOf(o), send ? () => send("action.run", pressArgs(on, o, headOf(o))) : async () => (onRun("action.run", pressArgs(on, o, headOf(o))), null)));
    void Promise.resolve(p).finally(() => setStarting((s) => (s === o.id ? null : s)));
  };
  return (
    <div class="offers">
      <div class="offb">
        {list.map((o) => {
          const why = unavailable(o, runs, change);
          // V0.75 (1), #62: a used action carries its result on the button and turns quiet; a failure keeps its weight.
          const { state: st, last, cls, mark, word } = offerLook(o, runs, hhmm);
          const title = st === "fresh" ? (why ?? offerDetail(o, cwd)) : `${offerDetail(o, cwd)} · the last run ${last?.running ? "is running" : last?.ok ? "succeeded" : "failed"}`;
          return (
            <Button key={o.id} variant={offerVariant(cls)} size="sm" loading={st === "running" || starting === o.id} class={cx("btn sm", cls.trim())} disabled={!!why || starting !== null} title={title} onClick={() => onPress(o)}>
              {mark}
              {headLabel(o.label, headOf(o))}
              {word}
            </Button>
          );
        })}
        {/* the newest run's output, one press away, on a control of its own: a button cannot hold a button */}
        {withOut && (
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
        )}
      </div>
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

/** V0.project-playbook: where a merged change is among its project's stages: each one reached, failed or ahead, and
 *  a reached stage with an address is a link to it. `inline` is the done row's form, after why the change finished.
 *  The same on the desktop and the phone. */
function StageTrail({ steps, inline }: { steps: StageStep[]; inline?: boolean }) {
  if (!steps.length) return null;
  const items = steps.map((s, i) => {
    const word = s.state === "reached" ? `on ${s.name}` : s.state === "failed" ? `${s.name} failed` : `${s.name} next`;
    const uiState = s.state === "reached" ? "done" : s.state === "failed" ? "fail" : "pending";
    return (
      <Fragment key={s.name}>
        {!inline && i > 0 && (
          <span class="ui-stage-sep" aria-hidden="true">
            →
          </span>
        )}
        <span class={cx("ui-stage", uiState, "chst", s.state)}>
          {s.url && s.state === "reached" ? (
            <a href={s.url} target="_blank" rel="noreferrer">
              {word}
            </a>
          ) : (
            word
          )}
        </span>
      </Fragment>
    );
  });
  return inline ? (
    <span class="chstages in" title={stageText(steps)}>
      {items}
    </span>
  ) : (
    <div class="ui-stages chstages" role="note" aria-label={`Stages: ${stageText(steps)}`}>
      {items}
    </div>
  );
}

const KIND: Record<string, string> = { code: "⌥", infra: "☁", host: "▣", data: "⛁", doc: "▤", design: "◇", other: "•" };

/** Phone equivalent of MoreMenu on a ChangeCard: opens a BottomSheet integrated with Back layers instead of an inline dropdown. */
function ChangeMoreSheet({ items, busy, onPick, label, title }: { items: MenuItem[]; busy?: boolean; onPick(id: string): void; label: string; title: string }) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      e.stopPropagation();
      setOpen(false);
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [open]);
  const portalHost = btn.current?.closest(".m-app") ?? document.body;
  return (
    <div class="tmenu mmenu">
      <button ref={btn} type="button" class="btn mmenu-b" disabled={busy} aria-busy={busy || undefined} aria-haspopup="dialog" aria-expanded={open} aria-label={label} title={label} onClick={() => !busy && setOpen(true)}>
        ⋯
      </button>
      {open &&
        createPortal(
          <BottomSheet onClose={() => setOpen(false)} label={label} cls="lensm phone" layer>
            <div class="m-shh ell">{title}</div>
            <div class="m-lens-list" role="menu" aria-label={label}>
              <MenuRows items={items} onPick={(it) => (setOpen(false), onPick(it.id))} />
            </div>
          </BottomSheet>,
          portalHost,
        )}
    </div>
  );
}

/** The Changes tab's list (V0.59 (8)): the open changes, newest first, above the branch diff; V0.98 (3): then the
 *  done ones, folded under "Done here", each with why it finished. */
export function ChangeList({ t, onRun, phone }: { t: Thread; onRun: Run; phone?: boolean }) {
  const { open, done } = openAndDone(t);
  // V0.project-playbook: where a merged change is among the project's stages.
  const project = projectOf(t, useDirectory().projects);
  const stages = stagesOf(project);
  if (!open.length && !done.length) return null;
  return (
    <section class="chl" aria-label="Changes">
      {open.map((c) => (
        <ChangeCard key={c.id} c={c} cwd={t.cwd} onRun={onRun} thread={t} stages={stages} project={project} phone={phone} />
      ))}
      {done.length > 0 && (
        <details class="chdone">
          <summary>
            Done here <Badge tone="neutral" mono class="bdn">{done.length}</Badge>
          </summary>
          {done.map((c) => (
            <div key={c.id} class="chdrow" title={c.key}>
              <span class="ell">{c.title}</span>
              <span class="ok">
                {doneText(c, hhmm)}
                <StageTrail steps={stageTrail(c, stages)} inline />
              </span>
            </div>
          ))}
        </details>
      )}
    </section>
  );
}

/** One change: rail, conditions, targets, proof and its actions. `from` is a line above the title (the board names
 *  the thread there). */
export function ChangeCard({ c, cwd, onRun, from, thread, stages, project, phone }: { c: Change; cwd?: string; onRun: Run; from?: ComponentChildren; /** the thread the change is of: its merge then reports the host's refusal in the Merge dialog */ thread?: Pick<Thread, "id" | "hostId">; /** V0.project-playbook: the stages of the change's project */ stages?: PlaybookEntry[]; /** V0.board-view: the change's project, so a repo target reads as its name */ project?: Pick<Project, "name" | "repo">; phone?: boolean }) {
  const api = useApi();
  const send: Send = async (action, args) => {
    if (!thread) return (onRun(action, args), null);
    const r = await api.command(thread.hostId, action, thread.id, args);
    return r.ok ? null : (r.error ?? "The merge did not start.");
  };
  const r = rail(c);
  const conds = openConditions(c);
  const hasFail = conds.some((k) => k.status === "fail");
  const rev = c.revisions?.at(-1);
  const ask = useAsk();
  const parked = parkedLine(c, hhmm);
  const [menuBusy, setMenuBusy] = useState(false);
  const [unparking, setUnparking] = useState(false);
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
            <Badge tone={phaseTone} class="chp" title={phaseText(c)}>
              {phaseText(c)}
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
          <ol class="chrail" aria-label={`Phase: ${c.phase}`}>
            {r.steps.map((s) => (
              <li key={s.phase} class={s.state}>
                {s.phase}
              </li>
            ))}
          </ol>
        )}
        <StageTrail steps={stageTrail(c, stages ?? [])} />
        {conds.length > 0 && (
          <ul class="chcond">
            {conds.map((k) => (
              <li key={k.type} class={k.status}>
                <b>{k.type}</b> {k.reason || k.status}
                {k.source === "agent" ? <span class="setd"> · reported</span> : null}
              </li>
            ))}
          </ul>
        )}
        {/* V0.board-view: one ink line with a lock: red is only for a failure. */}
        {c.sensitive && (
          <div role="note" class="chsens">
            <svg class="chlock" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <rect width="18" height="11" x="3" y="11" rx="2" ry="2" />
              <path d="M7 11V7a5 5 0 0 1 10 0v4" />
            </svg>
            <span>{sensitiveLine(c.sensitive)}</span>
          </div>
        )}
        {c.ciStale && (
          <Callout tone={c.need ? "beam" : "neutral"} role="note" class="chstale">
            {ciStaleLine(c.ciStale)}
          </Callout>
        )}
        {c.need && <NeedLine c={c} onRun={onRun} send={send} />}
        {autoMergeLine(c) && <div class="chauto setd">{autoMergeLine(c)}</div>}
        {parked && (
          <div class="chparked setd" title="It comes back to Needs you when something on it changes">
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
        <OfferBar on={c.id} offers={c.offers} runs={c.runs} change={c} cwd={cwd} onRun={onRun} send={send} />
        {c.done && <div class="chdonel setd">{doneText(c, hhmm)}</div>}
      </CardBody>
    </Card>
  );
}
