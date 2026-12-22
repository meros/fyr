package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/hostload"
	"github.com/meros/fyr/internal/store"
)

// SPEC 0.5 V0.80: GET /api/load is this host's load, named, as a list of one.
func TestV080LoadEndpoint(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	proc := t.TempDir()
	os.WriteFile(filepath.Join(proc, "loadavg"), []byte("3.50 2.00 1.00 1/10 1\n"), 0o644)
	s := &Server{Engine: engine.New(st), Host: "laptop", Load: &hostload.Sampler{Proc: proc, Cores: 8}}
	hs := httptest.NewServer(s.Handler())
	defer hs.Close()
	var got []map[string]any
	if err := json.NewDecoder(do(t, "GET", hs.URL+"/api/load", "", nil, "").Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["host"] != "laptop" || got[0]["cores"] != 8.0 || got[0]["cgroups"] != false {
		t.Fatalf("%v", got)
	}
	if l := got[0]["load"].([]any); l[0] != 3.5 {
		t.Fatalf("load %v", l)
	}
	if th, ok := got[0]["threads"].([]any); !ok || len(th) != 0 {
		t.Fatalf("threads %v", got[0]["threads"])
	}
}

// V0.heavy-queue: GET /api/load carries the host's one queue of heavy jobs, with each waiting one's estimate from its
// class's learned wall time, and GET /api/threads/{id}/load the thread's own entry.
func TestHeavyQueueInTheLoad(t *testing.T) {
	t.Parallel()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	proc := t.TempDir()
	os.WriteFile(filepath.Join(proc, "loadavg"), []byte("1.00 1.00 1.00 1/10 1\n"), 0o644)
	at := time.Now().Add(-time.Minute)
	queue := func() []resource.QueueEntry {
		return []resource.QueueEntry{
			{Thread: "t_run", State: resource.QueueRunning, Class: "c", Since: at},
			{Thread: "t_wait", State: resource.QueueQueued, Class: "c", Place: 1, Since: at, Why: "no room"},
		}
	}
	eng := engine.New(st)
	s := &Server{Engine: eng, Host: "laptop", Load: &hostload.Sampler{Proc: proc, Cores: 8, Queue: queue}}
	hs := httptest.NewServer(s.Handler())
	defer hs.Close()
	var got []struct {
		Queue []resource.QueueEntry `json:"queue"`
	}
	if err := json.NewDecoder(do(t, "GET", hs.URL+"/api/load", "", nil, "").Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0].Queue) != 2 || got[0].Queue[1].Thread != "t_wait" || got[0].Queue[1].State != resource.QueueQueued || got[0].Queue[1].Place != 1 || got[0].Queue[1].Why != "no room" {
		t.Fatalf("%+v", got)
	}
	var one struct {
		Queue *resource.QueueEntry `json:"queue"`
	}
	if err := json.NewDecoder(do(t, "GET", hs.URL+"/api/threads/t_wait/load", "", nil, "").Body).Decode(&one); err != nil {
		t.Fatal(err)
	}
	if one.Queue == nil || one.Queue.Thread != "t_wait" || one.Queue.Place != 1 {
		t.Fatalf("the thread's entry: %+v", one.Queue)
	}
}
