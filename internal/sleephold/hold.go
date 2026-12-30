// Package sleephold decides when the heavy jobs Fyr froze before the host
// slept may run again (V0.sleep-hold). It is pure: the engine feeds it the
// host's sleep and wake (from logind), whether the owner's session is
// locked, and whether the host is calm, and it answers with what to thaw.
//
// The rule: the jobs freeze before the sleep. After the wake they stay
// frozen until the session is unlocked and the host has been calm for
// CalmFor since the unlock, or until the host has been awake for MaxAwake
// whatever the lock says (a lid open on a desk, a server, an owner on the
// phone), so work never stands still for ever. Then they thaw one at a
// time, ReleaseGap apart while the host is calm and at most ReleaseMaxGap
// apart when it is not, but never while memory stalls. The owner's Go on
// thaws them all at once.
package sleephold

import "time"

// The rule's times.
const (
	// CalmFor is the calm spell after the unlock before the first thaw.
	CalmFor = time.Minute
	// MaxAwake is the longest the jobs wait after the wake for the unlock
	// and the calm.
	MaxAwake = 10 * time.Minute
	// ReleaseGap is the least time between two thaws; ReleaseMaxGap the
	// most, when the host does not become calm.
	ReleaseGap    = 20 * time.Second
	ReleaseMaxGap = 90 * time.Second
)

// Phase is where the hold is.
type Phase string

const (
	// Off: nothing is held.
	Off Phase = ""
	// Asleep: the jobs froze, the host sleeps (or is about to).
	Asleep Phase = "asleep"
	// Waking: the host is awake, the jobs wait for the unlock and the calm.
	Waking Phase = "waking"
	// Release: the jobs thaw one at a time.
	Release Phase = "release"
)

// Hold is the state. The zero value holds nothing.
type Hold struct {
	Phase Phase `json:"phase,omitempty"`
	// Since is when the jobs froze, Woke when the host woke last (zero while
	// asleep).
	Since time.Time `json:"since,omitzero"`
	Woke  time.Time `json:"woke,omitzero"`
	// Unlocked is since when the session is seen unlocked after the wake,
	// CalmSince since when the host is calm; zero when not.
	Unlocked  time.Time `json:"unlocked,omitzero"`
	CalmSince time.Time `json:"calmSince,omitzero"`
	// LastThaw is the last thaw of the release.
	LastThaw time.Time `json:"lastThaw,omitzero"`
	// Why is why the release began: "unlocked", "awake" (MaxAwake passed)
	// or "owner" (Go on).
	Why string `json:"why,omitempty"`
}

// Seen is what the engine observes on a tick.
type Seen struct {
	// Locked is the owner's session: true locked, false unlocked; nil when
	// the host has no session to read (a server), which counts as unlocked.
	Locked *bool
	// Calm says the host's CPU, disk and memory are calm now.
	Calm bool
	// MemShort says memory stalls now: no thaw then, not even the one
	// ReleaseMaxGap forces, since a frozen job's memory comes back with it
	// and something else may be reclaiming at that moment.
	MemShort bool
	// Left is how many held jobs are left to thaw.
	Left int
}

// Sleep is the host about to sleep: the jobs freeze. A sleep during the
// wait or the release starts the wait anew and keeps Since.
func (h *Hold) Sleep(now time.Time) {
	if h.Phase == Off {
		h.Since = now
	}
	h.Phase, h.Woke, h.Unlocked, h.CalmSince, h.LastThaw, h.Why = Asleep, time.Time{}, time.Time{}, time.Time{}, time.Time{}, ""
}

// Resume is the host awake again.
func (h *Hold) Resume(now time.Time) {
	if h.Phase != Asleep {
		return
	}
	h.Phase, h.Woke = Waking, now
}

// GoOn is the owner's press: everything held thaws now.
func (h *Hold) GoOn(now time.Time) {
	if h.Phase == Off {
		return
	}
	h.Phase, h.Why = Release, "owner"
	if h.Woke.IsZero() {
		h.Woke = now
	}
}

// Step moves the hold on by one tick and says how many jobs to thaw now:
// 0, 1, or all that are left (the owner's Go on). The hold ends (Off) when
// nothing is left in the release, or when it holds nothing while waking.
func (h *Hold) Step(now time.Time, s Seen) (thaw int) {
	switch h.Phase {
	case Off, Asleep:
		return 0
	}
	if s.Left == 0 {
		*h = Hold{}
		return 0
	}
	if s.Calm {
		if h.CalmSince.IsZero() {
			h.CalmSince = now
		}
	} else {
		h.CalmSince = time.Time{}
	}
	if h.Phase == Waking {
		unlocked := s.Locked == nil || !*s.Locked
		switch {
		case !unlocked:
			h.Unlocked = time.Time{}
		case h.Unlocked.IsZero():
			h.Unlocked = now
		}
		ready := !h.Unlocked.IsZero() && now.Sub(h.Unlocked) >= CalmFor &&
			!h.CalmSince.IsZero() && now.Sub(h.CalmSince) >= CalmFor
		switch {
		case ready:
			h.Phase, h.Why = Release, "unlocked"
		case now.Sub(h.Woke) >= MaxAwake:
			h.Phase, h.Why = Release, "awake"
		default:
			return 0
		}
	}
	if h.Why == "owner" {
		h.LastThaw = now
		return s.Left
	}
	if !h.LastThaw.IsZero() {
		gap := now.Sub(h.LastThaw)
		if gap < ReleaseGap || !s.Calm && gap < ReleaseMaxGap {
			return 0
		}
	}
	if s.MemShort && !s.Calm {
		return 0
	}
	h.LastThaw = now
	return 1
}

// Holding says new heavy jobs wait: the hold is on.
func (h Hold) Holding() bool { return h.Phase != Off }
