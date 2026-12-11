// SPEC V0.149: the Run card, one component for the desktop and the phone. A run request the agent declared offers
// Run (or Run as root), Copy and Not now; a command found in an agent's prose offers Copy only. The command wraps,
// never scrolls sideways; a Nix store path is shortened in the middle until the owner presses the command.
// The phone differs only in its stylesheet: 44 px targets (touch size).

import { createContext } from "preact";
import { useContext, useState } from "preact/hooks";
import type { Offer, Thread } from "./types.ts";
import { copyToClipboard } from "./copy.ts";
import { cardDomId, cardLook, cardShows, chips, settleChip, copyText, dismissArgs, dockRun, firstCommandLine, foldOutput, pressRunCard, requests, shortStore, stopArgs, waitingRequests } from "./runcard.ts";
import { sameAsRunCard } from "./decision.ts";
import { press } from "./confirm.ts";
import { useAsk } from "./confirm-ui.tsx";
import { Badge, Button, Callout, Card, CardBody, CardFooter, CardHeader, Chip, CodeWell, cx } from "./ui/index.ts";
import { reducedMotion } from "./motion-ui.tsx";

type Run = (action: string, args?: Record<string, unknown>) => unknown;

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
 *  command, since the conversation keeps only an anchor line while the request waits here. */
function DockCommand({ text }: { text: string }) {
  const [full, setFull] = useState(false);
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

function CopyCmd({ text }: { text: string }) {
  const [done, setDone] = useState(false);
  return (
    <Button
      size="sm"
      class="btn sm"
      onClick={async () => {
        if (await copyToClipboard(text)) {
          setDone(true);
          setTimeout(() => setDone(false), 1200);
        }
      }}
    >
      {done ? "Copied" : "Copy"}
    </Button>
  );
}

/** One run request: what runs, where, why, its run's output and the owner's buttons. `docked`: it waits in the dock
 *  (V0.next-step-dock (5)), so the buttons are there and this card points to them: one place to press. */
function RunCard({ o, t, host, onRun, docked }: { o: Offer; t: Pick<Thread, "runs" | "rootPrompt">; host?: string; onRun: Run; docked?: boolean }) {
  const l = cardLook(o, t.runs, { host, rootPrompt: t.rootPrompt });
  const ask = useAsk();
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState<null | "run" | "stop" | "dismiss">(null);
  const out = all ? { text: l.output.replace(/\n$/, ""), hidden: 0 } : foldOutput(l.output);
  const runBusy = async (kind: "run" | "stop" | "dismiss", fn: () => unknown) => {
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
  return (
    <Card as="article" id={cardDomId(o.id)} tone={tone} class={cx("runc", l.state, o.root && "root")} aria-label={`${l.title}: ${l.why}`}>
      <CardHeader raw class="runc-h">
        <span class="runc-t">{l.title}</span>
        <span class="runc-why">{l.why}</span>
      </CardHeader>
      <CardBody class="runc-body">
        <Command text={o.command ?? ""} status={prog} />
        <div class="runc-dir">in {l.folder}</div>
        {l.rootLine && (t.rootPrompt ? <Callout tone="beam" class="runc-root no">{l.rootLine}</Callout> : <div class="runc-root">{l.rootLine}</div>)}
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
      </CardBody>
      <CardFooter class="runc-b">
          {l.state === "running" ? (
            <>
              <Button variant="danger" size="sm" loading={busy === "stop"} disabled={busy !== null} class="btn sm bad" onClick={() => void runBusy("stop", () => onRun("action.stop", stopArgs(o)))}>
                {busy === "stop" ? "Stopping…" : "Stop"}
              </Button>
              <CopyCmd text={copyText(o)} />
            </>
          ) : l.state === "ok" ? (
            <>
              {/* V0.run-card-rerun: a succeeded card moves Run again out of the first slot, quiets it and confirms before re-running. */}
              <CopyCmd text={copyText(o)} />
              <Button size="sm" loading={busy === "dismiss"} disabled={busy !== null} class="btn sm" onClick={() => void runBusy("dismiss", () => onRun("action.dismiss", dismissArgs(o)))}>
                {l.close}
              </Button>
              <Button variant="ghost" size="sm" loading={busy === "run"} class="btn sm used" disabled={!!l.runOff || busy !== null} title={l.runOff ?? "Already succeeded; confirms before running again"} onClick={onPress}>
                {l.run}
              </Button>
            </>
          ) : (
            <>
              <Button variant={l.state === "fresh" ? "primary" : "default"} size="sm" loading={busy === "run"} class={cx("btn sm", l.state === "fresh" && "p")} disabled={!!l.runOff || busy !== null} title={l.runOff ?? undefined} onClick={onPress}>
                {l.run}
              </Button>
              <CopyCmd text={copyText(o)} />
              <Button size="sm" loading={busy === "dismiss"} disabled={busy !== null} class="btn sm" onClick={() => void runBusy("dismiss", () => onRun("action.dismiss", dismissArgs(o)))}>
                {l.close}
              </Button>
            </>
          )}
      </CardFooter>
    </Card>
  );
}

/** V0.next-step-dock (3), (4): a run request in the dock above the composer, short: why, the command's first line, the
 *  host, and Run, Copy and Not now (V0.one-decision: a press on the command shows all of it). Run scrolls to the full
 *  card, which streams the output.
 *  Desktop and phone share it; the phone's buttons are 44 px (ui-touch / phone.css, touch size). */
export function DockRun({ o, t, host, more, onRun, onShow, chip }: { o: Offer; t: Pick<Thread, "runs" | "rootPrompt">; host?: string; more: number; onRun: Run; onShow(id: string): void; chip?: boolean }) {
  const l = cardLook(o, t.runs, { host, rootPrompt: t.rootPrompt });
  const ask = useAsk();
  const [busy, setBusy] = useState<null | "run" | "dismiss">(null);
  return (
    <Card as="section" tone="beam" elevation="float" class={cx("ask dockrun", chip && "chiprun", o.root && "root")} aria-label={`${l.title}: ${l.why}`}>
      <CardHeader raw class="ah">
        <b>{l.title}</b>
        <span class="ell">{l.folder}</span>
        {more > 0 && (
          <Badge tone="beam" variant="soft" class="ml">
            +{more} more
          </Badge>
        )}
      </CardHeader>
      <CardBody class="ab">
        <div class="q">{l.why}</div>
        {/* V0.next-step-chips (4): an opened chip shows the whole command, since no card stands in the conversation yet */}
        {chip ? <Command text={o.command ?? ""} /> : <DockCommand text={o.command ?? ""} />}
        {l.rootLine && (t.rootPrompt ? <Callout tone="beam" class="runc-root no">{l.rootLine}</Callout> : <div class="runc-root">{l.rootLine}</div>)}
        <div class="runc-b">
          <Button
            variant="primary"
            size="sm"
            loading={busy === "run"}
            class="btn sm p"
            disabled={!!l.runOff || busy !== null}
            title={l.runOff ?? undefined}
            onClick={() => {
              if (busy !== null) return;
              setBusy("run");
              void pressRunCard(o, l.state, { host }, ask, onRun)
                .then((sent) => sent && onShow(o.id))
                .finally(() => setBusy(null));
            }}
          >
            {l.run}
          </Button>
          <CopyCmd text={copyText(o)} />
          <Button
            size="sm"
            loading={busy === "dismiss"}
            disabled={busy !== null}
            class="btn sm"
            onClick={() => {
              if (busy !== null) return;
              setBusy("dismiss");
              void Promise.resolve(onRun("action.dismiss", dismissArgs(o))).finally(() => setBusy(null));
            }}
          >
            {l.close}
          </Button>
        </div>
      </CardBody>
    </Card>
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
        const dock = document.querySelector<HTMLElement>(".dockrun:not(.chiprun)");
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
    <Card as="article" tone="neutral" elevation="flat" class="runc prose" aria-label="A command in the agent's message">
      <CardHeader raw class="runc-h">
        <span class="runc-t">Command</span>
        <span class="runc-why">Copy only: the agent wrote it in its message instead of sending a Run card.</span>
      </CardHeader>
      <CardBody class="runc-body">
        <Command text={text} />
      </CardBody>
      <CardFooter class="runc-b">
        <CopyCmd text={text} />
      </CardFooter>
    </Card>
  );
}

function FoldedCommand({ text }: { text: string }) {
  return (
    <details class="runc-fold">
      <summary>
        <span class="runc-t">Command</span>
        <span class="runc-why">The same as the Run card below</span>
      </summary>
      <Command text={text} />
    </details>
  );
}

/** V0.next-step-chips (2), (4): the optional next steps, as chips under the agent's newest message. A prompt chip sends
 *  its prompt (a script from before this version asks first, as its button did); a run chip opens a short Run card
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
            <span class={`chev${open === o.id ? " open" : ""}`} aria-hidden="true">▸</span>{" "}
            {o.why ?? o.label}
          </Chip>
        ))}
      </div>
      {opened && <DockRun chip o={opened} t={c.t} host={c.t.host || undefined} more={0} onRun={c.onRun} onShow={(id) => showCard(id, "conv", () => {})} />}
    </div>
  );
}
