// V0.round (decision 0050): the Round's screen, one component for both fronts. It shows one card of Your move at a time:
// the thread's own card (decision-card.tsx, phone-cards.tsx, runcard-ui.tsx, offers-ui.tsx) with the same commands,
// under a progress line and the thread it belongs to. The phone differs in touch sizes and the header that all its
// screens have, and names no keys (it has no keyboard). Nothing here takes the focus or moves by itself (U26).

import type { ComponentChildren, FunctionComponent } from "preact";
import { useContext, useMemo, useState } from "preact/hooks";
import { useApi } from "../../api/api-context.ts";
import { ruleOffer, RULE_SUGGEST_ACTION } from "../thread/approval.ts";
import type { RoundMerge, RoundView } from "../../app/app-round.tsx";
import { useGoals } from "../../app/app-goals.tsx";
import { finishPlan, finishText, goalAsk, goalDoneText } from "../goals/goals.ts";
import { leadSays } from "../goals/goal-lines.ts";
import { GoalBar } from "../goals/goal-bar-ui.tsx";
import { ThreadsContext } from "../thread/thread-context.ts";
import { briefView, prWords, riskLine } from "../thread/decision.ts";
import { currentDecision } from "../../api/decode.ts";
import { DecisionCard } from "../thread/decision-card.tsx";
import { RoundPlaceContext } from "../thread/decision-ui.tsx";
import { failureWords } from "../thread/failure-words.ts";
import { minuteOf } from "../../ui/format.ts";
import { AllClear, Unreachable } from "../inbox/home-ui.tsx";
import { clearLine, homeMode, homeRunning, nextWake, offLine } from "../inbox/home.ts";
import type { HostInfo } from "../hosts/hosts.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { MergeBrief, MergeFactRows, MergeLead } from "../changes/merge-brief-ui.tsx";
import { SensitiveCallout } from "../changes/merge-ui.tsx";
import { NeedLine } from "../thread/offers-ui.tsx";
import { prForEffect, rowNeed } from "../thread/offers.ts";
import { MAllow, MAsk } from "../../phone/phone-cards.tsx";
import { projectName, recordOf } from "../projects/projects.ts";
import { changeSensitive } from "../changes/sensitive.ts";
import { roundBatch, roundLeft, type Round, type RoundKind } from "./round.ts";
import { askContext, earlierPreviewsLabel, groupContextItems } from "./round-context.ts";
import { Prose } from "../thread/conversation-ui.tsx";
import { PreviewCardView } from "../thread/preview-ui.tsx";
import { HostContext, ThreadIdContext } from "../thread/tool-calls-ui.tsx";
import { failedWhy, rowDetail, rowState } from "../inbox/rows.ts";
import { DockRun, ProseCommand } from "../thread/runcard-ui.tsx";
import { dockRun, settleChip, splitProse, waitingRuns } from "../thread/runcard.ts";
import { SECTIONS, type Sections } from "../inbox/inbox-order.ts";
import { isAvailable, type Conn } from "../../state/store.ts";
import type { Project } from "../../state/types/project.ts";
import type { Decision, Thread } from "../../state/types/thread.ts";
import { ActionCard, ActionRow, Button, Callout, Disclosure, IconButton, Kbd, cx, type ActionItem } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";
import { Chevron, CloseIcon } from "../../ui/Glyphs.tsx";

interface BodyProps {
  v: RoundView;
  t: Thread;
  projects: Project[];
}

/** V0.round-question-context: what the thread showed (screenshots, images, HTML previews) and said for this question,
 *  below the card so async loading never shifts the options under the owner's hands (U26). */
function QuestionContext({ v, t, d }: { v: RoundView; t: Thread; d: Decision }) {
  const api = useApi();
  const outKey = t.outbox.map((m) => m.id).join(",");
  const ctx = useMemo(
    () => (v.events ? askContext(v.events, d, { host: t.hostId, urls: api, outbox: outKey ? outKey.split(",") : [] }) : null),
    [v.events, d, t.hostId, api, outKey],
  );
  const blocks = useMemo(() => (ctx ? groupContextItems(ctx.items) : []), [ctx]);
  const allPreviews = useMemo(() => (ctx ? [...ctx.previews, ...ctx.earlierPreviews] : []), [ctx]);

  if (v.events === undefined) {
    return (
      <div class="rd-qctx rd-qst" role="status">
        Loading context from the thread…
      </div>
    );
  }
  if (!ctx || (!blocks.length && !ctx.earlierPreviews.length)) {
    if (!v.eventsFailed) return null;
    return (
      <div class="rd-qctx rd-qst" role="status">
        Could not load the thread's messages and previews.
      </div>
    );
  }
  return (
    <HostContext.Provider value={t.hostId}>
      <ThreadIdContext.Provider value={t.id}>
        <section class="rd-qctx" aria-label="From the thread">
          {blocks.length > 0 && <div class="rd-qctx-h">From the thread</div>}
          {blocks.map((b) =>
            b.kind === "images" ? (
              <div key={b.key} class={cx("rd-qgrid", b.cards.length > 1 && "two")}>
                {b.cards.map((card) => (
                  <PreviewCardView key={card.seq} card={card} all={allPreviews} />
                ))}
              </div>
            ) : b.kind === "preview" ? (
              <PreviewCardView key={b.key} card={b.card} all={allPreviews} />
            ) : (
              <div key={b.key} class="rd-qmsg">
                {splitProse(b.text).map((part, i) =>
                  part.kind === "cmd" ? <ProseCommand key={i} text={part.text} /> : <Prose key={i} text={part.text} host={t.hostId} />,
                )}
              </div>
            ),
          )}
          {ctx.earlierPreviews.length > 0 && (
            <Disclosure variant="inline" chevronAt="start" class="rd-qearly" summary={earlierPreviewsLabel(ctx.earlierPreviews.length)}>
              <div class={cx("rd-qgrid", ctx.earlierPreviews.filter((c) => c.kind === "image").length > 1 && "two")}>
                {ctx.earlierPreviews.map((card) => (
                  <PreviewCardView key={card.seq} card={card} all={allPreviews} />
                ))}
              </div>
            </Disclosure>
          )}
        </section>
      </ThreadIdContext.Provider>
    </HostContext.Provider>
  );
}

/** A question, an approval or a merge the agent asks for: the thread's Decision card. */
function DecisionBody({ v, t, projects }: BodyProps) {
  const { phone } = useFront();
  const d = v.decision;
  if (!d) return null;
  const more = t.decisions.length - 1 + waitingRuns(t);
  const offer = ruleOffer(d, recordOf(projects, t.projectId));
  const onRule = (shape: string, accept: boolean) => v.run(RULE_SUGGEST_ACTION, { id: t.projectId, shape, accept });
  const onRefresh = (change: string) => void v.run("change.refresh", { change });
  if (!phone)
    return (
      <>
        <DecisionCard d={d} more={more} card={v.card} onCard={v.onCard} onAllow={(x, ok, change) => void v.allow(x, ok, change)} onSubmitAsk={(x, cs) => void v.submit(x, cs)} onCancelAsk={(x) => void v.cancel(x)} onRefresh={onRefresh} offer={offer} onRule={onRule} pr={prForEffect(t, d)} cwd={t.cwd} host={t.host || undefined} hostId={t.hostId} changes={t.changes} />
        {d.kind === "ask" && <QuestionContext v={v} t={t} d={d} />}
      </>
    );
  if (d.kind === "ask")
    return v.card && v.card.decisionId === d.id ? (
      <MAsk d={d} more={more} card={v.card} onCard={v.onCard} submit={(cs) => v.submit(d, cs)} cancel={() => v.cancel(d)} hostId={t.hostId} belowCard={<QuestionContext v={v} t={t} d={d} />} />
    ) : null;
  return <MAllow d={d} more={more} t={t} host={t.host ?? ""} commit={(ok, change) => v.allow(d, ok, change)} onRefresh={onRefresh} offer={offer} onRule={onRule} />;
}

/** A command the agent asks the owner to run: the thread's docked Run card. Its output is in the thread. */
function RunBody({ v, t }: BodyProps) {
  const dock = dockRun(t);
  if (!dock) return null;
  return <DockRun o={dock.o} t={t} host={t.host || undefined} more={dock.waiting - 1} onRun={v.run} onShow={() => {}} />;
}

/** The shell of the cards a thread has no docked card for, the same as the Decision card's. */
function PlainCard({ header, lead, children, actions, state }: { header: string; lead?: ComponentChildren; children?: ComponentChildren; actions?: ActionItem[]; state: Thread["attention"]["state"] }) {
  const { phone } = useFront();
  return (
    <ActionCard
      kind="approval"
      docked
      class={phone ? "m-ask dcard" : "ask dcard"}
      headerClass={phone ? "m-ah" : "ah"}
      bodyClass={phone ? "m-abody" : "ab"}
      aria-label={header}
      icon={<StateIcon state={state} size={14} />}
      header={<b class="dec-h ell">{header}</b>}
      lead={lead}
    >
      {children}
      {actions && <ActionRow actions={actions} class="dec" rowClass="runc-b dec-b" />}
    </ActionCard>
  );
}

const Lead = ({ text }: { text: string }) => (
  <div class="rd-lead">
    <h2 class="rd-what">{text}</h2>
  </div>
);

/** A change ready to merge with no ask behind it: the need line's own Merge (V0.101), bound to the head it shows. */
function MergeBody({ v, t }: BodyProps) {
  const { phone } = useFront();
  const n = rowNeed(t);
  if (!n) return null;
  const c = n.change;
  return (
    <PlainCard state="asking" header={c.pr ? `Merge #${c.pr.number}` : "Merge"} lead={<MergeLead d={{}} title={c.pr?.title ?? c.title} hostId={t.hostId} />}>
      <div class={cx("eff", phone && "m-eff")}>
        <SensitiveCallout sensitive={changeSensitive(c)} />
        <MergeFactRows pr={c.pr} onChanges={() => v.open("changes")} />
      </div>
      <div class="dec">
        <NeedLine c={c} onRun={v.run} send={v.send} thread={t} />
      </div>
    </PlainCard>
  );
}

function SettleBody({ v, t }: BodyProps) {
  const [busy, setBusy] = useState(false);
  const why = settleChip(t)?.why;
  return (
    <PlainCard
      state={t.attention.state}
      header="Settle"
      lead={<Lead text={t.title || "Untitled"} />}
      actions={[
        {
          id: "settle",
          kind: "primary",
          label: "Settle",
          kbd: "1",
          dataKey: "1",
          loading: busy,
          disabled: busy || !isAvailable(t, "thread.settle"),
          onClick: () => {
            setBusy(true);
            void v.run("thread.settle").finally(() => setBusy(false));
          },
        },
      ]}
    >
      <p class="rd-why">{why ? `The agent says the work is done: ${why}.` : "The agent says the work is done."}</p>
    </PlainCard>
  );
}

/** What cannot be answered here: its reason, Retry for a failed run, and the thread. */
function OpenBody({ v, t }: BodyProps) {
  const [busy, setBusy] = useState(false);
  const failed = t.attention.state === "failed";
  const next = failed && t.failure ? failureWords(t.failure).next : "";
  const why = failed ? [failedWhy(t), next].filter(Boolean).join(" · ") : rowDetail(t) || (t.attention.reason ?? "");
  const actions: ActionItem[] = [];
  if (failed && isAvailable(t, "thread.retry"))
    actions.push({
      id: "retry",
      kind: "primary",
      label: "Retry",
      kbd: "1",
      dataKey: "1",
      loading: busy,
      disabled: busy,
      onClick: () => {
        setBusy(true);
        void v.run("thread.retry").finally(() => setBusy(false));
      },
    });
  actions.push({ id: "open", kind: actions.length ? "secondary" : "primary", label: "Open thread", kbd: "t", onClick: () => v.open() });
  return (
    <PlainCard state={t.attention.state} header={rowState(t)} lead={<Lead text={t.title || "Untitled"} />} actions={actions}>
      {why && <p class="rd-why">{why}</p>}
    </PlainCard>
  );
}

/** V0.round-merges: one merge of a shared card: what it does, its risk and what was run, what Fyr read, its pictures and
 *  its thread. Its box takes it out of the press below. */
function MergeItem({ m, v, busy }: { m: RoundMerge; v: RoundView; busy: boolean }) {
  const d = currentDecision(m.thread);
  const b = d && briefView(d);
  if (!d || !b?.says) return null;
  const pr = prForEffect(m.thread, d);
  const num = pr?.number ?? Number(/\/pull\/(\d+)/.exec(String(d.effect?.args?.pr ?? ""))?.[1] ?? 0);
  const { says } = b;
  const more = [says.pairs.length ? "pictures" : "", says.lookAt.length ? "where to look" : ""].filter(Boolean).join(" and ");
  const state = m.item.done ? "Merging" : m.gone ? "No longer waits" : v.round?.sent.includes(m.item.key) ? "Next" : "";
  return (
    <li class={cx("rd-m", (m.item.done || m.gone) && "off", m.item.out && "out")} data-id={m.thread.id}>
      <label class="rd-mc">
        <input type="checkbox" checked={!m.item.out && !m.gone} disabled={busy || m.gone || m.item.done} onChange={(e) => v.leaveOut(m.item.key, !(e.currentTarget as HTMLInputElement).checked)} />
        <b class="rd-mw">{says.what}</b>
        {state && <span class="rd-ms">{state}</span>}
      </label>
      <div class="rd-md">
        <div class="mb-row">
          <span class="mb-src">Agent</span>
          <span class="mb-t">{[riskLine(says.risk, says.riskWhy), says.verified.length ? `ran ${says.verified.join(", ")}` : ""].filter(Boolean).join(" · ")}</span>
        </div>
        <div class="mb-row mb-known">
          <span class="mb-src">Fyr</span>
          <span class="mb-t">{[prWords(pr), b.known].filter(Boolean).join(" · ")}</span>
        </div>
        {more && (
          <Disclosure chevronAt="start" class="eff-det" summary={`See ${more}`}>
            <RoundPlaceContext.Provider value={{ onChanges: () => v.openMerge(m) }}>
              <MergeBrief d={d} pr={pr} hostId={m.thread.hostId} />
            </RoundPlaceContext.Provider>
          </Disclosure>
        )}
        <button type="button" class="rd-open" title="Its changes, in its thread; back returns here" onClick={() => v.openMerge(m)}>
          <span class="ell">{[num ? `#${num}` : "", m.thread.title || "Untitled"].filter(Boolean).join(" ")}</span>
          <span aria-hidden="true"><Chevron /></span>
        </button>
      </div>
    </li>
  );
}

/** V0.round-merges: several low-risk merges of one project, one press. Each is sent to its own thread and lands or fails
 *  by itself; what is left out or refused comes back as a card of its own. */
function MergesBody({ v }: BodyProps) {
  const busy = v.merges.some((m) => v.round?.sent.includes(m.item.key) || m.item.done);
  const n = v.merges.filter((m) => !m.item.out && !m.gone).length;
  return (
    <PlainCard
      state="asking"
      header={`${v.merges.length} low-risk merges`}
      lead={<p class="rd-why">Low risk by their agents' own word. Each is merged by itself: one that fails, or that you leave out, comes back alone.</p>}
      actions={[
        { id: "merges", kind: "primary", label: busy ? "Merging…" : n === 1 ? "Merge 1" : `Merge ${n}`, kbd: "1", dataKey: "1", loading: busy, disabled: busy || n === 0, onClick: () => void v.mergeAll() },
        { id: "apart", kind: "secondary", label: "One at a time", kbd: "2", dataKey: "2", disabled: busy, title: "A card of its own for each", onClick: v.apart },
      ]}
    >
      <ul class="rd-ml">
        {v.merges.map((m) => (
          <MergeItem key={m.item.key} m={m} v={v} busy={busy} />
        ))}
      </ul>
    </PlainCard>
  );
}

/** V0.goals-client: every point of a goal is done and nothing is open in its threads. */
function FinishBody({ v, t }: BodyProps) {
  const threads = useContext(ThreadsContext);
  const [busy, setBusy] = useState("");
  const g = t.goal;
  if (!g) return null;
  const go = (id: "finish" | "notYet") => {
    setBusy(id);
    void v.goal(id, g).finally(() => setBusy(""));
  };
  return (
    <PlainCard
      state="settled"
      header="Close workspace"
      lead={<Lead text={`${g.title} is done`} />}
      actions={[
        { id: "finish", kind: "primary", label: "Close", kbd: "1", dataKey: "1", loading: busy === "finish", disabled: !!busy, onClick: () => go("finish") },
        { id: "notYet", kind: "secondary", label: "Not yet", kbd: "2", dataKey: "2", disabled: !!busy, title: "Asked again only after something changed", onClick: () => go("notYet") },
      ]}
    >
      <GoalBar g={g} />
      <ul class="rd-gl">
        {g.points.map((p) => (
          <li key={p.id}>{p.text}</li>
        ))}
      </ul>
      <p class="rd-why">{finishText(finishPlan(g, threads))}</p>
    </PlainCard>
  );
}

/** V0.goals-client: a point only the owner can tell, once there is something to look at. */
function CheckBody({ v, t }: BodyProps) {
  const [busy, setBusy] = useState(false);
  const g = t.goal;
  const threads = useContext(ThreadsContext);
  const point = g && goalAsk(g)?.point;
  if (!g || !point) return null;
  // V0.goal-progress: what there is to look at, in the words of the agent that did the work.
  const did = threads[point.open ?? ""] ?? threads[g.lead];
  const says = leadSays(did);
  return (
    <PlainCard
      state="asking"
      header="Only you can tell"
      lead={<Lead text={point.text} />}
      actions={[
        {
          id: "tick",
          kind: "primary",
          label: "It is done",
          kbd: "1",
          dataKey: "1",
          loading: busy,
          disabled: busy,
          onClick: () => {
            setBusy(true);
            void v.goal("tick", g).finally(() => setBusy(false));
          },
        },
        { id: "open", kind: "secondary", label: "Open workspace", kbd: "t", onClick: () => v.open() },
      ]}
    >
      <p class="rd-why">A point of “{g.title}”, {goalDoneText(g)}. Fyr cannot check it.</p>
      {says && (
        <p class="rd-why">
          {did.title} says: {says}
        </p>
      )}
    </PlainCard>
  );
}

/** One body per kind of card: a new kind is a reader in round.ts and a line here. */
const BODIES: Record<RoundKind, FunctionComponent<BodyProps>> = {
  finish: FinishBody,
  check: CheckBody,
  merges: MergesBody,
  decision: DecisionBody,
  run: RunBody,
  merge: MergeBody,
  settle: SettleBody,
  failed: OpenBody,
  blocked: OpenBody,
};

/** One segment per card: answered, the one in view, and the rest. */
function Progress({ r }: { r: Round }) {
  const left = roundLeft(r);
  const total = r.items.length;
  const inView = new Set([r.at, ...roundBatch(r).map((i) => i.key)]);
  return (
    <div class="rd-prog" role="progressbar" aria-label="Your round" aria-valuemin={0} aria-valuemax={total} aria-valuenow={total - left}>
      {r.items
        .map((i) => (i.done ? "done" : inView.has(i.key) ? "on" : ""))
        .sort((a, b) => "done on ".indexOf(a || " ") - "done on ".indexOf(b || " "))
        .map((c, i) => (
          <i key={i} class={c} />
        ))}
    </div>
  );
}

/** "N left" and Not now, in the header of both fronts. With the card answered elsewhere it reads Next. */
export function RoundTools({ v }: { v: RoundView }) {
  const { keys } = useFront();
  if (!v.round || !v.thread) return null;
  return (
    <span class="rd-tools">
      <span class="rd-left tnum" role="status">
        {roundLeft(v.round)} left
      </span>
      <Button size="sm" class="rd-later" kbd={keys ? "s" : undefined} title={v.gone ? "On to the next card" : "Put it last in this round; nothing else changes"} onClick={() => !v.early() && v.later()}>
        {v.gone ? "Next" : "Not now"}
      </Button>
    </span>
  );
}

interface RoundProps {
  v: RoundView;
  sec: Sections;
  projects: Project[];
  hosts: HostInfo[];
  conn: Conn;
  now: number;
}

/** The round under its header: the progress line, then the card in view or the end. */
export function RoundScreen({ v, sec, projects, hosts, conn, now }: RoundProps) {
  const { phone } = useFront();
  const r = v.round;
  const t = v.thread;
  const { of: goalOf } = useGoals();
  if (!r) return <div class="rd" aria-busy="true" />;
  const Body = v.kind ? BODIES[v.kind] : null;
  // V0.goals-client: a thread in an open goal is named by it, in the project's place.
  const of = goalOf.get(t?.id ?? "");
  const where = !t ? "" : of && !of.finishedAt ? of.title : t.goal ? "" : projectName(t, projects);
  return (
    <div class={cx("rd", phone && "phone")}>
      {r.items.length > 0 && <Progress r={r} />}
      {t && Body ? (
        // Keyed by the card, so a button that had the focus or a pointer on it is never used again for the next one.
        <div
          key={v.id}
          class={cx("rd-in", v.gone && "gone")}
          data-card={v.id}
          onClickCapture={(e) => {
            if (!e.isTrusted || !v.early()) return;
            e.preventDefault();
            e.stopPropagation();
          }}
        >
          <div class="rd-ctx">
            {where && <span class="rd-proj ell">{where}</span>}
            {v.kind !== "merges" && (
              <button type="button" class="rd-open" title={t.goal ? "Open workspace" : "Open the thread; back returns here"} onClick={() => v.open()}>
                <span class="ell">{t.title || "Untitled"}</span>
                <span aria-hidden="true"><Chevron /></span>
                {!phone && <Kbd>t</Kbd>}
              </button>
            )}
          </div>
          {v.gone && (
            <Callout tone="neutral" role="status" class="rd-gone">
              {v.goneWhy || "This no longer waits for you: it was answered somewhere else, or taken back."} {phone ? "Next goes on." : "Next (s) goes on."}
            </Callout>
          )}
          <RoundPlaceContext.Provider value={{ onChanges: () => v.open("changes") }}>
            <Body v={v} t={t} projects={projects} />
          </RoundPlaceContext.Provider>
        </div>
      ) : (
        <RoundEnd v={v} r={r} sec={sec} hosts={hosts} conn={conn} now={now} />
      )}
    </div>
  );
}

/** The end: what still moves and the next wake-up, what was put off, or that Fyr has no answer (never all clear then). */
function RoundEnd({ v, r, sec, hosts, conn, now }: Omit<RoundProps, "projects"> & { r: Round }) {
  const { phone } = useFront();
  const listed = useMemo(() => [...sec.pinned, ...SECTIONS.flatMap((s) => sec[s.key])], [sec]);
  const running = useMemo(() => homeRunning(listed), [listed]);
  // eslint-disable-next-line react-hooks/exhaustive-deps -- recomputed once a minute (the minute of now), not on each tick of now
  const wake = useMemo(() => nextWake(listed, now), [listed, minuteOf(now)]);
  const left = roundLeft(r);
  if (homeMode({ conn, hosts, needs: 0 }) === "off")
    return (
      <div class={cx("rd-end home", phone && "phone")}>
        <Unreachable text={offLine({ conn, hosts })} />
      </div>
    );
  return (
    <div class={cx("rd-end home", phone && "phone")}>
      <AllClear heading={left ? `${left} left for later` : r.items.length ? "That was all" : "Nothing needs you"} line={clearLine(running.length, wake?.text ?? null)} moving={running} onOpen={v.openThread}>
        {left > 0 && (
          <Button variant="primary" class="btn p st-go" onClick={v.resume}>
            Go on
          </Button>
        )}
      </AllClear>
    </div>
  );
}

/** The desktop's pane. */
export function RoundPane(p: Omit<RoundProps, "phone">) {
  return (
    <section class="th rdpane" aria-label="Your round">
      <header class="rdh">
        <h1>Your round</h1>
        <RoundTools v={p.v} />
        <IconButton variant="ghost" size="sm" label="Close the round" title="Close the round (Esc)" onClick={p.v.close}>
          <CloseIcon />
        </IconButton>
      </header>
      <RoundScreen {...p} />
    </section>
  );
}
