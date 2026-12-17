// Pure priority logic for the Thread Notice Slot (Decision 0049 Pillar 1.2):
// At most one contextual bar renders under the thread header:
//   UndeclaredStrip > LeftoverStrip > HandoverLinkBar > ArrivedBar
// On phone when a decision card is open (`cardOpen`), only ArrivedBar is eligible (V0.arrived-from).

export type ThreadNoticeKind = "undeclared" | "leftovers" | "handover" | "arrived";

export interface ThreadNoticeInput {
  hasUndeclared: boolean;
  hasLeftovers: boolean;
  hasHandover: boolean;
  hasArrived: boolean;
  /** On phone while a decision card is open, only ArrivedBar shows under the header. */
  cardOpen?: boolean;
}

export function pickThreadNotice(input: ThreadNoticeInput): ThreadNoticeKind | null {
  if (input.cardOpen) {
    return input.hasArrived ? "arrived" : null;
  }
  if (input.hasUndeclared) return "undeclared";
  if (input.hasLeftovers) return "leftovers";
  if (input.hasHandover) return "handover";
  if (input.hasArrived) return "arrived";
  return null;
}
