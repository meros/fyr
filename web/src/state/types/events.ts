// The thread events of the stream and the timeline (docs/API-v0.md): one shape per event type, and a fallback for a
// type this client does not know.
import type { Failure } from "./thread.ts";

export interface FyrEventBase {
  seq: number;
  at: string;
  subject: string;
}

export interface FyrEventBlock {
  type: string;
  text?: string;
  id?: string;
  name?: string;
  input?: unknown;
  tool_use_id?: string;
  is_error?: boolean;
  content?: unknown;
}

export interface UserEventData {
  text?: string;
  id?: string;
  from?: string;
  images?: number;
  attachments?: unknown;
  held?: boolean;
}

export interface MessageStateEventData {
  id?: string;
  state?: string;
}

export interface MsgEventData {
  type?: string;
  parent_tool_use_id?: string | null;
  cut?: boolean;
  message?: { content?: string | FyrEventBlock[] | unknown };
}

export interface RunEndedEventData {
  failure?: Failure | null;
  interrupted?: boolean;
  durationMs?: number;
}

export interface TaskEventData {
  kind?: string;
  status?: string;
  [k: string]: unknown;
}

export interface EffectResultEventData {
  action?: string;
  ok?: boolean;
  text?: string;
  args?: Record<string, unknown>;
  [k: string]: unknown;
}

export interface ToolRefusedEventData {
  tool?: string;
  why?: string;
}

export interface AgentUnresponsiveEventData {
  reason?: string;
}

export interface AgentRestartedEventData {
  why?: string;
  tasks?: unknown[];
}

export interface SessionGoneEventData {
  path?: string;
  note?: string;
}

export interface RunRequestedEventData {
  action?: string;
}

export interface ActionEventData {
  output?: string;
  [k: string]: unknown;
}

export interface HandoverEventData {
  from?: string;
  to?: string;
  rung?: string;
  note?: string;
  fromHost?: string;
  fromHostId?: string;
  fromThread?: string;
  toHost?: string;
  toHostId?: string;
  toThread?: string;
  auto?: boolean;
  reason?: string;
  until?: string;
}

export interface EffectErrorEventData {
  kind?: string;
  error?: string;
}

export interface SlotEventData {
  undeclared?: string;
  leftovers?: string;
  mem?: unknown;
  cpu?: unknown;
  [k: string]: unknown;
}

export interface DecisionOpenedEventData {
  decision?: { id?: string; [k: string]: unknown };
  [k: string]: unknown;
}

export interface MilestoneEventData {
  phase?: string;
  change?: string;
  text?: string;
  [k: string]: unknown;
}

export interface DecisionClosedEventData {
  answer?: string;
  cancelled?: boolean;
  asked?: boolean;
  auto?: boolean;
  args?: Record<string, unknown>;
  gate?: boolean;
  void?: boolean;
  done?: boolean;
  replaced?: boolean;
  reason?: string;
}

export interface DecisionAutoApprovedEventData {
  tool?: string;
  summary?: string;
  reason?: string;
  model?: string;
}

export type KnownFyrEvent =
  | (FyrEventBase & { type: "run.started"; data?: Record<string, unknown> })
  | (FyrEventBase & { type: "user"; data?: UserEventData })
  | (FyrEventBase & { type: "message.state"; data?: MessageStateEventData })
  | (FyrEventBase & { type: "msg"; data?: MsgEventData })
  | (FyrEventBase & { type: "view.forced"; data?: Record<string, unknown> })
  | (FyrEventBase & { type: "run.ended"; data?: RunEndedEventData })
  | (FyrEventBase & { type: "preview"; data?: Record<string, unknown> })
  | (FyrEventBase & { type: "task"; data?: TaskEventData })
  | (FyrEventBase & { type: "effect.result"; data?: EffectResultEventData })
  | (FyrEventBase & { type: "tool.refused"; data?: ToolRefusedEventData })
  | (FyrEventBase & { type: "agent.unresponsive"; data?: AgentUnresponsiveEventData })
  | (FyrEventBase & { type: "agent.restarted"; data?: AgentRestartedEventData })
  | (FyrEventBase & { type: "goal.settled"; data?: { goal?: string; title?: string; why?: string } })
  | (FyrEventBase & { type: "goal.restarted"; data?: { goal?: string; title?: string; message?: string } })
  | (FyrEventBase & { type: "session.gone"; data?: SessionGoneEventData })
  | (FyrEventBase & { type: "change"; data?: Record<string, unknown> })
  | (FyrEventBase & { type: "run.requested"; data?: RunRequestedEventData })
  | (FyrEventBase & { type: "action"; data?: ActionEventData })
  | (FyrEventBase & { type: "handover"; data?: HandoverEventData })
  | (FyrEventBase & { type: "effect.error"; data?: EffectErrorEventData })
  | (FyrEventBase & { type: "slot"; data?: SlotEventData })
  | (FyrEventBase & { type: "decision.opened"; data?: DecisionOpenedEventData })
  | (FyrEventBase & { type: "milestone"; data?: MilestoneEventData })
  | (FyrEventBase & { type: "decision.closed"; data?: DecisionClosedEventData })
  | (FyrEventBase & { type: "decision.autoApproved"; data?: DecisionAutoApprovedEventData });

/** Forward-compatible fallback for future or unknown host event types. */
export type UnknownFyrEvent = FyrEventBase & { type: string & {}; data?: unknown };

export type FyrEvent = KnownFyrEvent | UnknownFyrEvent;
