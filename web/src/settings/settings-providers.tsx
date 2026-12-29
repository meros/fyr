// The Providers settings page (split from settings-ui.tsx): the host tabs, the list, System agents and a provider's page.
// Its groups are their own files (V0.web-file-splits): settings-provider-login, -models, -mcp; Add provider is -add.

import { subKey } from "./settings-types.ts";
import { activeTabId, type HostTabItem } from "../features/hosts/host-tabs.ts";
import { HostTabs } from "../features/hosts/host-tabs-ui.tsx";
import { useState } from "preact/hooks";
import { type ComponentChildren } from "preact";
import { Button, Disclosure } from "../ui/index.ts";
import { groupLine, readOnlyNote } from "../features/hosts/host-settings.ts";
import { ownQuota, quotaFor } from "../features/providers/quota.ts";
import { QuotaLine, useQuotas } from "../features/providers/quota-ui.tsx";
import { CARD_WORD, cardState } from "../features/providers/quota.ts";
import { removeProviderAsk } from "../ui/confirm.ts";
import { useAsk } from "../ui/confirm-ui.tsx";
import { jobLine, jobProviderOptions, jobShowsModel, jobsSummary, modelOptions, providerOptions, type Option, type SystemAgentChoice } from "../features/providers/system-agents.ts";
import { type PageRef } from "./settings-nav.ts";
import { Empty, Group, LoadError, Row, SetContext, Skeleton, useSet } from "./settings-rows.tsx";
import { importable, kindLabel, listLine, withCurrent, removeLine, STATUS_TEXT, usageLine, type ProviderDTO } from "../features/providers/providers.ts";
import { groupMembersWord } from "../features/projects/project-groups.ts";
import { type Run, type Data, type AllSettings } from "./settings-load.ts";
import { KeyRow, LoginGroup } from "./settings-provider-login.tsx";
import { ModelsGroup } from "./settings-provider-models.tsx";
import { McpGroup } from "./settings-provider-mcp.tsx";
import { hostWords, type ProviderAccount } from "../features/providers/provider-links.ts";
import { Chevron } from "../ui/Glyphs.tsx";

// ---- Providers ----

/** V0.127, V0.host-tabs: the per-host pages, tabbed by host when the front has several. With one host the part has no
 *  tabs or heading, as before; with several, HostTabs picks one host at a time (in the owner's host order) with its
 *  mark, offline state and attention count, and only that host's panel renders below. */
export function HostParts({
  s,
  now,
  picked,
  onPick,
  badge,
  onlineOnly,
  part,
}: {
  s: AllSettings;
  now: number;
  picked: string | null;
  onPick(host: string): void;
  badge?(d: Data): number;
  onlineOnly?: boolean;
  part(d: Data): ComponentChildren;
}) {
  const env = useSet();
  if (!s.grouped) return <>{part(s.all[0])}</>;
  const items: HostTabItem[] = s.all.map((d) => ({
    id: d.host.name,
    name: d.host.name,
    label: d.host.label,
    offline: !d.host.online || !!d.host.noId,
    badge: badge ? badge(d) : undefined,
  }));
  const activeId = activeTabId(items, picked);
  const d = s.all.find((x) => x.host.name === activeId) ?? s.all[0];
  const note = onlineOnly && !d.host.online && !d.host.noId ? `${d.host.label} is offline. Live setup checks run once it is back.` : readOnlyNote(d.host, d.readAt, now);
  // V0.host-ids: a host with no install id is listed with why nothing of it shows.
  const nothing = !!d.host.noId || (onlineOnly && !d.host.online) || (!d.host.online && !d.readAt && d.providers === null && d.deploy === null && d.repos === null);
  return (
    <>
      <HostTabs items={items} active={d.host.name} onPick={onPick} label="Hosts" />
      <section key={d.host.name} class={`hpart${d.host.online && !d.host.noId ? "" : " off"}`} role="tabpanel" data-host={d.host.name} aria-label={`Settings on ${d.host.label}`}>
        <div class="hpart-h">
          {/* V0.settings-ia: with no connection to Fyr the line cannot say "Online since": it is what was last read */}
          <span class="hpart-s">{env.readOnly ? "As last read" : groupLine(d.host, now)}</span>
        </div>
        {note && <div class="note hnote">{note}</div>}
        {!nothing && <HostEnv d={d}>{part(d)}</HostEnv>}
      </section>
    </>
  );
}

/** A host's controls are read-only while it is offline (V0.127), as the whole page is with no connection. */
export function HostEnv({ d, children }: { d: Data; children: ComponentChildren }) {
  const env = useSet();
  return <SetContext.Provider value={{ ...env, readOnly: env.readOnly || !d.host.online }}>{children}</SetContext.Provider>;
}

/** The status badge: today's words; V0.77 (1), #65: it tells the truth about the account, so Ready never sits beside
 *  its own error. V0.127: the quota is its host's. */
export function ProviderBadge({ p, host, online }: { p: ProviderDTO; host: string; /** its host can be reached: only then is a provider that needs a login or a key counted, and only a counted one is amber (settings-nav.ts settingsCounts); an offline host's shows the same words in grey */ online: boolean }) {
  const quota = ownQuota(useQuotas(), p.id, host || undefined); // its own login's state, also on a linked account
  return <span class={`pst${online ? ` ${p.status}` : ""}`}>{quota && p.status === "ready" ? CARD_WORD[cardState(quota)] : STATUS_TEXT[p.status]}</span>;
}

export function ProvidersPage({ d, go, accountOn }: { d: Data; go(r: PageRef): void; /** decision 0056: the account a provider of this host is linked in; it has its row above the host tabs */ accountOn(id: string): ProviderAccount | undefined }) {
  const quotas = useQuotas();
  const [more, setMore] = useState(false);
  const env = useSet();
  const finds = importable(d.found);
  const [importing, setImporting] = useState<string | null>(null);
  const [importErr, setImportErr] = useState<{ id: string; text: string } | null>(null);
  const none = d.providers?.length === 0;
  return (
    <>
      {d.provErr && d.providers === null ? (
        <LoadError text={d.provErr} onRetry={() => void d.loadProviders()} />
      ) : d.providers === null ? (
        <Skeleton rows={3} label="Loading the providers" />
      ) : none ? (
        <Group label="Providers">
          <Empty title="No providers yet" text="A provider is a Claude or Antigravity login, or an API endpoint that threads run on. Add provider makes one." />
        </Group>
      ) : (
        // No title: the page's title says it. The foot says where the model of a new thread comes from, which three
        // places decide (V0.settings-ia: the rule was told only under one provider's models).
        <Group
          label="Providers"
          foot="A new thread starts on its project's default provider and model."
          how="A project's defaults are on its page (Projects, a project, New threads). When its project names none, a new thread starts on what you picked last on this device; when there is no such pick either, on the first provider here that is ready, with its ★ model."
        >
          {d.providers.map((x) => {
            const a = accountOn(x.id);
            if (a)
              // V0.provider-link-settings: a pointer to the account's one row, not a second one. A login that is missing
              // on this host shows here too: the tab's count is of this host.
              return (
                <Row
                  key={x.id}
                  onClick={() => go(d.ref(x.id))}
                  data={{ sub: subKey(d.ref(x.id)) }}
                  class="prow plink"
                  lead={<span class="pdot" style={x.color ? { background: x.color } : undefined} />}
                  title={x.name}
                  ell
                  desc={`Listed above, with ${hostWords(a.members.filter((m) => m.hostId !== d.host.id).map((m) => m.host))}`}
                  end={
                    <>
                      {x.status !== "ready" && <ProviderBadge p={x} host={d.host.name} online={d.host.online} />}
                      <span class="chev"><Chevron /></span>
                    </>
                  }
                />
              );
            const q = quotaFor(quotas, x.id, d.host.name || undefined);
            return (
              <Row
                onClick={() => go(d.ref(x.id))}
                data={{ sub: subKey(d.ref(x.id)) }}
                class="prow"
                lead={<span class="pdot" style={x.color ? { background: x.color } : undefined} />}
                title={x.name}
                ell
                desc={
                  <>
                    {listLine(x)}
                    {q && <QuotaLine q={q} name={x.name} bare />}
                  </>
                }
                end={
                  <>
                    <ProviderBadge p={x} host={d.host.name} online={d.host.online} />
                    <span class="chev"><Chevron /></span>
                  </>
                }
              />
            );
          })}
        </Group>
      )}
      {finds.length > 0 && (
        // Open while there is no provider yet (importing one is then the first step); once there is one it is an offer
        // on the side, folded with its count.
        <Group title="Found on this host" label="Found on this host" fold={{ id: `${d.host.name}:found`, open: none, summary: `${finds.length} ${finds.length === 1 ? "login or key" : "logins and keys"} to import` }} foot="Logins and keys Fyr found here: Import makes one a provider, and nothing is copied off this host.">
          {(more ? finds : finds.slice(0, 3)).map((f) => (
            <Row
              class="found"
              title={f.name}
              error={importErr?.id === f.id ? importErr.text : null}
              desc={
                <>
                  {kindLabel(f.kind, f.cli)} · {f.keyFrom ? `key from ${f.keyFrom}` : f.source}
                  {f.note && <span class="sr-d2">{f.note}</span>}
                </>
              }
              end={
                <Button
                  class="btn"
                  disabled={env.readOnly || importing !== null}
                  onClick={async () => {
                    setImporting(f.id);
                    setImportErr(null);
                    try {
                      const e = await d.runProvider("provider.import", { foundId: f.id });
                      setImportErr(e ? { id: f.id, text: e } : null);
                    } finally {
                      setImporting(null);
                    }
                  }}
                >
                  {importing === f.id ? "Importing…" : "Import"}
                </Button>
              }
            />
          ))}
          {!more && finds.length > 3 && (
            <button type="button" class="more" onClick={() => setMore(true)}>
              Show {finds.length - 3} more
            </button>
          )}
        </Group>
      )}
      {/* Add provider is in the page's title line (settings-ui.tsx), as Add a host and New project are.
          V0.settings-ia: "Fyr's own calls" (the name Usage has for them), an ordinary group. */}
      {none ? (
        <Group class="sacalls" title="Fyr's own calls" label="Fyr's own calls">
          <Empty text="Add a provider first. Fyr's own calls run on one of them." />
        </Group>
      ) : (
        <SystemAgents d={d} />
      )}
    </>
  );
}

function Select({ label, value, options, disabled, onPick }: { label: string; value: string; options: Option[]; disabled?: boolean; onPick(v: string): void }) {
  const env = useSet();
  return (
    <select value={value} aria-label={label} disabled={disabled || env.readOnly} onChange={(e) => onPick((e.target as HTMLSelectElement).value)}>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  );
}

/** V0.115: the provider and model of the calls Fyr starts itself (thread titles, project setup), per host: for all
 *  jobs, and per job. No provider is the host's default, no model is its Haiku; a job that cannot run says why on its
 *  row and fails visibly, never on a bigger model. Only the owner changes it; no agent tool can. */
function SystemAgents({ d }: { d: Data }) {
  const [err, setErr] = useState<{ row: string; text: string } | null>(null);
  const [pending, setPending] = useState<Record<string, SystemAgentChoice | null>>({});
  const [jobsOpen, setJobsOpen] = useState<boolean | null>(null);
  const v = d.sa;
  const set = async (row: string, job: string, c: SystemAgentChoice | null) => {
    setPending((x) => ({ ...x, [row]: c }));
    setErr((cur) => (cur?.row === row ? null : cur));
    try {
      const e = await d.runSa(c ? { job, profile: c.profile ?? "", model: c.model ?? "" } : { job, clear: true });
      setErr(e ? { row, text: e } : null);
    } finally {
      setPending((x) => {
        const next = { ...x };
        delete next[row];
        return next;
      });
    }
  };
  const rowErr = (row: string) => (err?.row === row ? err.text : null);
  if (!v && d.saErr) return <LoadError text={d.saErr} onRetry={() => void d.loadSa()} />;
  if (!v) return <Skeleton rows={2} label="Loading Fyr's own calls" />;
  const defBusy = "" in pending;
  const def = (defBusy ? pending[""] : v.default) ?? {};
  const sum = jobsSummary(v);
  const perJobOpen = (jobsOpen ?? v.jobs.some((j) => j.override)) || sum.bad;
  return (
    <Group class="sacalls" title="Fyr's own calls" label="Fyr's own calls" foot="The model calls Fyr makes itself: thread titles, project setup and the like." how="A job that cannot run fails and says why; it never moves to a bigger model.">
      <Row
        title="Every job"
        desc="Unless a job under Per job has its own."
        error={rowErr("")}
        stack
        class="two"
        end={
          <>
            <Select label="Provider" value={def.profile ?? ""} options={providerOptions(v)} disabled={defBusy} onPick={(x) => void set("", "", { profile: x })} />
            <Select label="Model" value={def.model ?? ""} options={withCurrent(modelOptions(v, def.profile ?? ""), def.model)} disabled={defBusy} onPick={(x) => void set("", "", { profile: def.profile, model: x })} />
          </>
        }
      />
      <div class="sr col sajobs-wrap">
        <Disclosure
          variant="row"
          open={perJobOpen}
          onToggle={setJobsOpen}
          summary={
            <span class="sajobs-sum">
              <span>Per job</span>
              <span class={`sg-sum${sum.bad ? " bad" : ""}`}>{sum.text}</span>
            </span>
          }
        >
          <div class="sajobs-list">
            {v.jobs.map((j) => {
              const line = jobLine(v, j);
              const busy = j.id in pending;
              const pend = pending[j.id];
              const effOverride = busy ? pend !== null : j.override;
              const effChoice = busy ? (pend ?? {}) : j.choice;
              const own = effChoice.profile ?? def.profile ?? "";
              const showModel = busy ? pend !== null : jobShowsModel(j);
              return (
                <Row
                  key={j.id}
                  title={
                    <>
                      {j.name}
                      {/* the amber chip of a counted row (settings-nav.ts settingsCounts); an offline host's is not counted */}
                      {line.error && d.host.online && <span class="pst needs-login inl-p">Cannot run</span>}
                    </>
                  }
                  desc={line.error ? undefined : line.text}
                  error={rowErr(j.id) ?? (line.error ? line.text : null)}
                  stack
                  class={`sajob${showModel ? " two" : ""}`}
                  end={
                    <>
                      <Select label={j.name} value={effOverride ? (effChoice.profile ?? "") : "="} options={jobProviderOptions(v, j)} disabled={busy} onPick={(x) => void set(j.id, j.id, x === "=" ? null : { profile: x })} />
                      {showModel && <Select label="Model" value={effChoice.model ?? ""} options={withCurrent(modelOptions(v, own), effChoice.model)} disabled={busy} onPick={(x) => void set(j.id, j.id, { profile: effChoice.profile, model: x })} />}
                    </>
                  }
                />
              );
            })}
          </div>
        </Disclosure>
      </div>
    </Group>
  );
}

/** A provider's page: what blocks it first (a login, a key), its models, read-only policy summary, MCP, quota, Remove last. */
export function ProviderPage({
  p,
  host,
  groups = [],
  projects,
  run,
  refresh,
  now,
  clockKnown,
  go,
  onRemoved,
  hosts,
  linkRow,
}: {
  p: ProviderDTO;
  host: string;
  groups?: { id: string; name: string; count: number; usesProvider?: boolean }[];
  projects: { id: string; name: string; usesProvider?: boolean }[];
  run: Run;
  refresh(): Promise<string | null>;
  now: number;
  clockKnown: boolean;
  go(r: PageRef): void;
  onRemoved(): void;
  /** decision 0056: the hosts of its linked account, first on the page */
  hosts?: ComponentChildren;
  /** linking it with the same account on another host */
  linkRow?: ComponentChildren;
}) {
  const quota = quotaFor(useQuotas(), p.id, host || undefined);
  const ask = useAsk();
  const env = useSet();
  const [rmErr, setRmErr] = useState<string | null>(null);
  const [removing, setRemoving] = useState(false);
  return (
    <>
      {hosts}
      {p.kind === "endpoint" ? (
        <Group title="API key">
          <KeyRow p={p} run={run} />
        </Group>
      ) : (
        <LoginGroup p={p} run={run} />
      )}
      <ModelsGroup p={p} run={run} refresh={refresh} now={now} clockKnown={clockKnown} />
      <ProjectsSummaryGroup p={p} groups={groups} projects={projects} run={run} go={go} />
      <McpGroup p={p} run={run} now={now} />
      <Group title="Quota" class="usage">
        <Row title={quota ? <QuotaLine q={quota} name={p.name} bare /> : "No reading yet"} desc={usageLine(p)} />
      </Group>
      {linkRow}
      <Group danger title="Remove">
        <Row
          title="Remove provider"
          desc={removeLine(p.threads)}
          error={rmErr}
          end={
            <Button
              variant="danger"
              class="btn danger"
              disabled={p.threads > 0 || removing || env.readOnly}
              onClick={async () => {
                if (!(await ask(removeProviderAsk(p)))) return;
                setRemoving(true);
                setRmErr(null);
                try {
                  const e = await run("provider.delete", { id: p.id });
                  setRmErr(e);
                  if (!e) onRemoved();
                } finally {
                  setRemoving(false);
                }
              }}
            >
              {removing ? "Removing…" : "Remove…"}
            </Button>
          }
        />
      </Group>
    </>
  );
}

// Decision 0049 (Pillar 5.1): single authoritative home for provider-to-project/group policy is Projects & Groups.
// ProviderPage shows a read-only summary + links to Projects/Groups rather than duplicating mutable switch matrices.
function ProjectsSummaryGroup({
  p,
  groups,
  projects,
  run,
  go,
}: {
  p: ProviderDTO;
  groups: { id: string; name: string; count: number; usesProvider?: boolean }[];
  projects: { id: string; name: string; usesProvider?: boolean }[];
  run: Run;
  go(r: PageRef): void;
}) {
  const env = useSet();
  const [clearing, setClearing] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const limitGroups = p.groups ?? [];
  const limitProjects = p.projects ?? [];
  const limited = limitGroups.length > 0 || limitProjects.length > 0;
  const linkedGroups = groups.filter((g) => g.usesProvider || limitGroups.includes(g.id));
  const linkedProjects = projects.filter((x) => x.usesProvider || limitProjects.includes(x.id));
  const goneGroups = limitGroups.filter((id) => !groups.some((x) => x.id === id));
  const goneProjects = limitProjects.filter((id) => !projects.some((x) => x.id === id));
  const scopeText = limited
    ? `Limited on this provider to ${[...linkedGroups.map((g) => g.name), ...goneGroups, ...linkedProjects.map((x) => x.name), ...goneProjects].join(", ")}.`
    : "Available to all projects and groups on this host unless restricted in their policy.";

  const clearLimit = async () => {
    setClearing(true);
    setErr(null);
    try {
      setErr(await run("provider.update", { id: p.id, groups: [], projects: [] }));
    } finally {
      setClearing(false);
    }
  };

  return (
    <Group
      title="Projects & Groups"
      label="Projects & Groups"
      foot="Provider policies (primary, fallback, and strict rules) are managed per group or project under Projects."
    >
      <Row
        title="Availability"
        desc={scopeText}
        error={err}
        end={
          limited ? (
            <Button size="sm" class="btn sm" disabled={env.readOnly || clearing} onClick={() => void clearLimit()}>
              {clearing ? "Clearing…" : "Allow all"}
            </Button>
          ) : undefined
        }
      />
      {linkedGroups.map((g) => (
        <Row
          key={`g:${g.id}`}
          onClick={() => go({ page: "projects", sub: `group/${g.id}` })}
          title={g.name}
          desc={[g.count ? groupMembersWord(g.count) : "Group", limitGroups.includes(g.id) ? "provider limit" : "in group policy"].join(" · ")}
          end={<span class="chev"><Chevron /></span>}
        />
      ))}
      {linkedProjects.map((x) => (
        <Row
          key={`p:${x.id}`}
          onClick={() => go({ page: "projects", sub: x.id, focus: "agents" })}
          title={x.name}
          desc={limitProjects.includes(x.id) ? "Project · provider limit" : "Project · in provider policy"}
          end={<span class="chev"><Chevron /></span>}
        />
      ))}
      <Row
        onClick={() => go({ page: "projects" })}
        title="Manage provider policies in Projects"
        desc="Edit primary, fallback, and strict provider rules on each project's Agents & Policy tab or on a group."
        end={<span class="chev"><Chevron /></span>}
      />
    </Group>
  );
}
