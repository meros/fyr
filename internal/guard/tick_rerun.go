package guard

import (
	"fmt"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// The kill and rerun of the owner's rerunnable classes (V0.rerun-classes):
// work that costs less to run again than to hold frozen is killed, and its
// thread is woken to run it again when the gate lets it.

// rerunStuck kills each kept freeze that could not wake within RerunAfter and
// is rerunnable, so it runs again; it returns the freezes still kept and how
// many it killed.
func (t *tick) rerunStuck(keep []Frozen, sig resource.Signals) ([]Frozen, int) {
	if !t.in.Can.Rerun || len(keep) == 0 {
		return keep, 0
	}
	var still []Frozen
	killed := 0
	for _, f := range keep {
		if t.in.Now.Sub(f.At) >= RerunAfter {
			if entry := t.rerunEntry(f); entry != "" && t.rerunKill(f, entry, fmt.Sprintf("frozen %s and could not wake", RerunAfter), sig) {
				killed++
				continue
			}
		}
		still = append(still, f)
	}
	return still, killed
}

// rerunEntry is the owner's entry that makes f's work rerunnable now, "" when
// it is not: no entry matches, it is a service, or its class is capped.
func (t *tick) rerunEntry(f Frozen) string {
	if !t.in.Can.Kill || t.in.View.Service(f.Owner) {
		return ""
	}
	entry := t.in.View.Rerunnable(f.Class, f.Cmd)
	if entry == "" {
		return ""
	}
	if ks := recent(t.st.RerunKills[entry], t.in.Now); len(ks) >= RerunCap {
		until := ks[len(ks)-RerunCap].Add(RerunCapFor)
		t.once("rerun-cap:"+entry, fmt.Sprintf("not killing class=%q: killed %d times in an hour; frozen instead until %s", entry, RerunCap, until.Format("15:04")))
		return ""
	}
	return entry
}

// shortJob says thread's admitted job usually ends within RerunShort, so a
// rerun costs less than a freeze.
func (t *tick) shortJob(thread string) (time.Duration, bool) {
	w, ok := t.in.View.Wall(thread)
	return w, ok && w > 0 && w < RerunShort
}

// rerunKill kills f's work for entry, says why, and arranges its rerun; false
// when nothing was killed (the freeze then stays).
func (t *tick) rerunKill(f Frozen, entry, why string, sig resource.Signals) bool {
	now, st := t.in.Now, &t.st
	n := t.ask(Decision{Kind: Kill, Thread: f.Owner, Undeclared: f.Undeclared}).N
	if n == 0 {
		t.once("kill:"+f.Owner, fmt.Sprintf("could not kill thread=%s class=%q: no process left in its cgroup", f.Owner, entry))
		return false
	}
	kind, work := "job", "job"
	if f.Undeclared {
		kind, work = "undeclared work", "undeclared"
	}
	if st.RerunKills == nil {
		st.RerunKills = map[string][]time.Time{}
	}
	ks := append(recent(st.RerunKills[entry], now), now)
	st.RerunKills[entry] = ks
	kept := map[string][]time.Time{}
	for e, ks := range st.RerunKills {
		if ks = recent(ks, now); len(ks) > 0 {
			kept[e] = ks
		} else {
			delete(st.RerunKills, e)
		}
	}
	t.emit(Decision{Kind: KeepKills, Kills: kept})
	t.emit(Decision{Kind: RerunWait, Thread: f.Owner, Entry: entry})
	if f.Undeclared {
		u := st.UndFroze[f.Owner]
		u.ThawedAt = now
		st.UndFroze[f.Owner] = u
	}
	t.log("guard: killed %s thread=%s class=%q why=%q procs=%d mem=%s frozen_for=%s kills_this_hour=%d %s", kind, f.Owner, entry, why, n, resource.GB(float64(f.Mem)), now.Sub(f.At).Round(time.Second), len(ks), SignalsLine(sig))
	t.record(resource.GuardEvent{At: now, Kind: "kill", Work: work, Thread: f.Owner, Class: entry}, sig)
	if len(ks) == RerunCap {
		t.log("guard: class=%q killed %d times in an hour: frozen instead of killed until %s", entry, RerunCap, ks[0].Add(RerunCapFor).Format("15:04"))
		t.record(resource.GuardEvent{At: now, Kind: "capped", Class: entry}, sig)
	}
	if !f.Undeclared {
		t.emit(Decision{Kind: Raise, Thread: f.Owner})   // while it still holds the admission: its class is known
		t.emit(Decision{Kind: Release, Thread: f.Owner}) // the rerun is admitted again
	}
	t.emit(Decision{Kind: HoldKilled, Thread: f.Owner, Entry: entry}) // V0.killed-job-wake
	t.notify(f.Owner, map[string]any{"killed": entry, "work": f.Undeclared})
	return true
}
