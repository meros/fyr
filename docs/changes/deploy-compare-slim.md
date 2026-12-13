# V0.deploy-compare-slim: the updater keeps only what it reads of a GitHub compare

→ V0.update-changelog (the compare it reads), V0.fyrd-pprof (the profile that found it). *Amends what the updater's ETag cache keeps for a compare.*

(1) **Why.** A heap profile of a live host (V0.fyrd-pprof) showed 26 MB held by one call path: `Deployer.ship` → `SelfDeployed` → `Releases.Contains` → `compare` → `api` → `io.ReadAll`. The updater keeps each API answer for a conditional request (up to 64 answers, each up to 32 MB). A compare's answer lists every changed file with its patch, which the updater never reads, and each release asks for a new base...head pair.

(2) **What.** `Releases.apiSlim` applies a caller's slim to a 200's body before it is kept and returned. `compare` slims the answer to the fields of `comparison`: status, counts and each commit's SHA and message. A 304 returns the slimmed body, which `compare` parses the same way. Other API calls keep their answers as before.

Test: `internal/deploy/compareslim_test.go` (a compare whose files make it about 460 kB is kept in under 1 kB, and the next calls are answered by 304s from it).
