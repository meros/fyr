# V0.needs-count-title-flake: the needs-count layout test waits for the window title

→ amends V0.one-needs-count (its layout test only; the app does not change).

The test switched the inbox to Goals, waited for the button's `aria-pressed` and read every number at once. The button and the numbers are drawn by the render, but the window title is written by an effect that runs after it, so on a busy host the test could read the title of the view before ("want 8 everywhere", title 7).

The test now waits until the title says the header's number, and only then reads them all. A title that never follows still fails, with the two numbers named in the wait.
