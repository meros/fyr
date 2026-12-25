package learn

// Decision 0029 S3 (#187): each finished job teaches its class. The table
// keeps raw measures (cores, bytes, seconds), so a changed capacity or
// another host does not invalidate them; the cost is computed at admission
// (resource.NeedOf, CPU and memory apart). internal/cgroup measures
// each job (jobs.Jobs) and hands its record here when it ends.

import (
	"encoding/json"
	"log"
	"slices"
	"strings"
	"sync"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/kvstore"
)

// CostsKey is where the table is kept in the store's KV table.
const CostsKey = "slot-costs"

// CostsRaiseKey is where pending peak raises (waiting for a class's first peak)
// are kept in the store's KV table.
const CostsRaiseKey = "slot-costs-raise"

// Learning rates: demand and the memory peak follow a run's high and decay by
// peakDecay a run (the average under-predicted the runs that
// matter). A starved run (its demand factor above starvedAt) says little about
// the demand, so it only moves it by α/2.
const (
	alpha     = 0.3
	starvedAt = 3.0
	peakDecay = 0.9
	keepWalls = 10
)

// Run is what one finished job teaches its class: its demand (cores it
// would have used), the cores it got, its memory peak and its wall time in
// seconds.
type Run struct {
	Class         string
	Demand, Cores float64
	Peak          uint64
	// Work is Peak without the page cache the kernel can drop; only an Own
	// run's counts.
	Work uint64
	Wall float64
	// Own: measured from the command's own start to its own end, with no
	// other heavy command of its thread beside it. Shared: its wall is its own
	// but another heavy command ran beside it, so Demand and Peak are only an
	// upper bound.
	Own, Shared bool
}

// Costs is the learned cost table, per class. The zero value works; KV, set
// before the first call, keeps it across a restart.
type Costs struct {
	KV kvstore.Table

	mu     sync.Mutex
	saveMu sync.Mutex // orders the KV writes; taken without mu
	loaded bool
	table  map[string]resource.Learned
	// raise: per class, a peak raise (RaisePeak) that waits for its first
	// peak (persisted at CostsRaiseKey).
	raise map[string]float64
}

func (c *Costs) loadLocked() {
	if c.loaded {
		return
	}
	c.loaded = true
	c.table = map[string]resource.Learned{}
	if c.KV == nil {
		return
	}
	if raw, _ := c.KV.GetKV(CostsKey); raw != "" {
		if err := json.Unmarshal([]byte(raw), &c.table); err != nil {
			log.Printf("jobs: stored costs unreadable, starting empty: %v", err)
			c.table = map[string]resource.Learned{}
		}
	}
	// a Mac learned classes from holds it could not measure.
	for k, l := range c.table {
		if l.Demand == 0 && l.Peak == 0 {
			delete(c.table, k)
		}
	}
	// restore pending peak raises waiting for a class's
	// first peak, ignoring any entry whose class already has a learned peak.
	if raw, _ := c.KV.GetKV(CostsRaiseKey); raw != "" {
		var m map[string]float64
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			log.Printf("jobs: stored peak raises unreadable, starting empty: %v", err)
		} else {
			for k, f := range m {
				if f > 1 && c.table[k].Peak == 0 {
					if c.raise == nil {
						c.raise = map[string]float64{}
					}
					c.raise[k] = f
				}
			}
		}
	}
}

// Learn adds each run to its class and stores the table, the I/O after the
// lock.
func (c *Costs) Learn(runs ...Run) {
	c.mu.Lock()
	c.loadLocked()
	before := len(c.raise)
	for _, r := range runs {
		c.learnLocked(r)
	}
	raw := c.rawLocked()
	var raiseRaw string
	var saveRaise bool
	if len(c.raise) != before {
		raiseRaw, saveRaise = c.raiseRawLocked()
	}
	c.mu.Unlock()
	c.save(raw, raiseRaw, saveRaise)
}

// learnLocked adds r to its class. A run that measured nothing teaches
// nothing: it would make the class cost almost nothing. unless it was instant (at most resource.InstantWall): then it ended before
// the sampler read it and teaches resource.InstantDemand; a long run that
// measured nothing still adds its wall to a learned class, so the class is
// not Instant any more.
func (c *Costs) learnLocked(r Run) {
	l := c.table[r.Class]
	if r.Shared && l.Own >= resource.OwnRuns {
		// a bound may lower what the class's own runs taught,
		// never raise it.
		r.Demand, r.Peak = min(r.Demand, l.Demand), min(r.Peak, l.Peak)
	}
	if r.Demand == 0 && r.Peak == 0 {
		switch {
		case r.Wall > 0 && r.Wall <= resource.InstantWall:
			r.Demand = resource.InstantDemand
		case l.Runs > 0 && r.Wall > resource.InstantWall:
			l.Streak, l.StreakPeak = 0, 0
			l.Walls = append(l.Walls, r.Wall)
			if len(l.Walls) > keepWalls {
				l.Walls = l.Walls[len(l.Walls)-keepWalls:]
			}
			c.table[r.Class] = l
			return
		default:
			return
		}
	}
	if f, ok := c.raise[r.Class]; ok && r.Peak > 0 {
		r.Peak = uint64(float64(r.Peak) * f) // a raise that waited for this peak
		delete(c.raise, r.Class)
	}
	starved := r.Cores > 0 && r.Demand/r.Cores > starvedAt
	if l.Runs == 0 {
		l.Demand, l.Peak = r.Demand, r.Peak
	} else {
		if starved {
			l.Demand = round2((1-alpha/2)*l.Demand + alpha/2*r.Demand)
		} else {
			l.Demand = round2(max(r.Demand, peakDecay*l.Demand))
		}
		l.Peak = max(r.Peak, uint64(peakDecay*float64(l.Peak)))
	}
	// the newest instant runs in a row, and their peak.
	if r.Wall > 0 && r.Wall <= resource.InstantWall {
		l.Streak++
		l.StreakPeak = max(l.StreakPeak, r.Peak)
	} else {
		l.Streak, l.StreakPeak = 0, 0
	}
	l.Walls = append(l.Walls, r.Wall)
	if len(l.Walls) > keepWalls {
		l.Walls = l.Walls[len(l.Walls)-keepWalls:]
	}
	l.Runs++
	if r.Own {
		ownRun(&l, r)
		l.Works = append(slices.Clone(l.Works), min(r.Work, r.Peak))
		if len(l.Works) > resource.KeepWorks {
			l.Works = l.Works[len(l.Works)-resource.KeepWorks:]
		}
	}
	c.table[r.Class] = l
}

// ownRun counts r among l's own runs; the OwnRuns-th replaces
// what l learned before by the highest of them.
func ownRun(l *resource.Learned, r Run) {
	l.Own++
	if l.Own > resource.OwnRuns {
		return
	}
	l.OwnDemand, l.OwnPeak = max(l.OwnDemand, r.Demand), max(l.OwnPeak, r.Peak)
	l.OwnWalls = append(l.OwnWalls, r.Wall)
	if l.Own == resource.OwnRuns {
		l.Demand, l.Peak, l.Walls = l.OwnDemand, l.OwnPeak, l.OwnWalls
		l.OwnDemand, l.OwnPeak, l.OwnWalls = 0, 0, nil
	}
}

// rawLocked is the table to store; nil without a KV.
func (c *Costs) rawLocked() []byte {
	if c.KV == nil {
		return nil
	}
	b, _ := json.Marshal(c.table)
	return b
}

// raiseRawLocked is the pending raises to store ("" deletes the KV key when
// empty); false without a KV.
func (c *Costs) raiseRawLocked() (string, bool) {
	if c.KV == nil {
		return "", false
	}
	if len(c.raise) == 0 {
		return "", true
	}
	b, _ := json.Marshal(c.raise)
	return string(b), true
}

// save writes tableRaw (CostsKey) and/or raiseRaw (CostsRaiseKey) without c.mu,
// ordered by saveMu. CostsKey is written before CostsRaiseKey so a crash
// between the two never applies a consumed raise twice.
func (c *Costs) save(tableRaw []byte, raiseRaw string, saveRaise bool) {
	if tableRaw == nil && !saveRaise {
		return
	}
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	if tableRaw != nil {
		if err := c.KV.SetKV(CostsKey, string(tableRaw)); err != nil {
			log.Printf("jobs: store costs: %v", err)
		}
	}
	if saveRaise {
		if err := c.KV.SetKV(CostsRaiseKey, raiseRaw); err != nil {
			log.Printf("jobs: store peak raises: %v", err)
		}
	}
}

// Learned is class's measures; false before its first run.
func (c *Costs) Learned(class string) (resource.Learned, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadLocked()
	l, ok := c.table[class]
	return l, ok
}

// TinyMemory says class has at least one learned entry (unqualified or under
// any "Project: class" prefix) and every such entry proves tiny memory on sig.
func (c *Costs) TinyMemory(class string, sig resource.Signals) bool {
	if class == "" || sig.Memory == 0 {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadLocked()
	found := false
	for k, l := range c.table {
		if k == class {
			found = true
			if !l.TinyMemory(sig) {
				return false
			}
			continue
		}
		if _, rest, ok := strings.Cut(k, ": "); ok && rest == class {
			found = true
			if !l.TinyMemory(sig) {
				return false
			}
		}
	}
	return found
}

// Put sets class's measures as if learned (a test's starting table).
func (c *Costs) Put(class string, l resource.Learned) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadLocked()
	c.table[class] = l
}

// RaisePeak multiplies class's learned memory peak by f (decision 0036 (F): ×1.2 after Fyr killed a job of it to free memory, as
// VPA raises an estimate after an overrun), so its rerun is admitted only
// where the larger peak fits. False when the class has no peak yet: then the
// raise waits for the peak its running job teaches (a
// first run that hit its limit was lost, and taught the limit as its peak).
//
// need says the job was short of the memory itself (a kill): its working-set
// peaks rise too. A hit of memory.high is mostly page cache, so it raises only
// the peak the limit is sized from (V0.queue-fast-fair).
func (c *Costs) RaisePeak(class string, f float64, need bool) bool {
	c.mu.Lock()
	c.loadLocked()
	l, ok := c.table[class]
	if !ok || l.Peak == 0 {
		if c.raise == nil {
			c.raise = map[string]float64{}
		}
		c.raise[class] = max(1, c.raise[class]) * f
		raiseRaw, saveRaise := c.raiseRawLocked()
		c.mu.Unlock()
		c.save(nil, raiseRaw, saveRaise)
		return false
	}
	l.Peak = uint64(float64(l.Peak) * f)
	if need {
		l.Works = slices.Clone(l.Works)
		for i, w := range l.Works {
			l.Works[i] = uint64(float64(w) * f)
		}
	}
	c.table[class] = l
	var raiseRaw string
	var saveRaise bool
	if _, had := c.raise[class]; had {
		delete(c.raise, class)
		raiseRaw, saveRaise = c.raiseRawLocked()
	}
	raw := c.rawLocked()
	c.mu.Unlock()
	c.save(raw, raiseRaw, saveRaise)
	return true
}

// Reset forgets class (the owner's Reset); false when it was not learned.
func (c *Costs) Reset(class string) bool {
	c.mu.Lock()
	c.loadLocked()
	_, ok := c.table[class]
	_, hadRaise := c.raise[class]
	if !ok && !hadRaise {
		c.mu.Unlock()
		return false
	}
	delete(c.table, class)
	delete(c.raise, class)
	var raw []byte
	if ok {
		raw = c.rawLocked()
	}
	var raiseRaw string
	var saveRaise bool
	if hadRaise {
		raiseRaw, saveRaise = c.raiseRawLocked()
	}
	c.mu.Unlock()
	c.save(raw, raiseRaw, saveRaise)
	return ok
}

func round2(v float64) float64 { return float64(int(v*100+0.5)) / 100 }
