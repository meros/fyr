// Unified ComposerStatusBar (Decision 0049 Pillar 1.2): renders directly above the composer on both desktop
// and phone, merging live/agent status (AgentStatus), armed watches (WaitsStrip), scheduled & quota-reset
// wakes, and settleWhenDone into one clean zone with consistent Snooze until then, Cancel, Hand over…, and
// Restart agent actions. Never steals focus or interrupts typing (SPEC U26).
import { useState } from "preact/hooks";
import { useCommandBusy } from "../../state/commands.ts";
import { primaryComposerStatus, scheduledRulesOf, type ScheduledRule } from "./composer-status.ts";
import { StateIcon, ThreadIcon } from "../../ui/icons.tsx";
import { isAvailable, unavailableReason } from "../../state/store.ts";
import { DetailsText, DetailsToggle } from "./tool-calls-ui.tsx";
import type { Thread } from "../../state/types/thread.ts";
import { Button } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";

/** V0.quota-account-out, V0.quota-handover-buttons: Hand over beside a quota wait, and Hand over all when other threads
 *  wait on the same account. One markup on both fronts; phone.css stacks the row under the text at 44 px touch size. */
function QuotaHandover({ t, peers, onHandover }: { t: Thread; peers: number; onHandover?(all: boolean): void }) {
  if (!onHandover) return null;
  const why = unavailableReason(t, "thread.handover");
  return (
    <span class="sys-acts">
      <Button size="sm" class="btn" disabled={!!why} title={why ?? "Continue this thread on another provider"} onClick={() => onHandover(false)}>
        Hand over…
      </Button>
      {peers > 0 && (
        <Button size="sm" class="btn" disabled={!!why} title={why ?? `Move this thread and the ${peers} other${peers > 1 ? "s" : ""} waiting on this account to another provider`} onClick={() => onHandover(true)}>
          Hand over all {peers + 1}…
        </Button>
      )}
    </span>
  );
}

export interface ComposerStatusBarProps {
  t: Thread;
  now: number;
  onRestart(): void;
  /** V0.quota-account-out: other threads waiting on this account */
  peers?: number;
  onHandover?(all: boolean): void;
  /** Cancel an armed watch (`thread.cancelWait`) */
  onCancelWait?(rule: string): void;
  /** Snooze until an armed watch/wake fires (`thread.snoozeUntilWait`) */
  onSnoozeWait?(rule: string): void;
  /** Cancel a scheduled or quota-reset wake (`thread.cancelWake`) */
  onCancelWake?(rule: string): void;
  /** Cancel settle-when-done (`thread.unsettle`) */
  onCancelSettle?(): void;
  /** Hide scheduled rules list (e.g., on phone while a decision card is open). */
  hideScheduled?: boolean;
}

export function ComposerStatusBar({
  t,
  now,
  onRestart,
  peers = 0,
  onHandover,
  onCancelWait,
  onSnoozeWait,
  onCancelWake,
  onCancelSettle,
  hideScheduled = false,
}: ComposerStatusBarProps) {
  const { phone } = useFront();
  const [details, setDetails] = useState(false); // V0.error-voice: opens only on the owner's press
  const restarting = useCommandBusy("thread.restart", t.id);

  const primary = primaryComposerStatus(t, now);
  const allRules = hideScheduled ? [] : scheduledRulesOf(t, now);
  // Phone keeps vertical height compact (360x640): show the first scheduled rule + "+N more".
  const visibleRules = phone ? allRules.slice(0, 1) : allRules;
  const moreRules = allRules.length - visibleRules.length;

  if (!primary && visibleRules.length === 0) return null;

  const cls = phone ? "sys m-status" : "sys live";

  const renderPrimary = () => {
    if (!primary) return null;
    if (primary.kind === "stuck") {
      const why = unavailableReason(t, "thread.restart");
      // Phone: the button keeps the touch size of the phone's buttons (m-bt); the desktop uses its small .btn.
      return (
        <div class={`${cls} stuck`} role="status">
          <span class="icw">
            <StateIcon state="blocked" size={14} />
          </span>
          <span class="ell" title={primary.reason}>
            {primary.line}
          </span>
          <Button
            class={phone ? "m-bt" : "btn"}
            disabled={!isAvailable(t, "thread.restart") || restarting}
            aria-busy={restarting || undefined}
            title={restarting ? "Restarting…" : (why ?? "Restart the agent. It picks up where it left off and gets your unread messages again.")}
            onClick={onRestart}
          >
            {restarting ? "Restarting…" : "Restart agent"}
          </Button>
        </div>
      );
    }
    if (primary.kind === "working") {
      return (
        <div class={cls}>
          {/* V0.state-glyphs: thinking, a command, an edit…; the glyph moves by itself */}
          <span class="icw">
            <ThreadIcon t={t} size={14} as="working" />
          </span>
          <span class="ell">{primary.line}</span>
        </div>
      );
    }
    if (primary.kind === "bg-wait") {
      return (
        <div class={`${cls}${primary.quiet ? " stuck" : ""}`} role="status" data-bg-wait>
          <span class="icw">
            <ThreadIcon t={t} size={14} as="waiting" />
          </span>
          <span class="ell" title={primary.line}>
            {primary.line}
          </span>
        </div>
      );
    }
    // primary.kind === "wait"
    return (
      <div class={`${cls}${primary.rawDetails ? " fwrap" : ""}`} role="status" data-wait data-quota-out={primary.quota ? "" : undefined}>
        <span class="sys-msg">
          <span class="icw">
            <ThreadIcon t={t} size={14} as="waiting" />
          </span>
          <span class="ell" title={primary.line}>
            {primary.line}
          </span>
          {primary.rawDetails && <DetailsToggle open={details} onToggle={() => setDetails(!details)} />}
        </span>
        {primary.quota && <QuotaHandover t={t} peers={t.quotaAccount ? peers : 0} onHandover={onHandover} />}
        {primary.rawDetails && details && <DetailsText text={primary.rawDetails} />}
      </div>
    );
  };

  const renderRule = (r: ScheduledRule, idx: number) => {
    const suffix = idx === 0 && moreRules > 0 ? ` · +${moreRules} more` : "";
    if (r.kind === "watch") {
      return (
        <div class="ui-cstatus-rule wtsb-r" key={`watch:${r.rule}`}>
          <span class="ui-cstatus-rule-t wtsb-b">
            Waiting: {r.text}
            {suffix}
          </span>
          <span class="ui-cstatus-rule-acts">
            {r.canSnooze && onSnoozeWait && (
              <Button
                size="sm"
                title={r.at ? "Snooze this thread until the agent wakes. It leaves the list until then." : "Snooze this thread until this wait ends (at most 24 h). It leaves the list until then."}
                aria-label={`Snooze until then: ${r.text}`}
                onClick={() => onSnoozeWait(r.rule)}
              >
                {/* The phone says "Snooze": two buttons and the wait's words share 360 px. */}
                {phone ? "Snooze" : "Snooze until then"}
              </Button>
            )}
            {onCancelWait && (
              <Button
                size="sm"
                title="Stop waiting. The agent is told it will not wake for this."
                aria-label={`Cancel: ${r.text}`}
                onClick={() => onCancelWait(r.rule)}
              >
                Cancel
              </Button>
            )}
          </span>
        </div>
      );
    }
    if (r.kind === "wake") {
      return (
        <div class="ui-cstatus-rule wtsb-r" key={`wake:${r.rule}`}>
          <span class="ui-cstatus-rule-t wtsb-b" title={r.title}>
            {r.text}
            {suffix}
          </span>
          <span class="ui-cstatus-rule-acts">
            {r.canSnooze && onSnoozeWait && (
              <Button
                size="sm"
                title="Snooze this thread until the agent wakes. It leaves the list until then."
                aria-label={`Snooze until then: ${r.text}`}
                onClick={() => onSnoozeWait(r.rule)}
              >
                {phone ? "Snooze" : "Snooze until then"}
              </Button>
            )}
            {onCancelWake && (
              <Button
                size="sm"
                title="Cancel this scheduled wake-up."
                aria-label={`Cancel: ${r.text}`}
                onClick={() => onCancelWake(r.rule)}
              >
                Cancel
              </Button>
            )}
          </span>
        </div>
      );
    }
    // r.kind === "settle"
    return (
      <div class="ui-cstatus-rule wtsb-r" key="settle">
        <span class="ui-cstatus-rule-t wtsb-b">
          {r.text}
          {suffix}
        </span>
        {r.canCancel && onCancelSettle && (
          <span class="ui-cstatus-rule-acts">
            <Button
              size="sm"
              disabled={!!r.cancelDisabled}
              title={r.cancelDisabled ?? "Cancel settle when done"}
              aria-label="Cancel settle when done"
              onClick={onCancelSettle}
            >
              Cancel
            </Button>
          </span>
        )}
      </div>
    );
  };

  return (
    <div class="ui-cstatus">
      {renderPrimary()}
      {visibleRules.length > 0 && (
        <div class="ui-cstatus-rules wtsb" role="status">
          {visibleRules.map(renderRule)}
        </div>
      )}
    </div>
  );
}
