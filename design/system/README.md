Fyr is a calm control room for coding agents. Like a lighthouse, it watches everything and shines only when someone must act. The interface stays quiet, neutral and dense; one clear light, `beam`, marks what needs the user. Everything else is warm paper and espresso ink in light, warm charcoal and cream in dark: warm without a yellow cast.

## Voice

- Say what happened and what the user can do: "Checks failed on head", "2 questions", "Settled". No exclamation marks, no emoji, no "Oops".
- Name things by what the user recognises: thread, question, pull request, host. Never internal names (projection, Rule, eseq).
- Times are relative under a day ("9 min", "2 h"), absolute after ("Mon 06:00"), always Europe/Stockholm.
- Sentence case everywhere, except section headers (`caps`, uppercase).
- Swedish text keeps å, ä, ö. The name is always written Fyr.

## Colour

- `surface` is the page; `surface-raised` holds cards, the list pane and the thread header; `surface-sunken` is for wells (the rail, search, code). A row's tile takes the wash of its state (`beam-wash`, `harbour-wash`, a red wash).
- `ink` for text, `ink-muted` for metadata, `ink-faint` for icons and dividers only.
- `beam` is reserved. It fills the asking icon and the Needs you count, and `beam-wash` marks the Decision card header. Never use beam for buttons, links, brand decoration or charts. The one place it touches the logo is the halo below, and that halo is a signal, not decoration.
- State colours carry meaning only with their icon: `signal-ink` (failed), `harbour` (blocked, links, focus), `calm` (settled, passing). Working, waiting, seen and snoozed are `ink-muted` on purpose.
- `night` fills the one primary button per view; text on it is `on-night`.
- Every text pair is at least 4.5:1 in both themes; icons and borders at least 3:1. The focus ring is a 2px `harbour` outline with 2px offset, drawn for the keyboard (`:focus-visible`). A heading the app moves the focus to (`tabindex="-1"`, so a screen reader reads where the owner is) draws none (V0.settings-calm).

### State colour

Colour is for the states that ask the owner to act or report an outcome; everything in progress stays neutral, so the inbox never becomes a rainbow. `web/test/state-colors.test.ts` keeps the row states, the tiers and the defined properties honest.

| Meaning | Hue | Shape | States |
|---|---|---|---|
| Needs you | `beam` (icon `beam-icon`, text `beam-ink`) | filled disc with ? | asking, the Needs you count, a Run card waiting for a press, the board's Needs you head, the jump to the next card that waits |
| Failed | `signal-ink` | filled diamond with ! | failed, CI failing, a refused or broken run |
| Blocked, information, links, focus, selection | `harbour` | rounded square with a bar | blocked, a link, the focus ring, the selected row's edge |
| Settled, passing, merged | `calm` | check | settled, CI passing, merged, a stage reached |
| Done | `ink` | dot | done: the strongest neutral, not a hue |
| In progress or at rest | `ink-muted` | quarter arc, dashed ring, open square, crescent, box | working, waiting, seen, snoozed, archived, pending, draft |

- **One hue, one meaning.** `beam` means needs you and nothing else: not a warning, not pending, not selection, not decoration. `signal` means something failed and needs the owner; the only other uses are conventions, not states: a press that destroys and a diff's removed lines. `web/test/state-colors.test.ts` lists every rule that reads either hue and why (V0.calm-chrome).
- **Normal is not news.** A readout that is on all the time (load, CPU, quota, a count) is neutral at every level: `ink-muted`, and a bar's length is the reading. When it changes an outcome, say so in words in `ink` ("busy · jobs about 3× slower", "1 job waits") instead of turning a number red. A colour that is always on stops meaning anything. A count badge other than the Needs you count is neutral (ink on `raised`, `line-strong` ring) and counts only what needs the owner. On the phone, chrome that only says "all is well" (Connected, a calm load) hides until it is not.
- **Never colour alone.** Every coloured state also has its shape or its word (WCAG 1.4.1). Red and green are never the only difference: the diamond and the check differ in shape.
- **Emphasis tiers.** Each hue has the same tiers, and a state uses the weakest one that is enough:

  | Tier | Token | For |
  |---|---|---|
  | text | `signal-ink`, `harbour`, `calm`, `beam-ink` | the default in dense lists: an icon, a word, a count |
  | wash | `<hue>-wash` | a row, banner or card that carries the state (about 10 %, alpha) |
  | tint | `<hue>-tint` | a selected or hovered thing in that state; a soft ring (about 20 %, alpha) |
  | border | `<hue>-border` | the edge of a washed box (the hue at 35–40 % into `line`) |
  | solid | the hue itself, text `on-*` | the one thing that must win: the Needs you count, a primary destructive press |

  Washes and tints are alpha, so they sit on any surface, and every tier is mixed from the theme's own hue, so dark mode and the skins follow. Write a tier, never a `color-mix` of a state hue.
- **Interaction is an overlay on the state**, not a new colour: hover `sunken` (or the tint on a stated thing), pressed `well`, focus the harbour ring.
- **Every custom property exists.** A `var(--x, #fallback)` whose `--x` is never set silently draws the fallback, often off the palette.

## Type

Text is set by **role**, never by size. A role is a whole `font` (weight, size, line height, family) named for what the text is: `font: var(--t-label)`. The roles come from `tokens.json`; `web/src/base.css` carries them and `web/test/type-scale.test.ts` fails on a raw size, a fourth weight or a role that is not defined.

- **Families.** Geist for the interface, numbers included; Geist Mono for commands, paths, branches, hashes, code and output. Mono sits a step below the sans beside it (12 next to 13), as Geist, Primer and Atlassian do.
- **The ramp.** 9 · 10 · 11 · 12 · 13 · 14 · 15 · 16 · 17 · 20 px (`--fs-N`), and nothing between: no half pixels. The desktop lives on 11–14 with 15 and 20 for headings; the phone on 12–17. 9 and 10 are for the rail and charts only. A lone `font-size` (one that keeps the weight it inherits) takes a step: `font-size: var(--fs-13)`. A character drawn as an icon (×, ‹, an emoji) may keep its own size, marked `/* glyph */`.
- **Three weights.** 400 for text, 500 for things you act on and read at a glance (labels, buttons, tabs, counts), 600 for headings and the one emphasised name. No 300, no 700.
- **Single line or wrapping.** A label is one line next to an icon: tight leading (13/18, 12/16). Text that wraps takes copy leading (`prose` 14/22, `note` 12/18). A role's line height is its box: change it only for a fixed-height control (`line-height: 44px`) or a title that is always two lines.
- **Hierarchy has three levers, used together and sparingly:** size (the role), weight, colour (`ink`, `ink-muted`; `ink-faint` only for marks). Step one lever at a time between neighbours: a row is `label` in `ink` over `meta` in `ink-muted`. Never make a level by size alone at 0.5 px, and never by colour alone.
- **Tracking.** `title` takes −0.01em (`--ls-title`); `caps` takes +0.04em (`--ls-caps`) and is always uppercase. Everything else is 0.
- **Numbers.** `font-variant-numeric: tabular-nums` for times, counts, sizes and anything that updates in place.
- **Touch.** The phone and every `.phone` / `.ui-touch` variant use the `tm-` roles, which are the same roles two steps larger. Every field on a touch screen is 16 px or more (`tm-input`): iOS zooms the page into a smaller one.

| Desktop role | Font | For |
|---|---|---|
| `title` | 600 20/26 | the view's one title |
| `heading` | 600 15/22 | a pane, dialog or sheet heading |
| `subheading` | 600 14/20 | a card or step heading |
| `prose` | 400 14/22 | conversation and Markdown |
| `body` | 400 14/20 | text in a card, a field's value, the composer |
| `strong` | 600 13/18 | a heading inside a card, an emphasised name |
| `label` | 500 13/18 | row titles, buttons, tabs, menu items |
| `copy` | 400 13/18 | default interface text |
| `meta-strong` | 500 12/16 | counts, chips, the strong part of a meta line |
| `meta` | 400 12/16 | summaries, reasons, times |
| `note` | 400 12/18 | small text that wraps |
| `caps` | 600 11/16 | section headers, uppercase |
| `badge` | 500 11/16 | badges, pills, keys |
| `tiny` | 400 11/16 | fine print |
| `micro`, `readout` | 500 10/12, 400 9/11 | the rail and charts only |
| `mono-l`, `mono`, `mono-s` | 400 13/20, 12/18, 11/16 mono | file views; commands and code; hashes and hosts |

| Touch role | Font | For |
|---|---|---|
| `tm-title` | 600 17/22 | the screen's title |
| `tm-lead` | 500 17/24 | a Decision's question |
| `tm-heading`, `tm-option` | 600 / 500 16/22 | section headings and large buttons; options of a sheet |
| `tm-input`, `tm-prose` | 400 16/22, 16/24 | every field; conversation |
| `tm-strong`, `tm-label`, `tm-copy` | 600 15/20, 500 15/20, 400 15/22 | buttons; row titles and tabs; text |
| `tm-meta-strong`, `tm-meta` | 500 / 400 13/18 | section heads and chips; row lines |
| `tm-badge`, `tm-caption` | 500 / 400 12/16 | counts; fine print |

## Space and shape

Space, like type, comes from one ramp, and each value has a job. `web/test/space-scale.test.ts` fails on a padding, margin or gap off the ramp and on a control height off the ladder.

- **The ramp.** 2 · 4 · 6 · 8 · 10 · 12 · 14 · 16 · 20 · 24 px (`space-N` is N px), then 32 and 48 for page regions. It is a 4px grid with 2px half-steps below 16, which a dense interface needs and Primer and Atlassian also keep. 1px is allowed only to make up for a border. An odd value is a mistake: it goes to the multiple of 4 one pixel away. A value over 24 is an alignment (an indent under an icon column, a box offset), not rhythm: derive it from the column it lines up with.
- **Grouping by proximity.** Space inside a group is smaller than space between groups, by at least half a step again (×1.5): about 4 inside a row (icon to label, title to meta), 8–12 between rows of a group, 16 between groups in a card, 20 between cards and 24 between sections. A heading has at least twice the space above it that it has below it.
- **Inset, stack, inline.** Inset is a box's padding: square (16 for cards, 12 for compact cards) or squish (vertical half to two thirds of the inline padding, for rows, buttons and chips). Stack is the vertical gap between blocks: use `gap` on the parent, not margins on the children. Inline is the gap between items on one line: 4 icon to text, 6 between chips, 8 between buttons.
- **Controls.** Heights come from a ladder: 20 (badges), 24 (chips), 28 (compact), 32 (the desktop default: buttons, fields, search, tabs), 36, 40; on touch 44 (the floor for anything pressed), 48, 52, 56, 60. A control's vertical padding is (height − line height) / 2, so the type role and the height decide it; its inline padding is 1.5 to 2 times that. A square control's width follows its height.
- **Touch.** A target is at least 44 px; it may be bigger than what it draws. The phone's side margin is 16.
- **Separation.** Space first, then one hairline (`line`) where space alone does not separate; a card only around something that is one thing (a Decision, a Run card), never around everything.
- **Radius follows space.** A box nested inside another with a gap g takes the outer radius minus g, never less than 0, so the corners stay concentric.
- `radius-sm` for keys, `radius-md` for controls, `radius-lg` for rows, cards, the palette and toasts, `radius-xl` for the Decision card, the composer and dialogs. Chips and badges are pills.
- **Panels (V0.refresh-2026).** On the desktop the rail's well is the backdrop of the window; the list and the main pane are panels on it (radius-lg, `lift-1`, 8 px apart and from the edges), with no hairline between columns. The main pane's views (the thread, the status page, the Changes board) share one 24 px inset. Glass (`raised` at 80 % with a blur) is for what floats over something that scrolls: the phone's bottom bar, menus, popovers, toasts.
- Surfaces have an order: the rail lies under the list, the list over the page, cards over both. A card shows it with `lift-1` (a ring, a contact shadow, an ambient one) and no border; the Decision card and the composer with `lift-2`; dialogs, menus and toasts with `shadow-overlay`.
- Controls have an edge: a secondary button has `edge-control`, the primary `edge-primary`. What sits in (search, a disabled primary) has `well`. Rows in the list stay flat; only the selected one is tinted.
- Shadows are warm brown in light and black, with a faint light on the top edge, in dark. Never grey.

## Motion and calm

- Nothing moves under the pointer or the keyboard focus. The inbox reorders only when the pointer leaves the list, with a 150 ms move.
- Working shows one static icon per row; the only spinner is in the thread header of a running thread.
- Respect `prefers-reduced-motion`: no movement at all.
- **The pane opening (V0.refresh-2026).** When the owner opens another thread from the list, the main pane fades to it (a View Transition: 90 ms out, 200 ms in with a 4 px rise). Only the owner's press starts it; nothing that arrives does.
- Notifications only when something enters Needs you. Sound is off by default.
- **The lit lamp (V0.beam-halo).** While Your move is above zero, the logo in the rail and the phone's inbox header has a still halo: a radial glow of `beam-tint` fading through `beam-wash` to nothing, centred on the lamp. When nothing needs the user the lamp is dark: no halo. It is read from the corner of the eye, like a lit window (calm technology: the periphery informs without demanding the centre). It is never a count and it never moves: no pulse, no fade-in.
- **Lamp focus (V0.beam-halo (2)).** While the user's own focus is in a decision (a question, an approval or merge ask, a Run card), the rest of the conversation steps back: opacity .9 and saturate(.85), 180 ms, opacity and filter only, none under reduced motion. It follows the user's focus, never an arriving card. .9 is the floor: below it `ink-muted` drops under 4.5:1 in some skin; `web/test/lamp.test.ts` checks all six skins in both themes.

## Layout

- Desktop: the inbox (360–420px) on the left, the thread on the right, Decisions inline at the top of the thread.
- Phone (below 640px): one column; the inbox, then the thread; touch targets at least 44px; the Decision card works from a push notification.
- Every row explains its position in its reason text. Order is never a black box.

## Icons

- The nine state icons are part of the bundle (`StatusBadge`); they are geometric so they read at 14px: disc with ? (asking), diamond with ! (failed), rounded square with a bar (blocked), dot (done), quarter arc (working), dashed ring (waiting), open rounded square (seen), crescent (snoozed), check (settled); archived is a box.
- Chevrons, the × of a close button and the check of a chosen item are drawn, never typed: `Chevron`, `CloseIcon` and `CheckIcon` (`web/src/ui/Glyphs.tsx`), or the `--chev` mask in the summary of a `<details>`. A typed ▸ or × takes its size and height from whichever font has it (V0.ui-marks).
- The logo is an isometric lighthouse rendered with Blender: `design/logo/lighthouse.py` builds the scene, `design/logo/lighthouse-512.png` is the master, `web/assets/logo.png` (128 px) is what the desktop rail shows at 32 px and the phone's inbox header at 28 px, inside the lit-lamp halo (Motion and calm). Render again with `nix shell nixpkgs#blender --command blender -b -P design/logo/lighthouse.py -- OUT 128 256`. The app icons are cut from the same render by `design/logo/icons.sh` (V0.110). Where the name is set as text, use Geist 600.
