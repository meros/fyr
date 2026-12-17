# V0.title-think: a Fyr-made title drops the model's reasoning markup

→ V0.108 (3), #1082.

A goal title came out as "…steg för steg</think>" and the inbox row showed it: `CleanTitle` kept the first line of the model's answer as it was, and a model that writes its reasoning in `<think>…</think>` left the tag (or the whole reasoning) in the title.

`CleanTitle` now drops a leading `<think>…</think>` block, also one over several lines, before it picks the first line, and then any stray `<think>` or `</think>` left anywhere (case ignored). An answer that is only reasoning gives "", so the call fails with "the model gave no title" and the title stays (V0.108 (5)). Words such as "think" or "rethink" in a real title are kept.

Test: `TestCleanTitleDropsThinkTags`.
