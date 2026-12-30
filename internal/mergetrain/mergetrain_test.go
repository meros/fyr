package mergetrain

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func m(n int, ago time.Duration) Member {
	return Member{PR: fmt.Sprintf("https://github.com/o/r/pull/%d", n), Number: n, Head: "abcdef1", AskedAt: t0.Add(-ago)}
}

// three waiting PRs form a train, oldest ask first, at most
// eight; two do not, and a PR tested on its head does not count again.
func TestForm(t *testing.T) {
	if got := Form([]Member{m(1, 0), m(2, 0)}, nil); got != nil {
		t.Fatalf("two PRs formed a train: %v", got)
	}
	got := Form([]Member{m(5, time.Minute), m(3, 3*time.Minute), m(4, 2*time.Minute)}, nil)
	if !slices.Equal(Numbers(got), []int{3, 4, 5}) || Name(got) != "train-3" {
		t.Fatalf("order: %v %s", Numbers(got), Name(got))
	}
	seen := func(x Member) bool { return x.Number == 4 }
	if got := Form([]Member{m(5, 0), m(3, 0), m(4, 0)}, seen); got != nil {
		t.Fatalf("a tested PR counted again: %v", Numbers(got))
	}
	var many []Member
	for i := range 12 {
		many = append(many, Member{PR: fmt.Sprintf("u%d", i), Number: 100 + i, Head: "abcdef1", AskedAt: t0.Add(time.Duration(i) * time.Minute)})
	}
	if got := Form(many, nil); len(got) != MaxMembers || got[0].Number != 100 {
		t.Fatalf("cap: %v", Numbers(got))
	}
}

func TestParse(t *testing.T) {
	out := "merge-queue: left out (conflict; rebase on main after this train): #12 #15\nmerge-queue: train mq/train-10 = main + #10 #11\n"
	r := Parse(out, 0)
	if !r.OK || !slices.Equal(r.Left, []int{12, 15}) || r.NoneMerged {
		t.Fatalf("%+v", r)
	}
	r = Parse("merge-queue: left out #9: its base is feat, not main; retarget it to main\nmerge-queue: left out (conflict; rebase on main after this train): #12\n", 0)
	if !slices.Equal(r.Left, []int{12}) || r.Skipped[9] != "its base is feat, not main; retarget it to main" {
		t.Fatalf("skipped: %+v", r)
	}
	if r = Parse("merge-queue: left out #9: not an open PR\nmerge-queue: no PR to test\n", 1); !r.NoneMerged {
		t.Fatalf("none to test: %+v", r)
	}
	r = Parse("merge-queue: left out (conflict; rebase on main after this train): #3\nmerge-queue: no PR merged cleanly\n", 1)
	if r.OK || !r.NoneMerged || !slices.Equal(r.Left, []int{3}) {
		t.Fatalf("%+v", r)
	}
}

// bisecting finds the first member whose prefix fails in
// at most ceil(log2 n) runs after the whole train failed.
func TestBisect(t *testing.T) {
	for n := 1; n <= MaxMembers; n++ {
		for bad := range n {
			b := NewBisect(n)
			runs := 0
			for !b.Done() {
				k := b.Next()
				b.Record(k, k <= bad) // prefix k holds member bad only when k > bad
				runs++
			}
			if b.Culprit() != bad {
				t.Fatalf("n=%d bad=%d: culprit %d", n, bad, b.Culprit())
			}
			if lim := map[int]int{1: 0, 2: 1, 3: 2, 4: 2, 5: 3, 6: 3, 7: 3, 8: 3}[n]; runs > lim {
				t.Fatalf("n=%d bad=%d: %d runs, want at most %d", n, bad, runs, lim)
			}
		}
	}
}

// the gate names main; a stale green forms a train alone and
// is tried again once main moves.
func TestFreshCIMainAndStaleMembers(t *testing.T) {
	r := Parse("merge-queue: main c0ffee0000000000000000000000000000000001\nmerge-queue: train mq/train-5 = main + #5\n", 0)
	if r.Main != "c0ffee0000000000000000000000000000000001" {
		t.Fatalf("main %q", r.Main)
	}
	m := Member{PR: "u5", Number: 5, Head: "h5", Main: "m1"}
	if got := Form([]Member{m}, nil); len(got) != 1 {
		t.Fatalf("a stale green alone formed %v", got)
	}
	if Form([]Member{{PR: "u6", Number: 6, Head: "h6"}}, nil) != nil {
		t.Fatal("one pending PR formed a train")
	}
	moved := m
	moved.Main = "m2"
	if m.Key() == moved.Key() {
		t.Fatal("a stale green's key does not name main")
	}
}

// V0.train-covered-runs: the gate names the workflows it stands in for; one
// that names none covers none.
func TestParseCovers(t *testing.T) {
	if r := Parse("merge-queue: covers checks.yml lint.yml\nmerge-queue: train mq/train-5 = main + #5\n", 0); !slices.Equal(r.Covers, []string{"checks.yml", "lint.yml"}) {
		t.Fatalf("covers %v", r.Covers)
	}
	if r := Parse("merge-queue: train mq/train-5 = main + #5\n", 0); r.Covers != nil {
		t.Fatalf("covers %v", r.Covers)
	}
}
