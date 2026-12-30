# V0.nixos-update-channel: the NixOS module sets the update channel, the release repository and its key

→ SPEC 12.6, V0.versioned-releases (8), V0.release-without-gh (8), V0.180, decision 0007, #624. The install scripts write `updateChannel`, but the NixOS module had no option for it, so a NixOS host could only follow `main`, and a fork's host could not name its repository or key.

1. **Three options.** `services.fyr.updateChannel`, `updateRepo` and `updateKey` write the config keys of the same names. Each is unset by default and then writes no key: the config file of a host that sets none is byte for byte what it was.
2. **A bad value fails the rebuild.** fyrd follows `main` on a channel it does not know and installs nothing with a key it cannot read, and says so only once it runs. The module takes what fyrd takes: `main`, `stable` or a version, prereleases too; a base64 key of 32 bytes. It is stricter in two places: no spaces around a value, and a repository must be `owner/name` (fyrd does not check it).
3. **Go and Nix cannot share the rule**, so a test reads the module's patterns and holds them to `config.validate`.
4. **The key is public**, and stands in the Nix store. `fyrrelease keygen` prints a private key of the same length and alphabet, so no type can refuse it; the option's description says which line to take.
5. **A changed option reloads** like every other config change (V0.180): fyrd restarts, the agents keep running.
6. **Tests:** the module check of `nix flake check` (unset, each kind of channel, refused values, repository with key, the reload); `cmd/fyrd` TestNixModuleUpdatePatterns.
