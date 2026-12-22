# V0.ui-marks: one set of drawn marks, quieter controls, and the skins hold up on every surface

→ SPEC U16, U18; V0.warm-polish, V0.depth-polish, V0.polish-visual-skins, V0.small-surfaces-align, V0.compact-row-title-room, V0.141. *Amends V0.141: a section's icon and count share a row at every rail height, not only on a short one. Amends V0.warm-polish and V0.depth-polish: a segmented control is a well with a raised pill.*

Why: several rounds of review on the mock screens (both fronts, light and dark, all six skins) found that the parts no single change owned had drifted. The same chevron was typed as ▸, ▾ or › in about 35 places, and each font gave it another size and height. In the glass skins the "?" in the asking icon could not be seen. Two controls that do the same thing looked different, and a few skins had text or a seam that did not fit its surface.

1. **Drawn marks.** `web/src/ui/Glyphs.tsx` has `Chevron`, `CloseIcon` and `CheckIcon`; the summary of a `<details>` draws the same chevron from the `--chev` mask. They replace the typed marks on both fronts.
2. **The cut-out is opaque.** `--ui-beam-knock` mixes the beam into the raised surface. A translucent wash showed the disc's own fill through the "?".
3. **Segmented controls** are a well with a raised pill, also in Settings, where the chosen part was filled with ink and read as a primary button.
4. **A disabled primary button** is a shallow well at full opacity, so its label stays readable.
5. **The skin picker** shows each skin as a small mock of the app (rail, list, page) in at most three columns.
6. **The rail.** An icon and its count share a row at every height. The busy load meter has padding, a small radius and a lift. In Velvet Meadow it takes the rail's own plane: it had light text on a white box.
7. **Inbox rows.** Chips on row 2 start under the title when no words come before them, and compact rows share their columns with the tall ones on the phone.
8. **The phone.** The area under the notch has the header's colour. Rows fade out behind the floating bar. The ⋯ sheet has icons, attach tiles have a solid edge, and the favourites run to the screen's edges.
9. **Settings.** Quota and usage numbers use the UI face with tabular figures. The thumb of a switch that is off can be seen in the dark. A ready setup step has no gap for buttons it does not have.
