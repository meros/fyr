package server

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
)

// V0.round-measure: the first beat of a visit counts; beats that only say
// "still here" do not.
func TestOpensOncePerVisit(t *testing.T) {
	t.Parallel()
	var o opens
	now := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	step := func(d time.Duration) { now = now.Add(d) }
	count := 0
	beat := func(dev, th string, on bool) {
		if o.beat(dev, th, on, now) {
			count++
		}
	}
	for range 5 {
		beat("dev1", "a", true)
		step(20 * time.Second)
	}
	if count != 1 {
		t.Fatalf("five beats of one visit: %d opens", count)
	}
	beat("dev2", "a", true) // another device
	beat("dev1", "a", false)
	beat("dev1", "b", true)
	beat("dev1", "b", false)
	beat("dev1", "a", true) // back to a
	beat("dev1", "b", true) // a switch without the off for a
	if count != 5 {
		t.Fatalf("devices and switches: %d opens, want 5", count)
	}
	beat("dev1", "a", false) // an off for a thread it no longer shows changes nothing
	beat("dev1", "b", true)
	if count != 5 {
		t.Fatalf("a stale off: %d opens, want 5", count)
	}
	step(openGap) // a closed lid, then the same thread
	beat("dev1", "b", true)
	if count != 6 {
		t.Fatalf("after a gap: %d opens, want 6", count)
	}
}

// Through the focus route: beats of one visit are one thread.opened event.
func TestFocusWritesOneOpen(t *testing.T) {
	t.Parallel()
	hs, e := newServer(t)
	id := e.Command(api.Cmd{CommandID: "c", Action: "thread.create", Args: core.Args{"cwd": t.TempDir(), "text": "x"}}).ThreadID
	hdr := map[string]string{"X-Fyr": "1", "Content-Type": "application/json"}
	for range 3 {
		if r := do(t, "POST", hs.URL+"/api/threads/"+id+"/focus", "", hdr, `{"device":"d1"}`); r.StatusCode != 204 {
			t.Fatalf("focus: %d", r.StatusCode)
		}
	}
	evs, _ := e.Events(id, 0, 500)
	n := 0
	for _, ev := range evs {
		if ev.Type == core.KindThreadOpened {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d thread.opened events, want 1", n)
	}
}
