// SPEC 0.5 V0.44: provider quota where a profile is chosen and, V0.quota-in-thread, in the header of the open thread. One poll for the whole client
// (every minute while the page is visible; the host reads providers at most every five minutes).

import { profilesOf, type HostProfiles } from "../hosts/hosts.ts";
import { quotasForHost } from "../hosts/host-tabs.ts";
import { ProfilesContext, useHosts } from "../hosts/hosts-context.ts";
import { linkedAccounts, mergeQuotas, type LinkedAccount } from "./linked.ts";
import { Fragment } from "preact";
import { useContext, useEffect, useMemo, useState } from "preact/hooks";
import type { Profile } from "../../state/types/project.ts";
import type { WakeUp } from "../../state/types/thread.ts";
import type { Api } from "../../api/contract.ts";
import { useApi } from "../../api/api-context.ts";
import { busiestShare, hasData, ownQuota, quotaCard, quotaFor, quotaParts, quotaSummary, quotaWakeOptions, quotaWords, type Quota } from "./quota.ts";
import type { Card } from "../../ui/card.ts";
import { CardView, HoverCard, useHover, type AnchorAt } from "../../ui/card-ui.tsx";
import { Button } from "../../ui/index.ts";

const POLL_MS = 60_000;

interface QuotaState {
  current: Quota[];
  lastAt: number;
  timer: ReturnType<typeof setInterval> | undefined;
  subs: Set<(q: Quota[]) => void>;
  poll(): Promise<void>;
  onVisible(): void;
}

const QUOTA_STATES = new WeakMap<Pick<Api, "quota">, QuotaState>();

function quotaStateOf(api: Pick<Api, "quota">): QuotaState {
  let st = QUOTA_STATES.get(api);
  if (st) return st;
  const subs = new Set<(q: Quota[]) => void>();
  st = {
    current: [],
    lastAt: 0,
    timer: undefined,
    subs,
    async poll() {
      if (typeof document !== "undefined" && document.visibilityState === "hidden") return;
      st!.lastAt = Date.now();
      const q = await api.quota().catch(() => st!.current);
      st!.current = q;
      for (const s of subs) s(q);
    },
    onVisible() {
      if (document.visibilityState === "visible" && Date.now() - st!.lastAt > POLL_MS) void st!.poll();
    },
  };
  QUOTA_STATES.set(api, st);
  return st;
}

/** Trigger an immediate quota poll (e.g. once hosts arrive after a deep link mounted before /api/front/state). */
export function pollQuotasNow(api: Pick<Api, "quota">): void {
  const st = QUOTA_STATES.get(api);
  if (st && st.subs.size > 0) void st.poll();
}

/** Decision 0056: the accounts linked across hosts. */
export function useLinkedAccounts(): LinkedAccount[] {
  const byHost = useContext(ProfilesContext);
  const { hosts, all } = useHosts();
  const list = all ?? hosts;
  return useMemo(() => linkedAccounts(byHost, list), [byHost, list]);
}

/** Every provider's quota, a linked account's once (V0.linked-quota). */
export function useQuotas(): Quota[] {
  const list = useHostQuotas();
  const accounts = useLinkedAccounts();
  return useMemo(() => (accounts.length ? mergeQuotas(list, accounts) : list), [list, accounts]);
}

/** What each host read, as it said it. */
function useHostQuotas(): Quota[] {
  const api = useApi();
  const st = quotaStateOf(api);
  const [q, setQ] = useState(() => st.current);
  useEffect(() => {
    st.subs.add(setQ);
    setQ(st.current); // a poll that landed between this render and now reached the earlier subscribers only
    if (st.subs.size === 1) {
      if (Date.now() - st.lastAt > POLL_MS / 2) void st.poll();
      st.timer = setInterval(() => void st.poll(), POLL_MS);
      document.addEventListener("visibilitychange", st.onVisible);
    }
    return () => {
      st.subs.delete(setQ);
      if (st.subs.size === 0) {
        clearInterval(st.timer);
        st.timer = undefined;
        document.removeEventListener("visibilitychange", st.onVisible);
      }
    };
  }, [st]);
  return q;
}

const nameOf = (profiles: Profile[], id: string) => profiles.find((p) => p.id === id)?.name ?? id;

/** A quota's provider by name: the name on its own host; a linked account's on the first of its hosts, so it stays the
 *  same whichever host's reading shows. */
export function quotaName(q: Quota, byHost: HostProfiles): string {
  const at = q.on?.[0] ?? q;
  return nameOf(profilesOf(at, byHost), at.profile);
}

/** "Claude 5 h 34 % · 7 d 61 %" for the option text of a profile picker; "" without data. */
export function quotaSuffix(list: Quota[], profile: string, host?: string): string {
  const q = quotaFor(list, profile, host);
  return q && hasData(q) ? quotaParts(q).map((x) => x.text).join(" · ") : "";
}

/** One calm line; V0.hover-cards: hover shows its card (quotaCard), a tap opens the same card below (the phone's way:
 *  no hover there). Bare (inside a Settings row, both fronts): the card on hover only; the phone reaches the same card
 *  from the new-thread screen's quota list and the load sheet. */
export function QuotaLine(p: { q: Quota; name: string; color?: string; /** V0.119: the figures alone, no name and no button (inside a row that is a button) */ bare?: boolean }) {
  const [open, setOpen] = useState(false);
  const hv = useHover();
  const card = quotaCard(p.q, p.name, Date.now());
  const parts = quotaParts(p.q);
  if (p.bare)
    return (
      <span class={`qline bare${!hasData(p.q) && p.q.error ? " err" : ""}`} onMouseEnter={hv.bind.onMouseEnter} onMouseLeave={hv.bind.onMouseLeave}>
        {parts.length
          ? parts.map((x, i) => (
              <Fragment key={x.text}>
                {i > 0 && " · "}
                <span class={x.hot ? "hot" : undefined}>{x.text}</span>
              </Fragment>
            ))
          : (p.q.error ?? "Not read yet")}
        {hv.at && <QuotaHover c={card} at={hv.at} />}
      </span>
    );
  return (
    <div class={`qline${p.q.stale ? " stale" : ""}${!hasData(p.q) && p.q.error ? " err" : ""}`}>
      <button type="button" class="qsum" aria-expanded={open} {...hv.bind} onClick={() => (hv.close(), setOpen((o) => !o))}>
        {p.color && <i style={{ background: p.color }} />}
        {parts.length ? (
          <span class="ell">
            {p.name}{" "}
            {parts.map((x, i) => (
              <Fragment key={x.text}>
                {i > 0 && " · "}
                <span class={x.hot ? "hot" : undefined}>{x.text}</span>
              </Fragment>
            ))}
          </span>
        ) : (
          <span class="ell">{quotaSummary(p.q, p.name)}</span>
        )}
      </button>
      {hv.at && !open && <QuotaHover c={card} at={hv.at} />}
      {open && (
        <div class="qdet">
          <CardView c={card} head={false} />
        </div>
      )}
    </div>
  );
}

/** V0.status-today-first: one quota on the status page: the name, then its windows in words over a bar of the busiest
 *  one. Nothing is cut: the words wrap. Hover shows the card, a press opens it below, as QuotaLine. */
export function QuotaCell(p: { q: Quota; name: string }) {
  const [open, setOpen] = useState(false);
  const hv = useHover();
  const card = quotaCard(p.q, p.name, Date.now());
  const bar = busiestShare(p.q);
  return (
    <div class="qline qcell">
      <button type="button" class="qsum" aria-expanded={open} {...hv.bind} onClick={() => (hv.close(), setOpen((o) => !o))}>
        <span class="qcn">{p.name}</span>
        <span class="qcw">
          {quotaWords(p.q).map((x, i) => (
            <Fragment key={x.text}>
              {i > 0 && " · "}
              <span class={x.hot ? "hot" : undefined}>{x.text}</span>
            </Fragment>
          ))}
        </span>
        {bar !== null && (
          <span class="hmb qmb" aria-hidden="true">
            <i style={{ width: `${bar}%` }} />
          </span>
        )}
      </button>
      {hv.at && !open && <QuotaHover c={card} at={hv.at} />}
      {open && (
        <div class="qdet">
          <CardView c={card} head={false} />
        </div>
      )}
    </div>
  );
}

/** The quota's hover card, under the line or chip it belongs to. */
function QuotaHover({ c, at }: { c: Card; at: AnchorAt }) {
  return (
    <HoverCard at={at} place="below">
      <CardView c={c} />
    </HoverCard>
  );
}

/** The quota of one profile (new-thread dialog, under the picker); nothing when the host has none. */
export function ProfileQuota(p: { profile: string; profiles: Profile[]; host?: string }) {
  const q = quotaFor(useQuotas(), p.profile, p.host);
  return q ? <QuotaLine q={q} name={nameOf(p.profiles, p.profile)} /> : null;
}

/** Every profile's quota (phone new-thread screen, the load sheet), each named by its own host's provider. With `host`,
 *  shows only that host's providers (V0.host-tabs). */
export function QuotaList(p: { profiles: HostProfiles; host?: string }) {
  const list = quotasForHost(useQuotas(), p.host);
  if (!list.length) return null;
  return (
    <div class="qlist" aria-label="Quota">
      {list.map((q) => (
        <QuotaLine key={`${q.hostId ?? q.host ?? ""}:${q.profile}`} q={q} name={quotaName(q, p.profiles)} color={profilesOf(q, p.profiles).find((x) => x.id === q.profile)?.color} />
      ))}
    </div>
  );
}

/** V0.quota-reset-wake: wake-on-reset buttons under a quota card, shared by the desktop quota popover and phone Details. */
export function QuotaWakeActions(p: {
  q: Quota;
  wakes?: WakeUp[];
  wakeDisabled?: string;
  onWake(window: string): void;
  onCancelWake?(rule: string): void;
}) {
  const opts = quotaWakeOptions(p.q, p.wakes, Date.now(), p.wakeDisabled);
  if (!opts.length) return null;
  return (
    <div class="qwake">
      {opts.map((o) =>
        o.armedRule ? (
          <Button
            key={o.window}
            size="sm"
            class="btn sm"
            title={`Wakes when the ${o.window} window resets. Press to cancel.`}
            onClick={() => p.onCancelWake?.(o.armedRule!)}
          >
            Cancel {o.window} wake
          </Button>
        ) : (
          <Button
            key={o.window}
            size="sm"
            class="btn sm"
            disabled={!!o.disabledReason}
            title={o.disabledReason ?? `Continue this thread when the ${o.window} window resets${o.when ? ` (${o.when})` : ""}`}
            onClick={() => p.onWake(o.window)}
          >
            Wake when {o.window} resets{o.when ? ` (${o.when})` : ""}
          </Button>
        ),
      )}
    </div>
  );
}

/** V0.quota-in-thread, V0.hover-cards: the same quota card as the desktop chip's hover (the phone's thread Details,
 *  where there is no hover). null without a reading or an error. */
export function useThreadQuotaCard(profile: string, host: string | undefined, name: string): Card | null {
  const q = quotaFor(useQuotas(), profile, host);
  if (!q || !(hasData(q) || q.error)) return null;
  return quotaCard(q, name, Date.now());
}

/** The quota of a thread's provider, for the figure on its details line. */
export function useThreadQuota(profile: string, host: string | undefined): Quota | undefined {
  return quotaFor(useQuotas(), profile, host);
}

/** V0.quota-reset-wake: what the thread's own host read, for the wake controls: that host waits for the reset. */
export function useThreadWakeQuota(profile: string, host: string | undefined): Quota | undefined {
  return ownQuota(useQuotas(), profile, host);
}
