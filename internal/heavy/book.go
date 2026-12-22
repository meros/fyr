package heavy

// V0.164 section 4.6, V0.209: what undeclared episodes teach. A command that
// ran heavy without being admitted and matches no pattern is noted; after
// LearnAfter episodes Fyr treats it as a heavy job by itself. A learned pattern
// is soft: it is admitted when there is room and is never refused, because the
// command behind an episode is a best guess. The owner may remove one, and it
// is not learned again. All of it is kept in the store's KV table on the host.

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/kvstore"
)

type bookView struct {
	sugg  []Suggestion
	added []resource.Added
}

const (
	suggestionsKey = "heavy-suggestions"
	addedKey       = "heavy-added"
	ignoredKey     = "heavy-ignored"
	// MaxSuggestions is how many suggestions are kept, the newest first.
	MaxSuggestions = 30
	// LearnAfter is how many undeclared episodes make a command a heavy job.
	// V0.heavy-detection: one that crossed the memory threshold or was frozen
	// (Seen.Over) is learned on its first; CPU alone still takes LearnAfter.
	LearnAfter = 3
	// HardMemory is how far an undeclared episode's memory grows before its
	// command is learned hard at once (V0.undeclared-hard-learn): a learned
	// class that runs anyway when the host has no room filled it on 1 Dec,
	// one run to 9.9 GB of a 12 GB budget.
	HardMemory = 2 << 30
)

// Seen is one undeclared episode's command and size.
type Seen struct {
	Thread  string
	Command string
	At      time.Time
	Memory  uint64  // peak bytes above the idle level
	CPU     float64 // mean cores
	Seconds int     // how long it ran
	// Over: it crossed the undeclared memory threshold, or the guard froze it
	// (V0.heavy-detection: such a command is learned on its first episode).
	Over bool
}

// Suggestion is a command seen behind undeclared work, not yet learned.
type Suggestion struct {
	ID         string    `json:"id"`
	Command    string    `json:"command"`
	Pattern    string    `json:"pattern"`
	Kind       string    `json:"kind"`
	Seen       int       `json:"seen"`
	Threads    int       `json:"threads"`
	LastThread string    `json:"lastThread"`
	LastAt     time.Time `json:"lastAt"`
	Memory     uint64    `json:"memory"`
	CPU        float64   `json:"cpu"`
	Seconds    int       `json:"seconds"`
	ThreadIDs  []string  `json:"threadIds,omitempty"`
}

// Book keeps the suggestions and the added patterns, and gives the added ones
// to Matcher.
type Book struct {
	KV      kvstore.Table
	Matcher *Matcher
	// Base are the patterns of the host's config (`heavyAdded`), read with the
	// owner's added ones.
	Base []Pattern
	// TinyMemory reports whether a class's measured runs prove tiny memory
	// (V0.instant-gate-hold): called outside b.mu. Optional; when set, tiny
	// learned classes are not hardened on a single undeclared spike and
	// unwarranted Hard flags are demoted on load and DemoteTiny.
	TinyMemory func(class string) bool

	mu      sync.Mutex
	pub     atomic.Pointer[bookView] // for readers that must not wait (GET /api/load)
	loaded  bool
	sugg    []Suggestion
	added   []resource.Added
	ignored []string
}

// Load reads the book from the KV and gives the added patterns to the
// matcher; call it at start.
func (b *Book) Load() {
	b.mu.Lock()
	b.loadLocked()
	// V0.freeze-fast-class-name: a filter learned before names no work.
	var kept []resource.Added
	for _, a := range b.added {
		if a.Learned && Trivial(a.Pattern) {
			log.Printf("heavy: dropped the learned class %q: a filter or wrapper, not the command that did the work", a.Name)
			continue
		}
		kept = append(kept, a)
	}
	if len(kept) != len(b.added) {
		b.added = kept
		b.save(addedKey, b.added)
	}
	// Commands seen often enough before V0.209 waited for the owner's press.
	var keep []Suggestion
	for _, x := range b.sugg {
		if Trivial(x.Pattern) {
			continue
		}
		if x.Seen < LearnAfter || !b.learnLocked(x, false) {
			keep = append(keep, x)
		}
	}
	if len(keep) != len(b.sugg) {
		b.sugg = keep
		b.save(suggestionsKey, b.sugg)
	}
	b.applyLocked()
	b.publishLocked()
	b.mu.Unlock()
	b.DemoteTiny() // V0.instant-gate-hold: drop unwarranted Hard on tiny classes
}

// DemoteTiny clears Hard on learned classes whose measured runs prove tiny
// memory (V0.instant-gate-hold). When classes is empty, every hardened learned
// class is checked (Load); otherwise only the named classes are checked
// (after a finished run updates slot-costs). Calls TinyMemory outside b.mu.
func (b *Book) DemoteTiny(classes ...string) int {
	if b.TinyMemory == nil {
		return 0
	}
	b.mu.Lock()
	b.loadLocked()
	var check []string
	for _, a := range b.added {
		if !a.Learned || !a.Hard {
			continue
		}
		if len(classes) > 0 && !slices.Contains(classes, a.Name) {
			continue
		}
		check = append(check, a.Name)
	}
	b.mu.Unlock()
	if len(check) == 0 {
		return 0
	}
	demote := map[string]bool{}
	for _, name := range check {
		if b.TinyMemory(name) {
			demote[name] = true
		}
	}
	if len(demote) == 0 {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	changed := 0
	for i := range b.added {
		if b.added[i].Learned && b.added[i].Hard && demote[b.added[i].Name] {
			b.added[i].Hard = false
			changed++
			log.Printf("heavy: demoted the learned class %q to soft: its measured runs use tiny memory", b.added[i].Name)
		}
	}
	if changed > 0 {
		b.applyLocked()
		b.save(addedKey, b.added)
		b.publishLocked()
	}
	return changed
}

func (b *Book) loadLocked() {
	if b.loaded {
		return
	}
	b.loaded = true
	if b.KV == nil {
		return
	}
	get := func(k string, v any) {
		if raw, _ := b.KV.GetKV(k); raw != "" {
			json.Unmarshal([]byte(raw), v)
		}
	}
	get(suggestionsKey, &b.sugg)
	get(addedKey, &b.added)
	get(ignoredKey, &b.ignored)
}

func (b *Book) publishLocked() {
	b.pub.Store(&bookView{sugg: slices.Clone(b.sugg), added: slices.Clone(b.added)})
}

func (b *Book) save(k string, v any) {
	if b.KV == nil {
		return
	}
	raw, _ := json.Marshal(v)
	b.KV.SetKV(k, string(raw))
}

func (b *Book) applyLocked() error {
	if b.Matcher == nil {
		return nil
	}
	ps := slices.Clone(b.Base)
	var learned []Pattern
	for _, a := range b.added {
		switch {
		case a.Learned && !a.Hard:
			learned = append(learned, Pattern{Name: a.Name, Re: `(?:` + a.Pattern + `)` + wordEnd})
		case a.Learned:
			ps = append(ps, Pattern{Name: a.Name, Re: `(?:` + a.Pattern + `)` + wordEnd})
		default:
			ps = append(ps, Pattern{Name: a.Name, Re: a.Pattern})
		}
	}
	return b.Matcher.SetAdded(ps, learned...)
}

func sid(pattern string) string {
	h := sha1.Sum([]byte(pattern))
	return "s_" + hex.EncodeToString(h[:4])
}

// Saw records an undeclared episode's command. It reports whether the command
// already matches a heavy pattern (then there is no suggestion).
//
// V0.undeclared-hard-learn: an episode that grew past HardMemory makes its
// command a hard heavy job at once, one that waits for admission when the
// host has no room: a learned class it matched turns hard, and a command that
// matched none is learned hard without waiting for LearnAfter episodes.
func (b *Book) Saw(s Seen) (matched bool) {
	big := s.Memory >= HardMemory
	if b.Matcher != nil {
		if c := b.Matcher.Class(s.Command); c != "" {
			if big && b.Matcher.Soft(c) && (b.TinyMemory == nil || !b.TinyMemory(c)) {
				b.harden(c, s)
			}
			return true
		}
	}
	pat, kind := Suggest(s.Command)
	if pat == "" {
		return false
	}
	hard := big && (b.TinyMemory == nil || !b.TinyMemory(learnedName(pat, kind)))
	b.mu.Lock()
	defer b.mu.Unlock()
	b.loadLocked()
	if slices.Contains(b.ignored, pat) || slices.ContainsFunc(b.added, func(a resource.Added) bool { return a.Pattern == pat }) {
		return false
	}
	i := slices.IndexFunc(b.sugg, func(x Suggestion) bool { return x.Pattern == pat })
	var x Suggestion
	if i >= 0 {
		x = b.sugg[i]
		b.sugg = slices.Delete(b.sugg, i, i+1)
	} else {
		x = Suggestion{ID: sid(pat), Pattern: pat, Kind: kind}
	}
	x.Command = s.Command
	x.Seen++
	if !slices.Contains(x.ThreadIDs, s.Thread) {
		x.ThreadIDs = append(x.ThreadIDs, s.Thread)
	}
	x.Threads = len(x.ThreadIDs)
	x.LastThread, x.LastAt = s.Thread, s.At
	x.Memory, x.CPU, x.Seconds = max(x.Memory, s.Memory), max(x.CPU, s.CPU), max(x.Seconds, s.Seconds)
	if (x.Seen >= LearnAfter || big || s.Over) && b.learnLocked(x, hard) {
		b.save(suggestionsKey, b.sugg)
		b.publishLocked()
		return false
	}
	b.sugg = slices.Insert(b.sugg, 0, x)
	if len(b.sugg) > MaxSuggestions {
		b.sugg = b.sugg[:MaxSuggestions]
	}
	b.save(suggestionsKey, b.sugg)
	b.publishLocked()
	return false
}

func learnedName(pattern, kind string) string {
	name := strings.TrimSpace(strings.ReplaceAll(pattern, `\`, ""))
	if KindOf(name) != kind {
		name += " (" + kind + ")"
	}
	return name
}

// learnLocked makes x's pattern a learned heavy command; false when it was
// not taken (removed by the owner before, known already, or it does not
// compile). The caller drops x from the suggestions.
func (b *Book) learnLocked(x Suggestion, hard bool) bool {
	if slices.Contains(b.ignored, x.Pattern) || slices.ContainsFunc(b.added, func(a resource.Added) bool { return a.Pattern == x.Pattern }) {
		return false
	}
	name := learnedName(x.Pattern, x.Kind)
	b.added = append(b.added, resource.Added{Pattern: x.Pattern, Kind: x.Kind, Name: name, At: x.LastAt, Learned: true, Hard: hard})
	if err := b.applyLocked(); err != nil {
		b.added = b.added[:len(b.added)-1]
		b.applyLocked()
		return false
	}
	b.save(addedKey, b.added)
	if hard {
		log.Printf("heavy: learned %q as a heavy job that waits for admission: one run grew to %.1f GB unadmitted", name, float64(x.Memory)/1e9)
	}
	return true
}

// harden makes the learned class c hard (V0.undeclared-hard-learn): its run
// grew past HardMemory while the host had no room and it ran anyway.
func (b *Book) harden(c string, s Seen) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.loadLocked()
	i := slices.IndexFunc(b.added, func(a resource.Added) bool { return a.Learned && !a.Hard && a.Name == c })
	if i < 0 {
		return
	}
	b.added[i].Hard = true
	if err := b.applyLocked(); err != nil {
		b.added[i].Hard = false
		b.applyLocked()
		return
	}
	b.save(addedKey, b.added)
	b.publishLocked()
	log.Printf("heavy: the learned class %q now waits for admission: a run of it grew to %.1f GB unadmitted (thread=%s)", c, float64(s.Memory)/1e9, s.Thread)
}

// Suggestions are the commands seen and not learned yet, the newest first.
func (b *Book) Suggestions() []Suggestion {
	if v := b.pub.Load(); v != nil {
		return slices.Clone(v.sugg)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.loadLocked()
	b.publishLocked()
	return slices.Clone(b.sugg)
}

// Added are the learned and added patterns with how often the gate refused each.
func (b *Book) Added() []resource.Added {
	var out []resource.Added
	if v := b.pub.Load(); v != nil {
		out = slices.Clone(v.added)
	} else {
		b.mu.Lock()
		b.loadLocked()
		b.publishLocked()
		out = slices.Clone(b.added)
		b.mu.Unlock()
	}
	for i := range out {
		if b.Matcher != nil {
			out[i].Refused = b.Matcher.RefusedCount(out[i].Name)
		}
	}
	return out
}

// Remove takes a pattern out for good (it is not learned again); false when
// it is not one.
func (b *Book) Remove(pattern string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.loadLocked()
	i := slices.IndexFunc(b.added, func(a resource.Added) bool { return a.Pattern == pattern })
	if i < 0 {
		return false
	}
	b.added = slices.Delete(b.added, i, i+1)
	b.applyLocked()
	b.save(addedKey, b.added)
	if !slices.Contains(b.ignored, pattern) {
		b.ignored = append(b.ignored, pattern)
		b.save(ignoredKey, b.ignored)
	}
	b.publishLocked()
	return true
}

// trivial commands are never what made an episode heavy; git, gh and the like
// are usually just the last thing the thread ran. V0.admission-blips: nor is an
// instant or read-only command (`chmod +x`, `docker ps`, `docker stats`,
// `kubectl get`); on 9 Dec learned classes of both held agents at the gate
// for the 10-minute cap while the host had room. V0.freeze-fast-class-name:
// nor is a filter at the end of a pipeline (`| tail -8`, `| cut -c1-100`) or a
// wrapper left bare; on 20 Nov a learned "cut" held a diagnostic grep as a job.
var trivial = regexp.MustCompile(`^(?:cd|source|\.|export|set|echo|true|:|unset|pushd|popd|mkdir|rm|cat|ls|git|gh|sleep|wait|tail|head|grep|egrep|fgrep|rg|curl|ssh|cut|sed|awk|wc|sort|uniq|tee|tr|less|more|column|jq|find|xargs|kill|pkill|killall|ps|pgrep|stat|du|df|free|uptime|which|time|chmod|chown|chgrp|touch|ln|cp|mv|pwd|date|printf|test|\[|readlink|realpath|basename|dirname|file|id|whoami|hostname|nproc|lsof|ss|diff|cmp|md5sum|sha1sum|sha256sum|base64|journalctl|(?:docker|podman)(?:\s+compose)?\s+(?:ps|stats|images|logs|inspect|version|info|port|top|events|volume\s+ls|network\s+ls)|kubectl\s+(?:get|describe|logs|config|version)|systemctl\s+(?:--user\s+)?(?:status|show|is-active|list-units)|timeout|nice|ionice|env|done|fi|then|do|else|elif|esac|for|while|until|if|case|select|in|function|\{|\})(?:\s|$)`)

// assignOnly is a segment that only sets a variable (`f=`, from `f=$(ls)`
// split at its `$(`): V0.admission-blips, a learned "f=" held such a line at
// the gate.
var assignOnly = regexp.MustCompile(`^[A-Za-z_]\w*=\S*$`)

// bareWrapper is a wrapper left without the command it runs.
var bareWrapper = regexp.MustCompile(`^(?:nix\s+develop|nix-shell)(?:\s+-\S*)*\s*$`)

// redirect is a redirection among a command's words (`2>&1`, `>log`): from it
// on the words are not arguments.
var redirect = regexp.MustCompile(`^\d*[<>]`)

// Trivial says a learned pattern names no work of its own: a filter, a
// wrapper or one of the trivial commands (V0.freeze-fast-class-name).
//
// V0.freeze-controller: a shell keyword (`done`, from a for loop whose body
// was the heavy part) and a bare interpreter (`python3`, `python3 <<'EOF'`) are
// trivial too: on 26 Nov this host had learned both, and the gate held other
// threads' commands as class "done" while the lint runs it was meant for were
// never a class. A learned pattern that is trivial now is dropped at load.
//
// V0.undeclared-hard-learn: so is `find` (a walk of the disk reads, it does not
// grow: a learned "find /" held a harmless search at the gate), a bare `nix
// develop` or `nix-shell` (a wrapper whose command was not seen), a pattern
// that starts with a redirect (`2>&1`), and one with a quote in it: a word
// cut out of a quoted argument (`Tests "`, `nix-shell '`).
//
// V0.heavy-detection: so is a process tool (`kill`, `pkill`, `ps`): a learned
// "kill" held a grep for a word that began with it. So is a variable as the
// program (`$T --noEmit`): its value differs from one line to the next.
func Trivial(pattern string) bool {
	p := strings.TrimSpace(strings.ReplaceAll(pattern, `\`, ""))
	if trivial.MatchString(p) || assignOnly.MatchString(p) || redirect.MatchString(p) || strings.HasPrefix(p, "$") || strings.ContainsAny(p, `"'`) || bareWrapper.MatchString(p) {
		return true
	}
	f := strings.Fields(p)
	// V0.short-class: a program with no lowercase letter is a word left over
	// from the line's syntax (`HEAD` after `$(git merge-base …)`, `,1`).
	if len(f) > 0 && f[0] != "R" && !strings.ContainsFunc(f[0], unicode.IsLower) {
		return true
	}
	if len(f) > 0 && interpreters[f[0]] {
		return len(f) == 1 || strings.HasPrefix(f[1], "<<") || f[1] == "-c" || f[1] == "-e" || f[1] == "-"
	}
	return false
}

// interpreters are the programs whose name alone says nothing about the work.
var interpreters = map[string]bool{"python": true, "python3": true, "node": true, "bash": true, "sh": true, "zsh": true, "perl": true, "ruby": true, "deno": true, "bun": true}

// Suggest is the pattern and the kind to learn for a command: the program
// and the first argument that is not a flag, of the last segment that is not
// a cd or a source, escaped (V0.164 4.6). V0.freeze-fast-class-name: the
// segments come without their wrappers (sh -c, nix develop -c, nice, env), the
// filters are skipped, and a line of filters alone teaches nothing.
func Suggest(cmd string) (pattern, kind string) {
	segs := segments(message.ReplaceAllString(cmd, " ''"))
	var pick string
	for _, s := range segs {
		if !trivial.MatchString(s) && !assignOnly.MatchString(s) {
			pick = s
		}
	}
	if pick == "" {
		return "", ""
	}
	f := strings.Fields(pick)
	prog := f[0]
	arg := ""
	for _, a := range f[1:] {
		if redirect.MatchString(a) {
			break
		}
		if !strings.HasPrefix(a, "-") {
			arg = a
			break
		}
	}
	text := prog
	pat := regexp.QuoteMeta(prog)
	if arg != "" {
		text += " " + arg
		pat += " " + regexp.QuoteMeta(arg)
	}
	if Trivial(pat) {
		return "", ""
	}
	return pat, KindOf(text)
}
