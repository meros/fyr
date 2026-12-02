package core

import (
	"testing"
	"time"
)

// V0.action-result: the sender an Apply reads (ArgSentBy, ArgActor) is the
// Input's, set by the command's reduce over whatever the client sent.
func TestSendArgsSenderIsNotTheClients(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	th := &Thread{ID: "t1", Cwd: "/w", Profile: "claude"}
	th, _, _, err := Reduce(th, &View{}, Input{Source: FromAgent, From: "t2", Kind: "thread.send", Thread: "t1", Args: Args{
		"text": "see https://github.com/acme/app/issues/8", ArgSentBy: ByOwner, ArgActor: "device:x",
	}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if th.LastAsker != "" || len(th.Issues) != 0 {
		t.Fatalf("an agent's send passed as the owner's: asker=%q issues=%+v", th.LastAsker, th.Issues)
	}
	th, _, _, err = Reduce(th, &View{}, Input{Source: FromOwner, Actor: "device:phone", Kind: "thread.send", Thread: "t1", Args: Args{
		"text": "go", ArgActor: "device:other",
	}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if th.LastAsker != "device:phone" {
		t.Fatalf("asker %q, want the Input's actor", th.LastAsker)
	}
}

// V0.action-result: an answer to an async question is an event of the
// command, after its "command" event; no effect carries it.
func TestAsyncAnswerIsAnEvent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	q := Question{Question: "Which?"}
	th := &Thread{ID: "t1", Cwd: "/w", Profile: "claude", Decisions: []Decision{{ID: "d1", Kind: DecisionAsk, Async: true, Assignee: Owner, Questions: []Question{q}, CreatedAt: now}}}
	_, _, res, err := Reduce(th, &View{}, Input{Source: FromOwner, Kind: "thread.answer", Thread: "t1", Args: Args{"decisionId": "d1", "answers": map[string]any{"Which?": "A"}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Events) < 2 || res.Events[0].Type != "command" || res.Events[1].Type != "decision.closed" {
		t.Fatalf("events %+v", res.Events)
	}
	if d, _ := res.Events[1].Data.(map[string]any); d["answer"] != "Which? → A" {
		t.Fatalf("events %+v", res.Events)
	}
	for _, e := range res.Effects {
		if e.Kind == EffectAnswer {
			t.Fatalf("the answer went to the process: %+v", e)
		}
	}
}
