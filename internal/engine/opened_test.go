package engine

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
)

func openedEngine(t *testing.T) (*Engine, func(time.Duration), func(string) []map[string]any, string, string) {
	t.Helper()
	dir := t.TempDir()
	st, _ := store.Open(filepath.Join(dir, "db"))
	t.Cleanup(func() { st.Close() })
	e := New(st)
	now := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	e.SetNow(clock)
	a := e.Command(api.Cmd{CommandID: "a", Action: "thread.create", Args: core.Args{"cwd": dir, "text": "x"}})
	b := e.Command(api.Cmd{CommandID: "b", Action: "thread.create", Args: core.Args{"cwd": dir, "text": "y"}})
	opened := func(id string) []map[string]any {
		evs, _ := e.Events(id, 0, 500)
		var out []map[string]any
		for _, ev := range evs {
			if ev.Type == core.KindThreadOpened {
				var m map[string]any
				json.Unmarshal(ev.Data, &m)
				out = append(out, m)
			}
		}
		return out
	}
	return e, func(d time.Duration) { now = now.Add(d) }, opened, a.ThreadID, b.ThreadID
}

// V0.round-measure: a thread open is one event with the device and who
// acted; it is not news: it keeps the thread's UpdatedAt, and the agent hears nothing.
func TestThreadOpenedQuiet(t *testing.T) {
	t.Parallel()
	e, tick, opened, a, _ := openedEngine(t)
	th, _ := e.Thread(a)
	before := th.UpdatedAt
	queue := len(th.Feed.Queue)
	tick(time.Minute)
	if _, err := e.Apply(core.Input{Source: core.FromOwner, Kind: core.KindThreadOpened, Thread: a, Args: core.ThreadOpenedArgs{Device: "dev1"}, Actor: "device:dev1"}); err != nil {
		t.Fatal(err)
	}
	if got := opened(a); len(got) != 1 || got[0]["device"] != "dev1" || got[0]["actor"] != "device:dev1" {
		t.Fatalf("events: %v", got)
	}
	th, _ = e.Thread(a)
	if !th.UpdatedAt.Equal(before) || len(th.Feed.Queue) != queue {
		t.Fatalf("updatedAt %v → %v, feed %d → %d", before, th.UpdatedAt, queue, len(th.Feed.Queue))
	}
}

// A command's origin "round" or "notification" is on its event; another value is dropped.
func TestCommandOrigin(t *testing.T) {
	t.Parallel()
	e, _, _, a, _ := openedEngine(t)
	for _, c := range []api.Cmd{
		{CommandID: "r", Action: "thread.rename", ThreadID: a, Args: core.Args{"title": "one"}, Origin: "round"},
		{CommandID: "n", Action: "thread.rename", ThreadID: a, Args: core.Args{"title": "four"}, Origin: "notification"},
		{CommandID: "s", Action: "thread.rename", ThreadID: a, Args: core.Args{"title": "two"}, Origin: "elsewhere"},
		{CommandID: "t", Action: "thread.rename", ThreadID: a, Args: core.Args{"title": "three"}},
	} {
		if r := e.Command(c); !r.OK {
			t.Fatalf("%s: %s", c.CommandID, r.Error)
		}
	}
	evs, _ := e.Events(a, 0, 500)
	origin := map[string]any{}
	for _, ev := range evs {
		if ev.Type != "command" {
			continue
		}
		var m map[string]any
		json.Unmarshal(ev.Data, &m)
		origin[m["commandId"].(string)] = m["origin"]
	}
	if origin["r"] != "round" || origin["n"] != "notification" || origin["s"] != nil || origin["t"] != nil {
		t.Fatalf("origins: %v", origin)
	}
}
