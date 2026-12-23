// V0.rows-quiet: what is normal for a row, so the row says only what differs ("normal is not news"). A row names its
// provider only when it is not the one its project's threads usually run on, and its host only when it is not the
// default host. Pure, so the unit tests and both fronts read the same rule.

import { profilesOf, threadProvider, type HostInfo, type HostProfiles } from "../hosts/hosts.ts";
import { projectOf, recordOf } from "./projects.ts";
import type { HostId } from "../../state/hostid.ts";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";

type RowThread = Pick<Thread, "projectId" | "project" | "profile"> & { hostId?: HostId };

/** The key a thread's project is counted under: the project as the owner sees it (a linked project is one), else the
 *  thread's project name. */
function projectKey(t: Pick<Thread, "projectId" | "project">, projects: Project[]): string {
  const p = projectOf(t, projects);
  return p?.id ? `p:${p.id}` : `n:${t.project ?? ""}`;
}

/** The provider name the threads of each project usually run on, when the project has no default of its own: the
 *  name most of its threads run on (a tie goes to the name met first). Keyed by projectKey. */
export function usualProviders(threads: readonly RowThread[] | Record<string, RowThread>, projects: Project[], byHost: HostProfiles): Record<string, string> {
  const counts = new Map<string, Map<string, number>>();
  const add = (t: RowThread) => {
    const name = threadProvider(t, byHost).name;
    if (!name) return;
    const k = projectKey(t, projects);
    let c = counts.get(k);
    if (!c) {
      c = new Map<string, number>();
      counts.set(k, c);
    }
    c.set(name, (c.get(name) ?? 0) + 1);
  };
  if (Array.isArray(threads)) {
    for (let i = 0; i < threads.length; i++) add(threads[i]);
  } else {
    const rec = threads as Record<string, RowThread>;
    for (const id in rec) add(rec[id]);
  }
  const out: Record<string, string> = {};
  for (const [k, c] of counts) {
    let best = "", n = 0;
    for (const [name, m] of c) if (m > n) (best = name), (n = m);
    out[k] = best;
  }
  return out;
}

/** The provider name normal for this thread: its project's default (that project record's provider, looked up on the
 *  thread's host as the provider is), else the one most threads of the project run on; "" when nothing is known. */
export function usualProvider(t: RowThread, projects: Project[], byHost: HostProfiles, usual: Record<string, string>): string {
  const rec = recordOf(projects, t.projectId) ?? projectOf(t, projects);
  const def = rec?.profile;
  if (def) {
    const p = profilesOf(t, byHost).find((x) => x.id === def) ?? profilesOf(rec ?? {}, byHost).find((x) => x.id === def);
    return p?.name ?? def;
  }
  return usual[projectKey(t, projects)] ?? "";
}

/** The host a row names with its mark: none with one host, and none for the default host (the first in the owner's
 *  order) while it is online. An offline host is news, so its rows always carry the mark. */
export function rowHost(t: { host?: string; hostId?: HostId; hostOffline?: string }, hosts: readonly Pick<HostInfo, "id" | "name">[] | undefined): string | undefined {
  if (!hosts || hosts.length < 2 || !t.host) return undefined;
  const first = hosts[0];
  const home = first.id && t.hostId ? t.hostId === first.id : t.host === first.name;
  return home && !t.hostOffline ? undefined : t.host;
}
