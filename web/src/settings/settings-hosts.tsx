// The Hosts settings pages (split from settings-ui.tsx). Decision 0049 (Pillar 5.1): Hosts list + `hosts/add`
// sub-page, and each host opens a 4-tab detail view (Overview & Setup, Updates & Automation, Load & Diagnostics, About).

import { FreezeGroup, HostDiagnostics, HostLoadSection, HostUpdates, hasLoad, useHostLoad } from "./settings-host-groups.tsx";
import type { PageUi, SettingsProps } from "./settings-types.ts";
import { type SetupReport } from "../features/hosts/setup.ts";
import type { Data } from "./settings-load.ts";
import type { StallInfo } from "../features/thread/stall.ts";
import { readOnlyNote, type SettingsHost } from "../features/hosts/host-settings.ts";
import { HostMark, useHostMarks } from "../features/hosts/host-mark-ui.tsx";
import { HOST_ICON_NAMES, hostGlyph, ownerIcon } from "../features/hosts/host-mark.ts";
import { HOST_GLYPHS } from "../ui/lucide.ts";
import { PALETTE_NAMES } from "../features/projects/projects.ts";
import { useEffect, useRef, useState } from "preact/hooks";
import { type ComponentChildren } from "preact";
import { hostLine, linkLine, hostState, hostRoute, shortID, updateAction, updateTrouble, updateWords, type HostInfo } from "../features/hosts/hosts.ts";
import { setupLine } from "../features/projects/projects.ts";
import { SetBy } from "../features/projects/project-ui.tsx";
import { HOST_TABS, hostTabForFocus, providersSummary, type HostTab, type PageRef } from "./settings-nav.ts";
import { ConfirmButton, Empty, Group, Row, SaveField, SetContext, Switch, useSet } from "./settings-rows.tsx";
import { Grip, MoveControls, ReorderButton, useReorder } from "../features/inbox/reorder-ui.tsx";
import { useAsk } from "../ui/confirm-ui.tsx";
import { removeHostAsk } from "./settings-asks.ts";
import { useLoadRead } from "../features/hosts/load-ui.tsx";
import { SetupPage } from "../features/hosts/setup-ui.tsx";
import { Button, CopyButton, Tabs } from "../ui/index.ts";
import { useFront } from "../app/front.ts";
import { Chevron } from "../ui/Glyphs.tsx";

// ---- Hosts (V0.125, decision 0026 slice 1, Decision 0049 Pillar 5.1) ----

/** One host in Settings → Hosts, the same row on desktop and phone: state mark, name, one line of state, and an amber
 *  chip whenever this host contributes to the Hosts attention badge (changed ID, update trouble, or required setup checks). */
function HostRow({
  h,
  now,
  go,
  still,
  view,
  setupNeeds = 0,
}: {
  h: HostInfo;
  now: number;
  go(r: PageRef): void;
  still?: boolean;
  view?: { bad?: { commit: string; why: string } } | null;
  setupNeeds?: number;
}) {
  const env = useSet();
  const line = hostLine(h, now, env.readOnly);
  const link = linkLine(h.link, now);
  const trouble = updateTrouble(h, view);
  const setupCounted = !env.readOnly && h.online && !!h.id && setupNeeds > 0;
  const counted = !env.readOnly && (!!h.idWas || (h.online && !!h.id && !!trouble) || setupCounted);
  const word = h.idWas
    ? "Needs you"
    : !h.id
      ? "Update needed"
      : trouble
        ? h.online
          ? trouble.chip
          : `${trouble.chip} · offline`
        : setupCounted
          ? `${setupNeeds} setup`
          : "";
  if (still) return <Row class="host" lead={<HostMark name={h.name} size={24} />} title={h.name} mono data={{ host: h.name, sub: h.name, ...(h.id ? { id: h.id } : {}) }} />;
  return (
    <Row
      class={counted ? "host bad" : "host"}
      onClick={() => go({ page: "hosts", sub: h.name })}
      lead={<HostMark name={h.name} size={24} />}
      title={h.name}
      mono
      desc={h.idWas ? (counted ? undefined : line) : link ? <>{line}<span class="hlink">{link}</span></> : line}
      error={h.idWas && counted ? line : null}
      data={{ host: h.name, sub: h.name, ...(h.id ? { id: h.id } : {}) }}
      end={
        <>
          {word && <span class={counted ? "pst needs-login" : "pst"}>{word}</span>}
          <span class="chev"><Chevron /></span>
        </>
      }
    />
  );
}

/** The Hosts list page: every host in the owner's order (V0.132). Adding/pairing a host lives on `hosts/add`. */
export function HostsPage({
  rows,
  now,
  go,
  ui,
  run,
  viewOf,
  setupNeedsOf,
}: {
  rows: HostInfo[];
  now: number;
  go(r: PageRef): void;
  ui: PageUi;
  run(names: string[]): Promise<string | null>;
  viewOf(h: HostInfo): { bad?: { commit: string; why: string } } | null;
  setupNeedsOf?(h: HostInfo): number;
}) {
  const env = useSet();
  const { phone } = useFront();
  const ro = useReorder(
    rows.map((h) => h.name),
    async (next) => {
      const e = await run(next);
      if (!e) env.saved();
      return e;
    },
  );
  const shown = ro.sort(rows, (h) => h.name);
  const can = rows.length > 1 && !env.readOnly;
  const mode = phone && ui.reordering && can;
  return (
    <Group
      label="Hosts"
      foot={rows.length > 1 ? "The first host is the default for New project, New thread and the folder picker." : "This is your only host."}
      how={rows.length > 1 ? "The order is kept on your hosts, so every device shows it." : undefined}
    >
      {ro.err && (
        <div class="seterr" role="alert">
          {ro.err}
        </div>
      )}
      {shown.map((h, i) => {
        const r = ro.row(i);
        const sn = setupNeedsOf ? setupNeedsOf(h) : 0;
        if (mode)
          return (
            <div key={h.name} class={`hreo mvrow ${r.class}`} ref={r.ref} data-sub={h.name}>
              <HostRow h={h} now={now} go={go} still />
              <MoveControls ro={ro} i={i} name={h.name} />
            </div>
          );
        if (!can || phone) return <HostRow key={h.name} h={h} now={now} go={go} view={viewOf(h)} setupNeeds={sn} />;
        return (
          <div key={h.name} class={`hreo g ${r.class}`} ref={r.ref}>
            <Grip {...ro.grip(i, h.name)} />
            <HostRow h={h} now={now} go={go} view={viewOf(h)} setupNeeds={sn} />
          </div>
        );
      })}
    </Group>
  );
}

/** The phone's Reorder and Done for the Hosts page. */
export function HostsReorderButton({ ui, n }: { ui: PageUi; n: number }) {
  const env = useSet();
  const { phone } = useFront();
  if (!phone || n < 2 || env.readOnly) return null;
  return <ReorderButton on={ui.reordering} set={ui.setReordering} />;
}

/** Decision 0049 (Pillar 5.1): navigates to the dedicated `hosts/add` sub-page (replaces scroll-to-PeersPanel). */
export function AddHostButton({ onAdd }: { onAdd(): void }) {
  return (
    <Button class="btn addh" data-sub="add" onClick={onAdd}>
      Add a host
    </Button>
  );
}

/** The status pill at the end of a host's title (desktop) or first on its page (phone). */
export function HostPill({ h }: { h: HostInfo }) {
  const env = useSet();
  if (h.idWas) return <span class="pst needs-login">Needs you</span>;
  if (env.readOnly) return <span class="pst">As last read</span>;
  return <span class="pst">{!h.online ? "Offline" : h.id ? "Online" : "Online · update needed"}</span>;
}

/** An install id in full: four groups, the first (the short form) in ink. */
function IdFull({ id, big }: { id: string; big?: boolean }) {
  return (
    <span class={`idf${big ? " big" : ""}`} aria-label={`id ${id}`}>
      {id.split("-").map((g, i) => (
        <span key={i} class={i ? undefined : "s"}>
          {g}
        </span>
      ))}
    </span>
  );
}

/** Copy writes the id with its dashes; "Copied" for 2 s. Not rendered where the browser has no clipboard API. */
function CopyId({ id }: { id: string }) {
  if (typeof navigator === "undefined" || !navigator.clipboard?.writeText) return null;
  return <CopyButton text={id} ariaLabel={`Copy the id ${id}`} size="sm" resetMs={2000} class="btn" />;
}

/** A row whose text is a label, an id in full and a line under it (the id rows of a host's page). */
function IdRow({ title, id, desc, end, bad }: { title: string; id: string; desc: ComponentChildren; end?: ComponentChildren; bad?: boolean }) {
  return (
    <div class={`sr idr${bad ? " bad" : ""}`}>
      <span class="sr-b">
        <span class="sr-t">{title}</span>
        <IdFull id={id} big />
        <span class="sr-d">{desc}</span>
      </span>
      {end && <span class="sr-e">{end}</span>}
    </div>
  );
}

const sentence = (s: string) => {
  const t = s.trim();
  if (!t) return "";
  return `${t[0].toUpperCase()}${t.slice(1)}${/[.!?]$/.test(t) ? "" : "."}`;
};

const GLYPH_WORDS: Record<string, string> = { laptop: "a laptop (it has a battery)", monitor: "a desktop", server: "a server" };

/** V0.171: the host's mark (icon, colour, automatic fill-in) on the About tab. */
function HostMarkGroup({ h, api, part }: { h: HostInfo; api: SettingsProps["api"]; part: string }) {
  const env = useSet();
  const marks = useHostMarks();
  const [err, setErr] = useState<string | null>(null);
  const [setupErr, setSetupErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const edited = useRef(false);
  if (!h.id)
    return (
      <Group title="Mark">
        <Row title={<HostMark name={h.name} size={32} />} desc="Automatic. This host runs an older version of Fyr and has no ID, so its mark cannot be set until its next update." />
      </Group>
    );
  const own = marks[h.id] ?? {};
  const icon = ownerIcon(own.icon);
  const auto = hostGlyph(h.machine);
  const set = async (patch: { icon?: string; color?: string }) => {
    edited.current = true;
    const next = { icon: own.icon ?? "", color: own.color ?? "", ...patch };
    setBusy(true);
    const r = await api.frontCommand("front.hostMark", { id: h.id, ...next });
    setBusy(false);
    if (r.ok) {
      setErr(null);
      env.saved();
    } else setErr(r.error || "The mark could not be saved.");
  };
  const off = env.readOnly || busy;
  const iconBy = !!own.icon && own.by?.icon === "agent";
  const colorBy = !!own.color && own.by?.color === "agent";
  const setter = (own.icon && !iconBy) || (own.color && !colorBy) ? "you" : "an agent";
  const setup0 = setupLine({ setup: own.setup });
  const setup = async () => {
    setBusy(true);
    const r = await api.command(h.id!, "host.setupRun");
    setBusy(false);
    setSetupErr(r.ok ? null : (r.error ?? "Could not start automatic fill-in."));
  };
  const isSet = !!own.icon || !!own.color;
  return (
    <Group
      title="Mark"
      label="Mark"
      class="hmarkg"
      fold={{
        id: `${part}:mark`,
        open: !isSet || edited.current,
        summary: (
          <span class="hmsum">
            <HostMark name={h.name} size={16} /> {isSet ? `Set by ${setter}` : "Automatic"}
          </span>
        ),
      }}
      foot="Kept on every host by its id, so every device shows it."
    >
      <Row
        class="hmprev"
        title={<HostMark name={h.name} size={32} />}
        desc={!own.icon && !own.color ? `Automatic: ${GLYPH_WORDS[auto]}, a colour from its id.` : `Set by ${setter}.${!own.icon ? ` The icon is automatic: ${GLYPH_WORDS[auto]}.` : ""}${!own.color ? " The colour is automatic." : ""}`}
        error={err}
      />
      <div class="sr col hmicon">
        <span class="sr-t">Icon{iconBy && <SetBy of="host" />}</span>
        <div class="igrid" role="radiogroup" aria-label="Icon">
          <button type="button" class={`ig auto${!icon ? " on" : ""}`} role="radio" aria-checked={!icon} title="Automatic" aria-label="Automatic" disabled={off} onClick={() => icon && void set({ icon: "" })}>
            Auto
          </button>
          {HOST_ICON_NAMES.map((nm) => {
            const on = !!icon && "glyph" in icon && icon.glyph === nm;
            return (
              <button type="button" class={`ig${on ? " on" : ""}`} role="radio" aria-checked={on} title={nm} aria-label={nm} disabled={off} onClick={() => !on && void set({ icon: nm })}>
                <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" dangerouslySetInnerHTML={{ __html: HOST_GLYPHS[nm] }} />
              </button>
            );
          })}
        </div>
        <span class="pemoji">
          <SaveField
            value={icon && "emoji" in icon ? icon.emoji : ""}
            label="Emoji"
            placeholder="Or an emoji"
            onError={setErr}
            check={(v) => (v.trim() && !ownerIcon(v.trim()) ? "One emoji" : null)}
            onSave={async (v) => {
              const i = ownerIcon(v.trim());
              await set({ icon: i && "emoji" in i ? i.emoji : "" });
              return null;
            }}
          />
        </span>
      </div>
      <Row
        title={<>Colour{colorBy && <SetBy of="host" />}</>}
        stack
        end={
          <div class="swatches" role="radiogroup" aria-label="Colour">
            <button type="button" class={`sw auto${!own.color ? " on" : ""}`} role="radio" aria-checked={!own.color} aria-label="Automatic" title="Automatic" disabled={off} onClick={() => own.color && void set({ color: "" })}>
              A
            </button>
            {PALETTE_NAMES.map((c) => (
              <button type="button" class={`sw${c === own.color ? " on" : ""}`} role="radio" aria-checked={c === own.color} aria-label={c} title={c} style={{ "--pc": `var(--p-${c})` }} disabled={off} onClick={() => c !== own.color && void set({ color: c })} />
            ))}
          </div>
        }
      />
      <Row
        title="Fill in automatically"
        class="psetup"
        desc={!setupErr && !setup0?.error ? <>An agent on this host looks at it and fills in what you have not set.{!h.online ? " Needs the host online." : setup0 ? ` ${setup0.text}` : ""}</> : undefined}
        error={setupErr ?? (setup0?.error ? setup0.text : null)}
        end={
          <Button class="btn" disabled={off || !h.online} onClick={() => void setup()}>
            {own.setup ? "Run again" : "Run"}
          </Button>
        }
      />
    </Group>
  );
}

export interface HostPageProps {
  h: HostInfo;
  api: SettingsProps["api"];
  now: number;
  part: SettingsHost;
  d?: Data;
  hasDeploy: boolean;
  focus?: string;
  go(r: PageRef): void;
  /** Switch host detail tab or land on a section without pushing a new history entry. */
  jump(focus: string): void;
  single: boolean;
  setup: SetupReport | null;
  setupNeeds: number;
  shown?: { on: boolean; locked: boolean; set(on: boolean): void };
  unpair?(): Promise<string | null>;
  onOpenThread?(id: string): void;
  stall?: StallInfo;
}

/** Decision 0049 (Pillar 5.1): 4-tab Host detail view (Overview & Setup, Updates & Automation, Load & Diagnostics, About). */
export function HostPage({ h, api, now, part: sh, d, hasDeploy, focus, go, jump, single, setupNeeds, shown, unpair, onOpenThread, stall }: HostPageProps) {
  const env = useSet();
  const ask = useAsk();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [rmErr, setRmErr] = useState<string | null>(null);

  const tab: HostTab = hostTabForFocus(focus);
  const isSelf = h.link?.via === "pipe";
  const route = hostRoute(h);
  const trust = async () => {
    setBusy(true);
    const r = await api.frontCommand("front.hostId", { host: h.id });
    setBusy(false);
    if (r.ok) {
      setErr(null);
      env.saved();
    } else setErr(r.error || "The ID could not be saved.");
  };
  const state = env.readOnly ? "as last read" : hostState({ ...h, deploy: undefined }, now);
  const part = sh.name;
  const load = useHostLoad(h.name, single);
  const reading = !useLoadRead() && h.online && !!h.id;

  const scrollTo = (id: string) => document.querySelector(`.stp [data-section="${CSS.escape(id)}"]`)?.scrollIntoView({ block: "start" });
  useEffect(() => {
    if (focus === "diagnostics" || focus === "updates") scrollTo(focus);
  }, [focus, h.name]);

  const act = updateAction(h, d?.updates ?? null, now);
  const updateCount = !env.readOnly && h.online && !!h.id && !!act?.chip ? 1 : 0;
  const blocked = d?.sa?.jobs.filter((j) => j.error).length ?? 0;
  const note = readOnlyNote({ ...sh, label: h.name }, d?.readAt ?? null, now);
  const toHost = sh.name ? { host: sh.name } : {};
  const under = !h.online ? (
    <>
      {h.error && <span class="err">{sentence(h.error)} </span>}
      Its threads show as last read and cannot be changed.
    </>
  ) : h.deploy && updateWords(h) ? (
    `Updating Fyr: ${updateWords(h)}`
  ) : undefined;
  const liveVersion = d?.updates?.live || h.update?.running || h.update?.build;

  const tabItems = HOST_TABS.map((t) => ({
    id: t.id,
    label: t.title,
    ...(t.id === "overview" && setupNeeds > 0 && !env.readOnly && h.online && h.id ? { count: setupNeeds } : {}),
    ...(t.id === "updates" && updateCount > 0 ? { count: updateCount } : {}),
  }));

  return (
    <>
      {h.idWas && h.id && (
        <>
          <div class="note bad" role="alert">
            <span>
              <b>Another host answers as {h.name}.</b> That is normal after you reinstalled or replaced {h.name}. It is wrong if you did not.
            </span>
          </div>
          <Group title="Identity" foot={`Fyr still follows ${h.name}; if you do not know this host, take it off your tailnet.`} how="Today Fyr trusts a host through your tailnet login, not its key.">
            <IdRow title="It was" id={h.idWas} desc={`The id Fyr first saw for ${h.name}.`} />
            <IdRow title="It is now" id={h.id} bad desc={`To check, open Fyr on ${h.name}: Settings → Hosts → ${h.name} shows its own id under About.`} end={<CopyId id={h.id} />} />
            <Row
              class="trust"
              acts
              title={`Trust ${shortID(h.id)} as ${h.name}`}
              desc={err ? undefined : `Fyr then remembers this id as ${h.name}'s and warns again only if it changes once more. It cannot be taken back here.`}
              error={err ? `Not trusted: Fyr answered “${err}”. Nothing changed.` : null}
              end={
                <>
                  <span class="pst needs-login">Needs you</span>
                  <ConfirmButton label={`Trust ${shortID(h.id)}`} disabled={env.readOnly || busy} onConfirm={() => void trust()} />
                </>
              }
            />
          </Group>
        </>
      )}
      {note && <div class="note hnote">{note}</div>}
      <Tabs items={tabItems} value={tab} onChange={(next) => jump(next)} label={`Sections of ${h.name}`} class="set-tabs host-tabs" />

      {tab === "overview" && (
        <div class="set-tabpanel" role="tabpanel" data-tab="overview">
          <Group title="Overview" label="Overview">
            <Row class="hstate" title={state[0].toUpperCase() + state.slice(1)} desc={under} />
            <Row
              class="hprov"
              onClick={() => go({ page: "providers", ...toHost })}
              title="Providers"
              desc={sh.noId ? "Cannot be read until it updates" : d ? providersSummary(d.providers, blocked, !!d.provErr) || "Reading…" : "Not read yet"}
              end={<span class="chev"><Chevron /></span>}
            />
            <Row
              onClick={() => go({ page: "devices" })}
              title="Sign-in & paired devices"
              desc="Manage signed-in devices, pending approvals, and pairing QR links."
              end={<span class="chev"><Chevron /></span>}
            />
          </Group>
          {api.setup && (
            sh.noId ? (
              <Group title="Setup checks" label="Setup checks">
                <Empty text="This host runs an older version of Fyr and cannot run live setup checks until it updates." />
              </Group>
            ) : !h.online ? (
              <Group title="Setup checks" label="Setup checks">
                <Empty text={`${h.name} is offline. Live setup checks run once it is back.`} />
              </Group>
            ) : (
              <Group title="Setup checks" label="Setup checks">
                <div class="setup-host-wrap">
                  <SetupPage key={h.id ?? h.name} api={api} host={h.id} hostName={sh.name || undefined} go={go} onOpenThread={onOpenThread} />
                </div>
              </Group>
            )
          )}
        </div>
      )}

      {tab === "updates" && (
        <div class="set-tabpanel" role="tabpanel" data-tab="updates">
          <HostOwn online={h.online}>
            {d && <FreezeGroup d={d} row={h} />}
            <HostUpdates h={h} d={d} hasDeploy={hasDeploy} api={api} now={now} focus={focus} />
          </HostOwn>
          {!d && !h.update && (
            <Group title="Updates & Automation" label="Updates & Automation">
              <Empty text={sh.noId ? "This host runs an older version of Fyr and reports no update settings." : "No update or automation settings reported for this host."} />
            </Group>
          )}
          <Group title="Per project & repo" label="Per project & repo">
            <Row
              class="perproj"
              onClick={() => go({ page: "projects" })}
              title="Auto-merge, Agent says done, Tool approvals"
              desc="Repo-level Auto-merge rules and per-project Without asking settings live in Projects."
              end={<span class="chev"><Chevron /></span>}
            />
          </Group>
        </div>
      )}

      {tab === "load" && (
        <div class="set-tabpanel" role="tabpanel" data-tab="load">
          <HostOwn online={h.online}>
            <HostLoadSection
              h={load}
              reading={reading}
              part={part}
              id={h.id}
              api={api}
              focus={focus}
              jump={() => {
                jump("diagnostics");
                scrollTo("diagnostics");
              }}
            />
            <HostDiagnostics h={load} part={part} d={d} focus={focus} stall={stall} />
          </HostOwn>
          {!hasLoad(load) && !reading && !d?.updates?.github && (
            <Group title="Load & Diagnostics" label="Load & Diagnostics">
              <Empty text="No load or diagnostics data reported for this host yet." />
            </Group>
          )}
        </div>
      )}

      {tab === "about" && (
        <div class="set-tabpanel" role="tabpanel" data-tab="about">
          <HostMarkGroup h={h} api={api} part={part} />
          {shown && (
            <SetContext.Provider value={{ ...env, readOnly: false }}>
              <Group title="Show on this device" label="Show on this device" foot="A host you turn off is hidden on this device only, and keeps running." how="It leaves this device's inbox, filters, Changes, pickers and notifications; your other devices still show it.">
                <Row label title={`Show ${h.name}`} desc={shown.locked ? "The last host this device shows cannot be turned off." : undefined} end={<Switch on={shown.on} label={`Show host ${h.name}`} disabled={shown.locked} onChange={shown.set} />} />
              </Group>
            </SetContext.Provider>
          )}
          {!(h.idWas && h.id) && (
            <Group title="Identity" label="Identity">
              {h.id ? (
                <IdRow title="ID" id={h.id} desc={isSelf ? `The ID of the host this device is connected to. Your other hosts show this ID for ${h.name}.` : "Fyr remembers this ID and tells you when another host answers under this name."} end={<CopyId id={h.id} />} />
              ) : (
                <Row title="ID" desc="None. This host runs an older version of Fyr, which has no key of its own. It shows an ID after its next update." />
              )}
              {!isSelf && <Row title="Trust" desc="Through your tailnet: Fyr follows it because it is a node of your Tailscale login, not because of its key." />}
            </Group>
          )}
          <Group title="Connection & Version" label="Connection & Version">
            <Row class="hstate" title={state[0].toUpperCase() + state.slice(1)} desc={under} />
            {liveVersion && <Row title="Version" desc={<span class="mono">{liveVersion}</span>} />}
            {h.url && (
              <Row
                title="Address"
                desc={
                  <>
                    <span class="mono">{h.url}</span>
                    {route && ` · ${route}`}
                  </>
                }
              />
            )}
            {!isSelf &&
              (h.found ? (
                <Row title="Paired" desc="Fyr follows it over its peer link, as one of your hosts. It leaves this list when it is removed." />
              ) : (
                <Row
                  title="Set in the config"
                  desc={
                    <>
                      It is listed under <span class="mono">hosts</span> in the config file of the host this device is connected to, and stays on this list until it is taken out there.
                    </>
                  }
                />
              ))}
          </Group>
          {unpair && (
            <Group danger title="Remove" label="Remove">
              <Row
                class="hremove"
                title="Remove this host"
                desc="Ends its pairing forever: its link closes, and what it signed counts for nothing."
                error={rmErr}
                end={
                  <Button
                    variant="danger"
                    class="btn danger"
                    disabled={env.readOnly}
                    onClick={async () => {
                      if (!(await ask(removeHostAsk(h.name)))) return;
                      const e = await unpair();
                      setRmErr(e);
                      if (!e) go({ page: "hosts" });
                    }}
                  >
                    Remove…
                  </Button>
                }
              />
            </Group>
          )}
        </div>
      )}
    </>
  );
}

function HostOwn({ online, children }: { online: boolean; children: ComponentChildren }) {
  const env = useSet();
  return <SetContext.Provider value={{ ...env, readOnly: env.readOnly || !online }}>{children}</SetContext.Provider>;
}
