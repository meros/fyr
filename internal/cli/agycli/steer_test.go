package agycli

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

// steerRun starts a session on the fake agy of version, runs "steerable",
// sends "skip the build" once the turn started, and returns every event
// until the turn's result.
func steerRun(t *testing.T, version string) []cli.Event {
	t.Helper()
	return steerRunOn(t, version, "steerable", func(cli.Event) bool {
		return true
	})
}

// steerRunOn runs prompt and sends "skip the build" once the turn started and
// an event came for which ready says so, in either order.
func steerRunOn(t *testing.T, version, prompt string, ready func(cli.Event) bool) []cli.Event {
	t.Helper()
	l := fakeLaunch(t)
	l.Env = append(l.Env, "FYR_FAKE_AGY_VERSION="+version)
	sess, err := Adapter{}.Start(l, cli.Handlers{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Kill(); <-sess.Done() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := sess.Initialize(ctx, cli.Checkpoints{}); err != nil {
		t.Fatal(err)
	}
	if err := sess.SendUser([]cli.Msg{{"type": "text", "text": prompt}}, "m1"); err != nil {
		t.Fatal(err)
	}
	var evs []cli.Event
	sent, started, isReady := false, false, false
	deadline := time.After(10 * time.Second)
	for {
		select {
		case b, ok := <-sess.Events():
			if !ok {
				t.Fatalf("events closed before the result: %#v", evs)
			}
			for _, ev := range b.Events {
				evs = append(evs, ev)
				if d, ok := ev.(cli.Delivery); ok && d.MessageID == "m1" && d.State == cli.Started {
					started = true
				}
				if ready(ev) {
					isReady = true
				}
				if started && isReady && !sent {
					sent = true
					if err := sess.SendUser([]cli.Msg{{"type": "text", "text": "skip the build"}}, "m2"); err != nil {
						t.Fatal(err)
					}
				}
				if _, ok := ev.(cli.TurnEnded); ok {
					return evs
				}
			}
		case <-deadline:
			t.Fatalf("no result; events so far: %#v", evs)
		}
	}
}

func states(evs []cli.Event, id string) []cli.DeliveryState {
	var out []cli.DeliveryState
	for _, ev := range evs {
		if d, ok := ev.(cli.Delivery); ok && d.MessageID == id {
			out = append(out, d.State)
		}
	}
	return out
}

func texts(evs []cli.Event) []string {
	var out []string
	for _, ev := range evs {
		if m, ok := ev.(cli.Message); ok && m.Role == cli.Assistant {
			if s := m.PlainText(); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// V0.agy-prompt-steer: on agy 1.5+, a message sent during a turn goes to the
// agent at once as another prompt and steers the turn. The open prompt's
// end_turn does not end the turn; the steer is accepted, read when the step
// the agent was on ends, and the turn ends once, with the steer's answer.
func TestACPSteerReadsAtTheNextStep(t *testing.T) {
	t.Parallel()
	evs := steerRun(t, "1.5.13")
	var ended []cli.TurnEnded
	var reads cli.Reads
	for _, ev := range evs {
		switch e := ev.(type) {
		case cli.TurnEnded:
			ended = append(ended, e)
		case cli.SessionStarted:
			reads = e.Reads
		}
	}
	if reads != cli.ReadsAtStep {
		t.Fatalf("the session says it reads at %q, want step", reads)
	}
	if len(ended) != 1 || ended[0].Reason != "success" || ended[0].IsError {
		t.Fatalf("turn ends %+v, want one success (no cancel, no early end)", ended)
	}
	if ended[0].Usage == nil {
		t.Fatal("the result lost the steer's usage")
	}
	if got, want := states(evs, "m2"), []cli.DeliveryState{cli.Accepted, cli.Started, cli.Completed}; !slices.Equal(got, want) {
		t.Fatalf("m2 states %v, want %v", got, want)
	}
	if got := states(evs, "m1"); !slices.Equal(got, []cli.DeliveryState{cli.Started, cli.Completed}) {
		t.Fatalf("m1 states %v", got)
	}
	if got, want := texts(evs), []string{"before", "steered:skip the build"}; !slices.Equal(got, want) {
		t.Fatalf("assistant messages %q, want the reply before the steer apart from the one after it %q", got, want)
	}
}

// V0.agy-steer-read-idle: a steer sent while the agent waits on a command it
// started (its step ended) is read by the agent's next output. The message is
// read before that answer, so the answer never stands above the question.
func TestACPSteerWhileWaitingOnAToolIsReadAtOnce(t *testing.T) {
	t.Parallel()
	evs := steerRunOn(t, "1.5.26", "steer-while-tool", func(ev cli.Event) bool {
		m, ok := ev.(cli.Message)
		if !ok {
			return false
		}
		for _, b := range m.Blocks {
			if _, ok := b.(cli.ToolCall); ok {
				return true
			}
		}
		return false
	})
	read, answer := -1, -1
	for i, ev := range evs {
		if d, ok := ev.(cli.Delivery); ok && d.MessageID == "m2" && d.State == cli.Started && read < 0 {
			read = i
		}
		if m, ok := ev.(cli.Message); ok && m.Role == cli.Assistant && strings.Contains(m.PlainText(), "answer:") && answer < 0 {
			answer = i
		}
	}
	if read < 0 || answer < 0 {
		t.Fatalf("read at %d, answer at %d; events %#v", read, answer, evs)
	}
	if read > answer {
		t.Fatalf("m2 read at event %d, after the agent's answer to it at %d: the answer stands above the question", read, answer)
	}
	if got, want := states(evs, "m2"), []cli.DeliveryState{cli.Accepted, cli.Started, cli.Completed}; !slices.Equal(got, want) {
		t.Fatalf("m2 states %v, want %v", got, want)
	}
	var ended []cli.TurnEnded
	for _, ev := range evs {
		if e, ok := ev.(cli.TurnEnded); ok {
			ended = append(ended, e)
		}
	}
	if len(ended) != 1 || ended[0].Reason != "success" {
		t.Fatalf("turn ends %+v, want one success", ended)
	}
}

// V0.agy-prompt-steer: an agy before 1.5 queues a prompt sent during a turn,
// so the adapter keeps it until the turn ends and says the session reads at
// the turn's end.
func TestACPOldAgyQueuesInsteadOfSteering(t *testing.T) {
	t.Parallel()
	l := fakeLaunch(t)
	l.Env = append(l.Env, "FYR_FAKE_AGY_VERSION=1.4.2")
	sess, err := Adapter{}.Start(l, cli.Handlers{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Kill(); <-sess.Done() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := sess.Initialize(ctx, cli.Checkpoints{}); err != nil {
		t.Fatal(err)
	}
	if err := sess.SendUser([]cli.Msg{{"type": "text", "text": "slow"}}, "m1"); err != nil {
		t.Fatal(err)
	}
	var reads cli.Reads
	for b := range sess.Events() {
		for _, ev := range b.Events {
			if s, ok := ev.(cli.SessionStarted); ok {
				reads = s.Reads
			}
		}
		if reads != "" {
			break
		}
	}
	if reads != cli.ReadsAtTurnEnd {
		t.Fatalf("an old agy says it reads at %q, want turn", reads)
	}
	if err := sess.SendUser([]cli.Msg{{"type": "text", "text": "later"}}, "m2"); err != nil {
		t.Fatal(err)
	}
	for b := range sess.Events() {
		for _, ev := range b.Events {
			if d, ok := ev.(cli.Delivery); ok && d.MessageID == "m2" {
				if d.State != cli.Queued {
					t.Fatalf("m2 %s, want queued", d.State)
				}
				return
			}
		}
	}
}

func TestSteersWithPrompt(t *testing.T) {
	t.Parallel()
	for v, want := range map[string]bool{
		"1.5.26": true, "1.5.0": true, "v1.6.1": true, "2.0.0": true, "1.5.0-rc1": true,
		"1.4.9": false, "1.4": false, "": false, "dev": false, "0.9.0": false,
	} {
		if got := SteersWithPrompt(v); got != want {
			t.Errorf("SteersWithPrompt(%q) = %v, want %v", v, got, want)
		}
	}
}

// V0.agy-steer-reply-stored: the agent answers a steer while a command it
// started runs in the background, then holds the steer's prompt open and
// says nothing more. The answer it streamed is shown when its step ends,
// not kept until a stopReason that may never come.
func TestACPSteerReplyShownWithoutItsStopReason(t *testing.T) {
	t.Parallel()
	l := fakeLaunch(t)
	l.Env = append(l.Env, "FYR_FAKE_AGY_VERSION=1.5.26")
	sess, err := Adapter{}.Start(l, cli.Handlers{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Kill(); <-sess.Done() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := sess.Initialize(ctx, cli.Checkpoints{}); err != nil {
		t.Fatal(err)
	}
	if err := sess.SendUser([]cli.Msg{{"type": "text", "text": "steer-quiet"}}, "m1"); err != nil {
		t.Fatal(err)
	}
	var evs []cli.Event
	sent := false
	deadline := time.After(5 * time.Second)
	for {
		select {
		case b, ok := <-sess.Events():
			if !ok {
				t.Fatalf("events closed: %#v", evs)
			}
			for _, ev := range b.Events {
				evs = append(evs, ev)
				if _, ok := ev.(cli.TurnEnded); ok {
					t.Fatalf("the turn ended though the agent still holds the steer's prompt: %#v", evs)
				}
			}
			if !sent && slices.Contains(states(evs, "m1"), cli.Started) {
				sent = true
				if err := sess.SendUser([]cli.Msg{{"type": "text", "text": "status?"}}, "m2"); err != nil {
					t.Fatal(err)
				}
			}
			if slices.Contains(texts(evs), "status: the gate still runs") {
				if got := states(evs, "m2"); !slices.Equal(got, []cli.DeliveryState{cli.Accepted, cli.Started}) {
					t.Fatalf("m2 states %v, want accepted then read", got)
				}
				return
			}
		case <-deadline:
			t.Fatalf("the reply to the steer was never shown; assistant messages %q", texts(evs))
		}
	}
}
