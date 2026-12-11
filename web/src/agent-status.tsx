// SPEC 0.5 V0.143: the status line above the composer, one component on desktop and phone. While a run goes it
// spins with the live line (V0.153: "Waiting for the machine (memory pressure)" while Fyr waits for the host); while the agent does not respond it says since when and why, and offers Restart.
// V0.195: after the turn, it names the background command the thread waits for, how long it has run, and that the thread went quiet.
import { StateIcon, ThreadIcon } from "./icons.tsx";
import { liveLine, waitLine } from "./tasks.ts";
import { isAvailable, unavailableReason } from "./store.ts";
import type { Thread } from "./types.ts";
import { accountOutUntil } from "./handover.ts";
import { clockAt } from "./format.ts";
import { failureDetails, isProviderWait } from "./failure-words.ts";
import { DetailsText, DetailsToggle } from "./tool-calls-ui.tsx";
import { useCommandBusy } from "./commands.ts";
import { useState } from "preact/hooks";

/** V0.quota-account-out, V0.quota-handover-buttons: Hand over beside a quota wait, and Hand over all when other threads
 *  wait on the same account. One markup on both fronts; phone.css stacks the row under the text at 44 px touch size. */
function QuotaHandover({ t, peers, onHandover }: { t: Thread; peers: number; onHandover?(all: boolean): void }) {
  if (!onHandover) return null;
  const why = unavailableReason(t, "thread.handover");
  return (
    <span class="sys-acts">
      <button class="btn" disabled={!!why} title={why ?? "Continue this thread on another provider"} onClick={() => onHandover(false)}>
        Hand over…
      </button>
      {peers > 0 && (
        <button class="btn" disabled={!!why} title={why ?? `Move this thread and the ${peers} other${peers > 1 ? "s" : ""} waiting on this account to another provider`} onClick={() => onHandover(true)}>
          Hand over all {peers + 1}…
        </button>
      )}
    </span>
  );
}

export function AgentStatus({ t, now, phone, onRestart, peers = 0, onHandover }: { t: Thread; now: number; phone?: boolean; onRestart(): void; /** V0.quota-account-out: other threads waiting on this account */ peers?: number; onHandover?(all: boolean): void }) {
  const [details, setDetails] = useState(false); // V0.error-voice: opens only on the owner's press
  const restarting = useCommandBusy("thread.restart", t.id);
  const stuck = t.unresponsive;
  const cls = phone ? "sys m-status" : "sys live";
  if (!t.running && !stuck && !t.machineWait) {
    const wait = waitLine(t, now);
    if (!wait) {
      // V0.thread-claims: every other wait says why inside the thread too (CI, a quota reset, a held or queued command,
      // a handover), as its inbox row does; until now only the desktop chip's tooltip had it. The agent's own watches
      // have their strip with a Cancel (WaitsStrip), so they are not said twice.
      // Running subagents have theirs too (AgentsStrip).
      const reason = t.attention.reason ?? "";
      const watch = !!t.waits?.length && reason.startsWith(t.waits[0].text);
      const agents = t.tasks.some((x) => x.status === "running");
      const why = t.attention.state === "waiting" && !watch && !agents ? reason : "";
      // V0.quota-account-out: an idle thread on an account another thread found out of quota: the message the owner
      // writes now waits for the reset, and the line says so before it is sent.
      const out = !why ? accountOutUntil(t, now) : null;
      const line = why || (out ? `Quota is out on this account until ${clockAt(out)} · a message now waits for the reset` : "");
      if (!line) return null;
      const quota = !!t.quotaAccount || !!out;
      // V0.error-voice: the line is Fyr's (the host's reason); the provider's own text is one press away.
      const raw = why && t.failure && isProviderWait(t.failure.class) ? failureDetails(t.failure) : "";
      return (
        <div class={`${cls}${raw ? " fwrap" : ""}`} role="status" data-wait data-quota-out={quota ? "" : undefined}>
          <span class="sys-msg">
            <span class="icw">
              <ThreadIcon t={t} size={14} as="waiting" />
            </span>
            <span class="ell" title={line}>
              {line}
            </span>
            {raw && <DetailsToggle open={details} onToggle={() => setDetails(!details)} />}
          </span>
          {quota && <QuotaHandover t={t} peers={t.quotaAccount ? peers : 0} onHandover={onHandover} />}
          {raw && details && <DetailsText text={raw} />}
        </div>
      );
    }
    const quiet = t.tasks.some((x) => x.status === "running" && x.quietSince);
    return (
      <div class={`${cls}${quiet ? " stuck" : ""}`} role="status" data-bg-wait>
        <span class="icw">
          <ThreadIcon t={t} size={14} as="waiting" />
        </span>
        <span class="ell" title={wait}>
          {wait}
        </span>
      </div>
    );
  }
  if (!stuck) {
    return (
      <div class={cls}>
        {/* V0.state-glyphs: thinking, a command, an edit…; the glyph moves by itself */}
        <span class="icw">
          <ThreadIcon t={t} size={14} as="working" />
        </span>
        <span class="ell">{liveLine(t, now)}</span>
      </div>
    );
  }
  const why = unavailableReason(t, "thread.restart");
  // Phone: the button keeps the touch size of the phone's buttons (m-bt); the desktop uses its small .btn.
  return (
    <div class={`${cls} stuck`} role="status">
      <span class="icw">
        <StateIcon state="blocked" size={14} />
      </span>
      <span class="ell" title={stuck.reason}>
        {liveLine(t, now)}
      </span>
      <button class={phone ? "m-bt" : "btn"} disabled={!isAvailable(t, "thread.restart") || restarting} aria-busy={restarting || undefined} title={restarting ? "Restarting…" : (why ?? "Restart the agent. It picks up where it left off and gets your unread messages again.")} onClick={onRestart}>
        {restarting ? "Restarting…" : "Restart agent"}
      </button>
    </div>
  );
}
