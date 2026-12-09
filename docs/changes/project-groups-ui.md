# V0.project-groups-ui: Project Groups desktop and phone UI, compact inheritance rows, New Project group selector, and ProviderPage Groups & projects

→ implements decision 0047 PR 5 (#952); builds on V0.project-groups and V0.provider-policy; keeps desktop and phone in sync.

With the Project Groups backend live (`V0.project-groups`), the web client had no way to create, edit, or delete groups, assign projects to a group, view inherited vs. overridden settings, or scope providers by group.

1. **Client store, API streaming, and fail-closed picker filtering (`web/src/types.ts`, `web/src/hostfeed.ts`, `web/src/decode.ts`, `web/src/api.ts`, `web/src/store.ts`, `web/src/project-groups.ts`, `web/src/projects.ts`, `web/src/new-thread.ts`, `web/src/handover.ts`):**
   - Decoded and stored cross-host `projectGroups` and host-local `groupProviders` from snapshots, cache, and SSE frames (`projectGroups`, `groupProviders`), plus `groupId`, `own`, `groupAt`, `ownProviders`, `effective` on `Project` and `groups` on `Profile`/`ProviderDTO`.
   - Linked projects (`linkProjects`) resolve `groupId` and `own` by newest `groupAt` independently of `sharedAt`.
   - Updated `forProject`, `handoverTargets`, and `strictEmptyError` to honor `Provider.Groups` and group-inherited `ProviderPolicy` / cross-host `StrictProviders` (fail-closed when strict and host-local `group_providers` is empty).
2. **Settings → Projects and Group sub-page (`web/src/settings/settings-projects.tsx`, `web/src/settings/settings-group.tsx`, `web/src/settings/settings-ui.tsx`, `web/src/settings/settings-nav.ts`, `web/src/nav.ts`, `web/src/provider-policy-ui.tsx`):**
   - Added a compact **Groups** card with `+ New group` above the flat **Projects** list (preserving `front.projectOrder` and `useReorder` unbroken), showing member count, one-line policy summary, and quiet group prefixes in project subtitles.
   - Added the `projects/group/<id>` (and `projects/group/new`) sub-page on desktop and phone: Name (`SaveField`), Members (list + add/remove across hosts), Providers (per-host `HostTabs` reusing `ProviderPolicyEditor` with Primary/Fallback tiers, balancing, quota fallback, conditional pay-per-token gate, and cross-host `Only allow listed providers`), Without asking, Priority, standing Quiet hours (`QuietGroup` without `QuietNow`/`QuietLift`), and Delete group (`danger` confirmation).
3. **Compact inheritance UX on `ProjectEditor`, New Project group selector, and `ProviderPage` (`web/src/project-editor.tsx`, `web/src/project-picker.tsx`, `web/src/settings/settings-providers.tsx`, `web/src/phone.tsx`):**
   - Added a **Group** selector + `"Edit <Group> ›"` link under Identity, a calm inline `"N settings differ from <Group> · [Use group settings]"` banner when overrides exist, and collapsed one-row summaries with `Override` / `Use <Group>'s` for Providers, Without asking, Priority, and Quiet hours (keeping per-project `Quiet now` / `Quiet lift` accessible below the Quiet hours summary).
   - Added an optional **Group** selector (default `None`) to `NewProjectStep` across Settings, New Thread (desktop and phone), and Project Picker.
   - Updated `ProviderPage` from `Projects` to `Groups and projects`, showing group switches with member counts above individual project switches (`provider.update {id, groups, projects}`).
