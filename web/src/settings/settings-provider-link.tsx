// V0.provider-link-settings, decision 0056: one account on several hosts in Settings → Providers. The one row it has
// above the host tabs, the quiet offer to link, and the hosts on its page. The same on the desktop and the phone.
import { useState } from "preact/hooks";
import { Button } from "../ui/index.ts";
import { Chevron } from "../ui/Glyphs.tsx";
import { shortModel } from "../ui/format.ts";
import { hostWords, linkCandidates, linkOffers, providerAccounts, providerRef, type ProviderAccount, type ProviderMember } from "../features/providers/provider-links.ts";
import { STATUS_TEXT, type ProviderDTO } from "../features/providers/providers.ts";
import { quotaFor } from "../features/providers/quota.ts";
import { QuotaLine, useQuotas } from "../features/providers/quota-ui.tsx";
import { ProviderBadge } from "./settings-providers.tsx";
import { Group, Row, useSet } from "./settings-rows.tsx";
import { subKey } from "./settings-types.ts";
import type { AllSettings, Data } from "./settings-load.ts";
import type { PageRef } from "./settings-nav.ts";

const partOf = (s: AllSettings, m: ProviderMember) => s.all.find((d) => d.host.id === m.hostId)!;

/** One command at a time, with its error on the row that sent it. */
function useLinkRun() {
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState<{ row: string; text: string } | null>(null);
  const run = async (row: string, f: () => Promise<string | null>) => {
    setBusy(row);
    setErr(null);
    const e = await f().finally(() => setBusy(""));
    setErr(e ? { row, text: e } : null);
  };
  return { busy, run, errOn: (row: string) => (err?.row === row ? err.text : null) };
}

/** The accounts that are on several hosts, and those that could be. Nothing shows when there are none. An account whose
 *  logins differ now is not here: each of its providers has its own row under its host again. */
export function LinkedProviders({ s, go }: { s: AllSettings; go(r: PageRef): void }) {
  const quotas = useQuotas();
  const env = useSet();
  const { busy, run, errOn } = useLinkRun();
  const accounts = providerAccounts(s.all).filter((a) => a.same);
  const offers = linkOffers(s.all);
  if (!accounts.length && !offers.length) return null;
  return (
    <Group title="On several hosts" label="On several hosts" class="plinks" foot={accounts.length ? "One account with one quota. Each host keeps its own login and models." : undefined}>
      {accounts.map((a) => {
        const [first] = a.members;
        const off = a.members.filter((m) => !partOf(s, m).host.online);
        const need = a.members.find((m) => m.p.status !== "ready" && partOf(s, m).host.online);
        const shown = need ?? a.members.find((m) => !off.includes(m)) ?? first;
        const q = quotaFor(quotas, first.p.id, first.host);
        const ref = partOf(s, first).ref(first.p.id);
        return (
          <Row
            key={a.link}
            onClick={() => go(need ? partOf(s, need).ref(need.p.id) : ref)}
            data={{ sub: subKey(ref) }}
            class="prow"
            lead={<span class="pdot" style={first.p.color ? { background: first.p.color } : undefined} />}
            title={first.p.name}
            ell
            desc={
              <>
                {[hostWords(a.members.map((m) => m.host)), need && `${need.host} ${STATUS_TEXT[need.p.status].toLowerCase()}`, off.length && `${hostWords(off.map((m) => m.host))} offline`].filter(Boolean).join(" · ")}
                {q && <QuotaLine q={q} name={first.p.name} bare />}
              </>
            }
            end={
              <>
                <ProviderBadge p={shown.p} host={shown.host} online={!off.includes(shown)} />
                <span class="chev"><Chevron /></span>
              </>
            }
          />
        );
      })}
      {offers.map((list) => {
        const row = `offer:${list[0].p.loginId}`;
        return (
          <Row
            key={row}
            class="plink-offer"
            title={list[0].p.name}
            ell
            error={errOn(row)}
            desc={`The same account on ${hostWords(list.map((m) => m.host))}. Linked, it shows as one provider with one quota.`}
            end={
              <Button class="btn" disabled={env.readOnly || !!busy} aria-label={`Link ${list[0].p.name} on ${hostWords(list.map((m) => m.host))}`} onClick={() => void run(row, () => s.linkProviders(list.map(providerRef)))}>
                {busy === row ? "Linking…" : "Link"}
              </Button>
            }
          />
        );
      })}
    </Group>
  );
}

function modelWords(p: ProviderDTO): string {
  if (!p.models.length) return "No models";
  const names = p.models.map((m) => m.name ?? shortModel(m.id));
  return names.length > 4 ? `${names.slice(0, 3).join(", ")} and ${names.length - 3} more` : names.join(", ");
}

/** First on a linked provider's page: each host's login and models, which opens that host's part, and Unlink. */
export function AccountHosts({ account, here, s, open }: { account: ProviderAccount; here: Data; s: AllSettings; open(r: PageRef): void }) {
  const env = useSet();
  const { busy, run, errOn } = useLinkRun();
  const me = account.members.find((m) => m.hostId === here.host.id);
  const others = account.members.filter((m) => m !== me);
  if (!me) return null;
  return (
    <Group title="Hosts" label="Hosts" class="plink-hosts">
      {!account.same && (
        <Row
          class="plink-differ"
          title="The logins differ now"
          desc={`${hostWords(account.members.map((m) => m.host))} are signed in to different accounts, so each shows its own quota. Sign in to the same account again, or unlink them.`}
        />
      )}
      {account.members.map((m) => {
        const d = partOf(s, m);
        const current = m === me;
        return (
          <Row
            key={m.hostId}
            class={`plink-host${current ? " on" : ""}`}
            data={{ host: m.host }}
            onClick={current ? undefined : () => open(d.ref(m.p.id))}
            title={m.host}
            mono
            desc={[current ? "Shown below" : "", d.host.online ? "" : "Offline", modelWords(m.p)].filter(Boolean).join(" · ")}
            end={
              <>
                <ProviderBadge p={m.p} host={m.host} online={d.host.online} />
                {!current && <span class="chev"><Chevron /></span>}
              </>
            }
          />
        );
      })}
      <Row
        title={others.length > 1 ? `Unlink ${me.host}` : "Unlink"}
        error={errOn("unlink")}
        desc={`${!account.same ? "Fyr stops treating them as one account" : others.length > 1 ? `${me.host} shows as its own provider again` : `${hostWords(account.members.map((m) => m.host))} show as two providers again`}. Logins, models and threads stay as they are.`}
        end={
          <Button class="btn" disabled={env.readOnly || !!busy} onClick={() => void run("unlink", () => s.unlinkProvider(providerRef(me)))}>
            {busy ? "Unlinking…" : "Unlink"}
          </Button>
        }
      />
    </Group>
  );
}

/** Linking by hand, for a login that cannot say which account it is (a key, a token). Nothing shows without a provider
 *  of the same kind on another host. */
export function LinkProvider({ p, here, s }: { p: ProviderDTO; here: Data; s: AllSettings }) {
  const env = useSet();
  const { busy, run, errOn } = useLinkRun();
  const [pick, setPick] = useState("");
  const list = linkCandidates(p, here.host.id, s.all);
  if (!list.length || !here.host.id) return null;
  const chosen = list.find((m) => providerRef(m) === pick) ?? list[0];
  const mine = `${here.host.id}/${p.id}`;
  return (
    <Group title="On another host" label="On another host">
      <Row
        title="Same account on another host"
        desc="Link them to show one provider with one quota. Each host keeps its own login and models."
        error={errOn("link")}
        stack
        class="two"
        end={
          <>
            <select aria-label="Provider on another host" value={providerRef(chosen)} disabled={!!busy || env.readOnly} onChange={(e) => setPick((e.target as HTMLSelectElement).value)}>
              {list.map((m) => (
                <option key={providerRef(m)} value={providerRef(m)}>
                  {m.p.name} · {m.host}
                </option>
              ))}
            </select>
            <Button class="btn" disabled={!!busy || env.readOnly} onClick={() => void run("link", () => s.linkProviders([mine, providerRef(chosen)]))}>
              {busy ? "Linking…" : "Link"}
            </Button>
          </>
        }
      />
    </Group>
  );
}
