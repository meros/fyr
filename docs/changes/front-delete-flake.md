# V0.front-delete-flake: TestFrontDropsDeletedProject waits for the front's own copy at each step, not for the host's answer

→ V0.58 (project.delete through the front drops the project from the front's copy). Test only; the front does not change.

(1) **The failure.** The test failed once in a full `make test` with `the front's cache kept the deleted project`, on a branch that changed no Go. Run alone, 50 runs passed. Built once and run 400 times beside twice as many busy loops as cores, it failed once with the same message, so it was not a one-off.

(2) **The cause: the test, not the front.** While a host is online, the front forwards `/api/h/<id>/state` to the host (`internal/front/hostprefix.go`), so both of the test's waits ("the project on the front" after the create, "gone" after the delete) read the host's own answer. That answer is right as soon as each command returns. The front's copy changes only when the host's `project` frame arrives on the stream. Logging the frames in a failing run showed this order under load: the create command returned and the first wait passed on the host's answer; the delete went through, and the second wait also passed on the host's answer; then the create frame reached the front, and the test took the host down (`setDown(true)` closes the connections) before the delete frame arrived. The front never got the delete and kept serving what it last heard while the host was offline. That is correct: a front can show only what it received, and when the host comes back, `load` replaces the front's projects with the host's whole list.

A first attempt waited only for the front's copy to be empty after the delete. It still failed once in 400 runs: the copy was empty because the create frame had not arrived yet, not because the delete had.

(3) **The fix.** Each wait also checks the front's own copy (`link.projects`, read under the front's lock, as `copyLink` and `frontKnows` do in other tests): one project after the create, none after the delete. The offline read then checks what V0.58 claims. With the fix, 1600 runs passed, the first 800 of them under the same load.
