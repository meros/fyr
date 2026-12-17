// The docked decision card (V0.27, V0.readable-approvals): effect and approval bodies, the question card.
import { approvalView } from "./approval-view.ts";
import type { RuleOfferText } from "./approval.ts";
import { type ApprovalField, type ApprovalText } from "./approvals.ts";
import { ciStaleLine, type EffectText } from "./effects.ts";
import { doneLine, sensitiveLine } from "./sensitive.ts";
import { ChangeLine } from "./decline-ui.tsx";
import { useContext, useRef, useState } from "preact/hooks";
import { CardView, HoverCard, useHover } from "./card-ui.tsx";
import type { Change, Decision, PullRequest } from "./types.ts";
import type { HostId } from "./hostid.ts";
import { StateIcon } from "./icons.tsx";
import { back, openOther, pick, progressText, questionsOf, goTo, settledOf, skip, type CardState, nextOpen, submitState } from "./question.ts";
import { Badge, Button, Callout, Card, CardBody, CardFooter, CardHeader, CodeWell, Disclosure, Kbd, cx } from "./ui/index.ts";
import { decisionChoices, decisionHead, decisionLead, optionLook, type ChoiceId } from "./decision.ts";
import { cardKeys, DecisionActions, DecisionHead, DecisionPendingContext, SuggestedMark } from "./decision-ui.tsx";
import { MergeBrief } from "./merge-brief-ui.tsx";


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
  onSubmitAsk?(d: Decision): void;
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

/** One sentence for an effect decision (V0.27), for rows and previews. */
/** The plain body of an effect card (V0.27): reason, what happens, details behind a toggle. V0.merge-brief: a merge
 *  ask shows its brief (what Fyr knows, what the agent says) first; with a brief, what Fyr does on Merge moves into
 *  Details, so a low-risk card is one line over its buttons. */
export function EffectBody({ d, x, cls = "", hostId }: { d: Decision; x: EffectText; cls?: string; hostId?: HostId }) {
  const briefed = !!d.effect?.brief;
  return (
    <div class={cx("eff", cls)}>
      {x.sensitive && (
        <Callout tone="err" role="note" class="chsens">
          {sensitiveLine(x.sensitive)}
          {x.done && <span class="chdone">{doneLine(x.done)}</span>}
        </Callout>
      )}
      {x.ciStale && (
        <Callout tone="beam" role="note" class="chstale">
          {ciStaleLine(x.ciStale)}
        </Callout>
      )}
      <MergeBrief d={d} hostId={hostId} />
      {x.why && <p class="eff-why">{x.why}</p>}
      {!briefed && <p class="eff-what">{x.happens}</p>}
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

function ApprovalFieldRow({ f }: { f: ApprovalField }) {
  const [open, setOpen] = useState(false);
  const long = !f.mono && isLongField(f);
  return (
    <div class="appr-f">
      <div class="appr-k">{f.label}</div>
      {f.mono ? (
        <CodeWell class="appr-v mono">{f.value}</CodeWell>
      ) : (
        <>
          <div class={cx("appr-v prose", long && !open && "clamp")}>{f.value}</div>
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
export function ApprovalBody({ a, host, who, cls = "" }: { a: ApprovalText; host?: string; /** V0.one-decision: who asked, in Details now that the head line does not say it */ who?: string; cls?: string }) {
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
          Judge: {a.judgeNote}
        </Callout>
      )}
      {a.summary && <p class="appr-sum">{a.summary}</p>}
      {a.command && <CodeWell class="appr-cmd">{a.command}</CodeWell>}
      {a.fields.length > 0 && (
        <div class="appr-fields">
          {a.fields.map((f, i) => (
            <ApprovalFieldRow key={`${f.label}-${i}`} f={f} />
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

/** V0.approval-rule-suggest: after the owner allowed one command shape five times in a row, the line Fyr would add to
 *  the project's approval rules, beside the approval on desktop and phone alike. Nothing changes until a press: Add rule
 *  appends the line, Not this stops the offer for that shape; the approval still waits for Allow or Deny. It appears
 *  only inside the card the owner already has and never takes the focus (V0.no-interrupt). */
export function RuleOffer({ offer, onRule, phone }: { offer: RuleOfferText; onRule(key: string, accept: boolean): unknown; phone?: boolean }) {
  const [busy, setBusy] = useState<{ key: string; accept: boolean } | null>(null);
  const pending = busy && busy.key === offer.key ? busy : null;
  const press = async (accept: boolean) => {
    if (pending) return;
    setBusy({ key: offer.key, accept });
    try {
      await onRule(offer.key, accept);
    } finally {
      setBusy(null);
    }
  };
  // Touch size on the phone (no hover, a thumb): its buttons are the phone's 44 px ones.
  const size = phone ? "md" : "xs";
  return (
    <div class={cx("rule-offer", phone && "m-rule-offer")} role="group" aria-label="Suggested approval rule">
      <div class="ro-head">
        You allowed <code>{offer.words}</code>
        {offer.outside ? " outside the sandbox" : ""} {offer.allows} times in a row. Add this line to the project's approval rules?
      </div>
      <CodeWell class="ro-line">{offer.rule}</CodeWell>
      <div class="ro-acts">
        <Button size={size} variant="default" loading={pending?.accept === true} disabled={!!pending} onClick={() => void press(true)}>
          Add rule
        </Button>
        <Button size={size} variant="ghost" loading={pending?.accept === false} disabled={!!pending} onClick={() => void press(false)}>
          Not this
        </Button>
      </div>
    </div>
  );
}

export function DecisionCard(p: CardProps) {
  const { d } = p;
  const busy = useContext(DecisionPendingContext);
  // V0.decline-reason: Change… opens one line under the choices; a new decision starts closed.
  const [chg, setChg] = useState<{ id: string; text: string } | null>(null);
  const change = chg && chg.id === d.id ? chg : null;
  if (d.kind === "ask") return p.card && p.card.decisionId === d.id ? <AskCard {...p} card={p.card} /> : null;
  const v = approvalView(d, { cwd: p.cwd, host: p.host, changes: p.changes }, p.pr);
  const { approval: a, effect: x } = v;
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
    <Card as="div" tone="beam" elevation="float" class="ask dcard" aria-label={decisionHead(v, p.pr)} data-fyr-busy={change ? "" : undefined} {...cardKeys(choices, choose)}>
      <CardHeader raw class="ah">
        <StateIcon state="asking" size={14} />
        <DecisionHead text={decisionHead(v, p.pr)} />
        {p.more > 0 && (
          <Badge tone="beam" variant="soft" class="ml">
            +{p.more} more
          </Badge>
        )}
      </CardHeader>
      <CardBody class="ab">
        {lead && <div class="q">{lead}</div>}
        <div class="payload">
          {a && <ApprovalBody a={a} host={v.host} who={asker(d)} />}
          {x && <EffectBody d={d} x={x} hostId={p.hostId} />}
        </div>
        {a && p.offer && p.onRule && <RuleOffer offer={p.offer} onRule={p.onRule} />}
        <DecisionActions choices={choices} github={v.github} open={change ? "change" : null} busy={busy} onChoose={choose} onRefresh={p.onRefresh} />
        {change && <ChangeLine value={change.text} busy={busy} onInput={(text) => setChg({ id: d.id, text })} onSend={() => !busy && change.text.trim() && p.onAllow(d, false, change.text)} onCancel={() => setChg(null)} />}
      </CardBody>
    </Card>
  );
}

/** V0.ask-option-hover: one option of a question. Its label is one line and its description two; when either is cut,
 *  resting the mouse on it (or focusing it with the keyboard) shows the whole text in a hover card under it, in place
 *  of the browser's title, which waited a second and a half and lost its timer whenever the card moved or re-rendered.
 *  Desktop only: the phone's option shows its whole description and has no hover. The card is a tooltip: it takes no
 *  focus and closes when the pointer leaves, so it never changes what the owner's next key does (V0.no-interrupt). */
function OptionButton(p: { i: number; label: string; suggested: boolean; description?: string; on: boolean; multi: boolean; busy: boolean; onPick(): void }) {
  const ref = useRef<HTMLButtonElement>(null);
  const hv = useHover();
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
      onClick={p.onPick}
      {...hv.bind}
    >
      <span class="a ell">
        {p.label}
        {p.suggested && <SuggestedMark />}
      </span>
      <Kbd>{p.i + 1}</Kbd>
      <span class="d">{p.description ?? ""}</span>
      {hv.at && cut() && (
        <HoverCard at={hv.at} place="below">
          <CardView c={{ head: p.label, headWrap: true, verdict: p.suggested ? "Suggested" : undefined, summary: p.description, sections: [] }} />
        </HoverCard>
      )}
    </button>
  );
}

function AskCard(p: CardProps & { card: CardState }) {
  const { d, card } = p;
  const busy = useContext(DecisionPendingContext);
  const [actBusy, setActBusy] = useState<"submit" | "cancel" | null>(null);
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
  const cancel = () => {
    if (busy) return;
    setActBusy("cancel");
    p.onCancelAsk?.(d);
  };
  const primaryAct = st.act === "submit" || st.act === "cancel";
  return (
    <Card as="div" tone="beam" elevation="float" class="ask" data-fyr-busy="">
      <CardHeader raw class="ah">
        <StateIcon state="asking" size={14} />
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
        {(p.more > 0 || qs.length > 1) && (
          <span class="ml">
            {p.more > 0 && `+${p.more} more${qs.length > 1 ? " · " : ""}`}
            {qs.length > 1 && (
              <>
                <Kbd>Tab</Kbd> next question
              </>
            )}
          </span>
        )}
        <Button variant="ghost" size="xs" class="ahx" loading={busy && actBusy === "cancel"} disabled={busy} title="Cancel the question without answering it (⇧Esc)" onClick={cancel}>
          {busy && actBusy === "cancel" ? "Cancelling…" : "Cancel"}
        </Button>
      </CardHeader>
      <CardBody class="ab">
        <div class="q">{q.question}</div>
        {/* V0.composer-focus-reach (3): the options are a radio group (checkboxes for multi-select), as the phone's are */}
        <div class="ui-opt-grid grid4" role={q.multiSelect ? "group" : "radiogroup"} aria-label={q.question}>
          {q.options.map((o, i) => {
            // V0.one-decision: the option the agent suggests says so, in a small mark beside its label
            const look = optionLook(o);
            return <OptionButton key={`${i}:${o.label}`} i={i} label={look.label} suggested={look.suggested} description={o.description} on={picks.includes(o.label)} multi={!!q.multiSelect} busy={busy} onPick={() => p.onCard((cs) => pick(cs, d, i))} />;
          })}
          <button
            type="button"
            class={cx("ui-opt op", !!other && "on")}
            role={q.multiSelect ? "checkbox" : "radio"}
            aria-checked={!!other}
            disabled={busy}
            onClick={() => (p.onCard(openOther), setTimeout(() => document.getElementById("composer")?.focus(), 0))}
            title="Answer in your own words in the field below (0)"
          >
            <span class="a ell">Other…</span>
            <Kbd>0</Kbd>
            <span class="d">{other ?? ""}</span>
          </button>
        </div>
      </CardBody>
      <CardFooter class="askf">
        <span class="askp">{progressText(st)}</span>
        {card.index > 0 && (
          <Button variant="ghost" size="sm" class="askb" disabled={busy} title="Previous question (⇧Tab or ←)" onClick={() => p.onCard((cs) => back(cs, d))}>
            ‹ Back
          </Button>
        )}
        <Button variant="ghost" size="sm" pressed={passed} class={cx("askb", passed && "on")} disabled={busy} title={passed ? "Take the skip back (⇧S)" : "Leave this question without an answer (⇧S)"} onClick={() => p.onCard((cs) => skip(cs, d))}>
          {passed ? "Unskip" : "Skip"}
        </Button>
        <Button variant={primaryAct ? "primary" : "default"} size="sm" loading={busy && primaryAct} kbd={!busy && st.act === "submit" ? "↵" : undefined} class={cx("btn", primaryAct && "p")} disabled={st.act === "none" || busy} onClick={primary}>
          {busy && st.act === "submit" ? "Sending…" : busy && st.act === "cancel" ? "Cancelling…" : st.label}
        </Button>
      </CardFooter>
    </Card>
  );
}

