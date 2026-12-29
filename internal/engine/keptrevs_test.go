package engine

// V0.revs-across-restart: a thread the restart did not change keeps its rev.

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
)

// restart stops the engine as fyrd does and loads another on the same store.
func (r *coldRig) restart(stop bool) {
	r.t.Helper()
	if stop {
		r.e.Close()
	}
	r.st.Close()
	st, err := store.Open(r.db)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { st.Close() })
	*r.now = r.now.Add(time.Minute)
	after := r.e.ColdAfter
	r.st, r.e = st, New(st)
	r.e.SetNow(func() time.Time { return readClock(r.now) })
	r.e.ColdAfter = after
	if err := r.e.Load(); err != nil {
		r.t.Fatal(err)
	}
}

func (r *coldRig) revs() map[string]int64 {
	out := map[string]int64{}
	for _, e := range r.e.Index() {
		out[e.ID] = e.Rev
	}
	return out
}

func keptRig(t *testing.T) *coldRig {
	at := coldT0.Add(-3 * coldWeek)
	settled := func(id string) *core.Thread {
		th := &core.Thread{ID: id, Title: id, CreatedAt: at, UpdatedAt: at, Cwd: "/acme"}
		th.Settle.At = &at
		return th
	}
	open := &core.Thread{ID: "t_open", Title: "open", CreatedAt: at, UpdatedAt: at, Cwd: "/acme"}
	r := newColdRig(t, coldT0, coldWeek, nil, settled("t_a"), settled("t_b"), open)
	if !r.isCold("t_a") || !r.isCold("t_b") || r.isCold("t_open") {
		t.Fatal("the rig needs two cold threads and a live one")
	}
	r.cmd("thread.rename", "t_open", core.Args{"title": "open"})
	return r
}

func TestThreadsKeepTheirRevsOverARestart(t *testing.T) {
	r := keptRig(t)
	r.e.SetThreadUsage("t_open", api.Usage{}) // the meter gives it to a loaded engine
	was := r.revs()
	r.restart(true)
	now := r.revs()
	for _, id := range []string{"t_a", "t_b", "t_open"} { // two rows and one kept whole
		if now[id] != was[id] {
			t.Errorf("%s: rev %d, then %d", id, was[id], now[id])
		}
	}
	// Again: the kept revs are stored anew at each stop.
	r.restart(true)
	if again := r.revs(); again["t_a"] != was["t_a"] {
		t.Errorf("the second restart moved it: %d, then %d", was["t_a"], again["t_a"])
	}
	// A change after it gives a higher rev than any before.
	if rep := r.cmd("thread.rename", "t_a", core.Args{"title": "new"}); !rep.OK {
		t.Fatalf("rename: %+v", rep)
	}
	if got := r.revs()["t_a"]; got <= max(now["t_a"], now["t_b"], now["t_open"]) {
		t.Errorf("rev %d after a change, want above %v", got, now)
	}
}

// What a client would see of the thread changed over the restart (its record, or
// how a new build shows it): the rev moves.
func TestAChangedThreadGetsANewRev(t *testing.T) {
	r := keptRig(t)
	was := r.revs()
	r.e.Close()
	th, err := r.st.Thread("t_open")
	if err != nil {
		t.Fatal(err)
	}
	th.Title = "other"
	if _, err := r.st.Write(func(tx *store.Tx) error { return tx.PutThread(th) }); err != nil {
		t.Fatal(err)
	}
	r.restart(false)
	now := r.revs()
	if now["t_open"] <= was["t_open"] || now["t_b"] != was["t_b"] {
		t.Errorf("revs %v, then %v: want t_open moved and t_b kept", was, now)
	}
}

// A run that the restart ended is a change: the thread fails, and clients read it.
func TestAnEndedRunGetsANewRev(t *testing.T) {
	r := keptRig(t)
	r.e.Close()
	th, err := r.st.Thread("t_open")
	if err != nil {
		t.Fatal(err)
	}
	th.Running = true
	if _, err := r.st.Write(func(tx *store.Tx) error { return tx.PutThread(th) }); err != nil {
		t.Fatal(err)
	}
	was := r.revs()
	r.restart(false)
	if now := r.revs(); now["t_open"] <= was["t_open"] || now["t_a"] != was["t_a"] {
		t.Errorf("revs %v, then %v: want t_open moved and t_a kept", was, now)
	}
}

// A host that died without a stop has no revs to give back: those of the stop
// before are used once, so none is older than what a client may have.
func TestKeptRevsAreUsedOnce(t *testing.T) {
	r := keptRig(t)
	r.restart(true)
	was := r.revs()
	r.restart(false)
	if now := r.revs(); now["t_a"] <= was["t_a"] {
		t.Errorf("after a crash t_a kept rev %d", now["t_a"])
	}
}
