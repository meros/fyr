# V0.switch-dot: a switch's dot sits centred in its track, and is seen when off

→ amends V0.goal-rules-client (the switches on a goal's page; the shared `ui-switch`).

The dot had fixed sizes that did not count the track's border: on the desktop it had 2 px above and 4 px below, and on the phone it was larger than the room in the track and stood over its lower edge. Off, it had nearly the track's own colour.

1. **The dot's size and travel follow from the track's** (`--sw-w`, `--sw-h`), so the gap is 2 px above, below and at the end, on and off. The phone's larger switch sets only the two sizes.
2. **Off, the dot is `--ui-ink-muted`**, which every theme keeps readable on its surfaces, in light and dark.

Test: the layout test's goals section measures the gaps on both fronts.
