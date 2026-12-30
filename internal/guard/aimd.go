package guard

// Decision 0029 slice S4 (#188), per resource: the budget adapts
// slowly to the host (AIMD, as TCP and Netflix's concurrency limits do).
// Memory pressure (headroom under the reserve, or a critical stall of the
// agents themselves; a stall of the rest of the host holds new
// jobs in Decide but says nothing about what they may use) cuts the memory budget; new jobs running slow for a minute cut the CPU budget;
// while a job waits on a calm host and nothing was admitted for a while, the
// resource that held it back grows. Slow steps and holds, because the probe,
// PSI and the jobs take time to show a change. Without a provider the
// budget stays full (the fixed count holds).

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// The controller's settings.
const (
	AIMDEvery = 30 * time.Second // at most one step this often
	AIMDHold  = 60 * time.Second // the calm or the slowdown must last this long
	AIMDUp    = 0.125            // added to a factor a step (12.5 % of the host)
	AIMDDown  = 0.75             // a factor's share kept on a cut
	AIMDCalm  = 1.2              // a slowdown under this is calm
	AIMDSlow  = 3.0              // a slowdown over this, held AIMDHold, cuts CPU
	AIMDMax   = 2.0              // a factor's ceiling
	// a kept budget younger than this is taken back on
	// start; it is written on each move and at least this often.
	AIMDKeep  = 30 * time.Minute
	AIMDWrite = 5 * time.Minute
	// on a roomy host (the agents' headroom at least
	// AIMDRoomy, the host's own stall not critical, oomd not near) the agents'
	// critical stall cuts the memory budget only once it has held AIMDHold;
	// a single PSI trigger fire (200 ms in 2 s) is a blip. While roomy, a
	// factor under 1 grows back AIMDRestore a step, an elevated stall or not.
	AIMDRoomy   = resource.RoomyShare
	AIMDRestore = 0.25
	// V0.queue-fast-fair: on a calm and roomy host with a calm disk a budget
	// that holds a job back grows AIMDRestore as often as AIMDFastEvery, once
	// the last admitted job has run AIMDFastHold (the slowdown and the
	// headroom show it by then). The slow steps are for a host near its limits.
	AIMDFastEvery = 10 * time.Second
	AIMDFastHold  = 20 * time.Second
)

// AIMD is one host's budget controller; N is the host's `slots` setting:
// a factor never falls under 1/N (one prior job's share).
type AIMD struct {
	N float64
	// KV keeps the budget across a restart of fyrd, beside the guard's other
	// state; nil keeps it in memory only.
	KV KV
	// OldPath is the file a fyrd before V0.budget-in-store kept the budget in.
	// It is read at the start and never written; "" reads none.
	OldPath string
	// Policy is the host's thresholds, as admission reads them;
	// zero is DefaultPolicy.
	Policy resource.Policy

	f         resource.Factors
	started   bool
	last      time.Time
	slowSince time.Time
	critSince time.Time // the agents' critical stall, held since
	why       string
	written   time.Time
	wrote     resource.Factors // the budget KV holds
}

// KV is the host's store, where the guard's state outlives fyrd.
type KV interface {
	GetKV(key string) (string, error)
	SetKV(key, value string) error
}

// BudgetKey is the budget's key in KV.
const BudgetKey = "engine.slotBudget"

// keptPrefix starts the reason of a budget read back after a restart.
const keptPrefix = "kept across a restart: "

// trimKept drops every keptPrefix a reason already carries: a file an older
// fyrd wrote may hold several.
func trimKept(why string) string {
	for strings.HasPrefix(why, keptPrefix) {
		why = strings.TrimPrefix(why, keptPrefix)
	}
	return why
}

// kept is the budget as KV holds it.
type kept struct {
	resource.Factors
	Why string    `json:"why"`
	At  time.Time `json:"at"`
}

// Step moves the budget at now: waiting is whether a job waits, lastGrant
// the pool's last admission, binding the resource that holds the head back
// (resource.ResCPU, resource.ResMem, resource.ResHeadroom or ""; Snapshot.Bound). It returns the factors and why.
func (a *AIMD) Step(now time.Time, s resource.Signals, waiting bool, lastGrant time.Time, binding string) (resource.Factors, string) {
	if !a.started {
		a.started, a.f, a.last, a.why = true, resource.Full, now, "the full budget"
		if k, ok := a.load(now); ok {
			// what an earlier restart kept says so once.
			a.f, a.why, a.written, a.wrote = k.Factors, keptPrefix+trimKept(k.Why), k.At, k.Factors
		}
		return a.f, a.why
	}
	defer a.save(now)
	if s.Provider == "" {
		a.f, a.why = resource.Full, "no measures on this host: the fixed count"
		return a.f, a.why
	}
	slow := s.Slowdown != nil && *s.Slowdown > AIMDSlow
	if !slow {
		a.slowSince = time.Time{}
	} else if a.slowSince.IsZero() {
		a.slowSince = now
	}
	own := s.AgentsStall
	if own == "" {
		own = s.Stall
	}
	if own != resource.StallCritical {
		a.critSince = time.Time{}
	} else if a.critSince.IsZero() {
		a.critSince = now
	}
	pol := a.Policy
	if pol == (resource.Policy{}) {
		pol = resource.DefaultPolicy
	}
	roomy := Roomy(s, pol)
	// fast: nothing on the host says no, so a waiting job is held back by the
	// budget alone.
	fast := roomy && waiting && s.DiskCalm() && s.Slowdown != nil && *s.Slowdown < AIMDCalm &&
		okStall(own) && okStall(s.Stall) && (lastGrant.IsZero() || now.Sub(lastGrant) >= AIMDFastHold)
	if d := now.Sub(a.last); d < AIMDEvery && !(fast && d >= AIMDFastEvery) {
		return a.f, a.why
	}
	a.last = now
	floor := 1.0
	if a.N > 0 {
		floor = 1 / a.N
	}
	// on a roomy host the agents' critical stall must hold
	// AIMDHold (two steps in a row) before it cuts; a squeeze cuts at once.
	stalled := own == resource.StallCritical && (!roomy || now.Sub(a.critSince) >= AIMDHold)
	short := (s.Headroom != nil && *s.Headroom < s.Reserve(pol)) || stalled
	// A saturated disk leaves the CPU idle, which must not read as room.
	quiet := s.DiskCalm() && s.Slowdown != nil && *s.Slowdown < AIMDCalm && !short && own != resource.StallCritical
	calm := quiet && own != resource.StallElevated && s.Stall != resource.StallElevated && s.Stall != resource.StallCritical
	// restore: a cut factor grows back fast on a roomy, quiet host.
	restore := quiet && roomy
	// grow is f's next step up, and false when it may not grow: past a cut
	// (f at 1 or more) only on the full calm.
	grow := func(f float64) (float64, bool) {
		if restore && f < 1 {
			return min(1, f+AIMDRestore), true
		}
		if fast {
			return min(AIMDMax, f+AIMDRestore), true
		}
		return min(AIMDMax, f+AIMDUp), calm
	}
	switch {
	case short:
		a.f.Mem = max(floor, round(a.f.Mem*AIMDDown))
		a.why = "memory is short: the memory budget shrinks"
	case slow && now.Sub(a.slowSince) >= AIMDHold:
		a.f.CPU = max(floor, round(a.f.CPU*AIMDDown))
		a.why = fmt.Sprintf("new jobs run %.1f× slower: the CPU budget shrinks", *s.Slowdown)
	case (calm || restore) && waiting && (fast || lastGrant.IsZero() || now.Sub(lastGrant) >= AIMDHold):
		switch binding {
		case resource.ResDisk:
			// the disk holds it back; no budget changes that.
		case resource.ResHeadroom:
			// memory outside the budget holds the head
			// back; a larger budget would not admit it, only admit more once
			// that memory is freed (up to AIMDMax of the host).
		case resource.ResMem:
			if v, ok := grow(a.f.Mem); ok {
				a.f.Mem, a.why = v, "the host is calm and a job waits for memory: the memory budget grows"
			}
		default:
			if v, ok := grow(a.f.CPU); ok {
				a.f.CPU, a.why = v, "the host is calm and a job waits for CPU: the CPU budget grows"
			}
		}
	}
	return a.f, a.why
}

// okStall: a stall level that is neither elevated nor critical.
func okStall(s resource.Stall) bool {
	return s != resource.StallElevated && s != resource.StallCritical
}

// Roomy says the host has room whatever the agents' stall reads: their headroom is at least AIMDRoomy, the host's own
// stall is not critical, the swap is not full and oomd's limit is not near.
// On 9 Dec a host at 68-77 % headroom saw the PSI trigger fire about once a
// minute and each fire cut the memory budget, down to 1/N for an hour.
func Roomy(s resource.Signals, p resource.Policy) bool { return s.Roomy(p) }

func round(v float64) float64 { return float64(int(v*1000+0.5)) / 1000 }

// before, every start of fyrd (each deploy) began at the
// full budget, admitted two jobs into a host the budget had learned was full,
// and the memory guard froze one within a minute (19 Nov: 09:53, 11:04,
// 12:34). The budget is now kept in KV and taken back when it is younger
// than AIMDKeep, bounded to 1/N–AIMDMax.
//
// The newest of KV and OldPath counts: the file is newer after an update from
// a fyrd that wrote it, and after a rollback to one.
func (a *AIMD) load(now time.Time) (kept, bool) {
	var k kept
	found := false
	take := func(from string, b []byte) {
		var c kept
		if json.Unmarshal(b, &c) != nil || c.CPU <= 0 || c.Mem <= 0 {
			log.Printf("slots: ignoring an unreadable %s", from)
			return
		}
		if age := now.Sub(c.At); age < 0 || age > AIMDKeep {
			return
		}
		if !found || c.At.After(k.At) {
			k, found = c, true
		}
	}
	if a.KV != nil {
		if raw, err := a.KV.GetKV(BudgetKey); err != nil {
			log.Printf("slots: cannot read the kept budget: %v", err)
		} else if raw != "" {
			take("kept budget", []byte(raw))
		}
	}
	if a.OldPath != "" {
		if b, err := os.ReadFile(a.OldPath); err == nil {
			take(a.OldPath, b)
		}
	}
	if !found {
		return kept{}, false
	}
	floor := 1.0
	if a.N > 0 {
		floor = 1 / a.N
	}
	k.CPU = min(AIMDMax, max(floor, k.CPU))
	k.Mem = min(AIMDMax, max(floor, k.Mem))
	return k, true
}

// save writes the budget to KV when it moved or the last write is
// AIMDWrite old, so a kept budget's age says when it was last true.
func (a *AIMD) save(now time.Time) {
	if a.KV == nil {
		return
	}
	if a.wrote == a.f && now.Sub(a.written) < AIMDWrite {
		return
	}
	b, err := json.Marshal(kept{Factors: a.f, Why: a.why, At: now})
	if err != nil {
		return
	}
	if err := a.KV.SetKV(BudgetKey, string(b)); err != nil {
		log.Printf("slots: cannot keep the budget: %v", err)
		return
	}
	a.written, a.wrote = now, a.f
}
