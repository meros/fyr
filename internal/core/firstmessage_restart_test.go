package core

import "testing"

// V0.first-message-restart: a restart that kept no process loses the
// messages a process had, but sends again the ones no process ever got,
// and a start that waited only for those does not fail.
func TestRestartResendsPendingMessages(t *testing.T) {
	t.Parallel()
	now := t0
	th := &Thread{ID: "t1"}
	th.Starting = &now
	th.Outbox = []OutMsg{{ID: "m1", State: "sent", Text: "first words", From: "t_other", Attachments: []string{"a1"}, Pending: true}}
	th, _, res, err := Reduce(th, nil, Input{Source: Observer(ObsHost), Kind: KindHostRestarted, Thread: th.ID, Args: RestartArgs{}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if th.Failure != nil || th.Starting == nil || len(th.Outbox) != 1 {
		t.Fatalf("failure %+v starting %v outbox %+v", th.Failure, th.Starting, th.Outbox)
	}
	if len(res.Effects) != 1 {
		t.Fatalf("effects %+v", res.Effects)
	}
	ef := res.Effects[0]
	if ef.Kind != EffectSend || !ef.AsSend().Resend || ef.AsSend().MessageID != "m1" || ef.AsSend().Text != "first words" || ef.AsSend().From != "t_other" || len(ef.AsSend().Attachments) != 1 {
		t.Fatalf("resend %+v", ef)
	}

	// A message a process had is lost with it; the pending one is not.
	th = &Thread{ID: "t2"}
	th.Running = true
	th.Outbox = []OutMsg{{ID: "m1", State: "sent"}, {ID: "m2", State: "sent", Text: "later", Pending: true}}
	th, _, res, err = Reduce(th, nil, Input{Source: Observer(ObsHost), Kind: KindHostRestarted, Thread: th.ID, Args: RestartArgs{}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(th.Outbox) != 1 || th.Outbox[0].ID != "m2" || len(res.Effects) != 1 || res.Effects[0].AsSend().MessageID != "m2" {
		t.Fatalf("outbox %+v effects %+v", th.Outbox, res.Effects)
	}
	if th.Failure == nil || th.Failure.Class != "restart" {
		t.Fatalf("the run that died is not failed: %+v", th.Failure)
	}
	lost := false
	for _, ev := range res.Events {
		if d, ok := ev.Data.(map[string]any); ok && ev.Type == "message.state" && d["id"] == "m1" && d["state"] == "lost" {
			lost = true
		}
	}
	if !lost {
		t.Fatalf("m1 not lost: %+v", res.Events)
	}

	// A kept process: the pending message is sent to it, the row Starting.
	th = &Thread{ID: "t3"}
	th.Outbox = []OutMsg{{ID: "m1", State: "sent", Text: "hi", Pending: true}}
	th, _, res, err = Reduce(th, nil, Input{Source: Observer(ObsHost), Kind: KindHostRestarted, Thread: th.ID, Args: RestartArgs{Kept: true}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if th.Starting == nil || len(th.Outbox) != 1 || len(res.Effects) != 1 || !res.Effects[0].AsSend().Resend {
		t.Fatalf("kept: starting %v outbox %+v effects %+v", th.Starting, th.Outbox, res.Effects)
	}
}
