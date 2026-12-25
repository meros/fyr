// SPEC V0.149, Decision 0049 Pillar 4: the Run card surfaces built on one composable ActionCard (kind="command")
// and ActionRow for both desktop and phone: inline RunCard, docked DockRun, NextSteps compact run card, and ProseCommand.
// The phone differs only in its stylesheet (44 px targets, touch size) and collapsible dock header.

import { createContext } from "preact";
import { useContext, useState } from "preact/hooks";
import type { Offer } from "../../state/types/change.ts";
import type { Thread } from "../../state/types/thread.ts";
import { cardDomId, cardLook, cardShows, chips, settleChip, copyText, dismissArgs, dockRun, firstCommandLine, foldOutput, pressRootPasskey, pressRunCard, requests, shortStore, stopArgs, waitingRequests } from "./runcard.ts";
import { approveRoot, inDesktopApp, passkeysWork } from "../hosts/unlock.ts";
import { pageOrigin, readHostRoot, rootWay, useHostRoot, useMyRootKeys } from "../hosts/root-host.ts";
import { RootSetup } from "../hosts/root-setup-ui.tsx";
import { hostPath } from "../../api/urls.ts";
import { bare } from "../../state/hostid.ts";
import { sameAsRunCard } from "./decision.ts";
import { RoundPlaceContext } from "./decision-ui.tsx";
import { press } from "../../ui/confirm.ts";
import { useAsk } from "../../ui/confirm-ui.tsx";
import { ActionCard, ActionRow, Badge, Button, Callout, Chip, CodeWell, Disclosure, cx, type ActionItem } from "../../ui/index.ts";
import { reducedMotion } from "../../ui/motion-ui.tsx";
import { ThreadText } from "./thread-links-ui.tsx";
import { useFront } from "../../app/front.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { Chevron } from "../../ui/Glyphs.tsx";

type Run = (action: string, args?: Record<string, unknown>) => unknown;

type CardThread = Pick<Thread, "runs" | "rootPrompt" | "hostId" | "id" | "rid">;

/** V0.root-run, V0.root-any-host: how this device runs a root card on the card's own host, whichever that is: the host
 *  says which keys may approve there. The passkey sheet and the setup open only from the owner's press; nothing here
 *  opens by itself. `error` is what the last press could not do. */
function useRootPasskey(o: Offer, t: CardThread, host: string | undefined, onRun: Run) {
  const mine = useMyRootKeys();
  const root = useHostRoot(o.root ? t.hostId : undefined);
  const ask = useAsk();
  const [error, setError] = useState("");
  const [setup, setSetup] = useState(false);
  const hostId = t.hostId;
  const works = !!hostId && passkeysWork() && !inDesktopApp();
  const way = o.root ? rootWay(root, { mine, works, origin: pageOrigin() }) : undefined;
  const l = cardLook(o, t.runs, { host, rootPrompt: t.rootPrompt, way, key: works && mine.length > 0 });
  /** The run button: the passkey where it works, else the press that asks for the password there. */
  const press = async (by: "passkey" | "password"): Promise<boolean> => {
    setError("");
    if (by === "password" || !hostId) return pressRunCard(o, l.state, { host }, ask, onRun);
    const begin = hostPath(hostId, `/threads/${encodeURIComponent(t.rid ?? bare(hostId, t.id))}/root/begin`);
    const r = await pressRootPasskey(o, l.state, { host }, ask, (pr) => approveRoot(begin, pr, mine), onRun);
    setError(r.error);
    if (r.error) void readHostRoot(hostId, 0); // the key may have left that host: the card then offers the setup
    return r.sent;
  };
  return { l, error, press, setup, settingUp: setup && l.by !== "passkey", openSetup: () => setSetup(true), closeSetup: () => setSetup(false) };
}

const PASSKEY_TITLE = "This device's passkey approves exactly this script; the host's root helper checks it and runs it once";

/** What stands under a root card's command, on every card: how it is approved, the files to look at, what went wrong and
 *  the setup the owner opened, which stands in the place of the card's buttons until it is done or closed. */
function RootNotes({ t, host, pk }: { t: CardThread; host?: string; pk: ReturnType<typeof useRootPasskey> }) {
  const { l } = pk;
  if (!l.rootLine) return null;
  return (
    <>
      {t.rootPrompt && l.by === "password" ? <Callout tone="beam" class="runc-root no">{l.rootLine}</Callout> : <div class="runc-root">{l.rootLine}</div>}
      {l.risk && <Callout tone="beam" class="runc-root no">{l.risk}</Callout>}
      {pk.error && <Callout tone="err" class="runc-root">{pk.error}</Callout>}
      {pk.setup && t.hostId && <RootSetup hostId={t.hostId} host={host || "the host"} onClose={pk.closeSetup} />}
    </>
  );
}

/** The command: short until pressed; a press (a tap, a click, Enter) shows and keeps the full text. */
function Command({ text, status }: { text: string; status?: "idle" | "running" | "ok" | "failed" }) {
  const short = shortStore(text);
  const [full, setFull] = useState(false);
  const cut = short !== text;
  return (
    <CodeWell
      class={cx("runc-cmd", cut && "cut")}
      tabIndex={cut ? 0 : undefined}
      role={cut ? "button" : undefined}
      aria-expanded={cut ? full : undefined}
      title={cut && !full ? "Show the full command" : undefined}
      onClick={() => cut && setFull(!full)}
      onKeyDown={(e) => {
        if (cut && (e.key === "Enter" || e.key === " ")) {
          e.preventDefault();
          setFull(!full);
        }
      }}
    >
      {full ? text : short}
      {status && status !== "idle" && <span class={cx("ui-code-prog", status)} aria-hidden="true" />}
    </CodeWell>
  );
}

/** V0.one-decision: the dock's command, its first line until pressed; a press (a tap, a click, Enter) shows the whole
 *  command, since the conversation keeps only an anchor line while the request waits here. V0.round: in a round no
 *  conversation stands beside the card, so the command is whole from the start. */
function DockCommand({ text }: { text: string }) {
  const [full, setFull] = useState(!!useContext(RoundPlaceContext));
  const short = shortStore(firstCommandLine(text));
  const more = short !== text;
  if (full || !more)
    return (
      <div class="dock-full">
        <Command text={text} />
      </div>
    );
  return (
    <CodeWell
      class={cx("runc-cmd", more && "cut")}
      tabIndex={more ? 0 : undefined}
      role={more ? "button" : undefined}
      aria-expanded={more ? false : undefined}
      title={more ? "Show the whole command" : undefined}
      onClick={() => more && setFull(true)}
      onKeyDown={(e) => {
        if (more && (e.key === "Enter" || e.key === " ")) {
          e.preventDefault();
          setFull(true);
        }
      }}
    >
      {short}
    </CodeWell>
  );
}

/** One run request in the conversation, built on ActionCard (kind="command") + ActionRow.
 *  `docked`: while it waits in the dock (V0.next-step-dock (5)), the conversation holds an anchor pointing there. */
function RunCard({ o, t, host, onRun, docked }: { o: Offer; t: CardThread; host?: string; onRun: Run; docked?: boolean }) {
  const pk = useRootPasskey(o, t, host, onRun);
  const l = pk.l;
  const [open, setOpen] = useState(l.state !== "ok");
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState<null | "run" | "stop" | "dismiss" | "password">(null);
  const out = all ? { text: l.output.replace(/\n$/, ""), hidden: 0 } : foldOutput(l.output);
  const runBusy = async (kind: "run" | "stop" | "dismiss" | "password", fn: () => unknown) => {
    if (busy !== null) return;
    setBusy(kind);
    try {
      await Promise.resolve(fn());
    } finally {
      setBusy(null);
    }
  };
  const onPress = () => void runBusy("run", () => pk.press(l.by));
  const tone = l.state === "ok" ? "ok" : l.state === "failed" ? "err" : l.state === "running" ? "info" : "beam";
  const prog = l.state === "fresh" ? "idle" : l.state;
  // V0.one-decision: while the card waits in the dock, the conversation holds one line that points at it, not a second
  // copy of the command; the full card (with its output) stands here once the owner runs it.
  if (docked) return <RunAnchor id={o.id} title={l.title} why={l.why} />;
  // V0.owner-words: a command that succeeded is one line with its result; a press opens the card. One that finishes while
  // it is in view stays open, so nothing shrinks under the owner. A failed one stays whole.
  if (l.state === "ok" && !open)
    return (
      <button type="button" id={cardDomId(o.id)} class="runc-anchor done" aria-expanded={false} title="Show the command and its output" onClick={() => setOpen(true)}>
        <StateIcon state="settled" size={14} />
        <span class="ell">{l.why}</span>
        <span class="runc-anchor-go">
          Succeeded{host ? ` on ${host}` : ""} <Chevron />
        </span>
      </button>
    );

  const copyItem: ActionItem = { id: "copy", kind: "copy", text: copyText(o) };
  // V0.root-any-host: one run button, by the passkey where it works; the password is beside it, and Set up passkey
  // where this device has none on that host (in the run button's place when no password prompt can show there).
  const passwordItem: ActionItem[] = l.password
    ? [{ id: "password", kind: "secondary", label: l.password, loading: busy === "password", title: `Asks for your password on ${host || "the host"}'s screen instead`, onClick: () => void runBusy("password", () => pk.press("password")) }]
    : [];
  const setupItem: ActionItem[] = l.setup ? [{ id: "setup", kind: l.run ? "ghost" : "primary", label: "Set up passkey", onClick: pk.openSetup }] : [];
  const actions: ActionItem[] =
    l.state === "running"
      ? [
          {
            id: "stop",
            kind: "danger",
            label: busy === "stop" ? "Stopping…" : "Stop",
            loading: busy === "stop",
            onClick: () => void runBusy("stop", () => onRun("action.stop", stopArgs(o))),
          },
          copyItem,
        ]
      : l.state === "ok"
        ? [
            // V0.run-card-rerun: a succeeded card moves Run again out of the first slot, quiets it and confirms before re-running.
            copyItem,
            {
              id: "dismiss",
              kind: "secondary",
              label: l.close,
              loading: busy === "dismiss",
              onClick: () => void runBusy("dismiss", () => onRun("action.dismiss", dismissArgs(o))),
            },
            ...(l.run
              ? [
                  {
                    id: "run",
                    kind: "ghost",
                    label: busy === "run" && l.by === "passkey" ? "Approving…" : l.run,
                    loading: busy === "run",
                    disabled: !!l.runOff,
                    class: "used",
                    title: l.runOff ?? "Already succeeded; confirms before running again",
                    onClick: onPress,
                  } satisfies ActionItem,
                ]
              : []),
          ]
        : [
            ...(l.run
              ? [
                  {
                    id: "run",
                    kind: l.state === "fresh" ? "primary" : "secondary",
                    label: busy === "run" && l.by === "passkey" ? "Approving…" : l.run,
                    loading: busy === "run",
                    disabled: !!l.runOff,
                    title: l.runOff ?? (l.by === "passkey" ? PASSKEY_TITLE : undefined),
                    onClick: onPress,
                  } satisfies ActionItem,
                ]
              : []),
            ...passwordItem,
            ...setupItem,
            copyItem,
            {
              id: "dismiss",
              kind: "secondary",
              label: l.close,
              loading: busy === "dismiss",
              onClick: () => void runBusy("dismiss", () => onRun("action.dismiss", dismissArgs(o))),
            },
          ];

  return (
    <ActionCard
      phone={false}
      kind="command"
      as="article"
      id={cardDomId(o.id)}
      tone={tone}
      class={cx("runc", l.state, o.root && "root")}
      headerClass="runc-h"
      bodyClass="runc-body"
      footerClass="runc-b"
      aria-label={`${l.title}: ${l.why}`}
      header={
        <>
          <span class="runc-t">{l.title}</span>
          <span class="runc-why">
            <ThreadText text={l.why} host={t.hostId} />
          </span>
        </>
      }
      footer={pk.settingUp ? undefined : <ActionRow inline phone={false} actions={actions} busy={busy !== null} />}
    >
      <Command text={o.command ?? ""} status={prog} />
      <div class="runc-dir">in {l.folder}</div>
      <RootNotes t={t} host={host} pk={pk} />
      {/* V0.owner-words: the result before the output, which can be long */}
      {l.result && (
        <Badge tone={l.state === "ok" ? "ok" : l.state === "failed" ? "err" : "neutral"} class={cx("runc-res", l.state)}>
          {l.result}
        </Badge>
      )}
      {(l.output || l.state === "running") && (
        <div class="runc-o">
          {out.hidden > 0 && (
            <Button variant="ghost" size="xs" class="runc-more" onClick={() => setAll(true)}>
              {out.hidden} earlier {out.hidden === 1 ? "line" : "lines"}
            </Button>
          )}
          <CodeWell class="runc-out" aria-live="polite">
            {out.text || "…"}
          </CodeWell>
        </div>
      )}
    </ActionCard>
  );
}

/** Shared action list for a waiting command card (DockRun and NextSteps CompactRunCard). */
function useRunCardActions(o: Offer, t: CardThread, host: string | undefined, onRun: Run, onShow: (id: string) => void) {
  const pk = useRootPasskey(o, t, host, onRun);
  const l = pk.l;
  const [busy, setBusy] = useState<null | "run" | "dismiss" | "password">(null);
  const run = (kind: "run" | "password", by: "passkey" | "password") => {
    if (busy !== null) return;
    setBusy(kind);
    void pk
      .press(by)
      .then((sent) => sent && onShow(o.id))
      .finally(() => setBusy(null));
  };
  const inRound = !!useContext(RoundPlaceContext); // V0.round: its digits, and a close that is not the round's Not now
  const actions: ActionItem[] = [
    ...(l.run
      ? [
          {
            id: "run",
            kind: "primary",
            label: busy === "run" && l.by === "passkey" ? "Approving…" : l.run,
            loading: busy === "run",
            disabled: !!l.runOff,
            title: l.runOff ?? (l.by === "passkey" ? PASSKEY_TITLE : undefined),
            ...(inRound ? { kbd: "1", dataKey: "1" } : {}),
            onClick: () => run("run", l.by),
          } satisfies ActionItem,
        ]
      : []),
    ...(l.password
      ? [{ id: "password", kind: "secondary", label: l.password, loading: busy === "password", title: `Asks for your password on ${host || "the host"}'s screen instead`, onClick: () => run("password", "password") } satisfies ActionItem]
      : []),
    ...(l.setup ? [{ id: "setup", kind: l.run ? "ghost" : "primary", label: "Set up passkey", onClick: pk.openSetup } satisfies ActionItem] : []),
    { id: "copy", kind: "copy", text: copyText(o) },
    {
      id: "dismiss",
      kind: "secondary",
      label: inRound ? "Don't run" : l.close,
      loading: busy === "dismiss",
      ...(inRound ? { kbd: "2", dataKey: "2" } : {}),
      onClick: () => {
        if (busy !== null) return;
        setBusy("dismiss");
        void Promise.resolve(onRun("action.dismiss", dismissArgs(o))).finally(() => setBusy(null));
      },
    },
  ];
  return { l, busy, actions, pk };
}

/** V0.next-step-dock (3), (4), Decision 0049 Pillar 4: a required run request in the thread dock above the composer,
 *  sharing the docked ActionCard shell with Decisions across Desktop and Phone (collapsible on phone). */
export function DockRun({
  o,
  t,
  host,
  more,
  collapsed,
  onCollapse,
  onRun,
  onShow,
}: {
  o: Offer;
  t: CardThread;
  host?: string;
  more: number;
  collapsed?: boolean;
  onCollapse?: () => void;
  onRun: Run;
  onShow(id: string): void;
}) {
  const { phone } = useFront();
  const { l, busy, actions, pk } = useRunCardActions(o, t, host, onRun, onShow);
  return (
    <ActionCard
      kind="command"
      as="section"
      docked
      collapsed={collapsed}
      onCollapse={onCollapse}
      collapseLabel={collapsed ? "Show the Run card" : "Show the conversation"}
      more={more}
      class={cx("ask dockrun", o.root && "root")}
      headerClass={phone ? "ah m-ah" : "ah"}
      bodyClass="ab"
      aria-label={`${l.title}: ${l.why}`}
      header={
        <>
          <b>{l.title}</b>
          <span class="ell">{l.folder}</span>
        </>
      }
      lead={
        <div class="q">
          <ThreadText text={l.why} host={t.hostId} />
        </div>
      }
    >
      <DockCommand text={o.command ?? ""} />
      <RootNotes t={t} host={host} pk={pk} />
      {!pk.settingUp && <ActionRow actions={actions} busy={busy !== null} rowClass="runc-b" />}
    </ActionCard>
  );
}

/** Decision 0049 Pillar 4: compact inline ActionCard expanded from an optional run chip in NextSteps
 *  (replaces reusing DockRun outside the dock). Shows the full command since no conversation card stands yet. */
function CompactRunCard({ o, t, host, onRun, onShow }: { o: Offer; t: CardThread; host?: string; onRun: Run; onShow(id: string): void }) {
  const { l, busy, actions, pk } = useRunCardActions(o, t, host, onRun, onShow);
  return (
    <ActionCard
      phone={false}
      kind="command"
      as="section"
      tone="beam"
      elevation="raised"
      class={cx("ask chiprun", o.root && "root")}
      headerClass="ah"
      bodyClass="ab"
      aria-label={`${l.title}: ${l.why}`}
      header={
        <>
          <b>{l.title}</b>
          <span class="ell">{l.folder}</span>
        </>
      }
      lead={
        <div class="q">
          <ThreadText text={l.why} host={t.hostId} />
        </div>
      }
    >
      <Command text={o.command ?? ""} />
      <RootNotes t={t} host={host} pk={pk} />
      {!pk.settingUp && <ActionRow phone={false} actions={actions} busy={busy !== null} rowClass="runc-b" />}
    </ActionCard>
  );
}

/** V0.next-step-dock (3): scroll the conversation to a request's full card; on another tab, open the conversation first. */
export function showCard(id: string, tab: string, setTab: (tab: string) => void) {
  // The card may not stand yet (a chip's card shows once its run begins): look again for up to 3 s.
  const go = (tries: number) => {
    const el = document.getElementById(cardDomId(id));
    if (el) el.scrollIntoView({ behavior: reducedMotion() ? "auto" : "smooth", block: "center" });
    else if (tries > 0) setTimeout(() => go(tries - 1), 100);
  };
  if (tab !== "conv") setTab("conv");
  setTimeout(() => go(30), tab === "conv" ? 0 : 50);
}

/** What a card in the conversation needs: the thread and its commands. */
export const RunCards = createContext<{ t: Thread; onRun: Run } | null>(null);

/** V0.run-cards-in-conversation: one request's card, at its place in the conversation; nothing once it is closed. */
export function RunCardAt({ id }: { id: string }) {
  const c = useContext(RunCards);
  const o = c && requests(c.t).find((x) => x.id === id);
  if (!c || !o || !cardShows(o, c.t.runs)) return null;
  return <RunCard o={o} t={c.t} host={c.t.host || undefined} onRun={c.onRun} docked={dockRun(c.t)?.o.id === id} />;
}

/** V0.one-decision: the line a docked request leaves in the conversation. A press moves the focus to the dock's card
 *  (the owner's own press), where its primary takes Enter. */
function RunAnchor({ id, title, why }: { id: string; title: string; why: string }) {
  return (
    <button
      type="button"
      id={cardDomId(id)}
      class="runc-anchor"
      onClick={() => {
        const dock = document.querySelector<HTMLElement>(".dockrun");
        dock?.scrollIntoView({ block: "nearest" });
        dock?.querySelector<HTMLElement>(".runc-b .p")?.focus();
      }}
    >
      <b>{title}</b>
      <span class="ell">{why}</span>
      <span class="runc-anchor-go">Run card below ↓</span>
    </button>
  );
}

/** A command in an agent's message (V0.149 (8)): Copy only, since the agent did not declare it. V0.one-decision: the
 *  same command as a Run card that waits is one folded line, since the card already shows it. */
export function ProseCommand({ text }: { text: string }) {
  const c = useContext(RunCards);
  if (c && sameAsRunCard(text, waitingRequests(c.t))) return <FoldedCommand text={text} />;
  return (
    <ActionCard
      phone={false}
      kind="command"
      as="article"
      tone="neutral"
      elevation="flat"
      class="runc prose"
      headerClass="runc-h"
      bodyClass="runc-body"
      footerClass="runc-b"
      aria-label="A command in the agent's message"
      header={
        <>
          <span class="runc-t">Command</span>
          <span class="runc-why">Copy only: the agent wrote it in its message instead of sending a Run card.</span>
        </>
      }
      footer={<ActionRow inline phone={false} copy={text} />}
    >
      <Command text={text} />
    </ActionCard>
  );
}

function FoldedCommand({ text }: { text: string }) {
  return (
    <Disclosure
      variant="row"
      chevronAt="start"
      class="runc-fold"
      summary={
        <>
          <span class="runc-t">Command</span>
          <span class="runc-why">The same as the Run card below</span>
        </>
      }
    >
      <Command text={text} />
    </Disclosure>
  );
}

/** V0.next-step-chips (2), (4): the optional next steps, as chips under the agent's newest message. A prompt chip sends
 *  its prompt (a script from before this version asks first, as its button did); a run chip opens a compact ActionCard
 *  under the chips, whose Run scrolls to the full card. One component on desktop and phone (44 px on the phone). */
export function NextSteps() {
  const c = useContext(RunCards);
  const ask = useAsk();
  const [open, setOpen] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  if (!c) return null;
  const { prompts, runs } = chips(c.t);
  const done = settleChip(c.t); // V0.settle-request
  if (!prompts.length && !runs.length && !done) return null;
  const opened = runs.find((o) => o.id === open);
  const runChip = (key: string, fn: () => unknown) => {
    if (busy !== null) return;
    setBusy(key);
    void Promise.resolve(fn()).finally(() => setBusy(null));
  };
  return (
    <div class="nsteps" role="group" aria-label="Next steps">
      <div class="ui-offers nsteps-b">
        {done && (
          <Chip
            raw
            variant="soft"
            tone="accent"
            class="nstep settle"
            disabled={busy !== null}
            aria-busy={busy === "settle" || undefined}
            title="The agent says the work is done. Settle takes the thread out of the inbox."
            onClick={() => runChip("settle", () => c.onRun("thread.settle"))}
          >
            <span aria-hidden="true">✓ </span>
            {busy === "settle" ? "Settling…" : done.label}
          </Chip>
        )}
        {prompts.map((o) => (
          <Chip
            key={o.id}
            raw
            variant="outline"
            class="nstep"
            disabled={busy !== null}
            aria-busy={busy === o.id || undefined}
            title={o.prompt ?? o.label}
            onClick={() => runChip(o.id, () => press("thread", o, c.t.cwd, ask, c.onRun as (a: string, args?: Record<string, unknown>) => void))}
          >
            {busy === o.id ? "Sending…" : o.label}
          </Chip>
        ))}
        {runs.map((o) => (
          <Chip
            key={o.id}
            raw
            variant={open === o.id ? "soft" : "outline"}
            tone={open === o.id ? "accent" : "neutral"}
            class={cx("nstep run", open === o.id && "on")}
            aria-expanded={open === o.id}
            title={o.command}
            onClick={() => setOpen(open === o.id ? null : o.id)}
          >
            <span class={`chev${open === o.id ? " open" : ""}`} aria-hidden="true"><Chevron /></span>{" "}
            {o.why ?? o.label}
          </Chip>
        ))}
      </div>
      {opened && <CompactRunCard o={opened} t={c.t} host={c.t.host || undefined} onRun={c.onRun} onShow={(id) => showCard(id, "conv", () => {})} />}
    </div>
  );
}
