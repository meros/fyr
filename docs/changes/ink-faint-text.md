# V0.ink-faint-text: no text in the client is coloured `ink-faint`, and a test keeps it so

→ SPEC U9 ("Text never uses `ink-faint`"), `design/system/README.md`, Colour. *Enforces a rule that was already written; amends no rule.*

The rule was in the spec, but nothing checked it, and about 90 rules in the stylesheets coloured text with `ink-faint`: section heads (heavy queue, thread load, settings captions, the status page), counts on the rail, times and ages on PR cards, kbd hints, meta lines, axis labels of the charts, disabled buttons. In the warm skin `ink-faint` sits close to `ink-muted`, but in the other skins it is a real step fainter (dark Glass: `#6a758d` on a near-black card), so that text fell under the contrast the rest of the client keeps.

(1) **Text moves to `ink-muted`.** Every rule whose `color` (or `fill`, for the SVG axis labels of the status page and the guard chart) was `ink-faint` and that colours words, numbers or keys now takes `ink-muted`. That covers the component layer too (`ui/components.css`: section heads, a row's end, stage names, a disabled primary, a placeholder). Where text was faint to read as a lower level than `ink-muted` beside it (a disabled control, an off model, a host turned off), the other levers carry the level: a disabled button loses its fill, an off host in the inbox filter is struck through, an offline host tab greys its host mark (as the filter does), and an off model's name steps from `ink` to `ink-muted` beside its switch.

(2) **Marks keep `ink-faint`.** Chevrons, the → between stages and branches, the "·" separators drawn by `::before`, the diff's +/− gutter, the drag grip, the default's star, an empty lens's icon, the denied bell, a run step's ▸. Dots, rings and dividers drawn with `background`, `border` or `box-shadow` were never text and do not change.

(3) **The guard.** `web/test/ink-faint.test.ts` reads every stylesheet under `web/src` and fails when a rule sets `color` or `fill` to `ink-faint` (or `--ui-ink-faint`) and its selector is not on the list of marks. The list names each mark and why; a second test fails when a listed selector no longer exists, so the list cannot go stale.

(4) **Both fronts.** The phone's stylesheet is held to the same test; its text moved with the desktop's.
