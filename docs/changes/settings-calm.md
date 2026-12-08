# V0.settings-calm: Settings opens with one active page and no ring, and each explanation is one sentence

→ V0.settings-ia, V0.calm-chrome, V0.space-scale, V0.type-scale. Amends the focus ring rule in Colour of `design/system/README.md`.

**Why.** An audit of every Settings pane in both themes found four things that made Settings louder than what it holds:
- On open, the desktop dialog's focus trap put the focus on the first nav item, "This device", whatever page was open. Its keyboard ring then stayed beside the real page's highlight, so two nav items looked active. A heading the app focuses could also draw a ring when the dialog was opened from the keyboard.
- The nav's counts used beam, which means needs you (V0.calm-chrome, which landed first, made them neutral).
- Many group feet were long grey paragraphs that walked through internal logic ("…else on what you picked last on this device, else on the first provider…").
- A page's groups were 16 px apart, the same as the space inside a card, so sections did not read as sections.

1. **Focus on open.** On the desktop the Settings shell puts the focus on the page's heading when it mounts, before the dialog's trap runs; the trap leaves a focus that is already inside the panel. A heading the app focuses (`h1`–`h3` with `tabindex="-1"`, which Tab never reaches) draws no ring (`web/src/base.css`), whatever moved the focus there: it is focused so a screen reader reads the page's name. The keyboard keeps its ring on every control: ↑ and ↓ in the nav still move the focus and the page together. The phone has no heading in the page (the header carries the title) and is unchanged.
2. **One active nav item.** Follows from 1: only the open page's item is marked (`.on`); no other item holds the focus after opening or after a click.
3. **Counts.** The nav's and the host tabs' counts are neutral by V0.calm-chrome, which landed while this change was open; this change adds nothing to them. An earlier draft kept Sign-in's count beam (a device waiting to be allowed); it follows V0.calm-chrome's one rule instead.
4. **One sentence each.** Every group foot and page lede in Settings is one sentence that says what the group does; the detail moves one step away, into the group's "How it works" disclosure (`Group`'s `how`). No fact was dropped.
5. **Space.** A page's groups are 24 px apart on both fronts (sections), the lede 8 px under the heading, a sub-heading 24 above and 12 over its group, and a row's title and line 2 px apart (1 px is only for borders).
6. **Checks.** `web/test/layout.e2e.mjs` "V0.settings-calm desktop" opens every page, a host's page and a project's page in both themes and fails when the focus is not on the heading, the heading draws a ring, or more than one nav item looks active (`.on` or a ring); it then clicks another page with the mouse and checks the same, and checks that ↓ in the nav keeps one active item.

Desktop and phone change together (the text and the space are shared; the focus on open is desktop only because only the desktop has a heading in the page). Nothing here appears by itself, and the focus moves only when Settings opens or the owner picks a page (U26).
