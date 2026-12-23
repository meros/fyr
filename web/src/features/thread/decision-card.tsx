// The docked decision card (V0.27, V0.readable-approvals, Decision 0049 Pillar 4):
// built on ui/ActionCard, ui/ActionRow, ui/OptionGrid, and SensitiveCallout.
import { approvalView } from "./approval-view.ts";
import type { RuleOfferText } from "./approval.ts";
import { type ApprovalField, type ApprovalText } from "./approvals.ts";
import { ciStaleLine, type EffectText } from "../../app/effects.ts";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import { CardView, HoverCard, useHover } from "../../ui/card-ui.tsx";
import type { Change } from "../../state/types/change.ts";
import type { Decision, PullRequest } from "../../state/types/thread.ts";
import type { HostId } from "../../state/hostid.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { back, openOther, pick, progressText, questionsOf, goTo, pickSends, setOther, settledOf, skip, type CardState, nextOpen, submitState } from "./question.ts";
import { ActionCard, Badge, Button, Callout, CodeWell, Disclosure, Input, Kbd, OptionGrid, RuleOfferBox, cx } from "../../ui/index.ts";
import { decisionChoices, decisionHead, decisionLead, optionLook, type ChoiceId } from "./decision.ts";
import { cardKeys, DecisionActions, DecisionHead, DecisionPendingContext, RoundPlaceContext, SuggestedMark } from "./decision-ui.tsx";
import { MergeBrief, MergeLead } from "../changes/merge-brief-ui.tsx";
import { SensitiveCallout } from "../changes/merge-ui.tsx";
import { ThreadTitlesContext } from "./thread-context.ts";
import { ThreadLink, ThreadText } from "./thread-links-ui.tsx";
import { humanizeThreads } from "./threadlinks.ts";
import { Chevron } from "../../ui/Glyphs.tsx";


interface CardProps {
  d: Decision;
  more: number;
  card: CardState | null;
  /** V0.app-shell-tidy: an updater on the card as it is now, as the phone's card takes it */
  onCard(fn: (cs: CardState) => CardState): void;
  /** V0.decline-reason: a no to a merge ask is Not yet, or Change with the owner's line in `change` */
  onAllow(d: Decision, allow: boolean, change?: string): void;
  /** V0.github-merge-recheck: ask the host to re-check a change's PR on GitHub (`change.refresh`) */
  onRefresh?(change: string): void;
  /** U15: send the answers of an ask card */
  onSubmitAsk?(d: Decision, cs?: CardState): void;
  /** V0.approval-rule-suggest: the approval-rule line Fyr offers beside this approval, and the owner's press on it */
  offer?: RuleOfferText | null;
  onRule?(key: string, accept: boolean): unknown;
  /** V0.ask-cancel: close the card without an answer */
  onCancelAsk?(d: Decision): void;
  /** the thread's PR, to name it in a merge card */
  pr?: PullRequest | null;
  /** the thread's working directory and host, for readable approval cards */
  cwd?: string;
  host?: string;
  /** V0.merge-brief: the thread's host id, whose store holds a merge brief's pictures */
  hostId?: HostId;
  /** the thread's changes: a merge card says when its green ran on an older main (V0.fresh-ci) */
  changes?: Change[];
}

function asker(d: Decision): string {
  return d.agent ? `asked by subagent “${d.agent}”` : "asked by this thread";
}

/** The plain body of an effect card (V0.27): reason, what happens, details behind a toggle. V0.merge-brief: a merge
 *  ask shows its brief (what Fyr knows, what the agent says) first; with a brief, what Fyr does on Merge moves into
 *  Details, so a low-risk card is one line over its buttons. */
export function EffectBody({ d, x, cls = "", hostId, pr }: { d: Decision; x: EffectText; cls?: string; hostId?: HostId; /** the PR a merge lands, for what Fyr read of it (V0.round) */ pr?: PullRequest | null }) {
  const briefed = !!d.effect?.brief;
  return (
    <div class={cx("eff", cls)}>
      <SensitiveCallout sensitive={x.sensitive} done={x.done} />
      {x.ciStale && (
        <Callout tone="beam" role="note" class="chstale">
          {ciStaleLine(x.ciStale)}
        </Callout>
      )}
      <MergeBrief d={d} hostId={hostId} pr={pr} />
      {x.why && (
        <p class="eff-why">
          <ThreadText text={x.why} host={hostId} />
        </p>
      )}
      {!briefed && (
        <p class="eff-what">
          <ThreadText text={x.happens} host={hostId} />
        </p>
      )}
      <Disclosure variant="inline" chevronAt="start" class="eff-det" summary="Details">
        {briefed && <p class="eff-what">{x.happens}</p>}
        <div class="eff-who">{d.agent ? `Asked by subagent “${d.agent}”` : "Asked by this thread"} · the agent does not wait for the result</div>
        <CodeWell>{x.details.action + "\n" + JSON.stringify(x.details.args, null, 2)}</CodeWell>
      </Disclosure>
    </div>
  );
}

const LONG_FIELD_CHARS = 260;
const LONG_FIELD_LINES = 5;

function isLongField(f: ApprovalField): boolean {
  return f.value.length > LONG_FIELD_CHARS || f.value.split("\n").length > LONG_FIELD_LINES;
}

function ApprovalFieldRow({ f, hostId }: { f: ApprovalField; hostId?: HostId }) {
  const [open, setOpen] = useState(false);
  const long = !f.mono && !f.thread && isLongField(f);
  return (
    <div class="appr-f">
      <div class="appr-k">{f.label}</div>
      {f.thread ? (
        <div class="appr-v">
          <ThreadLink raw={f.value} host={hostId} />
        </div>
      ) : f.mono ? (
        <CodeWell class="appr-v mono">{f.value}</CodeWell>
      ) : (
        <>
          <div class={cx("appr-v prose", long && !open && "clamp")}>
            <ThreadText text={f.value} host={hostId} />
          </div>
          {long && (
            <Button variant="ghost" size="xs" class="appr-more" onClick={() => setOpen(!open)}>
              {open ? "Show less" : "Show full text"}
            </Button>
          )}
        </>
      )}
    </div>
  );
}

/** V0.readable-approvals: the human-readable body of an approval card, shared between desktop and phone.
 *  V0.tool-approval-judge: the sandbox badge and the judge's note stand above it on both fronts.
 *  The raw tool name and full JSON input stay behind Details. */
export function ApprovalBody({ a, host, hostId, who, cls = "" }: { a: ApprovalText; host?: string; hostId?: HostId; /** V0.one-decision: who asked, in Details now that the head line does not say it */ who?: string; cls?: string }) {
  const hasInput = Object.keys(a.details.input).length > 0;
  const whereLine = [a.where ? `in ${a.where}` : "", host ? `on ${host}` : ""].filter(Boolean).join(" · ");
  const metaLine = [a.details.tool || "tool", a.details.cwd ? `in ${a.details.cwd}` : "", host ? `on ${host}` : ""].filter(Boolean).join(" · ");
  return (
    <div class={cx("appr", cls)}>
      {a.outsideSandbox && (
        <Badge tone="beam" variant="soft" class="ap-badge">
          Outside sandbox
        </Badge>
      )}
      {a.judgeNote && (
        <Callout tone="beam" class="ap-note">
          Judge: <ThreadText text={a.judgeNote} host={hostId} />
        </Callout>
      )}
      {a.summary && (
        <p class="appr-sum">
          <ThreadText text={a.summary} host={hostId} />
        </p>
      )}
      {a.command && <CodeWell class="appr-cmd">{a.command}</CodeWell>}
      {a.fields.length > 0 && (
        <div class="appr-fields">
          {a.fields.map((f, i) => (
            <ApprovalFieldRow key={`${f.label}-${i}`} f={f} hostId={hostId} />
          ))}
        </div>
      )}
      {a.hiddenFields > 0 && <div class="appr-hidden">+{a.hiddenFields} more in Details</div>}
      {a.showWhere && whereLine && <div class="appr-where ell">{whereLine}</div>}
      <Disclosure variant="inline" chevronAt="start" class="eff-det" summary="Details">
        <div class="eff-who">{who ? `${who[0].toUpperCase()}${who.slice(1)} · ${metaLine}` : metaLine}</div>
        {hasInput && <CodeWell>{JSON.stringify(a.details.input, null, 2)}</CodeWell>}
      </Disclosure>
    </div>
  );
}

/** Re-export RuleOfferBox as RuleOffer for callers that render a standalone approval rule offer. */
export { RuleOfferBox as RuleOffer };

export function DecisionCard(p: CardProps) {
  const { d } = p;
  const busy = useContext(DecisionPendingContext);
  const inRound = !!useContext(RoundPlaceContext);
  // V0.decline-reason: Change… opens one line under the choices; a new decision starts closed.
  const [chg, setChg] = useState<{ id: string; text: string } | null>(null);
  const change = chg && chg.id === d.id ? chg : null;
  if (d.kind === "ask") return p.card && p.card.decisionId === d.id ? <AskCard {...p} card={p.card} /> : null;
  const v = approvalView(d, { cwd: p.cwd, host: p.host, changes: p.changes }, p.pr);
  const { approval: a, effect: x } = v;
  const kind = x?.details.action === "pr.merge" ? "merge" : "approval";
  // V0.one-decision: one head line ("Merge #4170 · CI green · approved"), the choices as one row of buttons, the
  // default the night primary; Enter takes it only while the owner has put the focus on the card.
  const choices = decisionChoices(v);
  const lead = decisionLead(v, p.pr);
  const choose = (id: ChoiceId) => {
    if (busy) return;
    if (id === "yes") p.onAllow(d, true);
    else if (id === "no") p.onAllow(d, false);
    else setChg(change ? null : { id: d.id, text: "" });
  };
  return (
    <ActionCard
      kind={kind}
      docked
      more={p.more}
      class="ask dcard"
      headerClass="ah"
      bodyClass="ab"
      aria-label={decisionHead(v, p.pr)}
      data-fyr-busy={change ? "" : undefined}
      icon={<StateIcon state="asking" size={14} />}
      header={<DecisionHead text={decisionHead(v, inRound ? null : p.pr)} />}
      lead={inRound && kind === "merge" ? <MergeLead d={d} title={lead} hostId={p.hostId} /> : lead ? <div class="q">{lead}</div> : undefined}
      {...cardKeys(choices, choose)}
    >
      <div class="payload">
        {a && <ApprovalBody a={a} host={v.host} hostId={p.hostId} who={asker(d)} />}
        {x && <EffectBody d={d} x={x} hostId={p.hostId} pr={p.pr} />}
      </div>
      <DecisionActions
        choices={choices}
        github={v.github}
        open={change ? "change" : null}
        busy={busy}
        ruleOffer={a && p.offer && p.onRule ? { offer: p.offer, onRule: p.onRule } : null}
        changeLine={
          change
            ? {
                value: change.text,
                busy,
                onInput: (text) => setChg({ id: d.id, text }),
                onSend: () => !busy && change.text.trim() && p.onAllow(d, false, change.text),
                onCancel: () => setChg(null),
              }
            : null
        }
        onChoose={choose}
        onRefresh={p.onRefresh}
      />
    </ActionCard>
  );
}

/** V0.ask-option-hover: one option of a question. Its label is one line and its description two; when either is cut,
 *  resting the mouse on it (or focusing it with the keyboard) shows the whole text in a hover card under it, in place
 *  of the browser's title, which waited a second and a half and lost its timer whenever the card moved or re-rendered.
 *  Desktop only: the phone's option shows its whole description and has no hover. The card is a tooltip: it takes no
 *  focus and closes when the pointer leaves, so it never changes what the owner's next key does (V0.no-interrupt). */
function OptionButton(p: { i: number; label: string; suggested: boolean; description?: string; hostId?: HostId; on: boolean; multi: boolean; busy: boolean; onPick(): void }) {
  const inRound = !!useContext(RoundPlaceContext);
  const ref = useRef<HTMLButtonElement>(null);
  const hv = useHover();
  const titles = useContext(ThreadTitlesContext);
  const label = humanizeThreads(p.label, titles, p.hostId);
  const desc = p.description ? humanizeThreads(p.description, titles, p.hostId) : undefined;
  const cut = () => {
    const b = ref.current;
    if (!b) return false;
    return [...b.querySelectorAll<HTMLElement>(".a, .d")].some((e) => e.scrollHeight > e.clientHeight + 1 || e.scrollWidth > e.clientWidth + 1);
  };
  return (
    <button
      ref={ref}
      type="button"
      class={cx("ui-opt op", p.on && "on", p.suggested && "sugg")}
      role={p.multi ? "checkbox" : "radio"}
      aria-checked={p.on}
      disabled={p.busy}
      data-key={inRound ? String(p.i + 1) : undefined}
      onClick={p.onPick}
      {...hv.bind}
    >
      <span class="a ell">
        {label}
        {p.suggested && <SuggestedMark />}
      </span>
      <Kbd>{p.i + 1}</Kbd>
      <span class="d">{desc ?? ""}</span>
      {hv.at && cut() && (
        <HoverCard at={hv.at} place="below">
          <CardView c={{ head: label, headWrap: true, verdict: p.suggested ? "Suggested" : undefined, summary: desc, sections: [] }} />
        </HoverCard>
      )}
    </button>
  );
}

function AskCard(p: CardProps & { card: CardState }) {
  const { d, card } = p;
  const busy = useContext(DecisionPendingContext);
  const [actBusy, setActBusy] = useState<"submit" | "cancel" | null>(null);
  // V0.round: no composer stands under the card in a round, so Other… opens a field of its own. It takes the focus only
  // from the owner's press (U26).
  const inRound = !!useContext(RoundPlaceContext);
  const otherRef = useRef<HTMLInputElement>(null);
  const otherPressed = useRef(false);
  useEffect(() => {
    if (card.otherOpen && otherPressed.current) otherRef.current?.focus();
    otherPressed.current = false;
  }, [card.otherOpen, card.index]);
  const qs = questionsOf(d);
  const q = qs[card.index];
  if (!q) return null;
  const picks = card.picks[card.index] ?? [];
  const other = card.other[card.index];
  const passed = settledOf(card, d, card.index) && picks.length === 0 && !other;
  // U15: always a visible way to finish (Enter still works). V0.ask-cancel: Back (⇧Tab, ←), Skip (⇧S)
  // and Cancel (⇧Esc) sit beside it, and the button sends, moves on, or cancels what the card holds.
  const st = submitState(card, d);
  const primary = () => {
    if (busy) return;
    if (st.act === "submit") {
      setActBusy("submit");
      p.onSubmitAsk?.(d);
    } else if (st.act === "cancel") {
      setActBusy("cancel");
      p.onCancelAsk?.(d);
    } else if (st.act === "next") p.onCard((cs) => goTo(cs, d, nextOpen(cs, d)));
  };
  const pickOne = (i: number) => {
    const sends = inRound ? pickSends(card, d, i) : null;
    p.onCard((cs) => pick(cs, d, i));
    if (sends) p.onSubmitAsk?.(d, sends);
  };
  const openOwn = () => {
    otherPressed.current = true;
    p.onCard(openOther);
    if (!inRound) setTimeout(() => document.getElementById("composer")?.focus(), 0);
    else otherRef.current?.focus();
  };
  const cancel = () => {
    if (busy) return;
    setActBusy("cancel");
    p.onCancelAsk?.(d);
  };
  const primaryAct = st.act === "submit" || st.act === "cancel";
  return (
    <ActionCard
      kind="question"
      docked
      more={p.more}
      hideMoreBadge={qs.length > 1}
      class="ask" data-fyr-busy=""
      headerClass="ah"
      bodyClass="ab"
      footerClass="askf"
      icon={<StateIcon state="asking" size={14} />}
      header={
        <>
          {qs.length > 1 ? (
            <button type="button" class="qn" disabled={busy} onClick={() => p.onCard((cs) => goTo(cs, d, (cs.index + 1) % qs.length))} title="Next question (Tab)">
              Question {card.index + 1} of {qs.length}
            </button>
          ) : (
            <b class="qn">
              Question {card.index + 1} of {qs.length}
            </b>
          )}
          <span class="ell">{asker(d)}</span>
        </>
      }
      headerEnd={
        <>
          {qs.length > 1 && (
            <span class="ml">
              {p.more > 0 && `+${p.more} more · `}
              <Kbd>Tab</Kbd> next question
            </span>
          )}
          <Button variant="ghost" size="xs" class="ahx" loading={busy && actBusy === "cancel"} disabled={busy} title="Cancel the question without answering it (⇧Esc)" onClick={cancel}>
            {busy && actBusy === "cancel" ? "Cancelling…" : "Cancel"}
          </Button>
        </>
      }
      lead={
        <div class="q">
          <ThreadText text={q.question} host={p.hostId} />
        </div>
      }
      footer={
        <>
          <span class="askp">{progressText(st)}</span>
          {card.index > 0 && (
            <Button variant="ghost" size="sm" class="askb" disabled={busy} title="Previous question (⇧Tab or ←)" onClick={() => p.onCard((cs) => back(cs, d))}>
              <Chevron back /> Back
            </Button>
          )}
          <Button variant="ghost" size="sm" pressed={passed} class={cx("askb", passed && "on")} disabled={busy} title={passed ? "Take the skip back (⇧S)" : "Leave this question without an answer (⇧S)"} onClick={() => p.onCard((cs) => skip(cs, d))}>
            {passed ? "Unskip" : "Skip"}
          </Button>
          <Button variant={primaryAct ? "primary" : "default"} size="sm" loading={busy && primaryAct} kbd={!busy && st.act === "submit" ? "↵" : undefined} class={cx("btn", primaryAct && "p")} disabled={st.act === "none" || busy} onClick={primary}>
            {busy && st.act === "submit" ? "Sending…" : busy && st.act === "cancel" ? "Cancelling…" : st.label}
          </Button>
        </>
      }
    >
      {/* V0.composer-focus-reach (3): the options are a radio group (checkboxes for multi-select), as the phone's are */}
      <OptionGrid class="grid4" multi={!!q.multiSelect} ariaLabel={q.question}>
        {q.options.map((o, i) => {
          // V0.one-decision: the option the agent suggests says so, in a small mark beside its label
          const look = optionLook(o);
          return <OptionButton key={`${i}:${o.label}`} i={i} label={look.label} suggested={look.suggested} description={o.description} hostId={p.hostId} on={picks.includes(o.label)} multi={!!q.multiSelect} busy={busy} onPick={() => pickOne(i)} />;
        })}
        <button
          type="button"
          class={cx("ui-opt op", !!other && "on")}
          role={q.multiSelect ? "checkbox" : "radio"}
          aria-checked={!!other}
          disabled={busy}
          data-key={inRound ? "0" : undefined}
          onClick={openOwn}
          title="Answer in your own words in the field below (0)"
        >
          <span class="a ell">Other…</span>
          <Kbd>0</Kbd>
          <span class="d">{inRound ? "" : (other ?? "")}</span>
        </button>
      </OptionGrid>
      {inRound && (card.otherOpen || other !== null) && (
        <Input
          ref={otherRef}
          class="rd-other"
          value={other ?? ""}
          disabled={busy}
          placeholder="Your answer"
          aria-label="Your answer"
          onInput={(e) => {
            const text = (e.target as HTMLInputElement).value;
            p.onCard((cs) => setOther({ ...cs, otherOpen: true }, d, text));
          }}
          onKeyDown={(e) => {
            if (e.key !== "Enter" || e.isComposing || e.repeat) return;
            e.preventDefault();
            e.stopPropagation();
            primary();
          }}
        />
      )}
    </ActionCard>
  );
}
