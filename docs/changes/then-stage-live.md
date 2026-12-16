# V0.then-stage-live: a then-watch on a stage also wakes the agent when the change goes live without that stage

→ V0.merge-then-stage. Closes #1067.

Why: a merge ask's `then: "<stage>"` (V0.merge-then-stage) armed a watch on the stage's condition, its failure, or the hour. A project whose playbook names a stage (`dev`) can hold a repository that never reports that name (it reports `development`, `shared` and production). Its change went live minutes after the merge, and the watch still waited the full hour: the agent slept about 50 minutes on work that was done, and the thread said it waited for a stage it would never see.

(1) **Live ends the wait.** The watch armed at the landing for a stage that is not the live one also holds when the change reaches live: live has passed every stage. The hour's bound stays, and the merge's success still does not wake the agent.

(2) **The note says so.** When the change is live and the stage's condition was never reported (neither ok nor failed), the watch's note says the change went live without Fyr seeing the stage, so the agent checks live instead of waiting for it. The note is set before the rules fire, in the same reduce.

(3) **At the ask.** The tool's reply to `then` says the watch also fires when the change goes live, so an agent whose repo does not report the stage knows it is not stuck for the hour.

(4) **Tests.** `internal/core/thenonland_test.go`: a change that goes live without its `then` stage wakes the agent at once, with a note naming the unseen stage; the stage's own ok still fires with the ordinary note.
