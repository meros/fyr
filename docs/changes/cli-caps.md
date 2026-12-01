# V0.cli-caps: the provider registry asks a CLI's capabilities instead of naming the CLI

→ V0.50, V0.adapter-registry, decision 0015. *Behaviour does not change; the web's kind strings do not change.*

(1) **Capabilities.** `internal/provider` answered about twenty questions by comparing a provider's CLI id with claude or agy: which UI kind a login is, whether an endpoint needs a base URL, whether an endpoint lists its models at `/v1/models`, whether the CLI's own model list applies to an endpoint, which quota a login reads, whether a model listing names the default config folder, and what detection looks for. Each is now a field of `cli.Caps` that the adapter sets: `LoginKind`, `EndpointNeedsBaseURL`, `EndpointListsModels`, `EndpointUsesModels`, `LoginQuota`, `ListsInDefaultDir`, `Logins` (the folders that hold logins) and `EnvKeys` (the endpoint keys in fyrd's environment). A third CLI sets its caps and needs no edit in the provider package.

(2) **What still names a CLI.** The import of the config's old profiles reads them as claude, since they predate providers and only ever ran claude. The quota identity of a default-CLI endpoint keeps its old key, without a CLI prefix, so its quota data stays.

(3) **The allowed CLIs and kinds come from the registry.** A new provider's CLI must be one `internal/cli/adapters` knows, and its kind one of the built-in adapters' `LoginKind`s or `endpoint`. `Caps.Auth`, which nothing read, now refuses a provider whose auth its CLI does not take.

(4) **Quota no longer imports claudecli.** The quota service reads a Claude login through `Service.Credentials`, which fyrd sets to `claudecli.Credentials` (the file, or macOS's Keychain); left unset, it reads the folder's `.credentials.json`.
