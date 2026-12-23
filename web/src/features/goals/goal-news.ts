// V0.goals-client: what happened in a goal, for its page. Apart from goals.ts, which the store reads: home.ts reads the store.
import type { Goal } from "./goals.ts";
import { homeLog } from "../inbox/home.ts";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";

export interface GoalNews {
  at: string;
  kind: string;
  word: string;
  text: string;
  thread: string;
}

/** What happened in a goal since the owner last looked: its threads' facts as the status screen words them, and the
 *  threads that were started for it (the lead starts with the goal, so that is no news). Newest first. */
export function goalNews(g: Goal, threads: Record<string, Thread>, projects: Project[], since: number, now: number): GoalNews[] {
  const mine = Object.fromEntries(g.threads.flatMap((id) => (threads[id] ? [[id, threads[id]]] : [])));
  const out: GoalNews[] = homeLog(mine, projects, since, now);
  for (const t of Object.values(mine)) if (t.id !== g.lead && Date.parse(t.createdAt) > since) out.push({ at: t.createdAt, kind: "started", word: "Started", text: t.title, thread: t.id });
  return out.sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
}
