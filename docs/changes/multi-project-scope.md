# V0.multi-project-scope: see across projects what applies to each, and where each setting comes from

→ Decision 0047 §4 (the Project Groups UI), V0.project-groups-ui, V0.211 (5) and V0.settings-ia (the project page's Other hosts group), V0.212 (2) (the reply of `front.projectShared`). *Amends V0.project-groups-ui (2) and (3): no Override step, no banner, the Group row leaves Identity; V0.settings-ia: the folded Other hosts group becomes the host rows of Group and hosts.*

(1) **Why.** Groups and linked projects decide what applies to a project, but nothing showed it across projects, and on a project's page a value's source was visible only while it was folded. The Group row sat inside Identity and the link rows were folded near the bottom. One page used four ways to show inheritance: an Override button, a "Use X's" link in a header, a sub-header line for Providers, and a separate "N settings differ" banner. The approval rules looked inherited although they are always the project's. A group's page did not say which members set something themselves.

(2) **Settings → Projects.**
- **Show** picks the view: *In your order* (today's list, which reorders) or *By* Agent says done, Tool approvals, Priority or Quiet hours.
- The By views list the projects under each value of that setting, in the order of the setting's control. Each row says where the value comes from: "From Personal", "Set here", or "No group". They have no grips and no Reorder.
- The choice is kept per device (`fyr.projectsView`).
- A row in the list starts with its group, its host when there are several (or "2 hosts" for a linked project) and "1 setting differs". A narrow row cuts the folder first.
- A Groups card row has two lines: its settings in short words ("Strict" is now "Listed providers only", "Default settings" is now "Nothing set") and its members ("Fyr, dotfiles and 3 more").

(3) **The project page.**
- **Group and hosts** comes right after Identity. Its Group row is always there:
  - Without groups it has **New group…**, which opens on the owner's press.
  - With a group it says "1 setting differs from Personal. Use all of Personal's · Edit Personal ›".
  - With several hosts or a link, the link rows follow, unfolded.
  - A linked project's foot says that folder and providers are each host's.
- **One way to inherit.**
  - Agent says done, Tool approvals, Priority and Quiet hours always show their control with the value that applies. The row ends with "From Personal." or "Set here. Use Personal's".
  - Changing a value makes it the project's (the host marks a touched field own), so there is no Override step.
  - Providers keep a summary row while inherited, with **Set for this project**, because their editor is a whole tiered list.
- A press on a segmented option that is already on sends nothing. On a grouped project that press used to fork the setting from its group with nothing visible.
- **Quiet hours.**
  - While not edited, the schedule shows what the host sends, so a change made on another device shows at once.
  - From the first edit it shows the owner's windows until the host sends back what was saved last. The own flag flipping no longer puts back what the owner is changing.
  - Schedules are compared in one form (`quietKey`): the front re-encodes a forwarded frame with its keys in name order.
  - An edit that ends where it started sends nothing, so it cannot fork the schedule from its group.
  - Use Personal's, Use all and a change of group cancel a quiet save that waits and let one already sent land first, so a late save cannot undo the press.
  - The group page's schedule follows the same rule.
- **Use Personal's on a linked project** resets the shared settings on one record: the member whose group values the list shows (newest `groupAt`). The own marks spread from that record and cannot race a group move made on another host. Each other online member that sets its own providers gets `reset: "providers"`. Providers stay each host's. While the leading member's host is offline nothing is sent, and the row says why.
- The phone's project screen is keyed by record, as the desktop's is.

(4) **The group page.** A member that sets something itself says so on its row: "Differs: Priority (High), Providers on host-b." It ends with a **Use Personal's** link, which sends the resets of (3) and waits while its host is offline. It is a link and not a second button, so the row fits 360 px.

(5) **A lost own mark is an error** (`internal/front/projectlink.go`).
- `front.projectShared` reports a failed `project.sharedGroup` in `failed`, with the host's name, in two cases:
  - no member stored the mark, so nothing can spread it;
  - the host is too old to keep it.
- A miss on some members only is still just logged: the members that stored it spread it. The reply keeps its shape.

How it behaves while the owner types: nothing here appears by itself or takes the focus. In the By views a value pushed by a host moves a project's row under its new value. The value headers and the rows are siblings in one keyed list, so the row moves rather than being made again.

Tests: `web/test/project-groups.test.ts` (settingOf, bySetting, differences, scopeParts, resetTargets, membersLine, quietKey); `web/test/layout.e2e.mjs` (V0.project-groups-ui on desktop 1280 and phone 390 and 360: the By setting view with no grips or Reorder and no overflow; each setting's source; no Override; a press on the option already on sends nothing; Use all sends `reset: "all"`; a group member's Differs line; the project page's groups on both fronts); `internal/front/projectgroups_test.go` (TestProjectSharedOwnMarkFailsEverywhere, TestProjectSharedOwnMarkFailsOnOne, TestProjectSharedOwnMarkOldHost).
