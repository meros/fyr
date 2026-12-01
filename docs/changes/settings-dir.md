# V0.settings-dir: Settings' fourteen modules are one folder, web/src/settings/

→ no behaviour changes. The `settings-*.ts(x)` files sat among the client's other modules; they are now `web/src/settings/` with the same file names, as the mock is `web/src/mock/` (V0.web-mock-dir). `settings.css` stays beside the other style sheets that `app.css` bundles.

1. Every import follows the move; no module was split or renamed.
2. The two guards that walk the client's modules by folder (`test/front-identity.test.ts`, `test/urls.test.ts`) read `src/settings/` too, so the move takes no module out of their checks.
