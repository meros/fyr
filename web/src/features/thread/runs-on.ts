// V0.runs-on-sheet, decision 0055: what runs a thread (provider, model, effort, host) is one choice in one sheet. Pure:
// the one list of choices, what a pick changes, what it does to the conversation, and why a change has to wait.
import type { HostId } from "../../state/hostid.ts";
import type { Profile, Project, ProjectGroup, ProviderPolicy } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { handoverPick } from "../providers/model-choice.ts";
import { memberOnHost, type LinkedAccount } from "../providers/linked.ts";
import { effortsFor, startEffort } from "../providers/providers.ts";
import { handoverTargetsForHost, rungText } from "./handover.ts";

/** Where the sheet starts: on what the thread runs on now ("own"), on the first other provider that can run ("away",
 *  from a quota wait), or there with the other threads on the account too ("all"). */
export type RunsOnStart = "own" | "away" | "all";

export interface RunsOnPick {
  profile: string;
  model: string;
  effort: string;
}

/** What a pick changes: nothing, the model or effort in place, the provider, or the host. */
export type RunsOnChange = "none" | "model" | "provider" | "host";

type ProjectScope = Pick<Project, "id" | "rid" | "providers" | "profile" | "model" | "effort" | "groupId" | "ownProviders" | "effective">;

/** The one list of what a thread can run on, on one host: its own provider first (also when the project no longer
 *  allows it: it runs there now), then every other one the project allows. On another host, all that are allowed there. */
export function runsOnChoices(t: Thread, host: HostId, profiles: Profile[], project?: ProjectScope, group?: ProjectGroup, groupProvider?: ProviderPolicy): Profile[] {
  const away = handoverTargetsForHost(t, host, profiles, project, group, groupProvider);
  const own = host === t.hostId ? profiles.find((p) => p.id === t.profile) : undefined;
  return own ? [own, ...away] : away;
}

/** On another host the same account is the best start (decision 0056: its linked member there, whatever its id), else the
 *  provider with the same id; none when it cannot run there. */
export function sameProviderOn(t: Pick<Thread, "hostId" | "profile">, host: HostId, targets: readonly Profile[], accounts: readonly LinkedAccount[]): Profile | undefined {
  const id = memberOnHost(accounts, t.hostId, t.profile, host)?.id ?? t.profile;
  return targets.find((x) => x.id === id && !x.unavailable);
}

/** What the thread runs on now, with the effort its provider gives it when it names none. */
export function ownPick(t: Pick<Thread, "profile" | "model" | "effort">, own: Profile | undefined): RunsOnPick {
  return { profile: t.profile, model: t.model, effort: startEffort(own, t.model, t.effort) };
}

/** The pick a provider starts on: the model and effort nearest the thread's (V0.model-choice (3)). */
export function awayPick(t: Thread, from: Profile | undefined, to: Profile | undefined): RunsOnPick | null {
  return to ? { profile: to.id, ...handoverPick(t, from, to) } : null;
}

/** The pick after the owner chose a provider and model: the thread's own as it is, else the nearest effort. */
export function choosePick(t: Thread, from: Profile | undefined, to: Profile | undefined, cur: RunsOnPick, model: string, sameHost: boolean): RunsOnPick {
  if (!to) return cur;
  if (sameHost && to.id === t.profile && model === t.model) return ownPick(t, from);
  if (to.id === cur.profile) return { profile: to.id, ...handoverPick({ model, effort: cur.effort || t.effort }, to, to) };
  const near = handoverPick(t, from, to);
  return { profile: to.id, ...(model === near.model ? near : handoverPick({ ...t, model }, from, to)) };
}

export function runsOnChange(t: Thread, own: RunsOnPick, pick: RunsOnPick, host: HostId): RunsOnChange {
  if (host !== t.hostId) return "host";
  if (pick.profile !== t.profile) return "provider";
  return pick.model !== own.model || pick.effort !== own.effort ? "model" : "none";
}

/** thread.setModel's arguments: only what changed. A model that takes no effort leaves the thread's effort alone, so it
 *  is there again on the next model that takes one. */
export function modelArgs(own: RunsOnPick, pick: RunsOnPick, to: Profile | undefined): { model?: string; effort?: string } {
  return {
    ...(pick.model !== own.model ? { model: pick.model } : {}),
    ...(pick.effort !== own.effort && effortsFor(to, pick.model).length ? { effort: pick.effort } : {}),
  };
}

/** The one line that says what happens to the conversation. Fyr picks how it moves; the owner reads the consequence. */
export function contextLine(change: RunsOnChange, rung: string | undefined, running: boolean): string {
  if (change === "none") return "Nothing is changed yet.";
  if (change === "model") return running ? "Keeps the conversation. Used from the next message, at the latest." : "Keeps the conversation. The next message uses it.";
  return rung ? `${rungText(rung)}.` : "";
}

/** Why another provider (or host) has to wait, in words, or null: the host's own reason, so an older host's shows too.
 *  The model and the effort do not wait (thread.setModel). */
export function moveWaits(t: Thread, profiles: Profile[], hosts: boolean): string | null {
  const why = t.unavailable?.["thread.handover"];
  if (!why) return null;
  const now = t.unavailable?.["thread.setModel"] ? "" : " The model and effort can change now.";
  if (t.handover) return `This thread is moving to ${profiles.find((p) => p.id === t.handover!.to)?.name ?? "another provider"} now.`;
  if (/^(Wait|Answer)\b/.test(why)) return `To change provider${hosts ? " or host" : ""}, ${why.charAt(0).toLowerCase()}${why.slice(1)}.${now}`;
  return `${why.replace(/\.$/, "")}.`;
}

/** The button says what the press does. */
export function runsOnButton(change: RunsOnChange, o: { effortOnly: boolean; toHost: string; hostDown: boolean; count: number }): string {
  if (change === "host") return o.toHost && !o.hostDown ? `Move to ${o.toHost} and settle here` : "Move";
  if (change === "provider") return o.count > 1 ? `Hand over ${o.count} threads` : "Hand over";
  if (change === "model") return o.effortOnly ? "Change effort" : "Change model";
  return "Change";
}
