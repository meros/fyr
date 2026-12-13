# V0.agy-oauth-token: an Antigravity account counts as signed in when agy keeps its token in antigravity-oauth-token

→ amends how the agy adapter tells a stored login (V0.53, the Antigravity adapter); amends no numbered rule.

**The problem.** Antigravity CLI 1.5 keeps a personal Google login in `<geminiDir>/antigravity-cli/antigravity-oauth-token`, writes no `oauth_creds.json`, and leaves every onboarding flag in `cache/onboarding.json` false. Fyr looked only at those two, so a working account (its quota poll signed in silently every few minutes) showed "Needs a login". Signing in from Settings did not help: `agy acp --login` exits at once when it is already signed in, Fyr's check still said no, and the login card said "The login ended without signing in."

1. `LoggedIn` also accepts `antigravity-oauth-token` as a regular file in the account's app data folder. It reads no secret: only that the file is there.
