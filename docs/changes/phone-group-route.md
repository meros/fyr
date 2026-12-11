# V0.phone-group-route: on the phone, New group and a group's page open in Settings

→ V0.119 (the phone's Settings screens), V0.settings-ia, Decision 0047 (project groups).

(1) **Why.** On the phone, Settings › Projects › + New group showed "This project is not here anymore." The phone turns a `projects/<sub>` Settings link into the project screen for every sub but `new`, so `group/new` (and `group/<id>`, from a project's group link) was read as a project id.

(2) **Fix.** `phoneSettingsScreen` (now in `web/src/nav.ts`) keeps `new` and every `group/…` sub in Settings, where the desktop already renders New group and the group page. A project id still opens the project screen.

Tests: `web/test/nav.test.ts`.
