# V0.fs-flake-log: the layout test's V0.165 fullscreen check logs the page's events and quotes them when it fails

→ a test only; amends no rule.

**The flake.** On a host at a load average of about 48 on 8 CPUs, one run of `FYR_LAYOUT_ONLY="V0.165"` failed `V0.165 fullscreen desktop: the HTML preview does not fill the screen` with `{"covers":false,"frame":0,"fs":false,"viewer":false,"card":false}`, and then `no element .pv.isfs .fz-x`. The second error names the Close round, so the failed press was the one on the HTML preview's Full screen button just after the Escape round. Its state says the in-place layer was not there at all: no `.pv.isfs`, no browser full screen, the thread's URL unchanged.

**What it was not, as far as we could tell.**

1. The press helper waits until the button holds still for two frames and is the element under its point (V0.fix-flakes), and the step before it waits until the layer and the browser's full screen are both gone, then for a settled DOM.
2. We suspected a late `popstate`. Escape calls `history.back()` and leaves the browser's full screen; if `fullscreenchange` came first, `useLayer` (`web/src/fullscreen.ts`) ended the layer there, the next press opened a new one, and the late `popstate` would close it. A run that held `history.back()` back by 300 ms so that order was certain passed on the old client: the late traversal lands on the old layer's entry, which still names the layer's id, so `onPop` keeps the new layer. That is not the cause, and the client is unchanged.
3. It did not happen again: 0 failures in 16 runs of `FYR_LAYOUT_ONLY="V0.165 fullscreen"` alone beside 16 busy loops on 8 CPUs, and 0 in 24 runs of `FYR_LAYOUT_ONLY="V0.165"`, four at a time beside 24 busy loops. The only failures in those runs were the phone image zoom's double tap, which has its own fix.

**What changes.** The section records the page's events from the moment the thread is drawn: `fullscreenchange` (with the element), `fullscreenerror`, `popstate` (with the state's layer ids), every `pushState`, keys, `mousedown` and `click` with their point and target, and `resize`, each with its time. Each check that a layer opened or closed quotes that list when it fails. The next failure then shows whether the press reached the button, whether a layer was pushed, and which event ended it, so the cause can be fixed from the log.

*Amended by V0.fullscreen-press-routing: the log caught it. The browser sent the press to the preview's frame, by the full-screen layout.*
