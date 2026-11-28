package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

// Decision 0044, V0.keeper-return-cards: a run that ends with its work done
// gets a return card from the keeper job, here the fake CLI's print run:
// Fyr's facts plus the model's lines as inferred, with only real evidence.
func TestKeeperCardFromTheFakeAgent(t *testing.T) {
	h := newHarness(t, time.Minute)
	h.e.Keeper = h.m.Keeper
	guardDeps(t, h.e)
	id := h.create("hello there")
	th := h.wait(id, "a return card", func(t core.Thread, _ core.Attention) bool { return t.Keeper != nil })
	k := th.Keeper
	if k.Error != "" {
		t.Fatalf("card error: %s", k.Error)
	}
	if len(k.Why) == 0 || k.Why[0].Kind != core.LineInferred || !strings.Contains(k.Why[0].Text, "You asked") {
		t.Fatalf("why %+v", k.Why)
	}
	var diff int
	for _, l := range k.Did {
		for _, r := range l.Refs {
			if r.Kind == "diff" {
				diff++
				if strings.Contains(r.Path, "..") {
					t.Fatalf("a path outside the repo kept: %+v", r)
				}
			}
			if r.Kind == "pr" {
				t.Fatalf("a PR the thread does not have kept: %+v", r)
			}
		}
	}
	if diff != 1 || k.Look == nil || k.Decision == nil || k.Decision.Action != "settle" || k.Decision.Kind != core.LineInferred {
		t.Fatalf("card %+v / look %+v / decision %+v", k.Did, k.Look, k.Decision)
	}
	if !hasEvent(h.events(id), "keeper.card", "") {
		t.Fatal("no keeper.card event in the log")
	}
	// The tracks hold the thread; its card's inferred line is the track's.
	tr := h.e.KeeperTracks()
	if len(tr) != 1 || tr[0].Threads[0] != id || tr[0].Line == nil {
		t.Fatalf("tracks %+v", tr)
	}
	// The owner dismisses it.
	if r := h.cmd(core.KindKeeperDismiss, id, nil); !r.OK {
		t.Fatalf("dismiss %+v", r)
	}
}

// V0.keeper-lane, V0.keeper-steer: the lane keeps only the proposals the
// grant allows, and never one Keeper may not make (an approval); on Watch it
// proposes nothing. The brief lists the changed tracks as facts and the
// model's line as inferred.
func TestKeeperLaneAndBrief(t *testing.T) {
	h := newHarness(t, time.Minute)
	h.e.Keeper = h.m.Keeper
	guardDeps(t, h.e)
	id := h.create("hello there")
	h.wait(id, "a return card", func(t core.Thread, _ core.Attention) bool { return t.Keeper != nil })
	m, err := h.e.KeeperAsk(context.Background(), "what can I settle?", "")
	if err != nil || m.Error != "" {
		t.Fatalf("ask %v %+v", err, m)
	}
	if len(m.Proposals) != 1 || m.Proposals[0].Action != "settle" || m.Proposals[0].Threads[0] != id {
		t.Fatalf("proposals %+v", m.Proposals)
	}
	if r := h.cmd(core.KindKeeperSet, "", core.Args{"op": "grant", "project": "", "level": GrantWatch}); !r.OK {
		t.Fatalf("grant %+v", r)
	}
	m, _ = h.e.KeeperAsk(context.Background(), "what can I settle?", "")
	if len(m.Proposals) != 0 {
		t.Fatalf("Watch proposed %+v", m.Proposals)
	}
	if v := h.e.KeeperView(); len(v.Lane) != 4 || v.Budget.Used[core.JobKeeperLane] != 2 || v.Budget.Used[core.JobKeeper] != 1 {
		t.Fatalf("lane %d budget %+v", len(v.Lane), v.Budget)
	}
	b, err := h.e.KeeperBriefNow(context.Background(), "return")
	if err != nil || b.Error != "" || len(b.Lines) != 2 || b.Lines[0].Kind != core.LineFact || b.Lines[1].Kind != core.LineInferred {
		t.Fatalf("brief %v %+v", err, b)
	}
	if r := h.cmd(core.KindKeeperSet, "", core.Args{"op": "seen"}); !r.OK {
		t.Fatalf("seen %+v", r)
	}
	if r := h.cmd(core.KindKeeperSet, "", core.Args{"op": "rename", "track": "tr_" + id, "title": "Greeting"}); !r.OK || h.e.KeeperTracks()[0].Title != "Greeting" {
		t.Fatalf("rename %+v", r)
	}
	if r := h.cmd(core.KindKeeperSet, "", core.Args{"op": "nope"}); r.OK {
		t.Fatal("an unknown op was taken")
	}
}

// The model's answer may come in a code fence or after a line of text.
func TestParseKeeperWords(t *testing.T) {
	w, err := ParseKeeperWords("Here:\n```json\n{\"why\":[{\"text\":\"a\",\"refs\":[\"#1\"]}],\"decision\":\"I suggest x\"}\n```")
	if err != nil || len(w.Why) != 1 || w.Why[0].Refs[0].Label != "#1" || w.Decision != "I suggest x" {
		t.Fatalf("%v %+v", err, w)
	}
	if _, err := ParseKeeperWords("no json"); err == nil {
		t.Fatal("prose parsed")
	}
}

// V0.keeper-now (1), (2): a thread of a project in its quiet hours is in no
// track, loose end or count; out of its quiet it is, with the project's
// name, and a ref to a thread carries its title, never its id.
func TestKeeperViewHidesQuietProjects(t *testing.T) {
	h := newHarness(t, time.Minute)
	id := h.create("hello there")
	h.wait(id, "the run's end", func(t core.Thread, _ core.Attention) bool { return !t.Running && t.RunEnds > 0 })
	until := h.e.Now().Add(time.Hour)
	h.e.mu.Lock()
	h.e.threads[id].ProjectID = "p_q"
	h.e.projects["p_q"] = &core.Project{ID: "p_q", Name: "acme", QuietNow: &until}
	h.e.mu.Unlock()
	if v := h.e.KeeperView(); len(v.Tracks) != 0 || len(v.Landed) != 0 || v.Counts != (core.KeeperCounts{}) {
		t.Fatalf("a quiet project's thread is shown: %+v", v)
	}
	h.e.mu.Lock()
	h.e.projects["p_q"].QuietNow = nil
	h.e.mu.Unlock()
	v := h.e.KeeperView()
	if len(v.Tracks) != 1 || v.Tracks[0].ProjectName != "acme" || v.Tracks[0].Titles[id] == "" || v.Tracks[0].Next == nil || v.Headline == "" {
		t.Fatalf("tracks %+v", v.Tracks)
	}
	ref := keeperTrackRefs(v.Tracks)[id]
	if ref.Label == id || ref.Label != v.Tracks[0].Titles[id] {
		t.Fatalf("a thread ref is labelled %q", ref.Label)
	}
}

// V0.keeper-now (5): the anchor moves only by Mark seen, carries the front
// that set it, never moves back, and a front's newer anchor counts.
func TestKeeperSeenAnchor(t *testing.T) {
	h := newHarness(t, time.Minute)
	at := h.e.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	if r := h.cmd(core.KindKeeperSet, "", core.Args{"op": "seen", "at": at.Format(time.RFC3339), "front": "phone:ab12"}); !r.OK {
		t.Fatalf("seen %+v", r)
	}
	v := h.e.KeeperView()
	if !v.SeenAt.Equal(at) || v.SeenFront != "phone:ab12" || !v.Anchor.Equal(at) {
		t.Fatalf("anchor %v %q", v.SeenAt, v.SeenFront)
	}
	if r := h.cmd(core.KindKeeperSet, "", core.Args{"op": "seen", "at": at.Add(-time.Hour).Format(time.RFC3339), "front": "desktop:cd34"}); !r.OK || h.e.KeeperView().SeenFront != "phone:ab12" {
		t.Fatalf("an older Mark seen moved the anchor back %+v", r)
	}
	later := at.Add(30 * time.Minute)
	if v := h.e.KeeperViewSince(later); !v.Anchor.Equal(later) || v.Exceptions == nil || v.Projects == nil || v.Settle == nil {
		t.Fatalf("since %+v", v.Anchor)
	}
}
