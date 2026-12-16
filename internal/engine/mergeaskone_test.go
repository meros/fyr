package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
)

// SPEC V0.merge-ask-one-per-pr (5): two threads ask to merge one PR at one
// head; the owner sees one card, and the second thread is told whose it is.
func TestMergeAskOfAnotherThreadIsOneCard(t *testing.T) {
	const head = "159cbb0a1b2c3d4e5f60718293a4b5c6d7e8f901"
	h := newHarness(t, time.Minute)
	url := "https://github.com/acme/app/pull/9"
	var ids []string
	for _, title := range []string{"x", "y"} {
		id := h.create(title)
		h.wait(id, "done", state(core.Done))
		coretest.Patch(h.e, id, func(t *core.Thread, now time.Time) []core.Event {
			core.PRObserved(t, core.PR{URL: url, Repo: "acme/app", Number: 9, State: "OPEN", Checks: core.ChecksPending, Head: head, MergeState: "CLEAN"}, now)
			return nil
		})
		ids = append(ids, id)
	}
	if out, isErr := callAs(t, h.e, ids[0], "change_request", map[string]any{"change": url, "ask": "merge", "after": "follow up"}); isErr {
		t.Fatalf("first ask: %s", out)
	}
	out, isErr := callAs(t, h.e, ids[1], "change_request", map[string]any{"change": "acme/app#9", "ask": "merge", "args": map[string]any{"head": head[:7]}, "after": "follow up"})
	if isErr || !strings.Contains(out, "Not asked again") || !strings.Contains(out, ids[0]) {
		t.Fatalf("second ask: %s", out)
	}
	if th, _ := h.e.Thread(ids[1]); len(th.Decisions)+len(th.HeldAsks) != 0 {
		t.Fatalf("the second thread holds a second card: %+v %+v", th.Decisions, th.HeldAsks)
	}
}
