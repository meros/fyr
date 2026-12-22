package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// SPEC 0.5 V0.kept-sends: another thread's message to a thread whose agent
// waits on the owner is kept, never reaches the agent while a card is open,
// and goes after the owner's answer (or the card's withdrawal), marked as
// having waited and as another thread's.
func TestKeptSendWaitsForTheOwnersCards(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	ask := func(id, q string) Decision {
		return Decision{ID: id, Kind: DecisionAsk, Async: true, Assignee: Owner, Questions: []Question{{Question: q}}, CreatedAt: now}
	}
	th := &Thread{ID: "t_member", Cwd: "/w", Profile: "claude", Decisions: []Decision{ask("d1", "Which?"), ask("d2", "Phone check?")}}
	v := &View{}
	sends := func(res Result) []Effect {
		var out []Effect
		for _, e := range res.Effects {
			if e.Kind == EffectSend {
				out = append(out, e)
			}
		}
		return out
	}

	res := step(t, th, v, Input{Source: FromAgent, From: "t_lead", Kind: KindThreadKeep, Thread: th.ID, Args: Args{"text": "use plan B"}}, now)
	if len(sends(res)) != 0 || len(th.Kept) != 1 {
		t.Fatalf("kept message went out while cards are open: effects %+v kept %+v", res.Effects, th.Kept)
	}

	// The owner answers one card; the other is still open: it still waits.
	res = step(t, th, v, Input{Source: FromOwner, Kind: "thread.answer", Thread: th.ID, Args: Args{"decisionId": "d1", "answers": map[string]any{"Which?": "A"}}}, now.Add(time.Hour))
	if len(sends(res)) != 0 || len(th.Kept) != 1 {
		t.Fatalf("kept message went out with a card still open: effects %+v", res.Effects)
	}

	// The last card is withdrawn: the message goes now, after the answer.
	res = step(t, th, v, Input{Source: FromOwner, Kind: "thread.cancelAsk", Thread: th.ID, Args: Args{"decisionId": "d2"}}, now.Add(2*time.Hour+5*time.Minute))
	got := sends(res)
	if len(got) != 1 || len(th.Kept) != 0 {
		t.Fatalf("want one send and an empty queue: sends %+v kept %+v", got, th.Kept)
	}
	if got[0].AsSend().From != "t_lead" {
		t.Fatalf("the send must read as the other thread's, from %q", got[0].AsSend().From)
	}
	if !strings.HasSuffix(got[0].AsSend().Text, "use plan B") || !strings.Contains(got[0].AsSend().Text, "2h 5min") || !strings.Contains(got[0].AsSend().Text, "not the owner's answer") {
		t.Fatalf("text not marked as having waited: %q", got[0].AsSend().Text)
	}
	last := slices.IndexFunc(res.Effects, func(e Effect) bool { return e.Kind == EffectSend })
	for _, e := range res.Effects[last:] {
		if e.Kind == EffectAnswer || e.Kind == EffectCancel || e.Kind == EffectFeed {
			t.Fatalf("the kept message must follow what tells the agent about its card: %+v", res.Effects)
		}
	}
}

// V0.kept-sends: an agent cannot close or answer the owner's card by keeping
// a message, and a direct send while a card is open is still refused.
func TestKeptSendNeverAnswersTheCard(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	th := &Thread{ID: "t_member", Cwd: "/w", Profile: "claude", Decisions: []Decision{{ID: "d1", Kind: DecisionAsk, Async: true, Assignee: Owner, Questions: []Question{{Question: "Which?"}}, CreatedAt: now}}}
	v := &View{}
	step(t, th, v, Input{Source: FromAgent, From: "t_lead", Kind: KindThreadKeep, Thread: th.ID, Args: Args{"text": "A"}}, now)
	if len(th.Decisions) != 1 {
		t.Fatalf("a kept message closed the card: %+v", th.Decisions)
	}
	if _, _, _, err := Reduce(th, v, Input{Source: FromAgent, From: "t_lead", Kind: "thread.send", Thread: th.ID, Args: Args{"text": "A"}}, now); err == nil {
		t.Fatal("a direct send reached a thread with an open card")
	}
	if _, _, _, err := Reduce(th, v, Input{Source: FromAgent, From: "t_lead", Kind: "thread.answer", Thread: th.ID, Args: Args{"decisionId": "d1", "answers": map[string]any{"Which?": "A"}}}, now); err == nil {
		t.Fatal("an agent answered the owner's card")
	}
}
