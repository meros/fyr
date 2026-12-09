# V0.nstep-wrap: a long next-step chip wraps inside its pill

→ V0.next-step-chips.

A next-step chip is a `Chip`, whose class list carries `chip`. The thread's own `.chip` rule (`web/src/thread.css`: a
24 px tall one-line pill with `overflow: hidden`) matched it too, so a chip whose text wrapped kept the height of its
`min-height` (44 px on the phone, 32 px on the desktop) and cut its first and last lines. `.ui-badge.nstep` now sets
`height: auto` and `overflow: visible`: the pill grows with its lines. Desktop and phone share the rule. The mock's
optional command has a long why, and the layout test checks on both fronts that no chip's text runs outside its pill.
