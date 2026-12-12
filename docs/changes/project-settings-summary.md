# V0.project-settings-summary: a project's settings read as one summary, and the Projects page shows any of them across projects

→ V0.multi-project-scope, V0.settings-ia (the project page's sections), V0.automation-folds (the fold), V0.project-playbook and V0.playbook-probe-health (the Playbook group). *Amends the Playbook group's fold: it no longer opens by itself while a probe waits.*

(1) **Why.** A project's page was a long column of open controls, so seeing what it was set to meant scrolling through editors. The Playbook took the most room: it opened by itself whenever a probe waited, and every entry showed all its fields. The By view of Settings → Projects covered only the four settings a group shares.

(2) **A row fold** (`Fold.row` in `web/src/settings/settings-rows.tsx`). A shut section's header is a row: the title, the value that applies, and below it where that value comes from.
- Shut neighbours join into one card, so a page of them reads as the settings at a glance.
- The phone is narrow, so there the value and source go under the title and wrap rather than being cut.
- While shut, the content stays mounted but hidden, so a draft typed into a section survives folding it.
- Other folds (Automation, a host's sections) are unchanged.

(3) **The project page** (desktop and phone alike). Every section is a shut row, and the device remembers which ones the owner keeps open, for every project alike (`project-section:*`):

| Section | Row value | Row source |
|---|---|---|
| Identity | name · colour · icon kind | setup's error, when it has one |
| Group and hosts | the group, and "on 2 hosts" | "1 setting differs from Acme" or "Follows Acme" |
| New threads | the folder | the providers, and where they come from |
| Without asking | both settings and the number of approval rules | "From Acme" or "Set here" |
| Playbook | its summary | |
| Priority | the value | "From Acme" or "Set here" |
| Quiet hours | the schedule, and a quiet stretch now | "From Acme" or "Set here" |
| Show on this device | Shown or Hidden | |
| Archive | Active or Archived | |

- Archive starts open while the project is archived, because its threads are listed there.
- Delete stays one visible row.
- A section opens only on the owner's press or a link. A pushed state (a waiting probe, an error) only colours its row and never opens it (never interrupt).

(4) **The Playbook.**
- Shut, it is one row. A probe that waits for the owner's yes shows in that row in the error colour.
- Open, each entry is one line: its title, what it says, and what waits for the owner ("suggestion waits", "waits for your yes", "probe fails"). A press opens the entry's fields.
- A stage in the pipeline opens the entry it goes to.

(5) **The group page.**
- Name and Members stay open.
- Providers, Without asking, Priority and Quiet hours are shut rows with what the group sets. The source line says who follows it: "Every member follows it", "acme/web sets its own", "2 members set their own".
- The fold ids are its own (`group-section:*`), separate from the project page's.

(6) **Settings → Projects, Show.** The By views now cover every project setting, in the project page's order:

| View | What each row shows |
|---|---|
| Group | what differs from the group, with No group last |
| Providers | this host's providers, each linked project by its first member, and where they come from |
| Agent says done | the value and where it comes from |
| Tool approvals | the value and where it comes from |
| Approval rules | the first rule |
| Playbook | its summary |
| Priority | the value and where it comes from |
| Quiet hours | the value and where it comes from |

Tests: `web/test/project-groups.test.ts` (viewValueOf and bySetting over every view); `web/test/layout.e2e.mjs`:
- V0.project-groups-ui on the desktop and the phone at 390 and 360 px: the page opens with every section shut to a row showing its value and source, with no controls and no overflow.
- The phone screens that read a section's controls open it first, through stored folds or `unfold`.
- V0.116 opens Identity first.
