# V0.ui-cards-migration: migrate Fyr cards and inbox controls to web/src/ui/

→ amends `V0.themeable-component-library`.

After `V0.themeable-component-library` introduced the `web/src/ui/` component library and six visual skins (`warm`, `ceramic`, `botanical`, `aurora`, `solstice`, `meadow`), Fyr's existing cards and inbox controls still rendered legacy un-themed elements, so non-default skins only partially reached the thread and inbox surfaces.

## What changed

1. **Run cards and next-step chips (`web/src/runcard-ui.tsx`)**: Migrated `RunCard`, `DockRun`, `ProseCommand` and `NextSteps` to `Card`, `CardHeader`, `CardBody`, `CardFooter`, `CodeWell`, `Button`, `Badge`, `Chip` and `Callout` on both desktop and phone, preserving nix-store shortening, output folding, confirmation flows and 44 px phone touch targets.
2. **Decision and approval cards (`web/src/decision-card.tsx`, `web/src/phone-cards.tsx`)**: Migrated desktop `DecisionCard`, `AskCard`, `ApprovalBody`, `EffectBody` and phone `MAsk`, `MAllow` to `Card`, `CardHeader`, `CardBody`, `CardFooter`, `CodeWell`, `Button`, `IconButton`, `Badge`, `Callout`, `Kbd`, `Input` and `.ui-opt` tiles, keeping desktop and phone in sync.
3. **Change cards and action bars (`web/src/offers-ui.tsx`)**: Migrated `ChangeCard`, `ChangeList`, `NeedLine`, `OfferBar` and `StageTrail` to `Card`, `CardHeader`, `CardBody`, `CardFooter`, `Button`, `IconButton`, `Badge`, `Callout`, `CodeWell`, `StatusDot` and `.ui-stages`.
4. **Inbox, rail and filters (`web/src/inbox.tsx`, `web/src/phone.tsx`)**: Migrated desktop and phone search inputs, filter chips (`FilterRow`), empty-filter action (`FilterEmpty`), rail count badges, section actions (`Settle merged`, `Show all`) and phone selection bar controls to `SearchInput`, `Chip`, `Button`, `IconButton` and `Badge`, and enabled `.ui-touch` density on `.m-app`.
5. **Theme cascade (`web/src/ui/components.css`, `web/src/ui/themes.css`, `web/src/warm.css`)**: Scoped legacy `warm.css` rules away from `.ui-*` primitives so every skin's surface bevels, recessed wells, dark code blocks, frosted panels and spring feedback apply across desktop and phone without breaking the default `warm` palette.
