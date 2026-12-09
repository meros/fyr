package heavy

import (
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.freeze-controller: what an agent ran, kept briefly, so work nobody
// admitted can be named from it. The detector sees a process command line
// (`node …/worktrees/<name>/.yarn/releases/yarn-3.5.1.cjs run lint:typecheck`),
// which the gate, matching the agent's Bash text (`cd web && yarn lint`),
// never meets; and each worktree made a new pattern, so none reached
// LearnAfter. The text the agent wrote is what the gate sees next time.

const (
	callsKept   = 8
	callsMaxLen = 2000
	// CallsBefore and CallsAfter bound how far from an episode's start a
	// command may be to be taken as its cause: the detector flags work after
	// its window, so the command ran before the flag.
	CallsBefore = 150 * time.Second
	CallsAfter  = 15 * time.Second
)

// Call is one Bash command of a thread.
type Call struct {
	Command    string
	At         time.Time
	ToolUse    string
	End        time.Time
	Background bool
}

// shortFinished reports a finished non-detached foreground command whose wall
// time was at most resource.InstantWall (V0.instant-gate-hold): such a quick
// helper cannot sustain an undeclared episode and should not be blamed for a
// peer process's memory spike.
func (c Call) shortFinished() bool {
	return !c.Background && !c.End.IsZero() && c.End.Sub(c.At).Seconds() <= resource.InstantWall
}

// Calls keeps each thread's latest Bash commands, and the folder its shell is
// in after them.
type Calls struct {
	mu  sync.Mutex
	by  map[string][]Call
	dir map[string]string
}

// Dir is the folder thread's shell is in (V0.heavy-detection: where a `yarn
// smoke` finds its package.json): base, the thread's folder, moved by each
// `cd` its commands ran. The CLI keeps the shell's folder between calls.
func (c *Calls) Dir(thread, base string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d, ok := c.dir[thread]; ok {
		return d
	}
	return base
}

// Moved follows the `cd`s of command, run in from; a `cd` that cannot be told
// (a variable) makes the folder unknown until the next absolute one.
func (c *Calls) Moved(thread, from, command string) {
	d := from
	for _, seg := range segments(message.ReplaceAllString(command, " ''")) {
		if m := cdTo.FindStringSubmatch(seg); m != nil {
			d = Chdir(d, m[1])
		}
	}
	if d == from {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dir == nil {
		c.dir = map[string]string{}
	}
	c.dir[thread] = d
}

// Note records a command the thread ran at at.
func (c *Calls) Note(thread, command string, at time.Time) {
	c.NoteCall(thread, "", command, Detached(command), at)
}

// NoteCall records a Bash tool call the thread ran at at, with its toolUse ID
// and whether it may outlive its tool call (background or detached,
// V0.instant-gate-hold).
func (c *Calls) NoteCall(thread, toolUse, command string, background bool, at time.Time) {
	if thread == "" || command == "" {
		return
	}
	if len(command) > callsMaxLen {
		command = command[:callsMaxLen]
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.by == nil {
		c.by = map[string][]Call{}
	}
	l := append(c.by[thread], Call{Command: command, At: at, ToolUse: toolUse, Background: background || Detached(command)})
	if len(l) > callsKept {
		l = l[len(l)-callsKept:]
	}
	c.by[thread] = l
}

// Done records when a thread's Bash tool call finished (V0.instant-gate-hold).
func (c *Calls) Done(thread, toolUse string, at time.Time) {
	if thread == "" || toolUse == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.by[thread]
	for i := len(l) - 1; i >= 0; i-- {
		if l[i].ToolUse == toolUse && l[i].End.IsZero() {
			l[i].End = at
			return
		}
	}
}

// Cause is the newest command of thread run within CallsBefore before start
// (or CallsAfter after it) that names work of its own: one Suggest would
// teach. "" when there is none, then the caller keeps the process command.
//
// V0.instant-gate-hold: prefers background/detached, still-running, or longer
// (> InstantWall) commands over a short finished foreground helper; a short
// finished foreground helper that exited before start or started after start
// is never blamed for a concurrent process's spike.
func (c *Calls) Cause(thread string, start time.Time) string {
	c.mu.Lock()
	l := append([]Call(nil), c.by[thread]...)
	c.mu.Unlock()
	for i := len(l) - 1; i >= 0; i-- {
		d := start.Sub(l[i].At)
		if d > CallsBefore || d < -CallsAfter || l[i].shortFinished() {
			continue
		}
		if p, _ := Suggest(l[i].Command); p != "" {
			return l[i].Command
		}
	}
	for i := len(l) - 1; i >= 0; i-- {
		if !l[i].shortFinished() || l[i].At.After(start) || l[i].End.Before(start) {
			continue
		}
		if p, _ := Suggest(l[i].Command); p != "" {
			return l[i].Command
		}
	}
	return ""
}

// RepeatWithin is how long an earlier run of the same command makes the next
// one a repeat.
const RepeatWithin = 10 * time.Minute

// Repeat is the class of command when the thread ran the same command (the
// one Suggest would teach) within RepeatWithin before at, "" when it did not or
// the command names no work of its own (V0.freeze-controller). Learning
// happens when an episode ends, and a retry storm is one long episode, so the
// first storm taught nothing; the repeat is the class at once. The class has
// no history, so admission charges it the prior (a share of the host) and the
// copies of it wait for room, one by one, as a known class does. The caller
// asks it before noting the command.
func (c *Calls) Repeat(thread, command string, at time.Time) string {
	pat, _ := Suggest(command)
	if pat == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.by[thread] {
		if at.Sub(p.At) > RepeatWithin {
			continue
		}
		if q, _ := Suggest(p.Command); q == pat {
			return strings.ReplaceAll(pat, `\`, "")
		}
	}
	return ""
}

// Forget drops a thread's commands (it ended).
func (c *Calls) Forget(thread string) {
	c.mu.Lock()
	delete(c.by, thread)
	delete(c.dir, thread)
	c.mu.Unlock()
}

// Class is the heavy class of the work flagged on thread since start, and the
// text its processes are found by (V0.late-admission): the agent's command
// behind it (Cause) as the gate would match it in the shell's folder, else the
// process command as the patterns match it, else the class Suggest would learn
// from either, as Repeat names it. "" when none names work of its own.
func (c *Calls) Class(m *Matcher, thread, base string, start time.Time, process string) (class, text string) {
	cause := c.Cause(thread, start)
	if cause != "" {
		if class, text = m.MatchIn(c.Dir(thread, base), cause); class != "" {
			return class, text
		}
	}
	if process != "" {
		if class, text = m.Match(process); class != "" {
			return class, text
		}
	}
	for _, cmd := range []string{cause, process} {
		if pat, _ := Suggest(cmd); pat != "" {
			pat = strings.ReplaceAll(pat, `\`, "")
			return pat, pat
		}
	}
	return "", ""
}
