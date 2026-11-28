package core

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func tthread(id string, at time.Duration, cs ...Change) *Thread {
	return &Thread{ID: id, Title: "T " + id, CreatedAt: ct0.Add(at), ActivityAt: ct0.Add(at), Changes: cs}
}

func trackOf(ts []Track, id string) *Track {
	for i := range ts {
		for _, x := range ts[i].Threads {
			if x == id {
				return &ts[i]
			}
		}
	}
	return nil
}

// V0.keeper-tracks: threads join on facts only: a stack (after), a change
// group, a feature branch they share in one repo. A thread with none is its
// own track; the default branch and the ↳ parent join nothing
// (V0.keeper-track-title (2)).
func TestBuildTracksJoinsOnFacts(t *testing.T) {
	a := tthread("t_a", 0, Change{ID: "c_a", Key: "a", Title: "PR A", Phase: PhaseReview, PR: &PR{Number: 1, Repo: "acme/app", State: "OPEN", Checks: ChecksPass}})
	b := tthread("t_b", time.Minute, Change{ID: "c_b", Title: "PR B", After: []string{"a"}, Phase: PhaseReview, PR: &PR{Number: 2, Repo: "acme/app", State: "OPEN", Checks: ChecksFail}})
	c := tthread("t_c", 2*time.Minute)
	c.Parent = "t_b"
	g1 := tthread("t_g1", 3*time.Minute, Change{ID: "c_g1", Title: "api", Group: "Release"})
	g2 := tthread("t_g2", 4*time.Minute, Change{ID: "c_g2", Title: "web", Group: "Release"})
	m1, m2 := tthread("t_m1", 5*time.Minute), tthread("t_m2", 6*time.Minute)
	m1.Branch, m2.Branch, m1.Cwd, m2.Cwd = "main", "main", "/r", "/r"
	f1, f2 := tthread("t_f1", 7*time.Minute), tthread("t_f2", 8*time.Minute)
	f1.Branch, f2.Branch, f1.Cwd, f2.Cwd = "feat/x", "feat/x", "/r", "/r"
	arch := tthread("t_z", 9*time.Minute)
	now := ct0
	arch.ArchivedAt = &now
	ts := BuildTracks([]*Thread{g2, b, a, c, g1, m1, m2, f1, f2, arch}, TrackEdits{})
	stack := trackOf(ts, "t_a")
	if stack == nil || stack.ID != "tr_t_a" || strings.Join(stack.Threads, ",") != "t_a,t_b" || stack.Stage != StageReview {
		t.Fatalf("stack %+v", stack)
	}
	if trackOf(ts, "t_c") == stack {
		t.Fatal("the ↳ parent joined a thread its agent started")
	}
	if got := stack.Facts[0].Text; got != "#1 green, #2 CI failed." {
		t.Fatalf("facts %q", got)
	}
	rel := trackOf(ts, "t_g1")
	if rel.Title != "Release" || len(rel.Threads) != 2 || rel.Stage != StageBuilding {
		t.Fatalf("group %+v", rel)
	}
	if trackOf(ts, "t_m1") == trackOf(ts, "t_m2") {
		t.Fatal("the default branch joined two threads")
	}
	if tf := trackOf(ts, "t_f1"); len(tf.Threads) != 2 {
		t.Fatalf("branch %+v", tf)
	}
	if trackOf(ts, "t_z") != nil {
		t.Fatal("an archived thread is in a track")
	}
	// Ordered by start, so a track never moves because it changed.
	for i := 1; i < len(ts); i++ {
		if ts[i].StartedAt.Before(ts[i-1].StartedAt) {
			t.Fatalf("order %v before %v", ts[i-1].ID, ts[i].ID)
		}
	}
	// The owner's edits: a name, a thread taken out, a thread joined.
	ed := TrackEdits{Names: map[string]string{"tr_t_a": "Seller matching"}, Leave: map[string]bool{"t_b": true}, Join: map[string]string{"t_m1": "t_g1", "t_c": "t_a"}}
	ts = BuildTracks([]*Thread{a, b, c, g1, g2, m1, m2}, ed)
	if s := trackOf(ts, "t_a"); s.Title != "Seller matching" || !s.Named || strings.Join(s.Threads, ",") != "t_a,t_c" {
		t.Fatalf("edited %+v", s)
	}
	if trackOf(ts, "t_m1").ID != "tr_t_g1" || len(trackOf(ts, "t_b").Threads) != 1 {
		t.Fatal("join or leave did not hold")
	}
	order := TrackOrder(ts)
	if order["t_a"] != order["t_c"] || order["t_a"] == order["t_g1"] {
		t.Fatalf("order %v", order)
	}
}

// V0.keeper-track-title (1): a track is named after its newest thread that
// is not settled, so a settled first thread does not name the live work;
// its id stays the oldest thread's. A change group still wins.
func TestTrackTitleIsTheNewestOpenThread(t *testing.T) {
	at := ct0
	a := tthread("t_a", 0, Change{ID: "c_a", Key: "exp", Title: "Experiment", Phase: PhaseLanded})
	a.Title, a.Settle.At = "exp/scatter mist", &at
	b := tthread("t_b", time.Minute, Change{ID: "c_b", Title: "Build A1", After: []string{"exp"}, Phase: PhaseWorking})
	b.Title = "Build the spec"
	c := tthread("t_c", 2*time.Minute, Change{ID: "c_c", Title: "Build A2", After: []string{"exp"}, Phase: PhaseLanded})
	c.Title, c.Settle.At = "A2 follow-up", &at
	tr := trackOf(BuildTracks([]*Thread{a, b, c}, TrackEdits{}), "t_a")
	if tr == nil || len(tr.Threads) != 3 || tr.ID != "tr_t_a" || tr.Title != "Build the spec" {
		t.Fatalf("track %+v", tr)
	}
	b.Settle.At = &at
	if tr := trackOf(BuildTracks([]*Thread{a, b, c}, TrackEdits{}), "t_a"); tr.Title != "exp/scatter mist" {
		t.Fatalf("all settled: %q", tr.Title)
	}
	b.Settle.At = nil
	c.Changes[0].Group = "Helm"
	if tr := trackOf(BuildTracks([]*Thread{a, b, c}, TrackEdits{}), "t_a"); tr.Title != "Helm" {
		t.Fatalf("group: %q", tr.Title)
	}
}

// V0.keeper-tracks: a track's stage is a pure function of its threads.
func TestTrackStage(t *testing.T) {
	now := ct0
	live := tthread("t_1", 0, Change{ID: "c", Phase: PhaseLive, PR: &PR{Number: 1, State: "MERGED"}})
	if s := TrackStage([]*Thread{live}); s != StageLive {
		t.Fatal(s)
	}
	live.Settle.At = &now
	if s := TrackStage([]*Thread{live}); s != StageSettled {
		t.Fatal(s)
	}
	if s := TrackStage([]*Thread{tthread("t_2", 0)}); s != StageExploring {
		t.Fatal(s)
	}
	landed := tthread("t_3", 0, Change{ID: "c", Phase: PhaseLanded, PR: &PR{Number: 3, State: "MERGED"}})
	if s := TrackStage([]*Thread{landed}); s != StageLanded {
		t.Fatal(s)
	}
}

// V0.keeper-tracks: loose ends are rules over facts: settled with an open
// PR, a stack whose upper PR fails while the lower is not merged, merged but
// not live past NotLiveAfter.
func TestLooseEnds(t *testing.T) {
	now := ct0.Add(5 * time.Hour)
	settledAt := ct0
	s := tthread("t_s", 0, Change{ID: "c_s", Title: "Watchlist", Phase: PhaseReview, PR: &PR{Number: 7, URL: "u7", State: "OPEN", Conflict: true}})
	s.Settle.At = &settledAt
	a := tthread("t_a", 0, Change{ID: "c_a", Key: "a", Title: "PR A", Phase: PhaseReview, PR: &PR{Number: 1, State: "OPEN"}})
	b := tthread("t_b", time.Minute, Change{ID: "c_b", Title: "PR B", After: []string{"a"}, Phase: PhaseReview, PR: &PR{Number: 2, State: "OPEN", Checks: ChecksFail}})
	landedAt := ct0
	l := tthread("t_l", 0, Change{ID: "c_l", Title: "Panel", Phase: PhaseLanded, LandedAt: &landedAt, PR: &PR{Number: 3, State: "MERGED"},
		Conditions: []Condition{{Type: "deploy:prod", Status: "failed"}}})
	ts := []*Thread{s, a, b, l}
	got := LooseEnds(ts, BuildTracks(ts, TrackEdits{}), now)
	kinds := map[string]string{}
	for _, le := range got {
		kinds[le.Kind] = le.Line.Text
		if le.Line.Kind != LineFact || le.Track == "" {
			t.Fatalf("loose end %+v", le)
		}
	}
	if !strings.Contains(kinds["settled-open"], "#7 is open with a merge conflict") || !strings.Contains(kinds["stack-fails"], "#2 fails CI while \"PR A\"") || !strings.Contains(kinds["not-live"], "#3 is merged but not live") {
		t.Fatalf("%+v", kinds)
	}
	if got := LooseEnds(ts, nil, ct0.Add(time.Hour)); len(got) != 2 {
		t.Fatalf("not-live before its time: %+v", got)
	}
}

// V0.keeper-return-cards (1): a card's "what it means" are Fyr's facts of
// the threads around it.
func TestRelatedFacts(t *testing.T) {
	a := tthread("t_a", 0, Change{ID: "c_a", Key: "a", Title: "PR A", Phase: PhaseReview, PR: &PR{Number: 1, State: "OPEN"}})
	b := tthread("t_b", time.Minute, Change{ID: "c_b", Title: "PR B", After: []string{"a"}, Phase: PhaseReview, PR: &PR{Number: 2, State: "OPEN", Checks: ChecksFail}})
	c := tthread("t_c", 2*time.Minute)
	c.Parent = "t_a"
	got := RelatedFacts(a, []*Thread{a, b, c})
	var texts []string
	for _, l := range got {
		texts = append(texts, l.Text)
	}
	j := strings.Join(texts, "|")
	if !strings.Contains(j, `"PR B" builds on "PR A": #2 CI failed.`) || !strings.Contains(j, `↳ It started "T t_c"`) {
		t.Fatalf("%s", j)
	}
	if got := RelatedFacts(b, []*Thread{a, b}); len(got) != 1 || !strings.Contains(got[0].Text, `"PR B" waits on "PR A": #1 open.`) {
		t.Fatalf("%+v", got)
	}
	if got := LineageFacts(c, []*Thread{a, c}); len(got) != 1 || got[0].Refs[0].Thread != "t_a" {
		t.Fatalf("%+v", got)
	}
}

// V0.keeper-now (3): a record many threads show (a checkout's branch), a
// thread that started threads, the default branch's record and a
// record two threads showed weeks apart join nothing; a few threads on
// one feature branch at one time still join.
func TestBuildTracksDoesNotJoinThroughSharedRecords(t *testing.T) {
	var ts []*Thread
	shared := Change{ID: "c_ws", Key: "git:github.com/acme/app#feat/long", Kind: KindCode, Title: "feat/long", Phase: PhaseWorking}
	for i := range JoinMaxThreads + 1 {
		x := tthread("t_s"+strconv.Itoa(i), time.Duration(i)*time.Hour, shared)
		ts = append(ts, x)
	}
	coord := tthread("t_coord", 0)
	ts = append(ts, coord)
	for i := range JoinMaxThreads + 1 {
		x := tthread("t_k"+strconv.Itoa(i), time.Duration(i)*time.Minute)
		x.Parent = "t_coord"
		ts = append(ts, x)
	}
	main := Change{ID: "c_main", Key: "git:github.com/acme/app#main~2", Kind: KindCode, Title: "main", Phase: PhaseWorking}
	m1, m2 := tthread("t_m1", 0, main), tthread("t_m2", time.Minute, main)
	late := Change{ID: "c_late", Key: "pr:acme/app#9", Kind: KindCode, Title: "PR 9", Phase: PhaseWorking}
	l1, l2 := tthread("t_l1", 0, late), tthread("t_l2", 30*24*time.Hour, late)
	f1, f2 := tthread("t_f1", 0), tthread("t_f2", time.Hour)
	f1.Branch, f2.Branch, f1.Cwd, f2.Cwd = "feat/x", "feat/x", "/r", "/r"
	ts = append(ts, m1, m2, l1, l2, f1, f2)
	tracks := BuildTracks(ts, TrackEdits{})
	for _, tr := range tracks {
		if len(tr.Threads) > 2 {
			t.Fatalf("a shared record or a coordinator joined %d threads: %v", len(tr.Threads), tr.Threads)
		}
	}
	if trackOf(tracks, "t_m1") == trackOf(tracks, "t_m2") || trackOf(tracks, "t_l1") == trackOf(tracks, "t_l2") {
		t.Fatal("the default branch's record or a record weeks apart joined two threads")
	}
	if trackOf(tracks, "t_f1") != trackOf(tracks, "t_f2") {
		t.Fatal("two threads on one feature branch at one time did not join")
	}
	if tr := trackOf(tracks, "t_f1"); tr.Titles["t_f2"] != "T t_f2" {
		t.Fatalf("titles %+v", tr.Titles)
	}
}
