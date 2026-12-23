package core

import (
	"fmt"
	"strings"
	"testing"
)

// V0.run-card-slots: a Run card that ran and ended holds no slot, so a
// long-lived thread can always post a new one.

// endedCards is a thread whose agent posted n Run cards that all ran and
// ended, as a thread does over days.
func endedCards(n int) *Thread {
	th := requestThread()
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("run-%d", i)
		th.Offers = append(th.Offers, ActionSpec{ID: id, On: OnThread, Label: "Run", Run: RunScript, Argv: RunArgv("true"), Request: true, Command: "true", Why: "w", By: ByAgent})
		end := at(i)
		th.Runs = append(th.Runs, ActionRun{On: OnThread, Action: id, Label: "Run", By: ByOwner, At: at(i), Request: true, OK: i%2 == 0, Exit: i % 2, EndedAt: &end})
	}
	return th
}

func TestRunRequestEndedCardsHoldNoSlot(t *testing.T) {
	t.Parallel()
	th, _, err := runReq(t, endedCards(maxOffers), RunRequestArgs{Command: "make test", Why: "Run the tests"})
	if err != nil {
		t.Fatalf("a thread full of ended cards refused a new one: %v", err)
	}
	if PendingRequest(th) == nil || PendingRequest(th).Why != "Run the tests" {
		t.Fatalf("the new card does not wait: %+v", th.Offers)
	}
	// The ended cards still stand, with their results.
	if h, _ := HolderOf(th, OnThread); h.Find("run-1") == nil || lastRunOf(th.Runs, "run-1", OnThread) == nil {
		t.Fatalf("an ended card went: %+v", th.Offers)
	}
}

func TestRunRequestKeepsNewestEndedCards(t *testing.T) {
	t.Parallel()
	th, _, err := runReq(t, endedCards(maxEndedCards+3), RunRequestArgs{Command: "make test", Why: "Run the tests"})
	if err != nil {
		t.Fatal(err)
	}
	h, _ := HolderOf(th, OnThread)
	for i := 1; i <= 3; i++ {
		if h.Find(fmt.Sprintf("run-%d", i)) != nil {
			t.Fatalf("the oldest ended card run-%d stays past %d", i, maxEndedCards)
		}
	}
	if h.Find("run-4") == nil || h.Find(fmt.Sprintf("run-%d", maxEndedCards+3)) == nil {
		t.Fatalf("a newer ended card went: %+v", th.Offers)
	}
	if len(th.Offers) != maxEndedCards+1 {
		t.Fatalf("offers: %d", len(th.Offers))
	}
}

func TestRunRequestOpenCardsStillLimited(t *testing.T) {
	t.Parallel()
	th := requestThread()
	var err error
	for i := 0; i < maxOffers; i++ {
		if th, _, err = runReq(t, th, RunRequestArgs{Command: "true", Why: fmt.Sprintf("w%d", i), Alongside: true}); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err = runReq(t, th, RunRequestArgs{Command: "true", Why: "one more", Alongside: true})
	if err == nil {
		t.Fatal("a 13th open card was taken")
	}
	// The error names what the agent can do.
	if !strings.Contains(err.Error(), "remove: true") || !strings.Contains(err.Error(), "alongside") {
		t.Fatalf("error: %v", err)
	}
	// Without alongside the new card replaces the waiting ones.
	if _, _, err = runReq(t, th, RunRequestArgs{Command: "true", Why: "one more"}); err != nil {
		t.Fatalf("a replacing card was refused: %v", err)
	}
}

// A new card never takes the id of a card that went: the web stands a card
// at the first place its id was asked in the log.
func TestRunRequestNeverReusesAnID(t *testing.T) {
	t.Parallel()
	th := endedCards(maxEndedCards + 5)
	th.Runs = th.Runs[len(th.Runs)-maxRuns:] // the oldest runs were trimmed
	th, _, err := runReq(t, th, RunRequestArgs{Command: "true", Why: "w"})
	if err != nil {
		t.Fatal(err)
	}
	if id := th.Offers[len(th.Offers)-1].ID; id != fmt.Sprintf("run-%d", maxEndedCards+6) {
		t.Fatalf("new id %s", id)
	}
	// A replaced card's id is not taken again either.
	th = requestThread()
	th, _, _ = runReq(t, th, RunRequestArgs{Command: "a", Why: "a"})
	th, _, _ = runReq(t, th, RunRequestArgs{Command: "b", Why: "b"})
	th, _, _ = runReq(t, th, RunRequestArgs{Command: "c", Why: "c"})
	if len(th.Offers) != 1 || th.Offers[0].ID != "run-3" {
		t.Fatalf("offers: %+v", th.Offers)
	}
}
