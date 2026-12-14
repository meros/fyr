package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
)

// V0.cold-threads-engine: the engine keeps a long-settled thread as its row.

const coldWeek = 7 * 24 * time.Hour

var coldT0 = time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)

// coldRig is an engine on a store seeded with threads, its clock at *now.
type coldRig struct {
	t   *testing.T
	e   *Engine
	st  *store.Store
	db  string
	now *time.Time
	n   int
}

// newColdRig seeds a store with threads (and projects), then loads an
// engine on it at now with ColdAfter after.
func newColdRig(t *testing.T, now time.Time, after time.Duration, ps []*core.Project, ts ...*core.Thread) *coldRig {
	t.Helper()
	SerialCheckEveryApply = false
	t.Cleanup(func() { SerialCheckEveryApply = true })
	db := filepath.Join(t.TempDir(), "fyr.db")
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Write(func(tx *store.Tx) error {
		for _, p := range ps {
			if err := tx.PutProject(p); err != nil {
				return err
			}
		}
		for _, th := range ts {
			if err := tx.PutThread(th); err != nil {
				return err
			}
			if err := tx.PutView(&core.View{User: core.Owner, Entity: th.ID, SeenAt: th.UpdatedAt}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r := &coldRig{t: t, st: st, db: db, now: &now}
	r.e = New(st)
	r.e.SetNow(func() time.Time { return readClock(r.now) })
	r.e.ColdAfter = after
	if err := r.e.Load(); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *coldRig) cmd(action, thread string, args core.Args) api.Reply {
	r.t.Helper()
	r.n++
	return r.e.Command(api.Cmd{CommandID: fmt.Sprintf("%s-%d", action, r.n), Action: action, ThreadID: thread, Args: args})
}

func (r *coldRig) isCold(id string) bool {
	r.e.mu.Lock()
	defer r.e.mu.Unlock()
	_, live := r.e.threads[id]
	_, view := r.e.views[id]
	_, stored := r.e.stored[id]
	if r.e.cold[id] != nil && (live || view || stored) {
		r.t.Fatalf("thread %s is cold and kept whole too", id)
	}
	return r.e.cold[id] != nil
}

// storedRows is the store's threads, views and events, as text.
func storedRows(t *testing.T, st *store.Store) (threads, views map[string]string, events []string) {
	t.Helper()
	ts, err := st.Threads()
	if err != nil {
		t.Fatal(err)
	}
	threads = map[string]string{}
	views = map[string]string{}
	for _, th := range ts {
		threads[th.ID] = coldJSON(th)
		if v, _ := st.View(core.Owner, th.ID); v != nil {
			views[th.ID] = coldJSON(v)
		}
		evs, err := st.EventsFor(th.ID, 0, 100000, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range evs {
			events = append(events, fmt.Sprintf("%d %s %s %s %s", ev.Seq, ev.At.UTC().Format(time.RFC3339Nano), ev.Subject, ev.Type, ev.Data))
		}
	}
	return
}

// rawThread is the stored bytes of one thread.
func rawThread(t *testing.T, db, id string) string {
	t.Helper()
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	th, err := st.Thread(id)
	if err != nil || th == nil {
		t.Fatalf("thread %s: %v", id, err)
	}
	return coldJSON(th)
}

func ptrTime(t time.Time) *time.Time { return &t }

// settledAt is a thread settled at at, in cwd, with a landed code change
// whose PR merged then; the change carries fields a row does not keep.
func settledAt(id, cwd string, at time.Time) *core.Thread {
	n := len(id)
	return &core.Thread{ID: id, Title: "Thread " + id, Cwd: cwd, Owner: core.Owner, Visibility: "private", Profile: "fake",
		CreatedAt: at.Add(-time.Hour), UpdatedAt: at, ActivityAt: at, Settle: core.Settle{At: ptrTime(at)}, MainChange: "c-" + id,
		Changes: []core.Change{{ID: "c-" + id, Key: "k", Kind: core.KindCode, Title: "Fix", Branch: "b-" + id, Phase: core.PhaseLanded,
			Label: "full only", Targets: []string{"repo:acme/app"}, CreatedAt: at.Add(-time.Hour), UpdatedAt: at, LandedAt: ptrTime(at),
			Workspace: &core.Workspace{Path: cwd + "/wt-" + id, MadeByFyr: true}, Done: &core.DoneMark{At: at, Reason: "merged"},
			PR: &core.PR{URL: fmt.Sprintf("https://github.com/acme/app/pull/%d", n), Repo: "acme/app", Number: n, State: "MERGED",
				Checks: core.ChecksPass, Branch: "b-" + id, Head: "aaaaaaa" + id, MergeSHA: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MergedAt: ptrTime(at)}}}}
}

func TestColdLoadSlims(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	live := &core.Thread{ID: "t_live", Title: "live", Cwd: cwd, Owner: core.Owner, Profile: "fake", CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour)}
	r := newColdRig(t, now, coldWeek, nil, settledAt("t_a", cwd, coldT0), settledAt("t_b", cwd, coldT0), settledAt("t_new", cwd, now.Add(-24*time.Hour)), live)
	for id, want := range map[string]bool{"t_a": true, "t_b": true, "t_new": false, "t_live": false} {
		if got := r.isCold(id); got != want {
			t.Errorf("%s cold = %v, want %v", id, got, want)
		}
	}
	idx := map[string]string{}
	for _, x := range r.e.Index() {
		idx[x.ID] = x.State
	}
	if len(idx) != 4 || idx["t_a"] != string(core.Settled) {
		t.Fatalf("index: %v", idx)
	}
	cold := 0
	for _, d := range r.e.Snapshot() {
		if d.Cold {
			cold++
			if d.Attention.State != core.Settled || d.SettledAt == nil || len(d.Changes) != 1 || d.Changes[0].PR == nil || d.PR == nil || d.Unavailable == nil {
				t.Errorf("cold DTO %s: %+v", d.ID, d)
			}
			if d.Changes[0].Label != "" {
				t.Errorf("cold DTO %s carries the full change", d.ID)
			}
		}
	}
	if cold != 2 {
		t.Fatalf("cold DTOs: %d", cold)
	}
}

// The cold pass writes nothing: the stored rows stay byte for byte, no
// event is added.
func TestColdPassWritesNothing(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	r := newColdRig(t, now, 0, nil, settledAt("t_a", cwd, coldT0), settledAt("t_b", cwd, coldT0))
	th0, v0, ev0 := storedRows(t, r.st)
	r.e.ColdAfter = coldWeek
	r.e.coldPass()
	if !r.isCold("t_a") || !r.isCold("t_b") {
		t.Fatal("not cold")
	}
	th1, v1, ev1 := storedRows(t, r.st)
	if fmt.Sprint(th0) != fmt.Sprint(th1) || fmt.Sprint(v0) != fmt.Sprint(v1) || strings.Join(ev0, "\n") != strings.Join(ev1, "\n") {
		t.Fatalf("the cold pass changed the store")
	}
}

// An Input on a cold thread thaws it and stores the full record with the
// change.
func TestColdApplyStoresFull(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	r := newColdRig(t, now, coldWeek, nil, settledAt("t_a", cwd, coldT0), settledAt("t_b", cwd, coldT0))
	if !r.isCold("t_a") || !r.isCold("t_b") {
		t.Fatal("not cold")
	}
	_, _, ev0 := storedRows(t, r.st)
	if rep := r.cmd("thread.unsettle", "t_a", nil); !rep.OK {
		t.Fatalf("unsettle: %+v", rep)
	}
	if rep := r.cmd("thread.send", "t_b", core.Args{"text": "one more thing"}); !rep.OK {
		t.Fatalf("send: %+v", rep)
	}
	for _, id := range []string{"t_a", "t_b"} {
		if r.isCold(id) {
			t.Fatalf("%s still cold", id)
		}
		st, _ := r.st.Thread(id)
		c := st.Changes[0]
		if c.Label != "full only" || c.PR.Checks != core.ChecksPass || c.Workspace == nil || c.Targets == nil {
			t.Fatalf("%s: the store lost the full change: %+v", id, c)
		}
	}
	if st, _ := r.st.Thread("t_a"); st.Settle.At != nil {
		t.Fatal("unsettle not stored")
	}
	if _, _, ev1 := storedRows(t, r.st); len(ev1) <= len(ev0) {
		t.Fatal("no event stored")
	}
	// It stays whole until the window after its thaw passes.
	r.e.coldPass()
	if r.isCold("t_b") {
		t.Fatal("thawed thread went cold again at once")
	}
}

// Reading a cold thread whole reads the store and keeps nothing.
func TestColdReadThrough(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	r := newColdRig(t, now, coldWeek, nil, settledAt("t_a", cwd, coldT0))
	if !r.isCold("t_a") {
		t.Fatal("not cold")
	}
	th, ok := r.e.Thread("t_a")
	if !ok || th.Changes[0].Label != "full only" || th.Slim() {
		t.Fatalf("Thread: %v %+v", ok, th.Changes)
	}
	sh, views, ok := r.e.Shown("t_a")
	if !ok || len(views) != 1 || sh.Changes[0].Label != "full only" {
		t.Fatalf("Shown: %v %+v", ok, views)
	}
	full := r.e.ThreadsByID([]string{"t_a"}, true)
	if len(full) != 1 || full[0].Cold || full[0].Changes[0].Label != "full only" || full[0].Changes[0].PR.Checks != core.ChecksPass {
		t.Fatalf("full: %+v", full)
	}
	row := r.e.ThreadsByID([]string{"t_a"}, false)
	if len(row) != 1 || !row[0].Cold || row[0].Changes[0].Label != "" {
		t.Fatalf("row: %+v", row)
	}
	if r.e.ChangesLook("t_a") != nil {
		t.Fatal("no look was stored")
	}
	if !r.isCold("t_a") {
		t.Fatal("a read kept the thread")
	}
	r.e.mu.Lock()
	_, inThreads := r.e.threads["t_a"]
	_, inViews := r.e.views["t_a"]
	r.e.mu.Unlock()
	if inThreads || inViews {
		t.Fatal("a read added to threads or views")
	}
}

// A row is never staged or stored; the store refuses a cold id.
func TestColdGuards(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	r := newColdRig(t, now, coldWeek, nil, settledAt("t_a", cwd, coldT0))
	before := rawThread(t, r.db, "t_a")
	r.e.mu.Lock()
	row := r.e.cold["t_a"].t
	_, err := r.e.stage(row, core.Input{Source: core.FromOwner, Kind: "thread.unsettle", Thread: "t_a"}, now, false)
	r.e.mu.Unlock()
	if err == nil {
		t.Fatal("stage took a row")
	}
	if _, err := r.st.Write(func(tx *store.Tx) error { return tx.PutThread(row) }); !errors.Is(err, store.ErrSlim) {
		t.Fatalf("PutThread of a row: %v", err)
	}
	full, _ := r.st.Thread("t_a")
	if _, err := r.st.Write(func(tx *store.Tx) error { return tx.PutThread(full) }); !errors.Is(err, store.ErrSlim) {
		t.Fatalf("PutThread of a cold id: %v", err)
	}
	if _, err := r.st.Write(func(tx *store.Tx) error { return tx.PutThreadJSON("t_a", []byte(`{"id":"t_a"}`)) }); !errors.Is(err, store.ErrSlim) {
		t.Fatalf("PutThreadJSON of a cold id: %v", err)
	}
	if got := rawThread(t, r.db, "t_a"); got != before {
		t.Fatal("the stored record changed")
	}
	if err := r.e.warm("t_a"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.Write(func(tx *store.Tx) error { return tx.PutThread(full) }); err != nil {
		t.Fatalf("a thawed thread is stored again: %v", err)
	}
}

func TestColdLeftoversAndTemp(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	r := newColdRig(t, now, coldWeek, nil, settledAt("t_a", cwd, coldT0), settledAt("t_old", cwd, coldT0.Add(-30*24*time.Hour)))
	if !r.isCold("t_a") || !r.isCold("t_old") {
		t.Fatal("not cold")
	}
	if known, asleep, running := r.e.LeftoverThread("t_a"); !known || !asleep || running {
		t.Fatalf("LeftoverThread: %v %v %v", known, asleep, running)
	}
	var got *TempThread
	for _, x := range r.e.TempThreads() {
		if x.ID == "t_old" {
			t.Fatal("a thread asleep past 14 days is in TempThreads")
		}
		if x.ID == "t_a" {
			got = &x
		}
	}
	if got == nil || !got.Asleep || got.Done[cwd+"/wt-t_a"].IsZero() {
		t.Fatalf("TempThreads: %+v", got)
	}
}

func TestColdSelfDeployedThaws(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	r := newColdRig(t, now, coldWeek, nil, settledAt("t_a", cwd, coldT0))
	if !r.isCold("t_a") {
		t.Fatal("not cold")
	}
	if n := r.e.SelfDeployed("acme/app", "build-1", func(string) bool { return true }); n != 1 {
		t.Fatalf("SelfDeployed: %d", n)
	}
	if r.isCold("t_a") {
		t.Fatal("still cold")
	}
	st, _ := r.st.Thread("t_a")
	if st.Changes[0].Phase != core.PhaseLive || st.Changes[0].Label != "full only" {
		t.Fatalf("stored change: %+v", st.Changes[0])
	}
}

func TestColdPRMergedAndCounts(t *testing.T) {
	cwd := t.TempDir()
	now := coldT0.Add(10 * 24 * time.Hour)
	p := &core.Project{ID: "p_1", Name: "app", Folder: cwd}
	a := settledAt("t_a", cwd, coldT0)
	a.ProjectID = "p_1"
	r := newColdRig(t, now, coldWeek, []*core.Project{p}, a)
	if !r.isCold("t_a") {
		t.Fatal("not cold")
	}
	r.e.mu.Lock()
	merged := r.e.prMerged(&core.Change{ID: "rec", Branch: "b-t_a", Workspace: &core.Workspace{Repo: "github.com/acme/app"}})
	r.e.mu.Unlock()
	if !merged {
		t.Fatal("prMerged missed the cold thread's merged PR")
	}
	if n := r.e.ThreadsOn("fake"); n != 1 {
		t.Fatalf("ThreadsOn: %d", n)
	}
	for _, x := range r.e.Projects() {
		if x.ID == "p_1" && x.Threads != 1 {
			t.Fatalf("project count: %d", x.Threads)
		}
	}
	if got := r.e.RecentFolders(); len(got) != 1 || got[0] != cwd {
		t.Fatalf("RecentFolders: %v", got)
	}
	if got := r.e.ThreadTitles([]string{"t_a"}); got["t_a"] != "Thread t_a" {
		t.Fatalf("ThreadTitles: %v", got)
	}
	if r.e.ThreadProject("t_a") != "app" {
		t.Fatal("ThreadProject")
	}
	if r.e.ThreadLabel("t_a") != "app" {
		t.Fatalf("ThreadLabel with project = %q, want app", r.e.ThreadLabel("t_a"))
	}
	r.e.threads["t_noproj"] = &core.Thread{ID: "t_noproj", Title: "Fix login timeout"}
	if got := r.e.ThreadLabel("t_noproj"); got != "Fix login timeout" {
		t.Fatalf("ThreadLabel without project = %q, want Fix login timeout", got)
	}
	if got := r.e.ThreadLabel("t_missing"); got != "" {
		t.Fatalf("ThreadLabel missing = %q, want empty", got)
	}
}

// A new project whose folder covers a cold thread files it: the thread
// comes back whole and its full record is stored with the project. A cold
// thread elsewhere stays cold.
func TestColdRefile(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	other := filepath.Join(root, "other")
	for _, d := range []string{app, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	now := coldT0.Add(10 * 24 * time.Hour)
	r := newColdRig(t, now, coldWeek, nil, settledAt("t_a", app, coldT0), settledAt("t_o", other, coldT0))
	if !r.isCold("t_a") || !r.isCold("t_o") {
		t.Fatal("not cold")
	}
	rep := r.cmd("project.create", "", core.Args{"name": "app", "folder": app})
	if !rep.OK {
		t.Fatalf("project.create: %+v", rep)
	}
	pid := rep.Result.(map[string]any)["id"].(string)
	st, _ := r.st.Thread("t_a")
	if st.ProjectID != pid || st.Changes[0].Label != "full only" {
		t.Fatalf("stored: project %q, change %+v", st.ProjectID, st.Changes[0])
	}
	if r.isCold("t_a") {
		t.Fatal("the refiled thread is still a row")
	}
	if !r.isCold("t_o") {
		t.Fatal("a thread the project does not cover came back")
	}
}

// The same inputs with cold threads on (after a minute) and off give the
// same store: threads, views and events. Record observations are left out:
// a cold thread does not take a new branch in its folder (the `here` half
// of showing), by design.
func TestColdDifferential(t *testing.T) {
	for seed := int64(1); seed <= 4; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			cwd := t.TempDir()
			off, offStats := coldSim(t, cwd, seed, 0)
			on, onStats := coldSim(t, cwd, seed, time.Minute)
			if onStats.cold == 0 || onStats.thawed == 0 {
				t.Fatalf("the run with cold threads never had one cold and thawed: %+v", onStats)
			}
			if offStats.cold != 0 {
				t.Fatal("cold threads while off")
			}
			for _, k := range []int{0, 1, 2} {
				if off[k] != on[k] {
					t.Fatalf("store differs (%d):\noff: %s\non:  %s", k, firstDiff(off[k], on[k]), firstDiff(on[k], off[k]))
				}
			}
		})
	}
}

type coldStats struct{ cold, thawed int }

var randomIDs = regexp.MustCompile(`fx_[0-9a-f]{16}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// coldSim runs seed's random inputs on threads seeded in a fresh store and
// returns its threads, views and events as text, random ids blanked.
func coldSim(t *testing.T, cwd string, seed int64, after time.Duration) ([3]string, coldStats) {
	now := coldT0.Add(time.Hour)
	var ts []*core.Thread
	for i := range 6 {
		ts = append(ts, settledAt(fmt.Sprintf("t_%d", i), cwd, coldT0.Add(time.Duration(i)*time.Minute)))
	}
	r := newColdRig(t, now, after, nil, ts...)
	rng := rand.New(rand.NewSource(seed))
	var stats coldStats
	ops := []string{"tick", "tick", "tick", "thread.settle", "thread.unsettle", "thread.send", "thread.archive", "thread.unarchive",
		"thread.pin", "thread.unpin", "thread.markSeen", "thread.rename", "read", "readfull", "snapshot"}
	for step := range 300 {
		setClock(r.now, readClock(r.now).Add(time.Duration(1+rng.Intn(90))*time.Second))
		id := fmt.Sprintf("t_%d", rng.Intn(len(ts)))
		wasCold := r.isCold(id)
		switch op := ops[rng.Intn(len(ops))]; op {
		case "tick":
			r.e.Tick()
		case "read":
			r.e.Thread(id)
		case "readfull":
			r.e.ThreadsByID([]string{id}, true)
		case "snapshot":
			r.e.Snapshot()
		default:
			args := core.Args{}
			switch op {
			case "thread.send":
				args["text"] = fmt.Sprintf("message %d", step)
			case "thread.rename":
				args["title"] = fmt.Sprintf("title %d", step)
			}
			r.e.Command(api.Cmd{CommandID: fmt.Sprintf("c%d", step), Action: op, ThreadID: id, Args: args})
			if wasCold && !r.isCold(id) {
				stats.thawed++
			}
		}
		r.e.mu.Lock()
		stats.cold = max(stats.cold, len(r.e.cold))
		r.e.mu.Unlock()
	}
	th, vs, evs := storedRows(t, r.st)
	return [3]string{randomIDs.ReplaceAllString(fmt.Sprint(th), "ID"), randomIDs.ReplaceAllString(fmt.Sprint(vs), "ID"),
		randomIDs.ReplaceAllString(strings.Join(evs, "\n"), "ID")}, stats
}

// firstDiff is a's text around where it first differs from b.
func firstDiff(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	lo, hi := max(0, i-200), min(len(a), i+200)
	return a[lo:hi]
}

func coldJSON(x any) string {
	b, _ := json.Marshal(x)
	return string(b)
}
