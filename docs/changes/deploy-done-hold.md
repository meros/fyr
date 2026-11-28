# V0.deploy-done-hold: the update status's done phase is measured on a held success, so its layout check no longer races the success's few seconds

→ V0.118 (2), CLAUDE.md (a flaky test is fixed at its root).

(1) **The failure.** A full `make test` on a host short of memory failed one of 8090 layout checks: `V0.118 phone 360×640 done: no update status`. Run alone, all V0.118 checks passed.

(2) **The cause.** A success on the update status shows for `OK_SHOW_MS` (5 s) from when the page first sees it, then goes by itself. The done section opened `?deploy=done`, waited for the page to load and settle, and only then read the status's box twice (closed, then with its details opened). That was a wall-time budget standing in for a condition: the reads had to come within 5 s of the page's start. Measured from navigation to the first read, the reads came at about 0.7 s on a quiet host and at 2.9 to 5.5 s beside 24 busy loops on 8 cores. The second read came later still, so under more load the success had gone before the check read it.

(3) **The fix.** The mock takes `?okhold=1` (`MOCK_OK_HOLD` in `web/src/api.ts`, read once at load and only with `?mock=`). The fronts pass it to `DeployBanner` as `holdOk`, and a held success starts no timer, so it stays until the page is left. The done section measures the held success. Then it clears the stored dismissal (#85), opens the page again without the hold, and waits for the condition that the success has gone and recorded itself dismissed. Only the success's own timer does both. The real host never holds a success, and the timer's length is unchanged.

Tests: `web/test/layout.e2e.mjs` (V0.118 … done). It passed 5 of 5 runs beside 24 busy loops. With a timer that never fires, it fails `a success does not go by itself` at all three sizes.
