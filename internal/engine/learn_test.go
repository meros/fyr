// Decision 0029 S3 (#187): a running job heavier than predicted tells its thread once; the owner resets a learned class.
package engine

import (
	"testing"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core/hostkinds"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

func TestS3HeavierThanPredictedIsToldOnce(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	p := slots.New(2)
	p.Now = e.Now
	e.UseSlots(p)
	a := bareThread(t, e)
	running(e, a)
	p.Acquire(a, resource.Test)
	e.SlotOver = func(owner string) (string, float64, float64, bool) { return "fyr: make test", 80, 50, owner == a }
	guardDeps(t, e)
	e.Tick()
	if !told(e, a, "Your job (fyr: make test) uses ≈ 80 % of this host; Fyr expected ≈ 50 %") {
		th, _ := e.Thread(a)
		t.Fatalf("%+v", th.Feed.Queue)
	}
	th, _ := e.Thread(a)
	n := len(th.Feed.Queue)
	e.Tick()
	if th, _ := e.Thread(a); len(th.Feed.Queue) != n {
		t.Fatal("told twice")
	}
}

func TestS3OwnerResetsAClass(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	p := slots.New(2)
	p.Now = e.Now // one clock for the pool and the engine
	e.UseSlots(p)
	var reset string
	e.JobReset = func(class string) bool { reset = class; return class == "fyr: make test" }
	guardDeps(t, e)
	r := e.Command(api.Cmd{CommandID: "c1", Action: hostkinds.KindJobReset, Args: map[string]any{"class": "fyr: make test"}})
	if !r.OK || reset != "fyr: make test" {
		t.Fatalf("%+v %q", r, reset)
	}
	if r := e.Command(api.Cmd{CommandID: "c2", Action: hostkinds.KindJobReset, Args: map[string]any{"class": "nope"}}); r.OK {
		t.Fatalf("an unknown class: %+v", r)
	}
}
