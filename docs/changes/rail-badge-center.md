# V0.rail-badge-center: the rail's Changes and Settings counts are one badge, centered

→ V0.settings-ia, V0.ui-cards-migration. *Amends V0.ui-cards-migration (the rail's Changes badge).*

V0.ui-cards-migration moved the Changes count onto the ui `Badge`, while the Settings gear kept its own span. The `Badge` is an inline flex box with its content at the start and the ui badge radius, so a single digit sat left of center in a squarer pill, beside the round, centered Settings count.

1. **One badge.** The Settings gear's count is the same `Badge` (solid, err) as the Changes count, and the old `.rchg .rb, .rgear .rb` rule is gone.
2. **Centered.** `.rail .ui-badge.rb` centers its content and keeps a full 8 px radius, so a one-digit count is a circle and longer ones a pill.
3. **Fronts.** The rail is desktop only; the phone's More sheet shows these counts as text in its rows, which this does not change. It is pure CSS and markup: nothing moves focus or changes while the owner types.
