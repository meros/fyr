package engine

import "testing"

// invariantGolden is every invariant the Settings list shows, in its order,
// with its kind and the sentence its card says. Ids key logs, cards and the
// invariant.fix command, and the texts are shown to the owner: a refactor of
// the registry must leave every byte of this list as it is.
var invariantGolden = []struct{ kind, id, text string }{
	{"load", "thaw-into-critical", "The guard thawed work while the agents' memory stalled critically (not at the 30 min ceiling, and not because its processes were gone)."},
	{"load", "freeze-held-long", "Work stayed frozen for more than 30 minutes."},
	{"load", "freeze-cycling", "One thread was frozen and thawed more than 3 times within an hour."},
	{"load", "short-nothing-frozen", "Memory has been short and stalling for more than 10 minutes with flagged work the guard may freeze (beside other heavy work, or in two or more parts), and nothing is frozen or held."},
	{"load", "limit-under-prior", "A job's memory.high was written below the prior (the agents' memory budget divided by the slots setting)."},
	{"load", "probe-silent", "A load provider runs, but the slowdown probe has given no reading for more than 5 minutes."},
	{"load", "psi-trigger-missing", "An hour after fyrd started, the scope layout still has no PSI trigger on the agents' memory stall."},
	{"thread", "thread-archived-live-work", "An archived thread still has live work, open decisions, a pin, a snooze, or armed rules."},
	{"thread", "thread-settled-contradiction", "A settled thread still has Starting, MachineWait, Handover, a pin, a settle offer, a settle rule, a snooze, or an armed watch."},
	{"thread", "thread-run-state-contradiction", "A thread's live run fields disagree (Running, Starting, RunStartedAt, Activity, Failure, or Stopped)."},
	{"thread", "thread-pin-contradiction", "A pinned thread is also archived, settled, actively snoozed, or has an unsuspended auto-settle rule."},
	{"thread", "thread-rule-invalid", "A thread or view rule has inconsistent suspend state, duplicate id, orphan change, dead timer, unwatchable PR condition, or a stuck one-shot watch."},
	{"thread", "thread-decision-invalid", "A thread has a duplicate, void, malformed, or mis-gated open decision or held merge ask."},
	{"thread", "thread-fyr-tool-approval", "A Fyr-owned MCP tool (mcp__fyr__*) or policy-gated tool opened an owner tool-approval card instead of being handled by Fyr."},
	{"thread", "thread-quota-misclassified", "A provider quota notice was misclassified, missed on run end, or left without a matching quota wait and reset clock."},
	{"thread", "thread-serialization-drift", "A thread's JSON save-and-load round trip changed its attention, rule digests, overdue-rule state, or next clock check."},
	{"thread", "thread-change-invalid", "A thread's change record has an invalid phase, PR mapping, done mark, stale park, or dropped PR conditions."},
	{"thread", "thread-outbox-invalid", "A thread's outbox contains an empty, duplicate, or terminal message state."},
	{"thread", "thread-feed-invalid", "A thread's agent feed exceeds its limits or holds a silent or duplicate-key notice."},
	{"thread", "thread-attention-placement", "A thread's computed attention state, section, group, or reason violates the placement rules."},
	{"thread", "thread-availability-mismatch", "A command's availability disagrees with the thread's state."},
	{"thread", "thread-archived-mutated", "An archived thread started a run, opened a decision, or queued a message without being unarchived."},
	{"thread", "thread-settled-run-started", "A run or start began on a settled thread without reviving it first."},
	{"thread", "thread-revive-incomplete", "A send or retry left a failure, settle, settle offer, or snooze behind, or an agent send moved the owner's read watermark."},
	{"thread", "thread-rights-violated", "An input overwrote a field protected by field rights (owner title, owner-ended change, or owner-done change)."},
	{"thread", "thread-counters-regressed", "A thread's monotonic fields regressed across a transition (id, createdAt, runEnds, or runEnded count)."},
	{"thread", "thread-poll-stole-seen", "A PR poll with no state change or new blocker moved a Seen thread back to Done."},
	{"thread", "thread-rule-loop", "A thread's rules hit the firing limit (rule.loop) during one transition."},
	{"thread", "thread-restart-left-live-work", "After host restart recovery, a thread still had live process state from before the restart."},
	{"thread", "thread-starting-stuck", "A thread stayed in Starting without a machine wait for more than 5 minutes."},
	{"thread", "thread-handover-stuck", "A handover stayed in progress for more than 15 minutes."},
	{"thread", "thread-machine-wait-stuck", "A thread waited for the machine for more than 20 minutes (past PressureMaxWait)."},
	{"thread", "thread-settled-still-running", "A settled thread stayed running for more than 2 minutes after settling."},
	{"thread", "thread-outbox-stuck", "A thread stayed idle with unread messages in its outbox for more than 2 minutes."},
	{"thread", "thread-waking-feed-stalled", "A wakeable idle thread had a waking notice within budget that did not start a turn for more than 2 minutes."},
	{"thread", "thread-rule-overdue", "A thread's armed rule held without firing after the clock pass."},
	{"thread", "thread-action-run-stuck", "A pressed action run stayed marked running for more than 2 hours."},
	{"thread", "thread-attention-drift", "The host's last broadcast attention state disagreed with the thread's computed attention."},
	{"thread", "thread-slot-queue-drift", "A thread's SlotQueued flag disagreed with the host's heavy-job queue after sync."},
	{"thread", "thread-phantom-running", "A thread is marked Running, but the agent manager has no live turn for it for more than 30 seconds."},
	{"thread", "thread-ghost-running", "The agent manager has a live turn for a thread that the engine marks as not Running for more than 30 seconds."},
	{"thread", "thread-phantom-tasks", "A thread's running background tasks disagreed with its agent process for more than 30 seconds."},
	{"thread", "thread-phantom-decision", "A thread has an open process-bound question or approval that the agent manager is not waiting on for more than 30 seconds."},
	{"thread", "thread-ghost-decision", "The agent manager is blocked waiting on a permission or question that is not open on the thread for more than 30 seconds."},
	{"thread", "thread-phantom-outbox", "A thread has unread messages in its outbox that the agent manager is not tracking for more than 30 seconds."},
	{"thread", "thread-self-wake-churn", "The CLI started 3 or more turns by itself within 10 minutes, each ended before the model answered or refused by the provider's quota."},
	{"thread", "thread-duplicate-send", "The same owner message text arrived twice on one thread within 3 seconds with distinct command ids."},
	{"thread", "thread-failure-churn", "A thread hit 3 or more consecutive failed runs within 10 minutes without an owner send or retry."},
	{"thread", "thread-run-silent-stuck", "A live turn with no open tools, tasks, decisions, or approval judge emitted no stream output for more than 15 minutes."},
	{"thread", "thread-quota-missed-on-end", "A run ended cleanly while its turn summary opened with a provider quota notice: the quota halt was not classified."},
}

func TestInvariantRegistryGolden(t *testing.T) {
	var got []string
	got = append(got, invOrder...)
	got = append(got, threadInvOrder...)
	if len(got) != len(invariantGolden) {
		t.Fatalf("%d invariants, want %d", len(got), len(invariantGolden))
	}
	for i, g := range invariantGolden {
		if got[i] != g.id {
			t.Errorf("order[%d] = %q, want %q", i, got[i], g.id)
		}
		if k := invKind(g.id); k != g.kind {
			t.Errorf("%s: kind %q, want %q", g.id, k, g.kind)
		}
		if s := invText(g.id); s != g.text {
			t.Errorf("%s: text\n got %q\nwant %q", g.id, s, g.text)
		}
	}
}
