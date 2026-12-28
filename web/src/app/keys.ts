// The key-hint bar: which keys work right now. Pure.

import { mod } from "./modkey.ts";

interface HintContext {
  dialog: string | null;
  /** SPEC 0.5 V0.67: how many snooze presets the menu shows (4 or 5) */
  snoozeCount?: number;
  zone: "list" | "thread";
  hasSelection: boolean;
  picked: number;
  view: "open" | null;
  /** V0.round: the round has the pane: a question, another card, or its end */
  round?: "ask" | "merges" | "card" | "end";
  /** V0.goals-client: the marked row is a goal's */
  goal?: boolean;
  card: "ask" | "approval" | "effect" | null;
  cardMulti: boolean;
  running: boolean;
  failed: boolean;
  undo: boolean;
  inText: boolean;
}

type Hint = [key: string, label: string];

export function keyHints(c: HintContext): Hint[] {
  if (c.dialog === "snooze") return [[`1–${c.snoozeCount ?? 5}`, "snooze"], ["t", "date and time"], ["Esc", "close"]];
  if (c.dialog === "new") return [["⏎", "start"], ["⇧⏎", "new line"], ["Esc", "back, then close"]]; // V0.dialogs-review (26): the button says Start
  if (c.dialog) return [["Esc", "close"]];
  if (c.inText && c.card === "ask" && c.view === "open") return [["⏎", "answer"], [mod("⏎"), "queue as message"], ["Tab", "next question"], ["Esc", "leave field"]];
  if (c.inText) {
    return [["⏎", "send"], ["⇧⏎", "new line"], ["Esc", "leave field"]];
  }
  if (c.round) {
    const h: Hint[] = c.round === "end" ? [] : [["1–4", "answer"], ...(c.round === "ask" ? ([["0", "other"]] as Hint[]) : []), ["s", "not now"], ...(c.round === "merges" ? [] : ([["t", "open thread"]] as Hint[]))];
    return [...h, ["c", "new"], ["Esc", "close the round"]];
  }
  const h: Hint[] = [];
  if (c.zone === "thread" && c.view === "open" && c.card === "ask") {
    // V0.ask-cancel: back a question, skip it, or close the card without an answer.
    h.push(["1–4", c.cardMulti ? "toggle" : "pick"], ["0", "other"], ["Tab/⇧Tab", "next/back"], ["⇧S", "skip"], ["⇧Esc", "cancel question"], ["⏎", "answer"]);
  } else if (c.zone === "thread" && c.view === "open" && (c.card === "approval" || c.card === "effect")) {
    h.push(["1", c.card === "approval" ? "allow" : "approve"], ["2", c.card === "approval" ? "deny" : "decline"]);
  }
  h.push(["j/k", "move"]);
  if (c.hasSelection) h.push(["⏎", c.zone === "thread" && c.view === "open" && !c.card ? "write" : "open"]);
  h.push(["n", "next needing you"]);
  if (c.goal) h.push(["→/←", "unfold, fold"], ["gw", "workspaces"], ["e", "close workspace"]); // V0.workspace-ux: the other keys are for one thread
  else if (c.hasSelection || c.view) h.push(["e", "settle"], ["s", "snooze"], ["#", "archive"], ["u", "unseen"], ["x", "select"]);
  if (c.picked > 0) h.push(["⇧E", `settle ${c.picked}`]);
  else if (c.hasSelection) h.push(["⇧E", "settle group"]);
  if (c.failed) h.push(["r", "retry"]);
  // V0.conversation-jumps: in the open conversation, your messages and the next card that waits for you.
  if (c.view) h.push(["[/]", "your messages"], ["w", "card waiting"]);
  h.push(["a", "start round"], ["c", "new"], ["g1–6", "section"]);
  if (c.undo) h.push([mod("Z"), "undo"]);
  if (c.view === "open" && c.zone === "thread") h.push(["Esc", "back to list"]);
  else if (c.view === "open") h.push(["Esc", "close"]);
  return h;
}

export function isTextTarget(t: EventTarget | null): boolean {
  const el = t as HTMLElement | null;
  if (!el || !el.tagName) return false;
  const tag = el.tagName;
  if (tag === "TEXTAREA" || tag === "SELECT") return true;
  if (tag === "INPUT") {
    const type = (el as HTMLInputElement).type;
    return type !== "checkbox" && type !== "radio" && type !== "button";
  }
  return el.isContentEditable;
}

/** True when the focused element handles Enter or Space natively (buttons, links, details summaries,
 *  checkboxes/radios, or interactive ARIA roles) so global inbox/thread shortcuts must not hijack it. */
export function takesActivateKey(t: EventTarget | null, key: string): boolean {
  if (key !== "Enter" && key !== " ") return false;
  const el = t as HTMLElement | null;
  if (!el || !el.tagName) return false;
  const tag = el.tagName;
  if (tag === "BUTTON" || tag === "SUMMARY") return true;
  if (tag === "A") return el.hasAttribute("href");
  if (tag === "INPUT") {
    const type = (el as HTMLInputElement).type;
    return type === "checkbox" || type === "radio" || type === "button" || type === "submit" || type === "reset";
  }
  const role = el.getAttribute?.("role");
  return !!role && /^(button|tab|menuitem|checkbox|radio|switch|link)$/.test(role);
}

