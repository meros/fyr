// Turns the event timeline into render items. Pure. Split into conversation/{tools,fold,pace}.ts.

export {
  type ToolCall,
  type SubStep,
  agentPrompt,
  summarizeInput,
  toolRows,
  hiddenCall,
  friendlyName,
  groupSummary,
  groupStats,
  groupTone,
  segments,
  VISIBLE_CALLS,
  capCalls,
  cutOutput,
  fullInput,
  relPath,
  callLabel,
  pastTense,
  fullOutputOf,
} from "./conversation/tools.ts";

export {
  type Item,
  findCall,
  previewsOf,
  conversationBuilder,
  buildConversation,
  conversationCache,
  deliveryLabel,
  failureWait,
  runLabel,
} from "./conversation/fold.ts";

export {
  type Entry,
  roles,
  liveRun,
  pace,
  entryOf,
} from "./conversation/pace.ts";
