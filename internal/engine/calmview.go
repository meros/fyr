package engine

import (
	"errors"
	"log"
	"time"

	"github.com/meros/fyr/internal/calmline"
	"github.com/meros/fyr/internal/core"
)

// The calm line as the owner sees it, and the owner's presses on it
// (V0.calm-line-view): host.calmLine {thread, action}.

// The actions of host.calmLine.
const (
	CalmFirst = "first" // move the entry first
	CalmEnd   = "end"   // end the quiet that clears or runs
	CalmDrop  = "drop"  // take the entry out of the line
)

// ErrNotInCalmLine: the thread has no such entry (it went, or another press
// got there first).
var ErrNotInCalmLine = errors.New("this thread is no longer in the line")

// View is the line now: who has or gets the quiet, then the waiting ones in
// their order.
func (c *CalmLine) View() []calmline.View {
	es := []calmline.Entry{}
	c.e.mu.Lock()
	for id, t := range c.e.threads {
		for _, w := range core.HostIdleWaits(t) {
			es = append(es, entryOf(id, w))
		}
	}
	c.e.mu.Unlock()
	calmline.Order(es)
	held := 0
	if c.e.Slots != nil {
		for _, w := range c.e.Slots.View().Waiting {
			if c.HoldWhy(w) != "" {
				held++
			}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []calmline.View{}
	q := &c.quiet.turns
	if q.Phase == calmline.On {
		until := q.Until
		out = append(out, calmline.View{Thread: q.Thread, Kind: calmline.Quiet, State: calmline.HasQuiet, Since: q.From, Until: &until, Held: held})
	}
	place := 0
	for _, x := range es {
		v := calmline.View{Thread: x.Thread, Kind: x.Kind, State: calmline.Waiting, Since: x.Since, Minutes: int(x.Need / time.Minute), First: !x.First.IsZero(), Why: c.why[x.Thread+" "+string(x.Kind)]}
		if x.Kind == calmline.Quiet && x.Thread == q.Thread {
			if q.Phase == calmline.On {
				continue
			}
			until := q.Until
			v.State, v.Until, v.Why, v.Held = calmline.Clearing, &until, "", held
			out = append([]calmline.View{v}, out...)
			continue
		}
		place++
		v.Place = place
		out = append(out, v)
	}
	return out
}

func entryOf(id string, w core.HostIdleWait) calmline.Entry {
	return calmline.Entry{Thread: id, Kind: calmline.Kind(w.For), Calm: time.Duration(w.Ms) * time.Millisecond, Since: w.Since, OnBattery: w.OnBattery, Need: time.Duration(w.Minutes) * time.Minute, First: w.First}
}

// Press is the owner's press on thread's entry.
func (c *CalmLine) Press(thread, action string) error {
	switch action {
	case CalmFirst:
		_, err := c.e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindCalmFirst, Thread: thread})
		if err != nil {
			return ErrNotInCalmLine
		}
	case CalmEnd:
		c.mu.Lock()
		phase, mine := c.quiet.turns.Phase, c.quiet.turns.Thread == thread
		if mine && phase == calmline.Clear {
			c.quiet.turns.Stop(c.e.Now())
			c.releaseLocked()
		}
		c.mu.Unlock()
		switch {
		case !mine || phase == calmline.None:
			return ErrNotInCalmLine
		case phase == calmline.Clear:
			c.fill()
		default:
			c.finishAs("the owner ended it", "The owner ended it early. ", true)
		}
	case CalmDrop:
		t, ok := c.e.Thread(thread)
		if !ok {
			return ErrNotInCalmLine
		}
		n := 0
		for _, id := range core.HostIdleRules(&t) {
			if _, err := c.e.Apply(core.Input{Source: core.FromOwner, Kind: core.KindCancelWait, Thread: thread, Args: core.Args{"rule": id}}); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			return ErrNotInCalmLine
		}
	}
	log.Printf("calm line: the owner pressed %s thread=%s", action, thread)
	return nil
}
