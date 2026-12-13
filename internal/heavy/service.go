package heavy

// V0.services-not-jobs (decision 0036 (D)): a service is a command that keeps
// running for the work beside it (a dev stack, a dev server, a compose project)
// rather than a job that ends. Fyr reserves its memory, never freezes it and
// never names it in a turn. The built-in patterns can be removed and others
// added in Settings → Automation; the list is kept in the store's KV table.

import (
	"encoding/json"
	"errors"
	"hash/maphash"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/kvstore"
)

// DefaultServices are the built-in service patterns, matched against a Bash
// command and against a process's command line.
var DefaultServices = []string{
	`(^|[\s/])process-compose(\s+up\b|\s+-f\b|\s+--config\b|\s+-t\b|\s+--tui\b|\s*$)`,
	`(^|[\s/])docker\s+compose\b.*\sup\b`,
	`(^|[\s/])docker-compose\b.*\sup\b`,
	`(^|[\s/])(npm|pnpm|bun)\s+run\s+dev\b`,
	`(^|[\s/])(yarn|pnpm)\s+dev\b`,
	`(^|[\s/])yarn\s+run\s+dev\b`,
	`(^|[\s/])vite(\s+(dev|serve|preview)\b|\s+--|\s*$)`,
}

const servicesKey = "service-patterns"

// Services is the host's service patterns: the built-in ones less those the
// owner removed, then the config's and the owner's own. Match never waits.
type Services struct {
	KV   kvstore.Table
	Base []string // the config's (`servicePatterns`)

	mu      sync.Mutex
	added   []string
	removed []string
	cur     atomic.Pointer[serviceSet]
}

type serviceSet struct {
	list []resource.ServicePattern
	res  []*regexp.Regexp

	// seen memoizes Match by a hash of the command (V0.fyrd-idle-cpu). The
	// sampler matches every process of every thread every tick, and command
	// lines barely change between ticks, while running the patterns over an
	// agent's 50 kB command line was a tenth of fyrd's idle CPU. A new set
	// (an edit) starts with an empty memo. Keyed by hash, not the text, so a
	// long command line is not kept.
	mu   sync.Mutex
	seen map[uint64]bool
}

// matchMemoMax bounds the memo; past it the memo starts over.
const matchMemoMax = 4096

var matchSeed = maphash.MakeSeed()

type servicesStored struct {
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

// Load reads what the owner saved; call it at start.
func (s *Services) Load() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.KV != nil {
		if raw, _ := s.KV.GetKV(servicesKey); raw != "" {
			var v servicesStored
			if json.Unmarshal([]byte(raw), &v) == nil {
				s.added, s.removed = v.Added, v.Removed
			}
		}
	}
	s.applyLocked()
}

func (s *Services) applyLocked() {
	set := &serviceSet{}
	add := func(p string, builtIn bool) {
		if slices.ContainsFunc(set.list, func(x resource.ServicePattern) bool { return x.Pattern == p }) {
			return
		}
		re, err := regexp.Compile(p)
		if err != nil {
			return
		}
		set.list = append(set.list, resource.ServicePattern{Pattern: p, BuiltIn: builtIn})
		set.res = append(set.res, re)
	}
	for _, p := range DefaultServices {
		if !slices.Contains(s.removed, p) {
			add(p, true)
		}
	}
	for _, p := range append(slices.Clone(s.Base), s.added...) {
		add(p, false)
	}
	s.cur.Store(set)
}

func (s *Services) set() *serviceSet {
	if c := s.cur.Load(); c != nil {
		return c
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.cur.Load(); c != nil {
		return c
	}
	s.applyLocked()
	return s.cur.Load()
}

// Match says whether command (a Bash command or a process's command line) is a service.
func (s *Services) Match(command string) bool {
	if s == nil {
		return false
	}
	return s.set().match(command)
}

func (set *serviceSet) match(command string) bool {
	h := maphash.String(matchSeed, command)
	set.mu.Lock()
	m, ok := set.seen[h]
	set.mu.Unlock()
	if ok {
		return m
	}
	for _, re := range set.res {
		if re.MatchString(command) {
			m = true
			break
		}
	}
	set.mu.Lock()
	if set.seen == nil || len(set.seen) >= matchMemoMax {
		set.seen = map[uint64]bool{}
	}
	set.seen[h] = m
	set.mu.Unlock()
	return m
}

// List is the patterns in force.
func (s *Services) List() []resource.ServicePattern {
	if s == nil {
		return nil
	}
	return slices.Clone(s.set().list)
}

// Edit applies the owner's change (host.servicePatterns): add a pattern, or
// remove one (a built-in one stays removed until it is added again).
func (s *Services) Edit(add, remove string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if add = strings.TrimSpace(add); add != "" {
		if _, err := regexp.Compile(add); err != nil {
			return errors.New("not a valid pattern: " + err.Error())
		}
		if i := slices.Index(s.removed, add); i >= 0 {
			s.removed = slices.Delete(s.removed, i, i+1)
		} else if !slices.Contains(s.added, add) && !slices.Contains(DefaultServices, add) {
			s.added = append(s.added, add)
		}
	}
	if remove = strings.TrimSpace(remove); remove != "" {
		switch i := slices.Index(s.added, remove); {
		case i >= 0:
			s.added = slices.Delete(s.added, i, i+1)
		case slices.Contains(DefaultServices, remove) && !slices.Contains(s.removed, remove):
			s.removed = append(s.removed, remove)
		default:
			return errors.New("no such service pattern")
		}
	}
	if s.KV != nil {
		raw, _ := json.Marshal(servicesStored{Added: s.added, Removed: s.removed})
		if err := s.KV.SetKV(servicesKey, string(raw)); err != nil {
			return err
		}
	}
	s.applyLocked()
	return nil
}
