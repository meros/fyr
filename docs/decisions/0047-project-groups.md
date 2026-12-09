# 0047 Project groups: shared project policies with explicit per-project overrides across hosts

Date: 2026-12-09 · Status: accepted (owner answered four design questions on 09 Dec) · Builds on 0014 (quiet hours), 0016 (fronts and hosts), 0017 (projects), 0031 (client names the host), 0034 (linked projects), 0046 (provider policy and fallback)

## Context

Many projects share the exact same operating rules: for example, a dozen personal projects sharing quiet hours, priority, auto-settle, auto-judge tool approvals, and a balanced pool of personal providers, while separate work contexts (`Acme`, `Beta`) each require stricter approvals, different quiet hours, and strict isolation to their own work accounts.

Today every setting lives on each individual project (and `Provider.Projects` names individual project IDs on a host). Changing one rule across ten projects or adding a new repository to a work context means repeating edits across every project, every provider allowlist, and every host.

## Options

1. **Copy-on-apply templates vs. live single-group inheritance.** Templates drift as soon as a shared setting changes. Live inheritance from **at most one group per project** (`GroupID == ""` for standalone) gives one place to edit shared rules with zero multi-group precedence conflicts.
2. **Default group for new projects vs. ungrouped by default.** Auto-assigning a default group (for example `Personal` with auto-approvals and personal providers) risks silently applying personal policies to a newly created work repository if the owner forgets to change it. Starting ungrouped with an optional Group selector in New Project is safer.
3. **Cross-host vs. host-local storage of group provider policies.** Providers exist per host (`0015`, `#499` not yet built). Replicating host-specific provider IDs inside a single cross-host group blob creates nested CRDT merge hazards across offline hosts. Keeping cross-host governance fields on the replicated `ProjectGroup` and storing each host's `ProviderPolicy` locally keyed by `groupId` matches `0034`'s proven split for linked projects.

## Decision

### 1. Data model and cross-host vs. host-local split

**Cross-host `core.ProjectGroup`** (replicated to every host via `host.projectGroupsSet`, persisted in each host's SQLite database):

```go
type ProjectGroup struct {
	ID              string     `json:"id"`                        // "g_<16 hex>"
	Name            string     `json:"name"`
	Quiet           QuietHours `json:"quiet,omitempty"`           // standing schedule only
	Priority        string     `json:"priority,omitempty"`        // "high" | "low" | "" (normal)
	AgentSettle     string     `json:"agentSettle,omitempty"`     // "auto" | "" (ask)
	ToolApproval    string     `json:"toolApproval,omitempty"`    // "auto" | "" (ask)
	StrictProviders bool       `json:"strictProviders,omitempty"` // cross-host fail-closed compliance policy
	UpdatedAt       time.Time  `json:"updatedAt"`
	DeletedAt       *time.Time `json:"deletedAt,omitempty"`       // tombstone, pruned after 90 days
}
```

- **Why `StrictProviders` lives on cross-host `ProjectGroup`:** If `Acme` is marked strict on `host-a`, `host-b` must fail closed immediately even before `host-b` has configured its local `group_providers["g_acme"]` (offering 0 providers and prompting `"Add an Acme provider on this host"` rather than leaking unlimited personal providers).
- **Standing schedule only:** Groups hold standing `Quiet` windows. Transient one-off `QuietNow` and `QuietLift` remain strictly per-project, avoiding four-way precedence rules between group and project pauses.
- **Explicit per-project overrides (`core.ProjectOverrides`):** Because `Project` normalizes `"normal"` and `"ask"` to `""` on the wire, an explicit override struct distinguishes "inherit from group" from "explicitly override to normal/ask/no quiet hours" without breaking existing wire contracts:

```go
type ProjectOverrides struct {
	Quiet        bool `json:"quiet,omitempty"`
	Priority     bool `json:"priority,omitempty"`
	AgentSettle  bool `json:"agentSettle,omitempty"`
	ToolApproval bool `json:"toolApproval,omitempty"`
}
```

- **Additions on `core.Project`:**
  - `GroupID string` (`json:"groupId,omitempty"`), `Own ProjectOverrides` (`json:"own,omitempty"`), and dedicated **`GroupAt time.Time`** (`json:"groupAt,omitzero"`).
  - `OwnProviders bool` (`json:"ownProviders,omitempty"`) — host-local override flag for `Project.Providers` (`0046`).
- **Host-local storage:**
  - Group provider policies (`ProviderPolicy`, `0046`) live locally on each host in SQLite (`group_providers[groupId]`), edited via `/api/h/<hostId>/command` → `projectGroup.setProviders`.
  - `Provider.Groups []string` (`json:"groups,omitempty"`) is added alongside `Provider.Projects []string` (`V0.provider-projects`), so scoping a work provider to `Acme` takes one switch instead of one per repository.
- **Not in groups:** Identity (`name`, `color`, `icon`, `image`), `folder`, `playbook`, `archivedAt`, and `auto-merge` repositories stay per-project or per-repo.

### 2. Resolution, migration and offline-safe materialization

- **Single pure resolver:** `core.ResolveProject(p, g, gp)` is the one path used by `SettlesOnRequest`, `AutoJudgesApprovals`, `Rank`, `QuietAt`, `AllowedProvider`, and `EffectiveProviderPolicy`. Resolution is strictly two-level: explicit project override → group value → system default. Transient `QuietNow`/`QuietLift` compose on top of effective `Quiet` as today.
- **Joining a group (existing project):** For each inheritable field, if the project's current value equals the system default or already equals the group's value, `Own.<Field>` is cleared so it inherits immediately. Any genuinely differing field keeps `Own.<Field> = true` (nothing silently overwritten), and `ProjectEditor` shows one calm banner: `"N settings differ from <Group> · [Use group settings]"`.
- **Host-local atomic materialization on ungroup or delete (offline-safe):**
  - When `host.projectGroupsSet` transitions a group to deleted (`DeletedAt != nil`) on any host (whether online at delete time or reconnecting days later), that host atomically:
    1. Copies effective cross-host fields (`Quiet`, `Priority`, `AgentSettle`, `ToolApproval`, `StrictProviders`) and local `group_providers[g.ID]` onto every local project with `GroupID == g.ID`, clearing `GroupID`, `Own`, and `OwnProviders`.
    2. Replaces `g.ID` in any local provider's `Provider.Groups` with those member projects' IDs in `Provider.Projects`, so former members are never bricked by a deleted group ACL.
  - When `project.update` or `project.sharedGroup` clears `GroupID` on a single project, that host atomically materializes effective cross-host fields and local `group_providers[oldGroupID]` onto the project so nothing changes abruptly.

### 3. Multi-host replication and engine cache invalidation

- **Cross-host groups:** Front commands `front.projectGroupSave` and `front.projectGroupDelete` write to online hosts via `host.projectGroupsSet` and catch up offline hosts on reconnect (following `hostorder.go` and `hostmarks.go`). Merge is **per group ID** (`incoming.UpdatedAt.After(local.UpdatedAt)` wins; tombstones win over older live edits and are pruned after 90 days), so concurrent edits to two different groups while partitioned never clobber each other.
- **Linked project membership (`0034`):** Synced through a dedicated host kind `project.sharedGroup` (`{id, link, at, groupId, own}`) stamped by `GroupAt` (mirroring `PlaybookAt` and `ImageAt`). Never piggybacked on `SharedAt`, so an older host during a rolling upgrade cannot strip `groupId`/`own`, advance `SharedAt`, and wipe them across upgraded hosts.
- **Engine invalidation:** Any `host.projectGroupsSet` change rebuilds `e.ranks` via `e.publishRanksLocked()`, recomputes quiet state (`e.quietSent`), and broadcasts `FrameProject` (with resolved effective values plus raw override bits) and affected `FrameThread`s.

### 4. UI (desktop and phone in sync)

- **Settings → Projects:** A compact **Groups** card sits above **Projects** with `+ New group` in its header. Each row shows the group name, member count, a one-line policy summary, and a chevron to `projects/group/<id>`. **Projects** remains a flat list in `front.projectOrder` (preserving `useReorder` unbroken), showing the group name quietly in each project's subtitle (`"Personal · ~/git/fyr"`).
- **Group page (`projects/group/<id>`):** Reuses `Group`, `Row`, `Seg`, `QuietGroup`, `HostTabs`, and `useReorder`. Sections: Name + Members (add/remove projects), Providers (per host via `HostTabs`, with Primary/Fallback tiers, balancing, quota fallback, and cross-host `Only allow listed providers`), Without asking (`Agent says done`, `Tool approvals`), Priority, Quiet hours (standing schedule), and Delete group (`danger`, confirming that member projects keep their current settings independently).
- **Project page (`ProjectEditor`):** Adds a **Group** row under Identity (`None` or group selector + `"Edit <Group> ›"`). For a grouped project, each inherited section collapses to **one compact summary row** (for example `"Without asking · From Personal: Settle, Auto-judge"` + `Override`), keeping the page shorter on a 360 px phone; clicking `Override` opens the standard controls plus a quiet `Use Personal's` reset button. `Quiet now` / `Quiet lift` remains accessible per project.
- **New Project step:** Includes an optional **Group** selector (default `None`).
- **Provider page (`ProviderPage`):** `Projects` becomes `Groups and projects`, listing group switches above individual project switches.

### 5. Order of work

Two vertical PRs after `0046` lands, each keeping `make test` green with its own `docs/changes/` entry:

1. **PR 4 — Project Groups core and multi-host sync:** `ProjectGroup`, `ProjectOverrides`, `ResolveProject`, `GroupAt` / `project.sharedGroup`, `host.projectGroupsSet` (per-group LWW, tombstones, local atomic materialization of projects and `Provider.Groups`), host-local `group_providers`, `Provider.Groups` enforcement in `AllowedProvider`, and engine rank/quiet cache invalidation.
2. **PR 5 — Project Groups UI (desktop and phone):** Settings → Projects `Groups` card, Group sub-page with `HostTabs`, compact `ProjectEditor` inherited summary rows + differing-settings migration banner, New Project group selector, and `ProviderPage` `Groups and projects`.

## Consequences

- `0017` and `0034` remain intact: a project is still one folder per host (optionally linked across hosts); a group is a lightweight policy layer with no folders or threads of its own.
- Every runtime host stays autonomous while offline because cross-host groups replicate locally and provider policies stay host-local.
- Deleting a group or rolling an upgrade across mixed-version hosts never silently drops quiet hours, approvals, or strict provider isolation.
