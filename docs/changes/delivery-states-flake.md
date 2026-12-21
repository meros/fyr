# V0.delivery-states-flake: the delivery test orders its steps, not a 700 ms tool

→ tests only; SPEC 0.5 V0.33.

`TestMessageDeliveryStates` failed on a busy host during a full `make test` ("timeout waiting for queued"), and passed alone. The host was right. The fake agent's turn `slow 700` ran its tool for 700 ms and then took in its queue; under load that time ran out before the test had sent "steer A" and seen it queued, so the message went straight to read. The test now starts the turn with `hold`, whose tool runs until a message "release" is queued, as `TestCancelUnreadMessage` already does: it sends "steer A", sees it queued, then sends "release".
