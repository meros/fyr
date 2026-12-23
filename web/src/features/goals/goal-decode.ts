// V0.goals-client: a goal as the host sends it: its shape and its reading from the wire. Pure, and apart from goals.ts,
// since the store reads it and goals.ts reads the rows, which read the store.

import { arr, obj, str, strings } from "../../api/decode.ts";
import type { HostId } from "../../state/hostid.ts";

export type PointState = "open" | "moving" | "yours" | "done";

export interface GoalLink {
  thread: string;
  change: string;
  landedAt?: string;
  off?: boolean;
}

export interface GoalPoint {
  id: string;
  text: string;
  /** "owner", or the agent's name for a draft the lead wrote */
  by: string;
  /** only the owner can judge it: it is ticked, not worked out */
  check: boolean;
  tickedAt?: string;
  changes: GoalLink[];
  threads: string[];
  state: PointState;
  /** the thread to open for the point; absent for none */
  open?: string;
  /** the changes behind it that landed, of those not dropped */
  landed: number;
  work: number;
  /** something is linked to it: an open one that is begun is not "not started" */
  begun: boolean;
  /** what keeps an open point from done, in the host's words */
  missing?: string;
}

/** V0.goal-rules: what Fyr may do alone in a goal, and one thing it did. `undo`: the thread is still settled by it. */
export type GoalRule = "settle" | "restart" | "hold";
export interface GoalRuleAct {
  thread: string;
  rule: GoalRule;
  at: string;
  undo?: boolean;
}

/** How many of the goal's threads wait for the owner, by move; `check` counts the owner's own checks. */
export interface GoalNeeds {
  answer: number;
  merge: number;
  run: number;
  allow: number;
  unblock: number;
  settle: number;
  check: number;
}

export interface Goal {
  id: string;
  hostId: HostId;
  title: string;
  /** "owner" once the owner named it; the lead names it before that */
  titleBy?: string;
  lead: string;
  threads: string[];
  points: GoalPoint[];
  projectId?: string;
  createdAt: string;
  updatedAt: string;
  finishedAt?: string;
  done: number;
  section: "needs" | "working" | "seen";
  needs: GoalNeeds;
  moving: number;
  /** those of `moving` that wait on a machine, a time or a hold; absent from an older host */
  waiting?: number;
  /** every point is done and nothing is open in its threads */
  ready: boolean;
  /** ready, and the owner did not say Not yet to it as it is now */
  offer: boolean;
  unread: boolean;
  activityAt: string;
  /** since when each rule is on; absent: off */
  rules: Partial<Record<GoalRule, string>>;
  /** what Fyr did under the rules, newest first */
  acts: GoalRuleAct[];
}

/** V0.goal-rules-client: the switches, in the words the owner decides by. Each is off until they turn it on. */
export const GOAL_RULES: readonly { rule: GoalRule; label: string; desc: string }[] = [
  { rule: "settle", label: "Settle a thread when its agent is done", desc: "Only if nothing waits for you. It stays listed here." },
  { rule: "restart", label: "Restart a thread that a crash or a reboot stopped", desc: "Once. If it stops again you get a card." },
  { rule: "hold", label: "Hold pushes until I look", desc: "Except when the whole goal stands still." },
];
export const ACT_WORDS: Record<GoalRule, string> = { settle: "Settled", restart: "Restarted", hold: "Held" };

/** The acts up to the newest one the open page has shown (`at`, "" for none): a later one waits for a press. */
export const actsUpTo = (acts: readonly GoalRuleAct[], at: string): GoalRuleAct[] => acts.filter((a) => !!at && Date.parse(a.at) <= Date.parse(at));

const isRule = (v: unknown): v is GoalRule => GOAL_RULES.some((r) => r.rule === v);

const STATES: readonly string[] = ["open", "moving", "yours", "done"] satisfies PointState[];
const NEEDS = ["answer", "merge", "run", "allow", "unblock", "settle", "check"] as const;
const num = (v: unknown): number => (typeof v === "number" && v > 0 ? v : 0);

function decodePoint(raw: unknown): GoalPoint[] {
  const p = obj(raw);
  if (!str(p.id)) return [];
  return [
    {
      id: str(p.id),
      text: str(p.text),
      by: str(p.by),
      check: p.check === true,
      ...(str(p.tickedAt) ? { tickedAt: str(p.tickedAt) } : {}),
      changes: arr<unknown>(p.changes).map((c) => {
        const l = obj(c);
        return { thread: str(l.thread), change: str(l.change), ...(str(l.landedAt) ? { landedAt: str(l.landedAt) } : {}), ...(l.off === true ? { off: true } : {}) };
      }),
      threads: strings(p.threads),
      state: (STATES.includes(str(p.state)) ? p.state : "open") as PointState,
      ...(str(p.open) ? { open: str(p.open) } : {}),
      landed: num(p.landed),
      work: num(p.work),
      begun: p.begun === true,
      ...(str(p.missing) ? { missing: str(p.missing) } : {}),
    },
  ];
}

/** A host's goals from the wire: its state's `goals`, or a frame's `{goals}`. Their thread ids are refs already
 *  (hostfeed.ts stampGoals). What has no id, lead or host is none. */
export function decodeGoals(raw: unknown, host: HostId): Goal[] {
  const list = Array.isArray(raw) ? raw : arr<unknown>(obj(raw).goals);
  return list.flatMap((x): Goal[] => {
    const g = obj(x);
    const id = str(g.id);
    const lead = str(g.lead);
    if (!id || !lead) return [];
    const points = arr<unknown>(g.points).flatMap(decodePoint);
    const n = obj(g.needs);
    const on = obj(g.rules);
    const opt = (k: "titleBy" | "projectId" | "finishedAt") => (str(g[k]) ? { [k]: str(g[k]) } : {});
    return [
      {
        id,
        hostId: host,
        title: str(g.title),
        ...opt("titleBy"),
        ...opt("projectId"),
        ...opt("finishedAt"),
        lead,
        threads: [...new Set([lead, ...strings(g.threads)])],
        points,
        createdAt: str(g.createdAt),
        updatedAt: str(g.updatedAt),
        done: points.filter((p) => p.state === "done").length,
        section: g.section === "needs" || g.section === "working" ? g.section : "seen",
        needs: Object.fromEntries(NEEDS.map((k) => [k, num(n[k])])) as unknown as GoalNeeds,
        moving: num(g.moving),
        ...(typeof g.waiting === "number" ? { waiting: num(g.waiting) } : {}),
        ready: g.ready === true,
        offer: g.offer === true,
        unread: g.unread === true,
        activityAt: str(g.activityAt) || str(g.updatedAt),
        rules: Object.fromEntries(GOAL_RULES.flatMap(({ rule }) => (str(on[rule]) ? [[rule, str(on[rule])]] : []))),
        acts: arr<unknown>(g.acts).flatMap((x): GoalRuleAct[] => {
          const a = obj(x);
          return str(a.thread) && str(a.at) && isRule(a.rule) ? [{ thread: str(a.thread), rule: a.rule, at: str(a.at), ...(a.undo === true ? { undo: true } : {}) }] : [];
        }),
      },
    ];
  });
}
