# V0.profiles-gone: providers are the only agent settings; the config's profiles, its quota map and their one-time import are gone

→ amends V0.11 (profiles in the config), V0.44 (the config's `quota` map and the quota kind guessed from a profile's binary and env), V0.45 (`CLAUDE_CONFIG_DIR` in a profile's env), V0.50 (3) and (5) (detection of today's profiles and the cut-over that imported them). A rule change: what fyrd reads from its config changes.

Why: every host has run on providers since V0.50. The profile path stayed beside them: a made-up default profile when the config had none, a fallback to the config's profiles while the registry was empty, a one-time import, detection that read wrapper scripts on PATH, and quota guessed from a binary's name and its env. Each of these was a second answer to "what does this agent run on". Each place that needed a default profile also named the literal id `claude`, which no provider has to carry.

(1) **No profiles in the config.** `profiles` and `quota` in `config.json` are read only to warn, once at start, that they are ignored and should be removed. fyrd never runs an agent, reads a quota or imports a provider from them. The NixOS module keeps `services.fyr.profiles` and `services.fyr.quota`, so an older configuration still evaluates. It writes neither to `config.json`, and it warns when either is set.

(2) **No cut-over.** The first start no longer imports profiles: a host without providers has none until the owner adds or imports one. Detection lists each built-in CLI's logged-in folders and the endpoint keys in fyrd's environment. It reads no wrapper script.

(3) **Quota comes from providers.** Each provider gives the quota service its spec, with a kind. A spec without a kind is `none`: nothing is guessed from a binary's name or from an env (`ANTHROPIC_BASE_URL`, `CLAUDE_CONFIG_DIR`, `GEMINI_API_KEY`). A key named by `keyEnv` is read from fyrd's environment.

(4) **One default provider.** A thread that names no provider gets the host's default (`provider.DefaultProfile`): the first provider that is ready, else the first, else none. `thread.create`, a child thread and the first command to a thread without a provider all take it. A launch whose provider is gone runs on the same default.

What the owner sees while typing: nothing appears by itself. A host whose config still has `profiles` or `quota` logs one warning for each at start.
