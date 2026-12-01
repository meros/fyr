# V0.fold-stored-at-press: a section's fold is stored in the press itself, so a reload right after it keeps it

→ V0.186 (2). Amends no rule: it makes (2) hold in a gap where it did not.

**The flake.** In a full layout run, V0.189 once failed twice: "the fixture has an unread thread" on the desktop and, on the phone, a 10 s wait for Unread that ended at the budget. The mock fixture was not the cause: it lives in memory, every load builds it again, and it has no clock or time-of-day dependence that decides Unread. The cause was a fold that came back. A few steps before, the test folds Unread, unfolds it, waits for the rows to show and reloads at once. The client wrote `fyr.sectionOpen` to storage in a `useEffect`, which runs after the next paint. On a loaded machine the reload can land between the render and that effect. Then storage still says Unread is folded (from the fold before), and every later page in that tab opens with Unread folded: `?open=t_nix` shows no Unread rows, and the phone's `?mock=rail` never draws them. `?open=t_triage` still passed, because a folded section draws the open thread's row (V0.192). The owner meets the same gap: folding a section and reloading at once, or a new build's reload, could bring the old fold back.

**What showed it.** Run alone or a few times, V0.189 passes. The check below, run on the build before the fix, failed every time: right after the press, storage held the value before it (`undefined`, then `false`).

1. `setSectionOpen` (`web/src/app-state.tsx`) works out the next folds, writes them to storage and then sets the state, all in the press. A fold that closes by itself (V0.196) goes through the same setter.
2. The V0.189 layout section reads `fyr.sectionOpen` in the same evaluate as the press on Unread's header, for both the fold and the unfold, and checks that the new value is already there.
