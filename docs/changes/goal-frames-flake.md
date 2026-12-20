# V0.goal-frames-flake: the goals test no longer counts frames while an agent runs

→ tests only; SPEC 3.19 (V0.goals-record).

`TestGoalFollowsItsThreads` failed about once in 80 runs ("1 frames with nothing new"), more under load. The merge it observes wakes the thread's agent, and that run starts and ends on its own time: a frame it causes is real news, but the test counted every frame after a tick as an error. The host was right. The test now ticks and reads the frames, and fails only when one says exactly what the one before it said.
