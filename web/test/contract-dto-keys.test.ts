// V0.dto-contract-fixtures: every key the client's types read is a key the host sends. The Go tests
// TestDTOContractFixtures (internal/server, internal/front) write test/fixtures/dto/<endpoint>.json from the Go type
// each handler sends, with every field filled ("full") and as the zero value ("zero"). This file is checked by
// `npm run typecheck`: `Missing<T, J>` lists the paths of keys of the client's type T that the host's value J never
// has, and each line below must list none. A Go field renamed or dropped fails here, at the key the client reads.
// The run-time half (contract-dto.test.ts) feeds the same fixtures through the screens' functions.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync } from "node:fs";
import type { AutoDeploySetting, AutoMergeRepo } from "../src/features/changes/automerge.ts";
import type { AuthState } from "../src/features/hosts/devices.ts";
import type { FileStat } from "../src/features/thread/filelinks.ts";
import type { HostLoad } from "../src/features/hosts/host-load.ts";
import type { PeerState } from "../src/features/hosts/peers.ts";
import type { FoundDTO, ProviderDTO } from "../src/features/providers/providers.ts";
import type { PrDetail } from "../src/features/changes/pr.ts";
import type { Quota } from "../src/features/providers/quota.ts";
import type { SetupReport } from "../src/features/hosts/setup.ts";
import type { SlashCommand } from "../src/features/thread/slash.ts";
import type { SystemAgentsView } from "../src/features/providers/system-agents.ts";
import type { UpdatesView } from "../src/features/hosts/updates.ts";
import type { FsDir, FsListing } from "../src/state/types/state.ts";
import type { Profile, Project, ProjectGroup } from "../src/state/types/project.ts";
import type { StateDTO } from "../src/state/types/state.ts";
import type { ThreadDTO } from "../src/state/types/thread.ts";
import type { HostInfo } from "../src/features/hosts/hosts.ts";
import type { FyrEventBase } from "../src/state/types/events.ts";
import type { ThreadLoadReply } from "../src/features/thread/thread-load.ts";
import type { HandoverPlan } from "../src/features/thread/handover.ts";
import type { ChangesDTO, FilePatchDTO } from "../src/features/changes/changes.ts";
import type { HostOverhead, HostUsage, HostUsageQuota } from "../src/features/providers/usage.ts";
import type { SearchHit } from "../src/api/index.ts";

/** The paths of keys T reads that J (the host's value, every field filled) never has. A map (an index signature)
 *  checks its values; a union checks each member. */
type Missing<T, J, P extends string = ""> = T extends readonly (infer TE)[]
  ? J extends readonly (infer JE)[]
    ? Missing<NonNullable<TE>, NonNullable<JE>, `${P}[]`>
    : never
  : T extends object
    ? string extends keyof T
      ? J extends object
        ? Missing<NonNullable<T[string & keyof T]>, NonNullable<J[keyof J]>, `${P}.*`>
        : never
      : { [K in keyof T & string]-?: K extends keyof J ? Missing<NonNullable<T[K]>, NonNullable<J[K]>, `${P}.${K}`> : `${P}.${K}` }[keyof T & string]
    : never;

/** A fixture's "full" value, as its JSON's type. */
type Full<M> = M extends { default: { full: infer F } } ? F : M extends { full: infer F } ? F : never;

/** Fails the typecheck, naming the paths, when T reads a key J lacks. */
type Covered<T, J> = [Missing<T, J>] extends [never] ? true : Missing<T, J>;
type Expect<X extends true> = X;

// Keys the client adds itself, never sent by the host, are left out with Omit and the reason.

/** A thread as a host sends it. host, hostId, hostOffline, rid: the front stamps the host a record came from (decision
 *  0031). */
type ThreadWire = Omit<ThreadDTO, "host" | "hostId" | "hostOffline" | "rid">;

/** A project as a host sends it. host, hostId, rid: the front stamps them. imageFrom, members: the client links
 *  records itself (decision 0034). deleted: only on the stream's `{id, deleted}` frame. by: a map in Go, so its keys
 *  are not fixed there. */
type ProjectWire = Omit<Project, "host" | "hostId" | "rid" | "imageFrom" | "members" | "deleted" | "by">;

/** GET /api/state as a host sends it. deploy, hostMarks and a front's hosts' deploy, update, freeze, wake and profiles are
 *  `any` in Go (each passes on what another part sent), so their keys are checked where they are made, not here. */
type StateWire = Omit<StateDTO, "threads" | "projects" | "projectGroups" | "deploy" | "hostMarks" | "hosts"> & {
  threads: ThreadWire[];
  projects: ProjectWire[];
  projectGroups?: ProjectGroup[];
  hosts?: Omit<HostInfo, "deploy" | "update" | "freeze" | "wake" | "profiles">[];
};

export type Contract = [
  Expect<Covered<AutoDeploySetting, Full<typeof import("./fixtures/dto/autoDeploy.json")>>>,
  Expect<Covered<AutoMergeRepo[], Full<typeof import("./fixtures/dto/autoMerge.json")>>>,
  Expect<Covered<SystemAgentsView, Full<typeof import("./fixtures/dto/systemAgents.json")>>>,
  Expect<Covered<SetupReport, Full<typeof import("./fixtures/dto/setup.json")>>>,
  Expect<Covered<UpdatesView, Full<typeof import("./fixtures/dto/updates.json")>>>,
  Expect<Covered<ProviderDTO[], Full<typeof import("./fixtures/dto/providers.json")>>>,
  Expect<Covered<FoundDTO[], Full<typeof import("./fixtures/dto/providersFound.json")>>>,
  Expect<Covered<Profile[], Full<typeof import("./fixtures/dto/profiles.json")>>>,
  // host, hostId: the front stamps the host each quota was read from. on: the client adds the hosts of a linked account.
  Expect<Covered<Omit<Quota, "host" | "hostId" | "on">[], Full<typeof import("./fixtures/dto/quota.json")>>>,
  // hostId: the front stamps the host each load was read from.
  Expect<Covered<Omit<HostLoad, "hostId">[], Full<typeof import("./fixtures/dto/load.json")>>>,
  Expect<Covered<ThreadLoadReply, Full<typeof import("./fixtures/dto/threadLoad.json")>>>,
  Expect<Covered<PrDetail, Full<typeof import("./fixtures/dto/prDetail.json")>>>,
  Expect<Covered<HandoverPlan, Full<typeof import("./fixtures/dto/handoverPlan.json")>>>,
  Expect<Covered<{ commands: SlashCommand[] }, Full<typeof import("./fixtures/dto/commands.json")>>>,
  Expect<Covered<FsListing, Full<typeof import("./fixtures/dto/fsList.json")>>>,
  Expect<Covered<{ dirs: FsDir[] }, Full<typeof import("./fixtures/dto/fsDirs.json")>>>,
  Expect<Covered<{ hits: SearchHit[] }, Full<typeof import("./fixtures/dto/search.json")>>>,
  Expect<Covered<{ files: FileStat[] }, Full<typeof import("./fixtures/dto/filesStat.json")>>>,
  Expect<Covered<ChangesDTO, Full<typeof import("./fixtures/dto/changes.json")>>>,
  Expect<Covered<FilePatchDTO, Full<typeof import("./fixtures/dto/filePatch.json")>>>,
  // hostId, host: decodeUsage, decodeOverhead and decodeUsageQuota stamp the host the sums are from.
  Expect<Covered<Omit<HostUsage, "hostId" | "host">, Full<typeof import("./fixtures/dto/usage.json")>>>,
  Expect<Covered<Omit<HostOverhead, "hostId" | "host">, Full<typeof import("./fixtures/dto/usageOverhead.json")>>>,
  Expect<Covered<Omit<HostUsageQuota, "hostId" | "host">, Full<typeof import("./fixtures/dto/usageQuota.json")>>>,
  Expect<Covered<AuthState, Full<typeof import("./fixtures/dto/authState.json")>>>,
  Expect<Covered<PeerState, Full<typeof import("./fixtures/dto/peerState.json")>>>,
  Expect<Covered<ThreadWire, Full<typeof import("./fixtures/dto/thread.json")>>>,
  Expect<Covered<ProjectWire, Full<typeof import("./fixtures/dto/project.json")>>>,
  Expect<Covered<StateWire, Full<typeof import("./fixtures/dto/state.json")>>>,
  // data: each event type's own JSON; the host's log keeps it as raw bytes, so only the envelope is checked here.
  Expect<Covered<FyrEventBase & { type: string }, Full<typeof import("./fixtures/dto/event.json")>>>,
];

/** The endpoints checked above, so a fixture the Go side adds is not left unchecked. */
export const CHECKED = [
  "autoDeploy", "autoMerge", "systemAgents", "setup", "updates", "providers", "providersFound", "profiles", "quota", "load", "threadLoad",
  "prDetail", "handoverPlan", "commands", "fsList", "fsDirs", "search", "filesStat", "changes", "filePatch", "usage", "usageOverhead", "usageQuota",
  "authState", "peerState", "thread", "project", "state", "event",
];

test("every fixture the Go side writes has a key check here", () => {
  const files = readdirSync(new URL("./fixtures/dto/", import.meta.url)).filter((f) => f.endsWith(".json")).map((f) => f.slice(0, -5));
  assert.deepEqual([...files].sort(), [...CHECKED].sort());
});
