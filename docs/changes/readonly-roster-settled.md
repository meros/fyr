# V0.readonly-roster-settled: the read-only phone test counts b's roster once it holds what a said

→ V0.readonly-client, V0.readonly-from-the-start. No rule change.

Why: `TestAReadOnlyPhoneWritesNothingOnAnyHost` failed in CI with "b's roster changed: 5 statements of devices, 4 before". Since V0.readonly-from-the-start, install a signs a new phone's read-only switch before its `device-add` and `client-add`. The test took b's count as soon as b refused the phone, which needs only the switch, so the phone's two add statements could still be on their way from a and arrive after the count, with no write by the phone. It did not fail alone or under load here (40 runs alone, 8 runs of the package beside busy loops); a run's statements logged locally showed the order: switch first, then the adds.

The fix: before it counts, the test waits until b holds as many device statements as a. A write the phone could make still changes the count after that.
