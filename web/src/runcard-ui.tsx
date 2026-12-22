// SPEC V0.149, Decision 0049 Pillar 4: the Run card surfaces built on one composable ActionCard (kind="command")
// and ActionRow for both desktop and phone: inline RunCard, docked DockRun, NextSteps compact run card, and ProseCommand.
// The phone differs only in its stylesheet (44 px targets, touch size) and collapsible dock header.

import { createContext } from "preact";
import { useContext, useState } from "preact/hooks";
import type { Offer } from "./types/change.ts";
import type { Thread } from "./types/thread.ts";
import { cardDomId, cardLook, cardShows, chips, settleChip, copyText, dismissArgs, dockRun, firstCommandLine, foldOutput, pressRootPasskey, pressRunCard, requests, shortStore, stopArgs, waitingRequests, type CardState } from "./runcard.ts";
import { approveRoot, inDesktopApp, passkeysWork } from "./unlock.ts";
import { hostPath } from "./urls.ts";
import { bare } from "./hostid.ts";
import { sameAsRunCard } from "./decision.ts";
import { RoundPlaceContext } from "./decision-ui.tsx";
import { press } from "./confirm.ts";
import { useAsk } from "./confirm-ui.tsx";
import { ActionCard, ActionRow, Badge, Button, Callout, Chip, CodeWell, Disclosure, cx, type ActionButtonKind, type ActionItem } from "./ui/index.ts";
import { reducedMotion } from "./motion-ui.tsx";
import { ThreadText } from "./thread-links-ui.tsx";
import { useFront } from "./front.ts";
import { Chevron } from "./ui/Glyphs.tsx";

type Run = (action: string, args?: Record<string, unknown>) => unknown;

/** V0.root-run: this device's Run as root keys at this address (the front's lock `rootKeys`). AppProviders gives it to
 *  both fronts, so a root card offers its passkey on the desktop and the phone alike. */
export const RootKeysContext = createContext<readonly string[]>([]);

type CardThread = Pick<Thread, "runs" | "rootPrompt" | "hostId" | "id" | "rid">;

/** V0.root-run (decision 0051 4): a root card's passkey, when this device has a Run as root key and the browser can
 *  use it (not the desktop app's window, whose passkeys are not the browser's). The passkey sheet opens only from the
 *  owner's press on the button; nothing here opens by itself. `error` is what the last press could not do. */
function useRootPasskey(o: Offer, t: CardThread, host: string | undefined, onRun: Run) {
  const mine = useContext(RootKeysContext);
  const ask = useAsk();
  const [error, setError] = useState("");
  const hostId = t.hostId;
  const works = !!o.root && !!hostId && passkeysWork() && !inDesktopApp();
  const can = works && mine.length > 0;
  const hint = works && mine.length === 0;
  const press = async (state: CardState): Promise<boolean> => {
    if (!hostId) return false;
    setError("");
    const begin = hostPath(hostId, `/threads/${encodeURIComponent(t.rid ?? bare(hostId, t.id))}/root/begin`);
    const r = await pressRootPasskey(o, state, { host }, ask, (pr) => approveRoot(begin, pr, mine), onRun);
    setError(r.error);
    return r.sent;
  };
  return { can, hint, error, press };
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
  if (full)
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
  const l = cardLook(o, t.runs, { host, rootPrompt: t.rootPrompt, passkey: pk.can, passkeyHint: pk.hint });
  const ask = useAsk();
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState<null | "run" | "stop" | "dismiss" | "passkey">(null);
  const out = all ? { text: l.output.replace(/\n$/, ""), hidden: 0 } : foldOutput(l.output);
  const runBusy = async (kind: "run" | "stop" | "dismiss" | "passkey", fn: () => unknown) => {
    if (busy !== null) return;
    setBusy(kind);
    try {
      await Promise.resolve(fn());
    } finally {
      setBusy(null);
    }
  };
  const onPress = () => void runBusy("run", () => pressRunCard(o, l.state, { host }, ask, onRun));
  const tone = l.state === "ok" ? "ok" : l.state === "failed" ? "err" : l.state === "running" ? "info" : "beam";
  const prog = l.state === "fresh" ? "idle" : l.state;
  // V0.one-decision: while the card waits in the dock, the conversation holds one line that points at it, not a second
  // copy of the command; the full card (with its output) stands here once the owner runs it.
  if (docked) return <RunAnchor id={o.id} title={l.title} why={l.why} />;

  const copyItem: ActionItem = { id: "copy", kind: "copy", text: copyText(o) };
  // V0.root-run: the passkey goes first on a fresh card (the device that has one is away from the host's screen); Run as
  // root stays beside it, unchanged.
  const passkeyItem = (kind: ActionButtonKind, cls?: string): ActionItem[] =>
    l.passkey
      ? [
          {
            id: "passkey",
            kind,
            label: busy === "passkey" ? "Approving…" : l.passkey,
            loading: busy === "passkey",
            ...(cls ? { class: cls } : {}),
            title: "This device's passkey approves exactly this script; the host's root helper checks it and runs it once",
            onClick: () => void runBusy("passkey", () => pk.press(l.state)),
          },
        ]
      : [];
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
            {
              id: "run",
              kind: "ghost",
              label: l.run,
              loading: busy === "run",
              disabled: !!l.runOff,
              class: "used",
              title: l.runOff ?? "Already succeeded; confirms before running again",
              onClick: onPress,
            },
            ...passkeyItem("ghost", "used"),
          ]
        : [
            ...passkeyItem(l.state === "fresh" ? "primary" : "secondary"),
            {
              id: "run",
              kind: l.state === "fresh" && !l.passkey ? "primary" : "secondary",
              label: l.run,
              loading: busy === "run",
              disabled: !!l.runOff,
              title: l.runOff ?? undefined,
              onClick: onPress,
            },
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
      footer={<ActionRow inline phone={false} actions={actions} busy={busy !== null} />}
    >
      <Command text={o.command ?? ""} status={prog} />
      <div class="runc-dir">in {l.folder}</div>
      {l.rootLine && (t.rootPrompt ? <Callout tone="beam" class="runc-root no">{l.rootLine}</Callout> : <div class="runc-root">{l.rootLine}</div>)}
      {pk.error && <Callout tone="err" class="runc-root">{pk.error}</Callout>}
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
      {l.result && (
        <Badge tone={l.state === "ok" ? "ok" : l.state === "failed" ? "err" : "neutral"} class={cx("runc-res", l.state)}>
          {l.result}
        </Badge>
      )}
    </ActionCard>
  );
}

/** Shared action list for a waiting command card (DockRun and NextSteps CompactRunCard). */
function useRunCardActions(o: Offer, t: CardThread, host: string | undefined, onRun: Run, onShow: (id: string) => void) {
  const pk = useRootPasskey(o, t, host, onRun);
  const l = cardLook(o, t.runs, { host, rootPrompt: t.rootPrompt, passkey: pk.can, passkeyHint: pk.hint });
  const ask = useAsk();
  const [busy, setBusy] = useState<null | "run" | "dismiss" | "passkey">(null);
  const inRound = !!useContext(RoundPlaceContext); // V0.round: its digits, and a close that is not the round's Not now
  const actions: ActionItem[] = [
    ...(l.passkey
      ? [
          {
            id: "passkey",
            kind: "primary",
            label: busy === "passkey" ? "Approving…" : l.passkey,
            loading: busy === "passkey",
            title: "This device's passkey approves exactly this script; the host's root helper checks it and runs it once",
            onClick: () => {
              if (busy !== null) return;
              setBusy("passkey");
              void pk
                .press(l.state)
                .then((sent) => sent && onShow(o.id))
                .finally(() => setBusy(null));
            },
          } satisfies ActionItem,
        ]
      : []),
    {
      id: "run",
      kind: l.passkey ? "secondary" : "primary",
      label: l.run,
      loading: busy === "run",
      disabled: !!l.runOff,
      title: l.runOff ?? undefined,
      ...(inRound ? { kbd: "1", dataKey: "1" } : {}),
      onClick: () => {
        if (busy !== null) return;
        setBusy("run");
        void pressRunCard(o, l.state, { host }, ask, onRun)
          .then((sent) => sent && onShow(o.id))
          .finally(() => setBusy(null));
      },
    },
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
  return { l, busy, actions, error: pk.error };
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
  const { l, busy, actions, error } = useRunCardActions(o, t, host, onRun, onShow);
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
      {l.rootLine && (t.rootPrompt ? <Callout tone="beam" class="runc-root no">{l.rootLine}</Callout> : <div class="runc-root">{l.rootLine}</div>)}
      {error && <Callout tone="err" class="runc-root">{error}</Callout>}
      <ActionRow actions={actions} busy={busy !== null} rowClass="runc-b" />
    </ActionCard>
  );
}

/** Decision 0049 Pillar 4: compact inline ActionCard expanded from an optional run chip in NextSteps
 *  (replaces reusing DockRun outside the dock). Shows the full command since no conversation card stands yet. */
function CompactRunCard({ o, t, host, onRun, onShow }: { o: Offer; t: CardThread; host?: string; onRun: Run; onShow(id: string): void }) {
  const { l, busy, actions, error } = useRunCardActions(o, t, host, onRun, onShow);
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
      {l.rootLine && (t.rootPrompt ? <Callout tone="beam" class="runc-root no">{l.rootLine}</Callout> : <div class="runc-root">{l.rootLine}</div>)}
      {error && <Callout tone="err" class="runc-root">{error}</Callout>}
      <ActionRow phone={false} actions={actions} busy={busy !== null} rowClass="runc-b" />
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
