package core

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// a thread whose agent has an armed watch of its own (a
// wake-up at a time, a wait for a change to go live) still has work coming:
// Attention puts it in Working as Waiting, with the watch as the reason,
// instead of in Seen as if it were finished. workGoing already counts it.

// agentWatches are the thread's armed notify watches (agent or owner quota
// wakes), soonest wake-up first.
func agentWatches(t *Thread) []Rule {
	var at, other []Rule
	for _, r := range t.Rules {
		if !namedWatch(r) {
			continue
		}
		if (r.When.Kind == WhenAt || r.When.Kind == WhenQuota) && r.When.At != nil {
			at = append(at, r)
		} else {
			other = append(other, r)
		}
	}
	slices.SortStableFunc(at, func(a, b Rule) int { return a.When.At.Compare(*b.When.At) })
	return append(at, other...)
}

// namedWatch reports an armed notify watch the row names: the agent's, or the
// owner's quota wake.
func namedWatch(r Rule) bool {
	return r.Purpose == PurposeWatch && (r.CreatedBy == ByAgent || r.CreatedBy == ByOwner) && r.Status == RuleArmed
}

// WatchWaitText is the Waiting reason of a thread with armed agent watches,
// or "" when it has none: "Wakes 07:00: check the soak test", "Waiting for
// PR #1009 to go live", with "+N more" for the rest. Times are in now's
// location (the host's local time when now is time.Now()); the date shows when
// it is not today.
func WatchWaitText(t *Thread, now time.Time) string {
	return watchWait(t, now, func(Rule) bool { return true })
}

// watchWait is WatchWaitText over the watches counts takes.
func watchWait(t *Thread, now time.Time, counts func(Rule) bool) string {
	ws := slices.DeleteFunc(agentWatches(t), func(r Rule) bool { return !counts(r) })
	if len(ws) == 0 {
		return ""
	}
	var parts []string
	for _, r := range ws[:min(2, len(ws))] {
		parts = append(parts, watchText(t, r.When, now))
	}
	s := capital(strings.Join(parts, " · "))
	// one wake-up says why it comes. The note is a prompt to
	// the agent, so only its first sentence shows, and only on a lone wait.
	if len(ws) == 1 && ws[0].When.Kind == WhenAt {
		if why := noteLine(str(ws[0].Then.Args["note"])); why != "" {
			s += ": " + why
		}
	}
	if n := len(ws) - len(parts); n > 0 {
		s += fmt.Sprintf(" · +%d more", n)
	}
	return s
}

// watchText is one watch's condition in a few words.
func watchText(t *Thread, w When, now time.Time) string {
	switch w.Kind {
	case WhenAt:
		if w.At == nil {
			break
		}
		return "wakes " + wakeClock(*w.At, now)
	case WhenQuota:
		if w.At == nil {
			break
		}
		when := wakeClock(*w.At, now)
		if w.Window != "" {
			return fmt.Sprintf("wakes %s, when the %s window resets", when, w.Window)
		}
		return fmt.Sprintf("wakes %s, when quota resets", when)
	case WhenReached:
		return "waiting for " + watchedChange(t, w.Change) + " to " + phaseVerb(w.Phase)
	case WhenCondition:
		return "waiting for " + conditionWords(w.Type, w.Status, watchedChange(t, w.Change))
	case WhenHeadMoved:
		return "waiting for a push to " + watchedChange(t, w.Change)
	case WhenRunEnded:
		return "waiting for the run to end"
	case WhenIdleFor:
		return fmt.Sprintf("wakes after %d min idle", max(1, w.Ms/60_000))
	case WhenDepLanded:
		return "waiting for an upstream change to land"
	case WhenHostIdle:
		if w.For == CalmQuiet {
			s := fmt.Sprintf("waiting for %d min of quiet on the computer", w.Minutes)
			if !w.OnBattery {
				s += ", plugged in"
			}
			return s
		}
		if w.For == CalmStart {
			if w.OnBattery {
				return "waiting for room on the computer to start work"
			}
			return "waiting for room on the computer, plugged in, to start work"
		}
		return fmt.Sprintf("waiting for the computer to be calm for %s", calmFor(w.Ms))
	}
	return "watching"
}

// wakeClock formats t in now's location (the host's local time when now is
// time.Now()), adding the date when it is not today.
func wakeClock(t, now time.Time) string {
	at := t.In(now.Location())
	if at.Year() == now.Year() && at.YearDay() == now.YearDay() {
		return at.Format("15:04")
	}
	return at.Format("2 Jan 15:04")
}

// watchedChange names a watched change with changeName, or its ref when
// the thread does not have it.
func watchedChange(t *Thread, ref string) string {
	if c := FindChange(t, ref); c != nil {
		return changeName(c)
	}
	return ref
}

// phaseVerb is a phase as something a change does.
func phaseVerb(p Phase) string {
	switch p {
	case PhaseReview:
		return "be ready for review"
	case PhaseLanded:
		return "merge"
	case PhaseLive:
		return "go live"
	}
	return "be " + string(p)
}

// conditionWords is a watched condition in the owner's words:
// "PR #12 to reach prod", never the record's "deploy:prod ok on PR #12".
func conditionWords(typ CondType, status CondStatus, change string) string {
	if stage, ok := strings.CutPrefix(string(typ), string(CondDeploy)+":"); ok {
		switch status {
		case CondFail:
			return change + " to fail on " + stage
		case CondPending:
			return change + " to start its deploy to " + stage
		}
		return change + " to reach " + stage
	}
	name := string(typ)
	switch typ {
	case CondChecks:
		name = "CI"
	case CondReview:
		switch status {
		case CondFail:
			return "review comments on " + change
		case CondPending:
			return "a review of " + change
		}
		return "an approval on " + change
	case CondConflict:
		if status == CondFail {
			return "a conflict on " + change
		}
		return change + " to have no conflict"
	case CondDeploy:
		name = "the deploy"
	case CondAfter:
		switch status {
		case CondFail:
			return "an upstream dependency of " + change + " to fail"
		case CondPending:
			return "an upstream dependency of " + change + " to wait"
		}
		return "upstream dependencies of " + change + " to land"
	default:
		name = strings.NewReplacer("_", " ", "-", " ", ":", " ").Replace(name)
	}
	switch status {
	case CondFail:
		return name + " to fail on " + change
	case CondPending:
		return name + " to start on " + change
	}
	return name + " to pass on " + change
}

// noteLineMax keeps a wake-up's reason to about one line of a row.
const noteLineMax = 90

// namesCommit reports a word that can only be a commit's hash: 7 to 40 hex
// digits, with both a digit and a letter, so never a number or a word.
func namesCommit(s string) bool {
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) >= 7 && len(w) <= 40 && strings.Trim(w, "0123456789abcdef") == "" && strings.ContainsAny(w, "0123456789") && strings.ContainsAny(w, "abcdef") {
			return true
		}
	}
	return false
}

// noteLine is the first sentence of a note, one short line; "" when that
// sentence is written for a machine (a path, a link, code, a tool, a commit).
func noteLine(note string) string {
	note, _, _ = strings.Cut(strings.TrimSpace(note), "\n")
	if i := strings.Index(note, ". "); i > 0 {
		note = note[:i]
	}
	if strings.ContainsAny(note, "`{}<>$_") || strings.Contains(note, " /") || strings.Contains(note, "://") || strings.HasPrefix(note, "/") || namesCommit(note) {
		return ""
	}
	return TruncHeadRunes(strings.TrimRight(strings.TrimSpace(note), ".:"), noteLineMax)
}

// capital is s with its first letter as a capital.
func capital(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// calmFor is a hostIdle watch's spell in a few words: "90 s", "5 min".
func calmFor(ms int64) string {
	if ms < 120_000 {
		return fmt.Sprintf("%d s", max(1, ms/1000))
	}
	return fmt.Sprintf("%d min", ms/60_000)
}
