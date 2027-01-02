# V0.lead-row: a workspace's lead has a mark and the name "Lead", and stands first in its group

→ amends SPEC 13.6b, V0.workspace-section and V0.workspace-ux.

**Situation (`docs/INFORMATION.md`): Triage the inbox.** The lead's row stood right under its workspace's with the same title, the project's icon and often a "merged" tag from some small change of its own. It looked like every worker's row, so the owner read one name twice and could not see which thread to talk to about the whole.

1. **The mark and the name.** The lead's row has its own mark (one box above two) in place of the project's icon, and "Lead" in place of the title. The second line says what it does now, or how it ended. The shape and the word carry it, not the colour; a screen reader hears "Lead". The thread's own title is on hover.
2. **First, always.** The lead is the first row of its group wherever it joined, also when it is finished or settled, so the owner finds it in one place as long as the workspace is open. A lead the owner snoozed is put away like any thread. The workspace's words do not count a finished lead as moving.
3. **No tags.** The compact row of a lead shows no change, PR or delivery tag: it says nothing about the workspace. A change that needs the owner is a row of Your move, with its tag and its button, as before.
4. **Outside the group** (Your move, Pinned, a search) the row keeps its title and its workspace's name, and has the mark. An ask of the lead is as visible as before.
5. **The workspace's page** names the lead the same way, and **the thread's header** has a "Lead" chip whose hover names the workspace.
6. **Not changed.** Keys, selection, swipes and the row menu act on the lead's row as on any thread's. An owner-led workspace has no such row. Desktop and phone are the same.

Weighed and not taken: the lead folded into the workspace's row (what waits was cut off, and the name opens the workspace's page), and a Lead button on that row (one more button per workspace, and no swipe or `j`/`k` for the lead).

Tests: `web/test/workspace-section.test.ts` and the layout test's section V0.workspace-section.
