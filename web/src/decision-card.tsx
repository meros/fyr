// The docked decision card (V0.27, V0.readable-approvals): effect and approval bodies, the question card.
import { approvalView } from "./approval-view.ts";
import { type ApprovalField, type ApprovalText } from "./approvals.ts";
import { ciStaleLine, type EffectText } from "./effects.ts";
import { doneLine, sensitiveLine } from "./sensitive.ts";
import { CHANGE, CHANGE_DESC } from "./decline.ts";
import { ChangeLine } from "./decline-ui.tsx";
import { useState } from "preact/hooks";
import type { Change, Decision, PullRequest } from "./types.ts";
import { StateIcon } from "./icons.tsx";
import { back, openOther, pick, progressText, questionsOf, goTo, settledOf, skip, type CardState, nextOpen, submitState } from "./question.ts";
import { Badge, Button, Callout, Card, CardBody, CardFooter, CardHeader, CodeWell, Kbd, cx } from "./ui/index.ts";import { GITHUB_MERGE } from "./workflow-scope.ts";


interface CardProps {
  d: Decision;
  more: number;
  card: CardState | null;
  /** V0.app-shell-tidy: an updater on the card as it is now, as the phone's card takes it */
  onCard(fn: (cs: CardState) => CardState): void;
  /** V0.decline-reason: a no to a merge ask is Not yet, or Change with the owner's line in `change` */
  onAllow(d: Decision, allow: boolean, change?: string): void;
  /** U15: send the answers of an ask card */
  onSubmitAsk?(d: Decision): void;
  /** V0.ask-cancel: close the card without an answer */
  onCancelAsk?(d: Decision): void;
  /** the thread's PR, to name it in a merge card */
  pr?: PullRequest | null;
  /** the thread's working directory and host, for readable approval cards */
  cwd?: string;
  host?: string;
  /** the thread's changes: a merge card says when its green ran on an older main (V0.fresh-ci) */
  changes?: Change[];
}

function asker(d: Decision): string {
  return d.agent ? `asked by subagent “${d.agent}”` : "asked by this thread";
}

/** One sentence for an effect decision (V0.27), for rows and previews. */
/** The plain body of an effect card (V0.27): reason, what happens, details behind a toggle. */
export function EffectBody({ d, x, cls = "" }: { d: Decision; x: EffectText; cls?: string }) {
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
      {x.why && <p class="eff-why">{x.why}</p>}
      <p class="eff-what">{x.happens}</p>
      <details class="eff-det">
        <summary>Details</summary>
        <div class="eff-who">{d.agent ? `Asked by subagent “${d.agent}”` : "Asked by this thread"} · the agent does not wait for the result</div>
        <CodeWell>{x.details.action + "\n" + JSON.stringify(x.details.args, null, 2)}</CodeWell>
      </details>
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
export function ApprovalBody({ a, host, cls = "" }: { a: ApprovalText; host?: string; cls?: string }) {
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
      <details class="eff-det">
        <summary>Details</summary>
        <div class="eff-who">{metaLine}</div>
        {hasInput && <CodeWell>{JSON.stringify(a.details.input, null, 2)}</CodeWell>}
      </details>
    </div>
  );
}

export function DecisionCard(p: CardProps) {
  const { d } = p;
  // V0.decline-reason: Change… opens one line under the choices; a new decision starts closed.
  const [chg, setChg] = useState<{ id: string; text: string } | null>(null);
  const change = chg && chg.id === d.id ? chg : null;
  if (d.kind === "ask") return p.card && p.card.decisionId === d.id ? <AskCard {...p} card={p.card} /> : null;
  const v = approvalView(d, { cwd: p.cwd, host: p.host, changes: p.changes }, p.pr);
  const { approval: a, effect: x } = v;
  return (
    <Card as="div" tone="beam" elevation="float" class="ask">
      <CardHeader raw class="ah">
        <StateIcon state="asking" size={14} />
        <b>{v.label}</b>
        <span class="ell">{asker(d)}</span>
        {p.more > 0 && (
          <Badge tone="beam" variant="soft" class="ml">
            +{p.more} more
          </Badge>
        )}
      </CardHeader>
      <CardBody class="ab">
        <div class="q">{v.title}</div>
        <div class="payload">
          {a && <ApprovalBody a={a} host={v.host} />}
          {x && <EffectBody d={d} x={x} />}
        </div>
        <div class={cx("ui-opt-grid grid4", v.change && "chg3")}>
          {v.github ? (
            // V0.workflow-scope: Fyr cannot merge it; the owner's yes is GitHub's own Merge, one press away
            <a class="ui-opt op ghm" href={v.github.url} target="_blank" rel="noreferrer">
              <span class="a ell">{GITHUB_MERGE}</span>
              <span class="d">{v.github.why}</span>
            </a>
          ) : (
            <button type="button" class="ui-opt op" onClick={() => p.onAllow(d, true)}>
              <span class="a ell">{v.yes}</span>
              <Kbd>1</Kbd>
              {v.yesDesc && <span class="d">{v.yesDesc}</span>}
            </button>
          )}
          <button type="button" class="ui-opt op" onClick={() => p.onAllow(d, false)}>
            <span class="a ell">{v.no}</span>
            <Kbd>2</Kbd>
            <span class="d">{v.noDesc}</span>
          </button>
          {v.change && (
            <button type="button" class={cx("ui-opt op decl-op", change && "on")} aria-expanded={!!change} onClick={() => setChg(change ? null : { id: d.id, text: "" })}>
              <span class="a ell">{CHANGE}</span>
              <span class="d">{CHANGE_DESC}</span>
            </button>
          )}
        </div>
        {change && <ChangeLine value={change.text} onInput={(text) => setChg({ id: d.id, text })} onSend={() => p.onAllow(d, false, change.text)} onCancel={() => setChg(null)} />}
      </CardBody>
    </Card>
  );
}

function AskCard(p: CardProps & { card: CardState }) {
  const { d, card } = p;
  const qs = questionsOf(d);
  const q = qs[card.index];
  if (!q) return null;
  const picks = card.picks[card.index] ?? [];
  const other = card.other[card.index];
  const passed = settledOf(card, d, card.index) && picks.length === 0 && !other;
  // U15: always a visible way to finish (Enter still works). V0.ask-cancel: Back (⇧Tab, ←), Skip (⇧S)
  // and Cancel (⇧Esc) sit beside it, and the button sends, moves on, or cancels what the card holds.
  const st = submitState(card, d);
  const primary = () => (st.act === "submit" ? p.onSubmitAsk?.(d) : st.act === "cancel" ? p.onCancelAsk?.(d) : st.act === "next" && p.onCard((cs) => goTo(cs, d, nextOpen(cs, d))));
  const primaryAct = st.act === "submit" || st.act === "cancel";
  return (
    <Card as="div" tone="beam" elevation="float" class="ask">
      <CardHeader raw class="ah">
        <StateIcon state="asking" size={14} />
        {qs.length > 1 ? (
          <button type="button" class="qn" onClick={() => p.onCard((cs) => goTo(cs, d, (cs.index + 1) % qs.length))} title="Next question (Tab)">
            Question {card.index + 1} of {qs.length}
          </button>
        ) : (
          <b class="qn">
            Question {card.index + 1} of {qs.length}
          </b>
        )}
        <span class="ell">{asker(d)}</span>
        <span class="ml">
          {p.more > 0 && `+${p.more} more · `}
          <Kbd>Tab</Kbd> next question
        </span>
        <Button variant="ghost" size="xs" class="ahx" title="Cancel the question without answering it (⇧Esc)" onClick={() => p.onCancelAsk?.(d)}>
          Cancel
        </Button>
      </CardHeader>
      <CardBody class="ab">
        <div class="q">{q.question}</div>
        {/* V0.composer-focus-reach (3): the options are a radio group (checkboxes for multi-select), as the phone's are */}
        <div class="ui-opt-grid grid4" role={q.multiSelect ? "group" : "radiogroup"} aria-label={q.question}>
          {q.options.map((o, i) => (
            <button
              type="button"
              class={cx("ui-opt op", picks.includes(o.label) && "on")}
              role={q.multiSelect ? "checkbox" : "radio"}
              aria-checked={picks.includes(o.label)}
              title={`${o.label}${o.description ? `\n${o.description}` : ""}`}
              onClick={() => p.onCard((cs) => pick(cs, d, i))}
            >
              <span class="a ell">{o.label}</span>
              <Kbd>{i + 1}</Kbd>
              <span class="d">{o.description ?? ""}</span>
            </button>
          ))}
          <button
            type="button"
            class={cx("ui-opt op", !!other && "on")}
            role={q.multiSelect ? "checkbox" : "radio"}
            aria-checked={!!other}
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
          <Button variant="ghost" size="sm" class="askb" title="Previous question (⇧Tab or ←)" onClick={() => p.onCard((cs) => back(cs, d))}>
            ‹ Back
          </Button>
        )}
        <Button variant="ghost" size="sm" pressed={passed} class={cx("askb", passed && "on")} title={passed ? "Take the skip back (⇧S)" : "Leave this question without an answer (⇧S)"} onClick={() => p.onCard((cs) => skip(cs, d))}>
          {passed ? "Unskip" : "Skip"}
        </Button>
        <Button variant={primaryAct ? "primary" : "default"} size="sm" kbd={st.act === "submit" ? "↵" : undefined} class={cx("btn", primaryAct && "p")} disabled={st.act === "none"} onClick={primary}>
          {st.label}
        </Button>
      </CardFooter>
    </Card>
  );
}

