# V0.themeable-component-library: themeable Preact component library and visual theme engine

Adds a themeable Preact component library under `web/src/ui/` and a bounded visual theme engine (`data-skin`) orthogonally paired with the existing light/dark scheme (`data-theme`).

## What changed

- **Theme token contract (`web/src/ui/themes.css`, `web/src/ui/theme.ts`)**: Defines semantic and bounded structural tokens (`--ui-*`: surfaces, inks, semantic accents, corner radii, border width, bevel/recess elevation shadows, press feedback, optional semantic left stripe, frosted blur, spring motion) across six skins (`warm`, `ceramic`, `botanical`, `aurora`, `solstice`, `meadow`), each supporting both light and dark modes, and bridges them into Fyr's existing CSS variables so switching skins themes the full desktop and phone client.
- **Component library (`web/src/ui/`)**: Exports reusable, accessible, desktop- and touch-aware (44 px on coarse pointers / `.ui-touch`) Preact primitives and domain building blocks: `Button`, `IconButton`, `ButtonGroup`, `Badge`, `Chip`, `Kbd`, `StatusDot`, `Spinner`, `Card`, `CardHeader`, `CardBody`, `CardFooter`, `CodeWell`, `Callout`, `Field`, `Input`, `Textarea`, `Select`, `SearchInput`, `Switch`, `Tabs`, `SegmentedControl`, `SectionHeader`, `ListRow`, `Meter`, `OptionGrid`, `CommandBlock`, `StageTrack`, `MessageBubble`, `OfferBar`, and `ThemePicker`.
- **Settings integration (desktop and phone)**: Adds a `Style` row with `ThemePicker` inside Settings → This device → Appearance (`web/src/settings-ui.tsx`), persisted in `localStorage` (`fyr.skin`) with pre-paint restoration in `web/scripts/build.mjs`. Defaults to `warm` (existing Fyr palette).
- **Interactive workbench (`web/src/ui/workbench.tsx`, `npm run build:workbench`)**: Standalone HTML catalog compiled from the real `web/src/ui/` components with live skin, light/dark, desktop/touch, and custom token override controls.
