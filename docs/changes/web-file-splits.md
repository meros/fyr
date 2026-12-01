# V0.web-file-splits: the mock and the Providers page are split along their seams

→ no behaviour changes. Two single-purpose files had grown past what one reads at once. They are split without changing a line of what they do: code moved unchanged, and only `export` keywords and imports were added.

1. **`web/src/mock/mock.ts`** (about 2000 lines) keeps the in-memory fyrd (`createMockServer`) and the slash commands. The fixtures it serves are split by area:
   - `mock-events.ts`: the event builders, the long texts and the turn fixtures.
   - `mock-previews.ts`: screenshots, the chart, the WebGL page and the live view with its bridge.
   - `mock-fixtures.ts`: the full and sparse fixtures, plus `&many=`.
   - `mock-rail.ts`: the rail fixture and the switches only it reads.
   - `mock-projects.ts`: the projects, the folder tree and quiet hours.
   - `mock-hosts.ts`: the hosts, the lab's trust, the host order and the deploy.

   The imports run one way: util → events → fixtures → rail → mock. Each `?query` switch and each piece of mutable state lives in exactly one module.
2. **`web/src/settings/settings-providers.tsx`** (about 1000 lines) keeps the Providers page, System agents and the provider page. The provider page's groups are split out:
   - `settings-provider-login.tsx`: the Login group, the API key row and the sign-in panels.
   - `settings-provider-models.tsx`: the Models group.
   - `settings-provider-mcp.tsx`: MCP servers and the add form.
   - `settings-provider-add.tsx`: Add provider.
3. `keeper-ui.tsx`, which the review also named, is already gone (V0.remove-keeper), so nothing is left to split there.
