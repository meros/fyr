# V0.flaky-project-link: TestProjectLink waits until the other front's own copy holds the link before it expects a second member to be refused

→ V0.flaky-project-add, V0.flaky-rollback-seed (a flaky test is fixed at its root).

(1) **The cause.** The test links two projects through front a, then asks front b to link a second project on host b and expects 409 ("already has a project in this link"). Before that it waited with `frontSees`, which reads `/api/h/<host>/state` through front b. For an online host the front forwards that request to the host, so the wait saw the host's state, not front b's. The refusal in `front.projectLink` reads front b's own copy of the hosts' projects, which the hosts' frames fill a frame later. On a loaded machine the wait could pass while front b's copy still showed the projects unlinked, and the link went through: 200 instead of 409. It failed this way once during a loaded `make test` (the layout e2e and the Go tests side by side).

(2) **The fix.** The wait also checks front b's copy (`copyLink`) for both members. The command is unchanged: the owner's second link comes long after the first link's frames have arrived. The file's other waits on `frontSees` follow a command made through the same front, whose `noteLink` updates that copy at once, so they do not have this window.

(3) **Not reproduced on demand.** 50 runs of the test alone and 10 runs of the whole package beside six busy loops passed, with and without the fix. Tests in `internal/front` running in parallel make the window more likely to show.

Tests: `internal/front/projectlink_test.go` (TestProjectLink).
