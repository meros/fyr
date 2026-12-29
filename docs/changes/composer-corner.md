# V0.composer-corner: the phone composer's buttons keep an even margin to the field's rounded edge, in every skin and corner setting

→ SPEC 0.5 V0.composer-focus-reach. No rule change.

**The situation.** The owner writes in the phone composer, or in a narrow window, which shows the same one. In a skin
with nearly square buttons, the lower right corner of Send (and of Stop, which takes its place) touched or crossed the
curved edge of the field.

**The cause.** The field's corner was fixed at 27 px, made for a round 44 px button, while Send took its corner from the
skin (`--ui-btn-radius`, 11 px in ceramic; 6, 11 or 13 px with the Corners presets). The corner of an 11 px button crossed
the field's edge by about half a pixel, that of a 6 px button by more than two.

1. **One value rounds both.** `--m-cmp-r` is the corner of every button in the field: Send, Stop, the attach buttons and
   Skills. The field's own corner is that value plus its 4 px padding and 1 px border, so the two curves share a centre and
   the margin stays 4 px along the corner. The value is the skin's button corner, at most 22 px (a round 44 px button).
2. **The margin is even above the button too.** One line of text made the field 46 px high inside, so a 44 px button had
   6 px above it and 4 px on its other sides, in every skin. The text now takes 1 px less above and below: the field is
   54 px high with one line (it was 56), which is twice its round corner.
3. **Round stays round.** Warm, the skins with round buttons and the pill preset give 22 px inside and 27 px outside,
   as before.
4. **What was looked at and left.** The desktop composer has an 8 px margin and a smaller corner that follows the same
   setting: its buttons stay clear of the edge in every combination. The other phone fields (New thread, the question's
   own words) hold no button, and New thread's button in the bottom bar stands in no rounded box.

The layout test `V0.composer-corner` walks the corners of every button in the field, in each skin, theme and preset, with
one line, four lines and Stop, on the phone and the desktop.
