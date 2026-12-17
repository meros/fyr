# V0.ux-css-convergence: complete `ui/` primitive adoption, dissolved `:not(.ui-*)` patch layers, and dead legacy CSS pruning

→ implements Decision 0049 (`docs/decisions/0049-orthogonal-ux.md`) Wave C (Final), Pillar 6. Amends V0.ui-themes, V0.warm-paper, V0.refresh, V0.calm-chrome, V0.phone-ergonomics.

Why: after Pillars 1–5 converged routing, inbox vocabulary, unified action cards, 3-slot notices, and Settings/New Thread onto `web/src/ui/` primitives, 180+ raw `<button class="btn">`, `<button class="m-bt">`, `<button class="ibtn">`, and `<a class="btn">` controls remained across desktop, phone, and Settings views, forcing `warm.css`, `refresh.css`, `phone.css`, and `ui/themes.css` to keep `:not(.ui-*)` exclusion patch layers alongside dead legacy selectors left behind by earlier refactors.

1. **Complete `ui/` primitive adoption across `web/src/`**:
   - Migrated every remaining raw `<button class="btn">`, `<button class="m-bt">`, `<button class="ibtn">`, `Picker` button, and `<a class="btn">` (~180 controls across 42 modules spanning dialogs, thread/composer/PR/diff/board, host/load/quota/playbook/setup, phone, and all Settings pages) onto `<Button>`, `<IconButton>`, and `a.ui-btn`.
   - Preserved domain/layout hook classes (`btn`, `m-bt`, `p`, `sm`, `danger`, `commit`, etc.), keyboard shortcuts, `data-fyr-busy` guards (SPEC U26), and touch ergonomics across desktop and phone while keeping zero circular runtime dependencies (`web/test/arch-cycles.test.ts`).
   - Consolidated destructive primary (`.ui-btn.primary.danger`), busy disabled (`.ui-btn.busy:disabled`), pin/used/anchor variants, and touch `.ui-btn` sizing directly in `web/src/ui/components.css` so all 6 skins (`warm`, `ceramic`, `botanical`, `aurora`, `solstice`, `meadow`) style every button uniformly via `--ui-*` tokens in light and dark modes.
2. **Dissolved `:not(.ui-*)` patch layers & pruned dead legacy CSS**:
   - Removed every `:not(.ui-*)` exclusion patch rule from `web/src/warm.css`, `web/src/refresh.css`, `web/src/phone.css`, and `web/src/ui/themes.css`, keeping `web/src/app.css`'s explicit cascade layer order (`@layer tokens, reset, layout, components, phone, polish, skins, utilities;`) cleanly respected.
   - Pruned dead legacy selectors left over from Pillars 1–5 across `phone.css`, `thread.css`, `layout.css`, `chrome.css`, `changes.css`, `cards.css`, `projects.css`, `settings.css`, `ui/components.css`, `app.css`, and `motion-ui.tsx` (including `.m-peekc`, `.m-project`, `.m-nopj`, `.m-hostn`, `.hjump`/`.hj-w`, `.stepstrip`, `.agsum`, `.cands`/`.cand`, `.offrun`, `.chchk`, `.m-thumbs`/`.thumbs`, `.dockrun-show`, `.chend`/`.chfoot`, `.stp-sub`, `.ug-big`/`.ug-host`, `.pv-open`, `.rlds`, `.lv-hl`, and duplicate legacy `.btn`/`.m-bt`/`[data-pressed]` overrides).
   - Verified `web/src/ui/workbench.tsx` showcases live production primitives only and updated `web/test/state-colors.test.ts`, `web/test/ui-theme.test.ts`, and `web/test/ux-css-convergence.test.ts` to lock down these invariants.
3. **Decision 0049 completion**:
   - Marked `docs/decisions/0049-orthogonal-ux.md` and `docs/decisions/README.md` as `accepted; built (Pillars 1–6)`.
