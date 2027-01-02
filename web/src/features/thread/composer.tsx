// The thread's composer of both fronts (SPEC V0.18, V0.128; V0.composer-focus-reach (1)): the field, the commands list,
// attachments and Send. `useComposer` is all of it but the markup; `Composer` (desktop) and `PhoneComposer` are two
// thin views over it, and each difference left between them says why next to it.
import { draftNow, useDraft } from "../../state/drafts.ts";
import { ComposerStatusBar } from "./composer-status-ui.tsx";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import type { Thread } from "../../state/types/thread.ts";
import { isAvailable, unavailableReason } from "../../state/store.ts";
import { ChipStrip, ClipPicker, PhonePickers, useAttachments } from "./attach-ui.tsx";
import { sendArgs } from "./attach.ts";
import { STOP_HELD_REASON, createSubmitGuard, phoneShowsStop, stopHold } from "./send-guard.ts";
import { SkillsButton, SlashList, useSlash } from "./slash-ui.tsx";
import { haptic } from "../../app/native.ts";
import { I } from "../../phone/phone-icons.tsx";
import { answerTakesComposer, composerKey, composerPlaceholder, remainingAfterSend } from "./compose.ts";
import { useCommandBusy } from "../../state/commands.ts";
import { mod } from "../../app/modkey.ts";
import { Button, cx } from "../../ui/index.ts";

export interface AnswerField {
  index: number;
  text: string;
  setText(text: string): void;
  /** Enter: take the text as this question's answer, then submit or move on */
  submit(): void;
  /** V0.no-interrupt (1): the owner chose to answer in their own words ("Other…", 0), so the field is the answer's
   *  even over a draft */
  chosen: boolean;
  /** True while the question's answer command is in flight */
  busy?: boolean;
}

/** What a send carries (SPEC V0.18): text and uploaded attachment ids; text may be empty. */
export interface SendArgs {
  text: string;
  attachments?: string[];
  /** V0.37: a press in the live view */
  from?: "view";
}

/** SPEC V0.128: the composer sends an ordinary message on every tab; sent from the View tab, the thread then shows
 *  the Conversation tab, which opens at its end, where the new message is. Desktop and phone. */
export async function sendFrom(tab: string, args: SendArgs, send: (a: SendArgs) => Promise<boolean>, setTab: (tab: string) => void): Promise<boolean> {
  const ok = await send(args);
  if (ok && tab === "view") setTab("conv");
  return ok;
}

/**
 * The composer's state and commands, the same on both fronts: the draft (or, while a question is open on the
 * desktop, the answer's text), attachments, the `/` list, the field's height and one guarded send. A send that
 * the host took clears the field and the chips and gives a short haptic tap (a no-op without a touch screen).
 */
export function useComposer(t: Thread, onSend: (a: SendArgs) => Promise<boolean>, asked: AnswerField | null = null) {
  const [draft, setDraft] = useDraft(t.id);
  // V0.no-interrupt (1): a question that arrives while the owner writes a message waits on its card; the field stays theirs.
  const answer = answerTakesComposer(draft, asked) ? asked : null;
  const att = useAttachments(t.hostId);
  const ta = useRef<HTMLTextAreaElement>(null);
  const [sending, setSending] = useState(false);
  const guard = useRef(createSubmitGuard(setSending)).current;
  const sendReason = unavailableReason(t, "thread.send");
  const text = answer ? answer.text : draft;
  const setText = answer ? answer.setText : setDraft;
  const textRef = useRef(text);
  textRef.current = text;
  const setTextRef = useRef(setText);
  setTextRef.current = setText;
  // An open question is answered even when a message could not be sent.
  const disabled = !answer && !!sendReason;
  // V0.79: `/` at the start lists the agent's commands and skills (not in the answer field).
  const slash = useSlash(answer || disabled ? null : { host: t.hostId, threadId: t.id }, text, setText, ta);

  // The field grows with its text up to the CSS max-height of each front (thread.css, phone.css), then scrolls.
  // Skip the height="auto" reset when single-line typing hasn't overflowed, avoiding a forced layout per keystroke.
  const prevTextRef = useRef("");
  const grownRef = useRef(false);
  useLayoutEffect(() => {
    const el = ta.current;
    if (!el) return;
    const prev = prevTextRef.current;
    prevTextRef.current = text;
    if (!text) {
      if (grownRef.current) {
        el.style.height = "";
        grownRef.current = false;
      }
      return;
    }
    const shrank = text.length < prev.length;
    if (grownRef.current && shrank) {
      el.style.height = "auto";
      const h = el.scrollHeight;
      el.style.height = h + "px";
      return;
    }
    if (!grownRef.current && !text.includes("\n") && el.scrollHeight <= el.clientHeight) return;
    if (grownRef.current && !shrank && el.scrollHeight <= el.clientHeight) return;
    el.style.height = "auto";
    el.style.height = el.scrollHeight + "px";
    grownRef.current = true;
  }, [text]);

  // V0.stop-after-send (1): Stop is held on this thread for a moment after a send, so a second tap or Esc Esc after
  // Enter does not stop the run the message just steered. stopHold keeps the time across a remount (a tab switch).
  const [stopHeldMs, setStopHeldMs] = useState(() => stopHold.left(t.id, Date.now()));
  useEffect(() => {
    if (stopHeldMs <= 0) return;
    const h = setTimeout(() => setStopHeldMs(stopHold.left(t.id, Date.now())), stopHeldMs);
    return () => clearTimeout(h);
  }, [stopHeldMs, t.id]);
  const stopHeld = stopHeldMs > 0;

  const plan = sendArgs(text, att.chips);
  const send = () => {
    if (sendReason || !plan.ok || guard.busy()) return;
    const args = plan.args;
    const sentText = text;
    const fromDraft = !answer;
    void guard.run(async () => {
      const ok = await onSend(args);
      if (ok) {
        stopHold.sent(t.id, Date.now());
        setStopHeldMs(stopHold.left(t.id, Date.now()));
        haptic();
        // V0.no-interrupt (U26): preserve anything the owner typed while the send was in flight.
        // V0.send-once (2): the draft is read where it is kept, as this composer may have been replaced since.
        if (fromDraft) setDraft(remainingAfterSend(draftNow(t.id), sentText));
        else setTextRef.current(remainingAfterSend(textRef.current, sentText));
        att.clear();
      }
      return ok;
    });
  };
  const onKeyDown = (e: KeyboardEvent, enterSends: boolean) => {
    if (slash.onKeyDown(e)) return;
    const k = composerKey(e, { enterSends, answering: !!answer });
    if (k === "none") return;
    e.preventDefault();
    e.stopPropagation();
    if (k === "answer") {
      if (!answer!.busy) answer!.submit();
    } else send();
  };
  const stopReason = unavailableReason(t, "thread.interrupt");
  const stopping = useCommandBusy("thread.interrupt", t.id);
  return {
    ta,
    /** The open question's answer field when it holds the composer now (V0.no-interrupt (1)) */
    answer,
    text,
    setText,
    att,
    slash,
    sendReason,
    disabled,
    sending,
    stopping,
    send,
    onKeyDown,
    placeholder: composerPlaceholder(t, sendReason, answer),
    /** Why Send is off now (sending, unavailable, nothing to send), or null when it can send */
    sendOff: sending ? "Sending…" : (sendReason ?? (plan.ok ? null : plan.reason)),
    /** Stop (thread.interrupt): available, or why not */
    canStop: isAvailable(t, "thread.interrupt") && !stopping && !stopHeld,
    stopReason: stopping ? "Stopping…" : (stopReason ?? (stopHeld ? STOP_HELD_REASON : null)),
    /** V0.stop-after-send (1): a send was taken a moment ago, and Stop waits */
    stopHeld,
    empty: !text.trim() && !att.chips.length,
  };
}

interface ComposerProps {
  t: Thread;
  now: number;
  answer: AnswerField | null;
  onSend(args: SendArgs): Promise<boolean>;
  /** V0.stop-after-send (2): the run stops with `via` naming the control */
  onInterrupt(via: string): void;
  /** V0.143: Restart an agent that does not respond */
  onRestart(): void;
  /** V0.quota-account-out: the other threads waiting on this account, and Hand over (all: with them) */
  peers?: number;
  onHandover?(all: boolean): void;
  onCancelWait?(rule: string): void;
  onSnoozeWait?(rule: string): void;
  onCancelWake?(rule: string): void;
  onCancelSettle?(): void;
}

/**
 * The desktop's composer. Enter sends (steers a running thread). While a question is open the composer is the answer
 * field for the active question's "Other" (U15): Enter answers, ⌘Enter queues the text as a message instead. A
 * question that arrives over a draft leaves the draft and its Enter alone until it is sent or cleared (V0.no-interrupt (1)).
 * Files: the paperclip, paste and drop, any type; each uploads at once and shows a chip.
 */
export function Composer({ t, now, answer: asked, onSend, onInterrupt, onRestart, peers, onHandover, onCancelWait, onSnoozeWait, onCancelWake, onCancelSettle }: ComposerProps) {
  const c = useComposer(t, onSend, asked);
  const answer = c.answer;
  return (
    <div class="cmpw" onDrop={c.att.onDrop} onDragOver={c.att.onDragOver}>
      <ComposerStatusBar
        t={t}
        now={now}
        onRestart={onRestart}
        peers={peers}
        onHandover={onHandover}
        onCancelWait={onCancelWait}
        onSnoozeWait={onSnoozeWait}
        onCancelWake={onCancelWake}
        onCancelSettle={onCancelSettle}
      />
      <ChipStrip chips={c.att.chips} onRemove={c.att.remove} />
      <SlashList s={c.slash} />
      <div class={`cmp${c.disabled ? " off" : ""}`}>
        <ClipPicker onFiles={c.att.add} disabled={!!c.sendReason} />
        <textarea
          ref={c.ta}
          id="composer"
          class="in"
          rows={1}
          value={c.text}
          disabled={c.disabled}
          placeholder={c.placeholder}
          // Desktop only: a hover shows why the field is off when the reason is longer than the placeholder's line.
          title={c.disabled ? (c.sendReason ?? undefined) : undefined}
          data-other={answer ? "1" : undefined}
          onInput={(e) => c.setText((e.target as HTMLTextAreaElement).value)}
          onPaste={c.att.onPaste}
          onKeyDown={(e) => c.onKeyDown(e, true)}
        />
        {answer && !c.sendReason && <span class="hint">{mod("⏎")} queue</span>}
        {/* Stop stands beside Send while a run goes on or starts: focused, Esc also stops it. */}
        {(t.running || !!t.starting) && (
          <Button class={cx("btn", c.stopping && "busy")} data-stop="" disabled={!c.canStop} aria-busy={c.stopping || undefined} title={c.stopReason ?? "Stop the run"} onClick={() => onInterrupt("composer")}>
            {c.stopping ? "Stopping…" : "Stop"}
          </Button>
        )}
        {answer ? (
          <Button variant="primary" class={cx("btn p", answer.busy && "busy")} kbd={!answer.busy ? "⏎" : undefined} disabled={!!answer.busy} aria-busy={answer.busy || undefined} title={answer.busy ? "Sending…" : "Answer (Enter)"} onClick={answer.submit}>
            {answer.busy ? "Sending…" : "Answer"}
          </Button>
        ) : (
          <Button variant="primary" class={cx("btn p", c.sending && "busy")} kbd={!c.sending ? "⏎" : undefined} disabled={c.sendOff !== null} aria-busy={c.sending || undefined} title={c.sendOff ?? "Send (Enter)"} onClick={c.send}>
            {c.sending ? "Sending…" : "Send"}
          </Button>
        )}
      </div>
    </div>
  );
}

/**
 * The phone's composer: the same state as the desktop's (useComposer); what differs, and why:
 * - Enter is a new line and Send is the button: the on-screen keyboard's return key is the only way to start a line.
 * - No answer mode: the phone's question sheet (MAsk) has its own field, and the composer is hidden while it shows,
 *   except under a sheet that came folded over a message the owner was writing (V0.no-interrupt (2)).
 * - Stop takes Send's place while a run goes on and the field is empty: one 44 px button at the thumb, no width for two.
 *   Right after a send it waits (V0.stop-after-send (1)), so a second tap on Send never lands on Stop; the desktop's
 *   Stop button is off for the same moment.
 * - The camera and file pickers instead of the paperclip: a phone takes a photo where a desktop picks a file.
 */
export function PhoneComposer({
  t,
  now,
  onSend,
  onStop,
  onRestart,
  peers,
  onHandover,
  hideScheduled,
  onCancelWait,
  onSnoozeWait,
  onCancelWake,
  onCancelSettle,
}: {
  t: Thread;
  now: number;
  onSend(args: SendArgs): Promise<boolean>;
  onStop(): void;
  onRestart(): void;
  /** V0.quota-account-out */
  peers?: number;
  onHandover?(all: boolean): void;
  hideScheduled?: boolean;
  onCancelWait?(rule: string): void;
  onSnoozeWait?(rule: string): void;
  onCancelWake?(rule: string): void;
  onCancelSettle?(): void;
}) {
  const c = useComposer(t, onSend);
  const stop = phoneShowsStop({ running: t.running || !!t.starting, empty: c.empty, held: c.stopHeld });
  return (
    <div class="m-cmpw" onDrop={c.att.onDrop} onDragOver={c.att.onDragOver}>
      <ComposerStatusBar
        t={t}
        now={now}
        onRestart={onRestart}
        peers={peers}
        onHandover={onHandover}
        hideScheduled={hideScheduled}
        onCancelWait={onCancelWait}
        onSnoozeWait={onSnoozeWait}
        onCancelWake={onCancelWake}
        onCancelSettle={onCancelSettle}
      />
      <ChipStrip chips={c.att.chips} onRemove={c.att.remove} />
      <SlashList s={c.slash} />
      <div class={`m-cmp${c.disabled ? " off" : ""}`}>
        <PhonePickers onFiles={c.att.add} disabled={!!c.sendReason} />
        <SkillsButton s={c.slash} compact />
        <textarea
          ref={c.ta}
          class="in"
          rows={1}
          value={c.text}
          disabled={c.disabled}
          placeholder={c.placeholder}
          onInput={(e) => c.setText((e.target as HTMLTextAreaElement).value)}
          onKeyDown={(e) => c.onKeyDown(e, false)}
          onPaste={c.att.onPaste}
        />
        {stop ? (
          <button class={`m-send${c.stopping ? " busy" : ""}`} aria-label={c.stopping ? "Stopping" : "Stop the run"} aria-busy={c.stopping || undefined} title={c.stopReason ?? "Stop the run"} disabled={!c.canStop} onClick={onStop}>
            {I.stop}
          </button>
        ) : (
          <button class={`m-send${c.sending ? " busy" : ""}`} aria-label={c.sending ? "Sending" : "Send"} aria-busy={c.sending || undefined} title={c.sendOff ?? "Send"} disabled={c.sendOff !== null} onClick={c.send}>
            {I.send}
          </button>
        )}
      </div>
    </div>
  );
}
