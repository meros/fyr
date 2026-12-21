// V0.agy-quota-background: an Antigravity quota read that runs out of time
// backs off instead of coming back a minute later and runs where Place says.
// That the read takes everything it started with it when its time is up is
// tested on agycli.ReadUsage, the reader fyrd wires.
package quota

import (
	"bytes"
	"context"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAgySlowReadBacksOff(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	var slow atomic.Bool
	slow.Store(true)
	c, log := newClock(), &bytes.Buffer{}
	s := svc(c, log, Profile{ID: "agy", Binary: "agy", Spec: &Spec{Kind: KindAgy}})
	s.ReadAgyUsage = func(context.Context, string, string) ([]byte, error) {
		hits.Add(1)
		if slow.Load() {
			return nil, context.DeadlineExceeded
		}
		return []byte(agyFixtureUsage), nil
	}
	get := func(want int32, step string) Status {
		t.Helper()
		st := s.Get(context.Background())[0]
		if n := hits.Load(); n != want {
			t.Fatalf("%s: %d reads, want %d", step, n, want)
		}
		return st
	}
	if st := get(1, "first"); !strings.Contains(st.Error, "in time") {
		t.Fatalf("first: %+v", st)
	}
	c.add(retryShort)
	get(1, "a minute after a slow read") // not another 20 s run a minute later
	c.add(TTL - retryShort)
	get(2, "after TTL")
	c.add(Backoff[0])
	get(2, "the second wait is longer")
	c.add(Backoff[1] - Backoff[0])
	get(3, "after the second wait")
	slow.Store(false)
	c.add(Backoff[2])
	if st := get(4, "answers again"); st.Error != "" || len(st.Windows) == 0 {
		t.Fatalf("after recovery: %+v", st)
	}
	c.add(TTL)
	get(5, "back on TTL") // a success resets the wait
	slow.Store(true)
	c.add(TTL)
	get(6, "slow again")
	c.add(TTL)
	get(7, "the wait starts over at TTL")
}

type placeKey struct{}

func TestAgyReadRunsWherePlaceSays(t *testing.T) {
	t.Parallel()
	c, log := newClock(), &bytes.Buffer{}
	s := svc(c, log, Profile{ID: "agy", Binary: "agy", Spec: &Spec{Kind: KindAgy}})
	s.Place = func(ctx context.Context) context.Context { return context.WithValue(ctx, placeKey{}, "background") }
	var got atomic.Value
	s.ReadAgyUsage = func(ctx context.Context, _, _ string) ([]byte, error) {
		got.Store(ctx.Value(placeKey{}))
		if _, ok := ctx.Deadline(); !ok {
			t.Error("the placed context lost its time limit")
		}
		return []byte(agyFixtureUsage), nil
	}
	if st := s.Get(context.Background())[0]; st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if got.Load() != "background" {
		t.Fatalf("the read ran in %v, not where Place said", got.Load())
	}
}
