# V0.harbour-render: the status screen's harbour is a Blender render of the lighthouse at sea

→ V0.home-next-decision (3), (4), V0.93. *Amends V0.home-next-decision (3) and (4): the harbour is a picture, not an SVG drawing.*

The all-clear harbour was a 64 px logo on a grey half-circle, with a ring for a moon and four grey lines for water. Next to the rendered logo, that line art read as a placeholder.

(1) **A rendered scene.** `design/harbour/harbour.py` loads the logo's own model (`design/logo/lighthouse.blend`: tower, gallery, lantern, lamp and rock) without its studio camera, lights and beams. It places the model on a wider islet of wet boulders in a glossy sea with waves in its normal, with low headlands on the horizon. It renders with Cycles through a low perspective camera at 8:3. There are two moods. **Day** is a golden evening with the sun half set and its path on the water, for the light theme. **Night** is a blue night with stars, a moon and its faint path, a cool fill on the tower and the two amber beams lit, for the dark theme.

(2) **Shipped.** `web/assets/harbour/day.webp` and `night.webp` (960 × 360, about 24 KB and 15 KB) are cut from the 1440 px masters in `design/harbour/`. The build copies them to `/harbour/`, and the service worker precaches them with the shell. The status screen shows the one that fits the theme (`data-theme`, or the system's scheme when it is unset) in a rounded frame, up to 480 × 180 px, on both fronts.

(3) **Unreachable.** The same picture turns grey, dim and faded: a harbour in fog, so a broken link never reads as the calm one. The rule of V0.home-next-decision (4) holds: the words and the failed diamond are in signal ink.

(4) **Still.** A picture, no motion, nothing that takes the focus (U26).
