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

// V0.keeper-now (5): the exceptions are facts with thread titles as nouns:
// a stack whose upper PR fails while the lower is not merged, settled work
// whose PR is open, conflicting or red, merged work not live. A reading is
// kept only while no fact it read changed after it.
func TestExceptions(t *testing.T) {
	now := ct0.Add(5 * time.Hour)
	settledAt := ct0
	pr := func(n int, ch Checks) *PR {
		return &PR{Number: n, Repo: "acme/web", State: "OPEN", Checks: ch}
	}
	a := tthread("t_a", 0, Change{ID: "c_a", Key: "a", Title: "PR A", Phase: PhaseReview, PR: pr(1, ChecksPass)})
	a.Title = "Will-sell sources"
	b := tthread("t_b", time.Minute, Change{ID: "c_b", Title: "PR B", After: []string{"a"}, Phase: PhaseReview, PR: pr(2, ChecksFail)})
	b.Title = "Will-sell model"
	s1 := tthread("t_s1", 0, Change{ID: "c_s1", Phase: PhaseReview, PR: &PR{Number: 7, State: "OPEN", Conflict: true}})
	s2 := tthread("t_s2", 0, Change{ID: "c_s2", Phase: PhaseReview, PR: pr(8, ChecksFail)})
	s3 := tthread("t_s3", 0, Change{ID: "c_s3", Phase: PhaseReview, PR: pr(9, ChecksPass)})
	for _, x := range []*Thread{s1, s2, s3} {
		x.Settle.At = &settledAt
	}
	landedAt := ct0
	l := tthread("t_l", 0, Change{ID: "c_l", Phase: PhaseLanded, LandedAt: &landedAt, PR: &PR{Number: 3, State: "MERGED"},
		Conditions: []Condition{{Type: "deploy:development", Status: "pending"}}})
	a.Keeper = &KeeperCard{At: ct0.Add(time.Hour), Means: []KeeperLine{{Text: "Merging it first should turn the model green.", Kind: LineInferred}}}
	got := Exceptions([]*Thread{a, b, s1, s2, s3, l}, now)
	var kinds []string
	for _, x := range got {
		kinds = append(kinds, x.Kind)
	}
	if strings.Join(kinds, ",") != "stack-fails,settled-conflict,settled-ci,settled-open,not-live" {
		t.Fatalf("kinds %v", kinds)
	}
	st := got[0]
	if st.Title != "Merge “Will-sell sources” before “Will-sell model”" || st.Thread != "t_a" || st.Button != "Open “Will-sell sources”" || st.Small != "web #2 on web #1" || st.Bad {
		t.Fatalf("stack %+v", st)
	}
	if st.Inferred == nil || st.Inferred.Text != "Merging it first should turn the model green." {
		t.Fatalf("inferred %+v", st.Inferred)
	}
	if !got[1].Bad || got[1].Text != "“T t_s1” is settled, but its PR has a merge conflict." || got[4].Title != "Merged 5 h ago, not live yet" {
		t.Fatalf("%+v / %+v", got[1], got[4])
	}
	for _, x := range got {
		if strings.Contains(x.Title+x.Text, "t_") && !strings.Contains(x.Title+x.Text, "“T t_") {
			t.Fatalf("an id in %+v", x)
		}
	}
	// A fact it read moved after the reading: the reading is dropped.
	a.Changes[0].UpdatedAt = ct0.Add(2 * time.Hour)
	if x := Exceptions([]*Thread{a, b}, now); len(x) != 1 || x[0].Inferred != nil {
		t.Fatalf("a reading outlived its facts: %+v", x)
	}
}

// V0.keeper-now (5): ready to settle from facts only: merged and live (or
// merged with no deploy stage) ticked; an open PR, a deploy not live or
// only the agent's word listed unticked with why; running, asked and
// settled threads not at all.
func TestReadyToSettle(t *testing.T) {
	live := tthread("t_live", 0, Change{ID: "c1", Kind: KindCode, Phase: PhaseLive, PR: &PR{Number: 1, State: "MERGED"}})
	merged := tthread("t_m", 0, Change{ID: "c2", Kind: KindCode, Phase: PhaseLanded, PR: &PR{Number: 2, State: "MERGED"}})
	open := tthread("t_o", 0, Change{ID: "c3", Kind: KindCode, Phase: PhaseReview, PR: &PR{Number: 3, State: "OPEN"}})
	open.SettleAsk = &SettleAsk{Why: "done"}
	word := tthread("t_w", 0)
	word.SettleAsk = &SettleAsk{Why: "done"}
	run := tthread("t_r", 0, Change{ID: "c4", Kind: KindCode, Phase: PhaseLive})
	run.Running = true
	asked := tthread("t_q", 0, Change{ID: "c5", Kind: KindCode, Phase: PhaseLive})
	plain := tthread("t_p", 0)
	att := map[string]Attention{"t_q": {Section: NeedsYou, Group: GroupAnswer}}
	got := ReadyToSettle([]*Thread{open, live, merged, word, run, asked, plain}, att, ct0)
	var lines []string
	for _, s := range got {
		lines = append(lines, s.Thread+"="+s.Reason)
	}
	if strings.Join(lines, "|") != "t_live=merged, live|t_m=merged|t_o=PR still open, not included|t_w=only the agent says it is done, not included" {
		t.Fatalf("%v", lines)
	}
	if !got[0].Ready || !got[1].Ready || got[2].Ready || got[3].Ready {
		t.Fatalf("%+v", got)
	}
}

// V0.keeper-now (5): a project's block says what merged since the anchor,
// what is merged and not live, and its goals of several threads; a project
// with none of it has no block.
func TestProjectOverview(t *testing.T) {
	now := ct0.Add(10 * time.Hour)
	at := func(h int) *time.Time { x := ct0.Add(time.Duration(h) * time.Hour); return &x }
	m := tthread("t_m", 0, Change{ID: "c_m", Phase: PhaseLive, LandedAt: at(8), PR: &PR{Number: 5, Repo: "acme/web", State: "MERGED"}})
	old := tthread("t_old", 0, Change{ID: "c_o", Phase: PhaseLive, LandedAt: at(1), PR: &PR{Number: 4, State: "MERGED"}})
	nl := tthread("t_nl", 0, Change{ID: "c_n", Phase: PhaseLanded, LandedAt: at(9), Conditions: []Condition{{Type: "deploy:prod", Status: "pending"}}})
	g1 := tthread("t_g1", time.Hour, Change{ID: "c_g1", Group: "Helm redesign", Phase: PhaseWorking})
	g2 := tthread("t_g2", 2*time.Hour, Change{ID: "c_g2", Group: "Helm redesign", Phase: PhaseWorking})
	g2.Running, g2.Summary, g2.ActivityAt = true, "Building slice 2", now
	lone := tthread("t_lone", time.Hour)
	for _, x := range []*Thread{m, old, nl} {
		x.ProjectID = "p_web"
	}
	for _, x := range []*Thread{g1, g2} {
		x.ProjectID = "p_app"
	}
	lone.ProjectID = "p_quiet"
	ts := []*Thread{m, old, nl, g1, g2, lone}
	sc := ScopeTracks(BuildTracks(ts, TrackEdits{}), ts, nil, nil, ct0.Add(5*time.Hour), now)
	got := ProjectOverview(ts, sc, ct0.Add(5*time.Hour), now)
	if len(got) != 2 {
		t.Fatalf("blocks %+v", got)
	}
	web, app := got[0], got[1]
	if web.ID != "p_web" || len(web.Merged) != 2 || web.Merged[0].PR != "web #5" || len(web.NotLive) != 1 || len(web.Goals) != 0 {
		t.Fatalf("web %+v", web)
	}
	if app.ID != "p_app" || len(app.Goals) != 1 || app.Goals[0].Title != "Helm redesign" || app.Goals[0].Working != "t_g2" || app.Goals[0].Activity != "Building slice 2" || len(app.Goals[0].Threads) != 2 {
		t.Fatalf("app %+v", app)
	}
}
