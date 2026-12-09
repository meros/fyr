/** V0.usage-ledger: the thread's tokens are in its details (V0.quiet-header, thread-details.tsx).
 *  V0.usage-page, V0.usage-quota: the token bars, shared by Settings → Usage and the status home; each bar names its
 *  time and count on hover (and optionally reports hover/tap selection for an interactive readout). */
import { tokens } from "./usage.ts";

export interface UsageBar {
  at: string;
  total: number;
  /** optional display label for axis ticks (defaults to `at`) */
  tick?: string;
  /** optional custom tooltip text (defaults to "`at`: `tokens(total)` tokens") */
  title?: string;
  now?: boolean;
}

/** Bars of one series: the tallest fills the height. `at` names each bar in its tooltip; `ticks` are a few bars' labels
 *  under the axis, each centred under its bar (never one per bar). */
export function UsageBars({
  bars,
  label,
  ticks,
  cls,
  active,
  onPick,
}: {
  bars: UsageBar[];
  label: string;
  ticks?: number[];
  cls?: string;
  active?: number | null;
  onPick?(index: number | null): void;
}) {
  const max = Math.max(1, ...bars.map((b) => b.total));
  return (
    <div class={`ug-chart${cls ? ` ${cls}` : ""}`} onMouseLeave={onPick ? () => onPick(null) : undefined}>
      <div class="ug-days" role="img" aria-label={label}>
        {bars.map((b, i) => {
          const isAct = active === i;
          return (
            <span
              key={b.at}
              class={`ug-day${b.now ? " now" : ""}${isAct ? " act" : ""}${onPick ? " hit" : ""}`}
              title={b.title ?? `${b.at}: ${tokens(b.total)} tokens`}
              onMouseEnter={onPick ? () => onPick(i) : undefined}
              onClick={onPick ? () => onPick(isAct ? null : i) : undefined}
            >
              <i style={{ height: b.total > 0 ? `${Math.max(2, Math.round((b.total / max) * 100))}%` : "0" }} />
            </span>
          );
        })}
      </div>
      {ticks && ticks.length > 0 && (
        <div class="ug-ticks" aria-hidden="true">
          {ticks.map((i) => {
            const all = ticks.length === bars.length;
            const first = !all && i === 0;
            const last = !all && i === bars.length - 1;
            const left = first ? "0%" : last ? "100%" : `${((i + 0.5) / Math.max(1, bars.length)) * 100}%`;
            return (
              <span key={i} class={first ? "first" : last ? "last" : undefined} style={{ left }}>
                {bars[i]?.tick ?? bars[i]?.at}
              </span>
            );
          })}
        </div>
      )}
    </div>
  );
}
