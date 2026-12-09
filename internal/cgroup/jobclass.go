package cgroup

// A job's class, and what it learned (decision 0029 S3): the table itself is
// learn.Costs (V0.cgroup-learn); Jobs measures the jobs and names their
// classes.

import (
	"strings"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
)

// seenFor is how long a thread's named job (a refused or announced heavy
// command) names its class while it waits.
const seenFor = 30 * time.Minute

// costTable is the learned cost table, after load gave it j.KV.
func (j *Jobs) costTable() *learn.Costs {
	j.mu.Lock()
	j.load()
	j.mu.Unlock()
	return &j.costs
}

// Learned is class's measures; false before its first run.
func (j *Jobs) Learned(class string) (resource.Learned, bool) {
	if j == nil {
		return resource.Learned{}, false
	}
	return j.costTable().Learned(class)
}

// RaisePeak multiplies class's learned memory peak by f; see
// learn.Costs.RaisePeak.
func (j *Jobs) RaisePeak(class string, f float64) bool {
	if j == nil {
		return false
	}
	return j.costTable().RaisePeak(class, f)
}

// TinyMemory says every learned entry for class proves tiny memory on sig
// (V0.instant-gate-hold).
func (j *Jobs) TinyMemory(class string, sig resource.Signals) bool {
	if j == nil {
		return false
	}
	return j.costTable().TinyMemory(class, sig)
}

// Reset forgets class (the owner's Reset); false when it was not learned.
func (j *Jobs) Reset(class string) bool { return j.costTable().Reset(class) }

// ClassOf is the class a thread's slot runs or will run: its project and
// the heavy command of its hold, or the one it named while waiting (within
// seenFor), else the slot's kind.
func (j *Jobs) ClassOf(thread, kind string) string {
	if j == nil {
		return kind
	}
	j.mu.Lock()
	j.load()
	c := ""
	if h := j.holds[thread]; h != nil && h.class != "" {
		c = h.class
	} else if s, ok := j.seen[thread]; ok && j.now().Sub(j.seenAt[thread]) < seenFor {
		c = s
	}
	p := j.projects[thread]
	j.mu.Unlock()
	if c == "" {
		c = kind
	}
	if p != "" {
		return p + ": " + c
	}
	return c
}

// Qualify is class as ClassOf names it for thread: its project and class
// (V0.admission-tidy: the gate asks the need of a command it has not run yet).
func (j *Jobs) Qualify(thread, class string) string {
	if j == nil {
		return class
	}
	j.mu.Lock()
	p := j.projects[thread]
	j.mu.Unlock()
	if p != "" {
		return p + ": " + class
	}
	return class
}

// RefreshProjects caches the project names of threads, asking Project
// outside every lock (#206's order: nothing under Jobs.mu or the pool's lock
// calls the engine). The sampler's Tick calls it for the pool's owners.
func (j *Jobs) RefreshProjects(threads []string) {
	if j == nil || j.Project == nil {
		return
	}
	names := make(map[string]string, len(threads))
	for _, th := range threads {
		names[th] = j.Project(th)
	}
	j.mu.Lock()
	if j.projects == nil {
		j.projects = names
	} else {
		// V0.instant-gate-hold: keep project names cached by Saw for seen
		// threads not yet in the pool's snapshot.
		for th := range j.projects {
			if _, ok := names[th]; !ok && j.seen[th] == "" && j.holds[th] == nil {
				delete(j.projects, th)
			}
		}
		for th, p := range names {
			if p != "" {
				j.projects[th] = p
			} else {
				delete(j.projects, th)
			}
		}
	}
	j.mu.Unlock()
}

// LiveUse is thread's hold now: its cores over the last reading and how much
// its memory grew since the grant; false without a hold or a reading.
func (j *Jobs) LiveUse(thread string) (cores float64, grew uint64, ok bool) {
	if j == nil {
		return 0, 0, false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	h := j.holds[thread]
	if h == nil || h.rateAt.IsZero() {
		return 0, 0, false
	}
	if h.mem > h.mem0 {
		grew = h.mem - h.mem0
	}
	return max(0, h.rate-h.base), grew, true
}

// overrunRaise is how much a class's learned peak rises when its job hit the
// memory.high its peak set (V0.job-limits; VPA raises by ×1.2 after an overrun).
const overrunRaise = 1.2

// RaiseOverrun raises class's learned peak by overrunRaise: its job hit the
// limit the peak set, so the peak was too low (V0.job-limits). Nothing for a
// class not learned yet.
func (j *Jobs) RaiseOverrun(class string) {
	if class != "" {
		j.RaisePeak(class, overrunRaise)
	}
}

// SizeOf is what the class of thread's job learned (V0.job-limits): its hold's
// class, or the heavy command it ran last (ClassOf). No class, or one not
// learned yet, is not Known. It does no I/O and calls nothing out.
func (j *Jobs) SizeOf(thread string, _ bool) resource.JobSize {
	if j == nil {
		return resource.JobSize{}
	}
	class := j.ClassOf(thread, "")
	if class == "" || strings.HasSuffix(class, ": ") {
		return resource.JobSize{}
	}
	l, ok := j.Learned(class)
	return resource.JobSize{Class: class, Peak: l.Peak, Demand: l.Demand, Known: ok, Runs: l.Runs}
}
