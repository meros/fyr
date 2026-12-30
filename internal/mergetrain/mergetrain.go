// Package mergetrain is the plan of a merge train (SPEC 8.4):
// which PRs of a repo form one, in what order, and how a red train is halved
// until the PR that breaks it is found. It runs nothing: the engine runs the
// repo's gate (scripts/merge-queue.sh) and asks this package
// what to run next.
package mergetrain

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// MinPile is how many PRs of one repo waiting for CI at once make a
	// pile-up.
	MinPile = 3
	// MaxMembers caps a train: a longer one costs more bisect runs when red.
	MaxMembers = 8
	// Script is the gate contract a repo opts in with.
	Script = "scripts/merge-queue.sh"
)

// Member is one PR of a train: an open PR with an open merge ask on Head.
type Member struct {
	PR      string    `json:"pr"`
	Number  int       `json:"number"`
	Head    string    `json:"head"`
	Thread  string    `json:"thread"`
	AskedAt time.Time `json:"askedAt"`
	// Main is set on a PR that joins because its green ran on an older
	// main: the main it is stale against.
	Main string `json:"main,omitempty"`
}

// Key names a member on its head: a push is another key. A stale green's
// key also names main, so it is tested again once main moves again.
func (m Member) Key() string {
	if m.Main != "" {
		return m.PR + "@" + m.Head + "@" + m.Main
	}
	return m.PR + "@" + m.Head
}

// Form picks the next train of one repo from its candidates: the ones not
// already tested on their head (seen), oldest ask first, at most MaxMembers.
// nil when fewer than MinPile are left, unless one of them is a stale green: it has no runner job to wait for, so it never waits for a
// pile-up.
func Form(cands []Member, seen func(Member) bool) []Member {
	var out []Member
	for _, m := range cands {
		if m.Number > 0 && m.Head != "" && (seen == nil || !seen(m)) && !slices.ContainsFunc(out, func(o Member) bool { return o.PR == m.PR }) {
			out = append(out, m)
		}
	}
	if len(out) < MinPile && !slices.ContainsFunc(out, func(m Member) bool { return m.Main != "" }) {
		return nil
	}
	slices.SortStableFunc(out, func(a, b Member) int {
		if c := a.AskedAt.Compare(b.AskedAt); c != 0 {
			return c
		}
		return a.Number - b.Number
	})
	return out[:min(len(out), MaxMembers)]
}

// Name is a train's name: train-<first PR>, the script's branch mq/train-<n>.
func Name(ms []Member) string {
	if len(ms) == 0 {
		return ""
	}
	return fmt.Sprintf("train-%d", ms[0].Number)
}

// Numbers are the members' PR numbers in order, the script's arguments.
func Numbers(ms []Member) []int {
	out := make([]int, len(ms))
	for i, m := range ms {
		out[i] = m.Number
	}
	return out
}

// List writes numbers as "#a #b #c".
func List(ns []int) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = "#" + strconv.Itoa(n)
	}
	return strings.Join(s, " ")
}

// Result is one run of the gate script on a list of PRs.
type Result struct {
	OK bool
	// Left are the PRs the script left out for a conflict.
	Left []int
	// Skipped are the PRs the script did not try, with why (a base that is
	// not main): not tested, and not to blame.
	Skipped map[int]string
	// NoneMerged: no PR merged cleanly, or none was left to test, so no
	// gate ran.
	NoneMerged bool
	// Err is a run that could not start or stopped (not a red gate).
	Err error
	// Tail is the end of its output, for the owner.
	Tail string
	// Main is the origin/main the train was built on.
	Main string
	// Covers are the workflow files whose pull_request runs the gate stands
	// in for (V0.train-covered-runs); none when the script names none.
	Covers []string
}

var leftLine = regexp.MustCompile(`(?m)^merge-queue: left out[^:]*\):\s*(.*)$`)
var prNum = regexp.MustCompile(`#(\d+)`)
var mainLine = regexp.MustCompile(`(?m)^merge-queue: main ([0-9a-f]{40})\s*$`)
var coversLine = regexp.MustCompile(`(?m)^merge-queue: covers ([^\n]+)$`)
var skipLine = regexp.MustCompile(`(?m)^merge-queue: left out #(\d+): (.*)$`)

// Parse reads the merge-queue script's output and exit code.
func Parse(out string, exit int) Result {
	r := Result{OK: exit == 0, NoneMerged: strings.Contains(out, "merge-queue: no PR merged cleanly") || strings.Contains(out, "merge-queue: no PR to test")}
	for _, m := range skipLine.FindAllStringSubmatch(out, -1) {
		if v, err := strconv.Atoi(m[1]); err == nil {
			if r.Skipped == nil {
				r.Skipped = map[int]string{}
			}
			r.Skipped[v] = m[2]
		}
	}
	if m := leftLine.FindStringSubmatch(out); m != nil {
		for _, n := range prNum.FindAllStringSubmatch(m[1], -1) {
			if v, err := strconv.Atoi(n[1]); err == nil {
				r.Left = append(r.Left, v)
			}
		}
	}
	if m := mainLine.FindStringSubmatch(out); m != nil {
		r.Main = m[1]
	}
	if m := coversLine.FindStringSubmatch(out); m != nil {
		r.Covers = strings.Fields(m[1])
	}
	r.Tail = tail(out, 1500)
	return r
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

// Bisect finds the shortest failing prefix of a train whose whole length
// fails: prefix Lo passes (0, main alone, is taken to pass) and prefix Hi
// fails. Each step runs prefix Next(); when Done, member Hi-1 breaks it.
type Bisect struct{ Lo, Hi int }

// NewBisect starts on a train of n members that failed as a whole.
func NewBisect(n int) *Bisect { return &Bisect{Lo: 0, Hi: n} }

// Done reports that the failing member is known.
func (b *Bisect) Done() bool { return b.Hi-b.Lo <= 1 }

// Next is the length of the prefix to run next.
func (b *Bisect) Next() int { return (b.Lo + b.Hi + 1) / 2 }

// Record notes the result of running the prefix of length k.
func (b *Bisect) Record(k int, ok bool) {
	if ok {
		b.Lo = max(b.Lo, k)
	} else {
		b.Hi = min(b.Hi, k)
	}
}

// Culprit is the index of the member that breaks the train.
func (b *Bisect) Culprit() int { return b.Hi - 1 }
