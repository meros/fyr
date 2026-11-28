package core

import (
	"strings"
	"testing"
	"time"
)

// V0.keeper-now (1), (3): Keeper shows the tracks in motion, the owner's
// move first; a track that landed since the owner looked is folded into
// Landed; one settled before that, or idle for more than IdleAfter, is not
// sent. Each track has its next line from facts.
func TestScopeTracks(t *testing.T) {
	now := ct0.Add(30 * 24 * time.Hour)
	at := func(ago time.Duration) time.Time { return now.Add(-ago) }
	th := func(id string, ago time.Duration, cs ...Change) *Thread {
		x := &Thread{ID: id, Title: "T " + id, CreatedAt: at(ago), ActivityAt: at(ago), Changes: cs}
		return x
	}
	settled := func(x *Thread) *Thread { s := x.ActivityAt; x.Settle.At = &s; return x }
	old := settled(th("t_old", 10*24*time.Hour))
	fresh := settled(th("t_fresh", 2*time.Hour))
	idle := th("t_idle", 9*24*time.Hour)
	quietIdle := th("t_qi", time.Hour)
	merge := th("t_merge", 3*time.Hour, Change{ID: "c_m", Kind: KindCode, Title: "Panel", Phase: PhaseReview,
		PR: &PR{Number: 18, State: "OPEN", Checks: ChecksPass, URL: "u18", Repo: "acme/web"}})
	red := th("t_red", 4*time.Hour, Change{ID: "c_r", Kind: KindCode, Title: "Search", Phase: PhaseReview,
		PR: &PR{Number: 771, State: "OPEN", Checks: ChecksFail, URL: "u771"}})
	run := th("t_run", 5*time.Hour)
	run.Running = true
	ts := []*Thread{old, fresh, idle, quietIdle, merge, red, run}
	tracks := BuildTracks(ts, TrackEdits{})
	att := map[string]Attention{
		"t_merge": {State: Blocked, Section: NeedsYou, Group: GroupApprove, Reason: "Merge: Panel", Word: "Merge", Subject: "Panel"},
		"t_run":   {State: Working, Section: WorkingSec},
	}
	seen := at(3 * time.Hour)
	sc := ScopeTracks(tracks, ts, att, nil, seen, now)
	var ids, motions []string
	for _, tr := range sc.Tracks {
		ids = append(ids, tr.Threads[0])
		motions = append(motions, tr.Motion)
	}
	if got := strings.Join(ids, ","); got != "t_merge,t_red,t_run,t_qi" {
		t.Fatalf("tracks %s (%s)", got, strings.Join(motions, ","))
	}
	if len(sc.Landed) != 1 || sc.Landed[0].Threads[0] != "t_fresh" || sc.Older != 1 {
		t.Fatalf("landed %+v older %d", sc.Landed, sc.Older)
	}
	if n := sc.Tracks[0].Next; n == nil || n.Who != "owner" || n.Text != "Merge #18 — CI green." || n.PR != 18 {
		t.Fatalf("merge next %+v", n)
	}
	if n := sc.Tracks[1].Next; n == nil || n.Text != "CI failed on #771." {
		t.Fatalf("red next %+v", n)
	}
	if n := sc.Tracks[2].Next; n == nil || n.Who != "agent" || n.Text != "Agent working." {
		t.Fatalf("run next %+v", n)
	}
	if sc.Headline != "1 waits for you · 1 stuck · 1 moving · 1 landed since you looked" {
		t.Fatalf("headline %q", sc.Headline)
	}
	// The landed fold never reaches back more than a day, whatever the look.
	if sc := ScopeTracks(tracks, ts, att, nil, time.Time{}, now); sc.Since != now.Add(-LandedWithin) || len(sc.Landed) != 1 || !strings.Contains(sc.Headline, "landed in the last day") {
		t.Fatalf("no look: %+v", sc)
	}
	if sc := ScopeTracks(tracks, ts, nil, nil, seen, now); sc.Headline != "Nothing waits for you · 1 stuck · 1 moving · 1 landed since you looked" {
		t.Fatalf("headline %q", sc.Headline)
	}
	// A loose end folds into its track's row.
	le := LooseEnd{Kind: "settled-open", Thread: "t_idle", Track: "tr_t_idle", Line: fact("x is settled, but #3 is still open.")}
	sc = ScopeTracks(tracks, ts, att, []LooseEnd{le}, seen, now)
	for _, tr := range sc.Tracks {
		if tr.ID == "tr_t_idle" && (tr.Motion != MotionStuck || len(tr.Loose) != 1 || tr.Next.Text != le.Line.Text) {
			t.Fatalf("loose %+v", tr)
		}
	}
}

func TestPRLabel(t *testing.T) {
	if PRLabel("acme/web", 12) != "web #12" || PRLabel("", 3) != "#3" {
		t.Fatal(PRLabel("acme/web", 12))
	}
}
