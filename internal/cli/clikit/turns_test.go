package clikit

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

// scriptedSession drives Turns the way an adapter does: each step is a
// message sent or an event of the CLI, and the session writes what it did
// to a log the test reads.
type scriptedSession struct {
	t        Turns
	canSteer bool
	log      []string
}

func text(s string) []cli.Msg { return []cli.Msg{{"type": "text", "text": s}} }

func (s *scriptedSession) send(id, body string) {
	switch s.t.Route(text(body), s.canSteer) {
	case RouteSteer:
		adopted := s.t.Steer(id)
		s.log = append(s.log, fmt.Sprintf("steer %s adopted=%v", id, adopted))
	case RouteQueue:
		s.t.Enqueue(cli.QueuedMessage{ID: id, Content: text(body)})
		s.log = append(s.log, "queue "+id)
	case RouteStart:
		s.t.Begin(id)
		s.log = append(s.log, "start "+id)
	}
}

// end ends the turn and begins the next queued one, as both adapters do.
func (s *scriptedSession) end() {
	s.log = append(s.log, "end "+strings.Join(s.t.End(), ","))
	if q, ok := s.t.Next(); ok {
		s.t.Begin(q.ID)
		s.log = append(s.log, "start "+q.ID)
	}
}

func (s *scriptedSession) run(step string) {
	f := strings.Fields(step)
	switch f[0] {
	case "send":
		s.send(f[1], strings.Join(f[2:], " "))
	case "self":
		s.log = append(s.log, fmt.Sprintf("self %v", s.t.SelfStart()))
	case "end":
		s.end()
	case "read":
		s.log = append(s.log, "read "+s.t.ReadSteer())
	case "readall":
		s.log = append(s.log, "readall "+strings.Join(s.t.TakeAccepted(), ","))
	case "refuse": // the CLI refused steer f[1]: it goes again first
		s.t.Unsteer(f[1])
		s.t.Requeue(cli.QueuedMessage{ID: f[1]})
		s.log = append(s.log, "requeue "+f[1])
	case "cancel":
		s.log = append(s.log, fmt.Sprintf("cancel %s %v", f[1], s.t.Cancel(f[1])))
	case "release":
		o := map[string]TurnOwner{"self": SelfStarted, "reattached": Reattached}[f[1]]
		s.t.Release(o)
	case "owner":
		s.log = append(s.log, "owner "+[]string{"none", "prompted", "self", "reattached"}[s.t.Owner()])
	default:
		panic("unknown step " + step)
	}
}

func TestTurnsScripted(t *testing.T) {
	cases := []struct {
		name     string
		canSteer bool
		reattach func(*Turns)
		steps    []string
		want     []string
	}{
		{
			name:  "an idle session starts, a busy one queues, the queue runs in order",
			steps: []string{"send a hi", "send b two", "send c three", "end", "end", "end", "owner"},
			want:  []string{"start a", "queue b", "queue c", "end a", "start b", "end b", "start c", "end c", "owner none"},
		},
		{
			name:     "a message during a turn steers it and the turn completes both",
			canSteer: true,
			steps:    []string{"send a hi", "send b more", "send c more", "read", "readall", "end"},
			want:     []string{"start a", "steer b adopted=false", "steer c adopted=false", "read b", "readall c", "end a,b,c"},
		},
		{
			name:     "a CLI that cannot steer queues",
			canSteer: false,
			steps:    []string{"send a hi", "send b more", "end", "end"},
			want:     []string{"start a", "queue b", "end a", "start b", "end b"},
		},
		{
			name:     "a /command waits for the turn's end, and nothing steers past it",
			canSteer: true,
			steps:    []string{"send a hi", "send b /compact", "send c more", "end", "end", "end"},
			want:     []string{"start a", "queue b", "queue c", "end a", "start b", "end b", "start c", "end c"},
		},
		{
			name:     "a steer takes over a turn the CLI began by itself",
			canSteer: true,
			steps:    []string{"self", "self", "owner", "send a hi", "owner", "end"},
			want:     []string{"self true", "self false", "owner self", "steer a adopted=true", "owner prompted", "end a"},
		},
		{
			name:     "a turn the CLI began by itself takes no messages",
			canSteer: false,
			steps:    []string{"self", "send a hi", "end", "end"},
			want:     []string{"self true", "queue a", "end ", "start a", "end a"},
		},
		{
			name:     "a refused steer goes again first, before what was queued",
			canSteer: true,
			steps:    []string{"send a hi", "send b more", "send c /x", "refuse b", "end", "end", "end"},
			want:     []string{"start a", "steer b adopted=false", "queue c", "requeue b", "end a", "start b", "end b", "start c", "end c"},
		},
		{
			name:  "a queued message can be taken back, a started one cannot",
			steps: []string{"send a hi", "send b two", "cancel b", "cancel a", "end", "owner"},
			want:  []string{"start a", "queue b", "cancel b true", "cancel a false", "end a", "owner none"},
		},
		{
			name:     "a reattached turn runs on and its queue starts after it",
			canSteer: false,
			reattach: func(t *Turns) { t.Reattach(true, false, []cli.QueuedMessage{{ID: "q1"}}) },
			steps:    []string{"owner", "send a hi", "release self", "owner", "release reattached", "owner", "end", "end", "end"},
			want:     []string{"owner reattached", "queue a", "owner reattached", "owner none", "end ", "start q1", "end q1", "start a", "end a"},
		},
		{
			name:     "a reattached reactive turn is the CLI's own",
			canSteer: true,
			reattach: func(t *Turns) { t.Reattach(true, true, nil) },
			steps:    []string{"owner", "send a hi", "end"},
			want:     []string{"owner self", "steer a adopted=true", "end a"},
		},
		{
			name:     "a reattached idle session starts at once",
			reattach: func(t *Turns) { t.Reattach(false, true, nil) },
			steps:    []string{"owner", "send a hi"},
			want:     []string{"owner none", "start a"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &scriptedSession{canSteer: tc.canSteer}
			if tc.reattach != nil {
				tc.reattach(&s.t)
			}
			for _, st := range tc.steps {
				s.run(st)
			}
			if !slices.Equal(s.log, tc.want) {
				t.Fatalf("log\n got %q\nwant %q", s.log, tc.want)
			}
		})
	}
}

func TestTurnsBusyAndUnsteer(t *testing.T) {
	var tr Turns
	if tr.Busy() || tr.Active() || tr.Prompted() {
		t.Fatal("a new driver is idle")
	}
	tr.Enqueue(cli.QueuedMessage{ID: "a"})
	if !tr.Busy() || tr.Active() {
		t.Fatal("a queued message makes it busy, not active")
	}
	if q, ok := tr.Next(); !ok || q.ID != "a" {
		t.Fatalf("Next = %v %v", q, ok)
	}
	tr.Begin("a")
	tr.Steer("b")
	tr.Steer("")
	tr.Unsteer("b")
	if tr.Accepted() {
		t.Fatal("an unsteered message is not waiting to be read")
	}
	if got := tr.End(); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("End = %v, want [a]", got)
	}
	tr.Enqueue(cli.QueuedMessage{ID: "x"})
	tr.Begin("")
	if _, ok := tr.Next(); ok {
		t.Fatal("Next while a turn runs")
	}
	if got := tr.Drain(); len(got) != 1 || tr.Queued() != 0 {
		t.Fatalf("Drain = %v, queued %d", got, tr.Queued())
	}
}
