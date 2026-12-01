# V0.card-edge-seam: a tone card's border is one color all round

→ V0.ui-cards-migration.

A card with a tone (the Run card, a failed run, a question) drew its left border in the strong tone color and the other three in the pale tone border color. With the stripe at 0px (every theme's default) the left edge was still 1px of the strong color, and on the rounded corners it met the pale top and bottom borders in a diagonal seam: the left side looked glitched and of another color. The border is now one color on all four sides on both fronts. The stripe, when a theme sets `--ui-card-stripe`, is drawn as a `::before` inside the card, clipped by its radius, so it curves with the corners instead of meeting them in a seam.
