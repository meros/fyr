package services

// V0.services-not-jobs (decision 0036 (D)): services are not jobs. A process
// whose command matches a service pattern (a dev stack, a dev server, `docker
// compose up`) and the containers of a compose project a thread started are
// the thread's services. Their memory is reserved from their learned peak (a
// decaying max with a 48 h half-life) for as long as they run, so admission
// counts it before a batch job starts. The undeclared-work detector does not
// count it, and the guard never freezes a service, never takes one as a root
// or an elder, and never names one as a part in a turn.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/kvstore"
	"github.com/meros/fyr/internal/learn"
	"github.com/meros/fyr/internal/procfs"
)

const (
	// serviceComposeKey: each thread's started compose projects (V0.compose-persist).
	serviceComposeKey = "service-compose"
	// serviceNoticedKey: when each thread was last told about its containers.
	serviceNoticedKey = "service-noticed"
	// composeGrace is how long a compose project a thread started counts with
	// no container running (docker may still be starting them).
	composeGrace = 2 * time.Minute
	// ServiceNoticeEvery is how often a thread is told about its containers.
	ServiceNoticeEvery = time.Hour
	serviceNameMax     = 100
)

// Service is one running service of a thread.
type Service struct {
	Thread string `json:"-"`
	// Name is the command, or "compose <project>" for containers whose client ended (`up -d`).
	Name string `json:"name"`
	// Memory is what its processes hold in the thread's cgroup (their RSS).
	Memory uint64 `json:"memory"`
	// Project and Containers: the compose project and what its containers hold, outside agents/.
	Project    string `json:"project,omitempty"`
	Containers uint64 `json:"containers,omitempty"`
	// Reserve is what admission counts for it: its learned peak, at least what it holds now.
	Reserve uint64 `json:"reserve"`
	PID     int    `json:"-"`
}

// Services follows the threads' services. Match is the service patterns
// (*heavy.Services, set by the wiring); Cwd a thread's folder, for a compose
// project named by its directory; Alive whether a thread is still live (not
// settled, archived or gone), to prune its persisted compose projects; Trees
// and CLIs read each thread's process tree on hosts without cgroups (macOS,
// Linux without delegation). Each optional.
type Services struct {
	Match  func(command string) bool
	Docker *Docker
	KV     kvstore.Table
	Cwd    func(thread string) string
	Alive  func(thread string) bool
	Now    func() time.Time
	Proc   string
	Trees  *cgroup.TreeReader
	CLIs   func() map[string]int

	mu      sync.Mutex
	loaded  bool
	compose map[string]map[string]time.Time // thread → compose project → when it was started
	peaks   learn.ServicePeaks              // class → decaying max (V0.cgroup-learn)
	saved   time.Time
	noticed map[string]time.Time
	pub     atomic.Pointer[map[string][]Service]
}

func (s *Services) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Services) proc() string {
	if s.Proc == "" {
		return "/proc"
	}
	return s.Proc
}

// IsService says a process's command line is a service: it matches a service
// pattern and is not the CLI's shell around a Bash command (its child is the
// service). For the guard: a service is never frozen or named in a turn.
func (s *Services) IsService(cmdline string) bool {
	if s == nil || s.Match == nil {
		return false
	}
	return !cgroup.AgentShell(cmdline) && s.Match(cmdline)
}

// Bash hears a thread's Bash command: a compose project it starts (`up`,
// with or without -d) belongs to the thread until a command of the thread
// stops it (`down`, `stop`, `kill`, `rm`) or no container of it runs.
func (s *Services) Bash(thread, command string) {
	if s == nil {
		return
	}
	cwd := ""
	if s.Cwd != nil {
		cwd = s.Cwd(thread)
	}
	project, up, down := ComposeProject(command, cwd)
	if project == "" || (!up && !down) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if down {
		if _, ok := s.compose[thread][project]; ok {
			delete(s.compose[thread], project)
			if len(s.compose[thread]) == 0 {
				delete(s.compose, thread)
			}
			s.saveComposeLocked()
		}
		return
	}
	if s.compose[thread] == nil {
		s.compose[thread] = map[string]time.Time{}
	}
	s.compose[thread][project] = s.now()
	s.saveComposeLocked()
}

// Of is thread's services at the last tick.
func (s *Services) Of(thread string) []Service {
	if s == nil {
		return nil
	}
	if p := s.pub.Load(); p != nil {
		return (*p)[thread]
	}
	return nil
}

// Threads are the thread ids that had running services at the last tick.
func (s *Services) Threads() []string {
	if s == nil {
		return nil
	}
	p := s.pub.Load()
	if p == nil || len(*p) == 0 {
		return nil
	}
	out := make([]string, 0, len(*p))
	for th, vs := range *p {
		if len(vs) > 0 {
			out = append(out, th)
		}
	}
	sort.Strings(out)
	return out
}

// InCgroup is what thread's services hold in its cgroup: the undeclared-work
// detector takes it off the thread's working set.
func (s *Services) InCgroup(thread string) uint64 {
	var n uint64
	for _, v := range s.Of(thread) {
		n += v.Memory
	}
	return n
}

// Extras are the services' reservations for admission: one per thread, named
// by name (its project or title).
func (s *Services) Extras(name func(thread string) string) []resource.Extra {
	if s == nil {
		return nil
	}
	p := s.pub.Load()
	if p == nil {
		return nil
	}
	var out []resource.Extra
	for th, vs := range *p {
		var r uint64
		for _, v := range vs {
			r += v.Reserve
		}
		if r > 0 {
			out = append(out, resource.Extra{Owner: th, Name: name(th), Need: resource.Need{Mem: r}, Service: true})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Owner < out[j].Owner })
	return out
}

// Notice tells a thread, at most once per serviceNoticeEvery, that the
// containers it started hold memory outside its cgroup: at least the
// undeclared memory threshold's share of the agents' capacity c. "" otherwise.
func (s *Services) Notice(thread string, c resource.Capacity) string {
	if s == nil || c.Memory == 0 {
		return ""
	}
	var big Service
	for _, v := range s.Of(thread) {
		if v.Containers > big.Containers {
			big = v
		}
	}
	if float64(big.Containers) < learn.DefaultUndeclared.Memory*float64(c.Memory) {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	now := s.now()
	if now.Sub(s.noticed[thread]) < ServiceNoticeEvery {
		return ""
	}
	s.noticed[thread] = now
	s.saveNoticedLocked(now)
	return fmt.Sprintf("[Fyr] The containers of compose project %s, which this thread started, hold %s outside this thread's own memory. "+
		"Fyr counts them as this thread's service: it reserves that memory before admitting heavy jobs and never pauses them. "+
		"Stop them (`docker compose -p %s down`) when this thread no longer needs them.", big.Project, resource.GB(float64(big.Containers)), big.Project)
}

func (s *Services) loadLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.compose = map[string]map[string]time.Time{}
	s.noticed = map[string]time.Time{}
	if s.KV == nil {
		s.peaks.Load("")
		return
	}
	raw, _ := s.KV.GetKV(learn.ServicePeaksKey)
	s.peaks.Load(raw)
	now := s.now()
	if raw, _ := s.KV.GetKV(serviceNoticedKey); raw != "" {
		json.Unmarshal([]byte(raw), &s.noticed)
		for th, at := range s.noticed {
			if now.Sub(at) >= ServiceNoticeEvery {
				delete(s.noticed, th)
			}
		}
	}
	if raw, _ := s.KV.GetKV(serviceComposeKey); raw != "" {
		json.Unmarshal([]byte(raw), &s.compose)
		for th, ps := range s.compose {
			if len(ps) == 0 {
				delete(s.compose, th)
			}
		}
	}
}

// saveComposeLocked keeps each thread's started compose projects
// (V0.compose-persist), so detached containers outlive a fyrd restart. Holds s.mu.
func (s *Services) saveComposeLocked() {
	for th, ps := range s.compose {
		if len(ps) == 0 {
			delete(s.compose, th)
		}
	}
	if s.KV == nil {
		return
	}
	if len(s.compose) == 0 {
		s.KV.SetKV(serviceComposeKey, "")
		return
	}
	if b, err := json.Marshal(s.compose); err == nil {
		s.KV.SetKV(serviceComposeKey, string(b))
	}
}

// saveNoticedLocked keeps when each thread was last told about its
// containers (V0.survive-update), so a restart does not tell it again within
// serviceNoticeEvery; an entry older than that is dropped. Holds s.mu.
func (s *Services) saveNoticedLocked(now time.Time) {
	for th, at := range s.noticed {
		if now.Sub(at) >= ServiceNoticeEvery {
			delete(s.noticed, th)
		}
	}
	if s.KV == nil {
		return
	}
	if len(s.noticed) == 0 {
		s.KV.SetKV(serviceNoticedKey, "")
		return
	}
	if b, err := json.Marshal(s.noticed); err == nil {
		s.KV.SetKV(serviceNoticedKey, string(b))
	}
}

// procEntry is one process of a thread's cgroup.
type procEntry struct {
	ppid int
	cmd  string
	rss  uint64
}

// HoldChecker returns a predicate reporting whether ctl holds any of a
// thread's running services (decision 0036 (D)): the guard passes over such a
// thread instead of freezing its service.
func (s *Services) HoldChecker(ctl cgroup.Control) func(thread string) bool {
	return func(thread string) bool {
		if s == nil || ctl == nil {
			return false
		}
		for _, sv := range s.Of(thread) {
			if ctl.Holds(thread, sv.PID) {
				return true
			}
		}
		return false
	}
}

// Tick reads each thread's services: from its cgroup with a tree, from its
// process tree without one (macOS), and the compose projects it started.
// The sampler's Tick calls it, outside every lock.
func (s *Services) Tick(tr *cgroup.Tree, threads []string) {
	if s == nil {
		return
	}
	now := s.now()
	found := map[string][]Service{}
	if tr != nil && s.Match != nil {
		for _, th := range threads {
			if th == "probe" || th == cgroup.DeployDir {
				continue
			}
			found[th] = s.read(tr, th)
		}
	} else if tr == nil && s.Match != nil && s.Trees != nil && s.CLIs != nil {
		if clis := s.CLIs(); len(clis) > 0 {
			if tab, ok := s.Trees.Table(now); ok {
				kids := tab.Kids()
				for _, th := range threads {
					if th == "probe" || th == cgroup.DeployDir {
						continue
					}
					if cli := clis[th]; cli > 0 {
						if svcs := s.readTree(tab, kids, th, cli); len(svcs) > 0 {
							found[th] = svcs
						}
					}
				}
			}
		}
	}
	s.mu.Lock()
	s.loadLocked()
	compose := map[string]map[string]time.Time{}
	for th, ps := range s.compose {
		compose[th] = map[string]time.Time{}
		for p, at := range ps {
			compose[th][p] = at
		}
	}
	s.mu.Unlock()
	type composeDrop struct {
		thread, project string
		at              time.Time
	}
	var drop []composeDrop
	// The containers, outside every lock (docker is asked at most every 10 s).
	for th, ps := range compose {
		if s.Alive != nil && !s.Alive(th) {
			for p, at := range ps {
				drop = append(drop, composeDrop{thread: th, project: p, at: at})
			}
			delete(compose, th)
			continue
		}
		counted := map[string]bool{}
		for i, v := range found[th] {
			if v.Project != "" {
				counted[v.Project] = true
				found[th][i].Containers, _ = s.Docker.Memory(v.Project)
			}
		}
		projects := make([]string, 0, len(ps))
		for p := range ps {
			projects = append(projects, p)
		}
		sort.Strings(projects)
		for _, p := range projects {
			if counted[p] {
				continue
			}
			at := ps[p]
			mem, n := s.Docker.Memory(p)
			if n == 0 {
				if now.Sub(at) >= composeGrace {
					drop = append(drop, composeDrop{thread: th, project: p, at: at})
				}
				continue
			}
			found[th] = append(found[th], Service{Thread: th, Name: "compose " + p, Project: p, Containers: mem})
		}
	}
	// A compose client the thread runs counts its containers too.
	for th, vs := range found {
		if compose[th] != nil {
			continue
		}
		for i, v := range vs {
			if v.Project != "" {
				found[th][i].Containers, _ = s.Docker.Memory(v.Project)
			}
		}
	}
	s.mu.Lock()
	composeDirty := false
	for _, d := range drop {
		if cur, ok := s.compose[d.thread][d.project]; ok && cur.Equal(d.at) {
			delete(s.compose[d.thread], d.project)
			if len(s.compose[d.thread]) == 0 {
				delete(s.compose, d.thread)
			}
			composeDirty = true
		}
	}
	if composeDirty {
		s.saveComposeLocked()
	}
	out := map[string][]Service{}
	for th, vs := range found {
		for _, v := range vs {
			class := v.Name
			if v.Project != "" {
				class = "compose " + v.Project
			}
			v.Reserve = s.peaks.Learn(class, v.Memory+v.Containers, now)
			out[th] = append(out[th], v)
		}
	}
	var raw []byte
	if s.peaks.Dirty() && s.KV != nil && now.Sub(s.saved) >= time.Minute {
		raw = s.peaks.Marshal()
		s.saved = now
	}
	s.mu.Unlock()
	s.pub.Store(&out)
	if raw != nil {
		s.KV.SetKV(learn.ServicePeaksKey, string(raw))
	}
}

// read finds thread's service processes from its cgroup.
func (s *Services) read(tr *cgroup.Tree, thread string) []Service {
	td := tr.ThreadDir(cgroup.UnsafeChars.ReplaceAllString(thread, "_")) // its scope, or agents/<thread> (V0.agents-unit)
	proc := s.proc()
	table := map[int]procEntry{}
	for _, p := range cgroup.UndeclaredPids(td) {
		st, ok := procfs.ReadStat(proc, p)
		if !ok {
			continue
		}
		table[p] = procEntry{ppid: st.PPID, cmd: procfs.Cmdline(proc, p), rss: cgroup.ReadRSS(proc, p)}
	}
	return s.findServices(thread, table, func(p int) string {
		cwd, _ := os.Readlink(filepath.Join(proc, strconv.Itoa(p), "cwd"))
		return cwd
	})
}

// readTree finds thread's service processes from the process tree under cli
// (hosts without cgroups, such as macOS).
func (s *Services) readTree(tab cgroup.ProcTable, kids map[int][]int, thread string, cli int) []Service {
	if _, ok := tab[cli]; !ok {
		return nil
	}
	table := map[int]procEntry{}
	for _, p := range cgroup.Under(kids, cli) {
		if p == cli {
			continue
		}
		r := tab[p]
		table[p] = procEntry{ppid: r.PPID, cmd: r.Args, rss: r.RSS}
	}
	threadCwd := ""
	if s.Cwd != nil {
		threadCwd = s.Cwd(thread)
	}
	return s.findServices(thread, table, func(int) string { return threadCwd })
}

// findServices finds the topmost process of each subtree in table whose
// command is a service, with the subtree's memory.
func (s *Services) findServices(thread string, table map[int]procEntry, cwdOf func(pid int) string) []Service {
	children := map[int][]int{}
	for p, e := range table {
		children[e.ppid] = append(children[e.ppid], p)
	}
	var sum func(p, depth int) uint64
	sum = func(p, depth int) uint64 {
		if depth > 64 {
			return 0
		}
		n := table[p].rss
		for _, c := range children[p] {
			n += sum(c, depth+1)
		}
		return n
	}
	isSvc := map[int]bool{} // per pid: each ancestor is checked once, not once per descendant
	svc := func(p int) bool {
		v, ok := isSvc[p]
		if !ok {
			v = s.IsService(table[p].cmd)
			isSvc[p] = v
		}
		return v
	}
	underSvc := func(p int) bool { // an ancestor in the thread is a service
		for q, n := table[p].ppid, 0; n < 64; q, n = table[q].ppid, n+1 {
			if _, ok := table[q]; !ok {
				return false
			}
			if svc(q) {
				return true
			}
		}
		return false
	}
	var out []Service
	for p, e := range table {
		if !svc(p) || underSvc(p) {
			continue
		}
		v := Service{Thread: thread, Name: e.cmd, PID: p, Memory: sum(p, 0)}
		if len(v.Name) > serviceNameMax {
			v.Name = v.Name[:serviceNameMax]
		}
		if project, _, _ := ComposeProject(e.cmd, cwdOf(p)); project != "" {
			v.Project = project
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out
}
