// Package heavy recognises heavy commands (full test suites, builds, e2e
// runs) in an agent's Bash command and names their class, the part of a job's
// identity that recurs across threads (decision 0029 section 2, #185; #174
// uses the same patterns). The host setting `heavyCommands` replaces the
// defaults.
package heavy

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
)

// Pattern is one heavy command: Re matches it, Name is its class, where $1
// is Re's first group.
type Pattern struct {
	Name string `json:"name"`
	Re   string `json:"pattern"`
	// Part is a run of a part of the work (one folder's tests): it names a
	// line only when the line runs nothing larger (V0.go-test-part).
	Part bool `json:"part,omitempty"`
}

// wordEnd ends a learned pattern: `kill` is not `killed`, `yarn smoke` not
// `yarn smoke:e2e`.
const wordEnd = `(?:[\s;&|()<>]|$)`

// nixFlags matches optional Nix CLI flags before a subcommand:
// e.g. `-L`, `--impure`, `--extra-experimental-features '…'`, `--option cores 4`.
const (
	nixVal   = `(?:'[^']*'|"[^"]*"|[^-\s|;&"'()]\S*)`
	nixFlags = `(?:\s+(?:--option\s+\S+\s+(?:'[^']*'|"[^"]*"|\S+)|-\S+(?:\s+` + nixVal + `)?))*`
)

// Defaults are the patterns without a host setting (#174: the commands that
// ran 1–10 min in the thread logs). A pattern matches where the shell runs a
// command: at the start of a segment (see segments). A quick check (one
// package, -run; `npm test`, 3 s at the median; `npm run build`, 9 s) is
// not a heavy job.
var Defaults = []Pattern{
	{Name: "make $1", Re: `make\s+(?:-C\s+\S+\s+|-\S+\s+)*(test[\w:-]*|check|e2e[\w-]*)\b`},
	// The whole module, or one of the folders that hold most of one, is the
	// suite. Any other `./folder/...` is a part of it, with a class of its own
	// (V0.go-test-part): booked as the suite, a 5 s run waited like one.
	{Name: "go test ./...", Re: `go\s+test\b[^|;&]*\s\./(?:(?:internal|pkg|cmd|src|lib|libs|apps|services|modules)/)?\.\.\.`},
	{Name: "go test", Re: `go\s+test\b[^|;&]*\s\./(?:[\w.-]+/)+\.\.\.`, Part: true},
	{Name: "playwright test", Re: `playwright\s+test\b`},
	{Name: "yarn $1", Re: `yarn\s+(?:run\s+)?(test[\w:-]*|screenshot:diff|e2e[\w:-]*)\b`},
	{Name: "npm run $1", Re: `npm\s+run\s+(test:[\w:-]+|e2e[\w:-]*)\b`},
	{Name: "nix build", Re: `nix` + nixFlags + `\s+build\b`},
	{Name: "nix flake check", Re: `nix` + nixFlags + `\s+flake` + nixFlags + `\s+check\b`},
	{Name: "nix-build", Re: `nix-build\b`},
	{Name: "cargo test", Re: `cargo\s+(?:\+\S+\s+)?test\b`},
	{Name: "pytest", Re: `pytest\b`},
	// A browser harness over many headless Chrome tabs (the layout and
	// timing tests), a repo's pre-push gate, and anything that starts
	// headless Chrome: the two jobs behind the 14:04 thrash matched none.
	{Name: "node $1", Re: `node\s+(?:--\S+\s+)*(?:\S+/)?([\w.-]*e2e[\w.-]*\.m?js)\b`},
	{Name: "yarn $1", Re: `yarn\s+(?:run\s+)?(pre-push[\w:-]*)`},
	{Name: "headless chrome", Re: `(?:google-chrome|chromium|chrome)(?:-\S+)?\s+(?:\S+\s+)*?--headless\b`},
	// what the guard froze unadmitted most, a week of one
	// host's log. A repo's gate scripts (`yarn smoke`, `check`, `fix`, `lint`,
	// `typecheck`), its tests in one workspace, a monorepo task runner, a
	// type check of a whole project (tsc with no file), a test runner over a
	// whole package (vitest or jest with no file), a script named for CI.
	{Name: "$1 $2", Re: `(yarn|pnpm|bun)\s+(?:run\s+)?(smoke[\w:-]*|check[\w:-]*|fix|lint[\w:-]*|typecheck[\w:-]*|type-check)(?:\s|$)`},
	{Name: "npm run $1", Re: `npm\s+run\s+(?:-\S+\s+)*(smoke[\w:-]*|check[\w:-]*|fix|lint[\w:-]*|typecheck[\w:-]*|type-check)(?:\s|$)`},
	{Name: "yarn workspace $1 $2", Re: `yarn\s+workspace\s+(\S+)\s+(?:run\s+)?(test[\w:-]*|e2e[\w:-]*|check[\w:-]*|typecheck[\w:-]*|lint[\w:-]*|smoke[\w:-]*)(?:\s|$)`},
	{Name: "yarn workspaces foreach", Re: `yarn\s+workspaces\s+foreach\b`},
	{Name: "pnpm -r $1", Re: `pnpm\s+(?:-r|--recursive)\s+(?:run\s+)?(\w[\w:-]*)`},
	{Name: "turbo $1", Re: `(?:(?:yarn|pnpm|bun)\s+(?:exec\s+)?)?(?:\S*/)?turbo\s+(?:run\s+)?(?:-\S+\s+)*(\w[\w:-]*)`},
	{Name: "nx $1", Re: `(?:(?:yarn|pnpm)\s+)?nx\s+(run-many|affected)\b`},
	{Name: "tsc", Re: `(?:(?:yarn|pnpm|bun)\s+(?:exec\s+)?)?(?:\S*/)?tsc(?:\s+(?:-p|--project|-b|--build)\s+[^-\s<>]\S*|\s+-\S+(?:\s+(?:false|true|\d+))?)*\s*(?:$|\d*[<>])`},
	{Name: "$1", Re: `(?:(?:yarn|pnpm|bun)\s+(?:exec\s+)?)?(?:\S*/)?(vitest|jest)(?:\s+run)?(?:\s+-\S+)*\s*(?:$|\d*[<>])`},
	{Name: "$1", Re: `(?:(?:ba)?sh\s+)?(?:\./)?(?:\S*/)?(scripts/[\w.-]*\bci\b[\w.-]*\.sh)\b`},
	{Name: "cargo $1", Re: `cargo\s+(?:\+\S+\s+)?(build|clippy|nextest)\b`},
}

type rule struct {
	name string
	re   *regexp.Regexp
	soft bool
	part bool // Pattern.Part
}

// Matcher names the class of a command. the owner's added patterns
// (SetAdded) are read after the others, and may change while it runs.
type Matcher struct {
	rules []rule

	mu      sync.RWMutex
	added   []rule
	refused map[string]int

	scripts Scripts // what a yarn, npm or make call runs
}

// SetAdded replaces the added patterns and the ones Fyr learned
// (soft, a full host never refuses them); a pattern that does not
// compile is an error and changes nothing.
func (m *Matcher) SetAdded(ps []Pattern, learned ...Pattern) error {
	var rs []rule
	add := func(ps []Pattern, soft bool) error {
		for _, p := range ps {
			re, err := regexp.Compile(`^(?:` + p.Re + `)`)
			if err != nil {
				return fmt.Errorf("heavy command %q: %w", p.Name, err)
			}
			rs = append(rs, rule{p.Name, re, soft, p.Part})
		}
		return nil
	}
	if err := add(ps, false); err != nil {
		return err
	}
	if err := add(learned, true); err != nil {
		return err
	}
	m.mu.Lock()
	m.added = rs
	m.mu.Unlock()
	return nil
}

// Soft says class comes from a pattern Fyr learned: it is admitted
// when there is room and otherwise runs anyway.
func (m *Matcher) Soft(class string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, r := range m.added {
		if r.soft && r.name == class {
			return true
		}
	}
	return false
}

// Refused counts a refusal of class by the gate (shown with an added
// pattern); a class that is not an added pattern's is ignored.
func (m *Matcher) Refused(class string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.added {
		if r.name == class {
			if m.refused == nil {
				m.refused = map[string]int{}
			}
			m.refused[class]++
		}
	}
}

// RefusedCount is how often the gate refused class since this start.
func (m *Matcher) RefusedCount(class string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.refused[class]
}

// New compiles ps; a pattern that does not compile is an error.
func New(ps []Pattern) (*Matcher, error) {
	m := &Matcher{}
	for _, p := range ps {
		re, err := regexp.Compile(`^(?:` + p.Re + `)`)
		if err != nil {
			return nil, fmt.Errorf("heavy command %q: %w", p.Name, err)
		}
		m.rules = append(m.rules, rule{p.Name, re, false, p.Part})
	}
	return m, nil
}

// message is a quoted message or title argument, so "git commit -m 'make
// test'" is not a run; a quoted script (sh -c '...') still is. A message
// ends at its line, so a --body "$(cat <<'EOF'" keeps its heredoc.
var message = regexp.MustCompile(`(?:\s-[mt]|\s--(?:message|title|body|subject))(?:=|\s+)(?:'[^'\n]*'|"[^"\n]*")`)

var (
	heredoc = regexp.MustCompile(`<<-?\s*['"]?(\w+)['"]?`)
	split   = regexp.MustCompile("&&|\\|\\||[;|\n()]|\\$\\(|`")
	// wrap is what runs a command without being it: an assignment, timeout,
	// time, nice, ionice, env, exec, command, npx,
	// nix develop -c (or --command), sh -c, a quote.
	wrap = regexp.MustCompile(`^(?:\w+=\S*\s+|timeout\s+(?:-\S+\s+)*\S+\s+|time\s+|nice\s+(?:-n\s*-?\d+\s+|-\d+\s+)?|ionice\s+(?:-[cnpt]\s*\d*\s+)*|env\s+|exec\s+|command\s+|npx\s+|(?:do|then|else|if|elif)\s+|!\s+|nix\s+develop\s+(?:\S+\s+)*?(?:-c|--command)\s+|(?:ba)?sh\s+-l?c\s+|['"])`)
)

// script is the "-c " (sh -c, bash -lc, nix develop -c) that makes the
// single-quoted text after it a command line of its own.
var script = regexp.MustCompile(`(?:^|\s)-l?c\s*$`)

// blankQuoted replaces the text inside single quotes with spaces, except a
// script after -c: the shell runs nothing in single quotes, so a `|` or a
// backtick there starts no command. On 2026-11-19 a sed edit of a PR body,
// 's/- `make check SHELL_RUN=`: …/', was queued as a heavy job.
//
// inside double quotes the separators (`|`, `;`,
// `&`, parentheses, newlines) are blanked too, outside a $() or a backtick
// and except a script after -c: `grep -E "KEPT|LOST"` split at its `|` and
// taught the class `LOST"`.
func blankQuoted(cmd string) string {
	b := []byte(cmd)
	double, dscript, sub, tick := false, false, 0, false
	for i := 0; i < len(b); i++ {
		if double && !dscript && sub == 0 && !tick {
			switch b[i] {
			case '|', ';', '&', '(', ')', '\n':
				b[i] = ' '
				continue
			}
		}
		switch {
		case b[i] == '\\':
			i++ // an escaped character is no quote
			// nor a separator inside double quotes, so
			// `grep "a\|killed"` is one command, not `killed"`.
			if i < len(b) && double && !dscript && sub == 0 && !tick && strings.IndexByte("|;&()\n", b[i]) >= 0 {
				b[i] = ' '
			}
		case double && b[i] == '$' && i+1 < len(b) && b[i+1] == '(':
			sub++
			i++
		case double && sub > 0 && b[i] == '(':
			sub++
		case double && sub > 0 && b[i] == ')':
			sub--
		case double && b[i] == '`':
			tick = !tick
		case b[i] == '"' && sub == 0 && !tick:
			double = !double
			dscript = double && script.MatchString(cmd[:i])
		case b[i] == '\'' && !double:
			end := strings.IndexByte(cmd[i+1:], '\'')
			if end < 0 {
				return string(b)
			}
			end += i + 1
			if !script.MatchString(cmd[:i]) {
				for j := i + 1; j < end; j++ {
					if b[j] != '\n' {
						b[j] = ' '
					}
				}
			}
			i = end
		}
	}
	return string(b)
}

// segments are the commands a shell line runs: heredoc bodies dropped,
// single-quoted arguments blanked (blankQuoted), split at && || ; | ( ) $(
// ` and newlines, each without its wrappers.
func segments(cmd string) []string {
	var keep []string
	end := ""
	for _, ln := range strings.Split(cmd, "\n") {
		if end != "" {
			if strings.TrimSpace(ln) == end {
				end = ""
			}
			continue
		}
		if m := heredoc.FindStringSubmatch(ln); m != nil {
			end = m[1]
		}
		keep = append(keep, ln)
	}
	var out []string
	for _, seg := range split.Split(blankQuoted(strings.Join(keep, "\n")), -1) {
		seg = strings.TrimSpace(seg)
		for {
			t := strings.TrimLeft(wrap.ReplaceAllString(seg, ""), " \t")
			if t == seg {
				break
			}
			seg = t
		}
		if seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// Class is the class of cmd's heavy command, the longest match of all
// patterns over the commands it runs, or "" when it runs none.
func (m *Matcher) Class(cmd string) string {
	c, _ := m.Match(cmd)
	return c
}

// Match is Class and the matched text as cmd has it (decision 0029 S5: the
// job's processes are found by it in their command lines).
func (m *Matcher) Match(cmd string) (class, text string) {
	class, text, _ = m.match(cmd)
	return class, text
}

// match is Match, and whether the class is a Part's: then the line may still
// run larger work through a script or a make target (MatchIn).
func (m *Matcher) match(cmd string) (class, text string, part bool) {
	if m == nil {
		return "", "", false
	}
	cmd = expandVars(message.ReplaceAllString(cmd, " ''"))
	type hit struct {
		name, text string
		soft       bool
	}
	var whole, some hit // the longest match of the patterns, and of the Part ones
	m.mu.RLock()
	all := append(append([]rule(nil), m.rules...), m.added...)
	m.mu.RUnlock()
	// A pattern learned under a Part's name (`go test`, from runs that name
	// their packages) is a part as well.
	parts := map[string]bool{}
	for _, r := range all {
		if r.part {
			parts[r.name] = true
		}
	}
	for _, seg := range segments(cmd) {
		for _, r := range all {
			loc := r.re.FindStringSubmatchIndex(seg)
			best := &whole
			if parts[r.name] {
				best = &some
			}
			if loc == nil || loc[1]-loc[0] <= len(best.text) {
				continue
			}
			name := r.name
			for g := len(loc)/2 - 1; g >= 1; g-- { // the highest first, so $1 is not part of $12
				if loc[2*g] >= 0 {
					name = strings.ReplaceAll(name, fmt.Sprintf("$%d", g), seg[loc[2*g]:loc[2*g+1]])
				}
			}
			*best = hit{name, seg[loc[0]:loc[1]], r.soft}
		}
	}
	// A learned pattern is a best guess, so it does not hide a part that says
	// more of the line.
	if some.name != "" && (whole.name == "" || whole.soft && len(whole.text) < len(some.text)) {
		return some.name, some.text, true
	}
	return whole.name, whole.text, false
}

// MatchIn is Match for cmd run in the folder cwd: a command that matches no
// pattern is heavy when a package.json script or a make target it calls runs
// heavy work. The class is the call as the agent wrote
// it, `yarn smoke` or `make web-layout`.
func (m *Matcher) MatchIn(cwd, cmd string) (class, text string) {
	class, text, part := m.match(cmd)
	if m == nil || class != "" && !part {
		return class, text
	}
	// `go test ./docs/... && make test-all` is the target's work.
	if c, t := m.scripts.Find(m, cwd, cmd); c != "" {
		return c, t
	}
	return class, text
}

var (
	assign = regexp.MustCompile(`(?:^|[;&|\n(]\s*|\s)([A-Za-z_]\w*)=([^\s;&|()'"` + "`" + `]+)`)
	varRef = regexp.MustCompile(`\$\{?([A-Za-z_]\w*)\}?`)
)

// expandVars puts the value of a plain assignment (`T=node_modules/.bin/tsc`)
// where the line uses it later (`$T --noEmit`), so a tool run through a
// variable is matched by its name (a type check of each
// package in a loop ran as `$TSC -p $p`). Only for matching: a value with a
// quote or a substitution is left alone, and so is a variable without one.
func expandVars(cmd string) string {
	if !strings.Contains(cmd, "$") {
		return cmd
	}
	vals := map[string]string{}
	var b strings.Builder
	last := 0
	for _, loc := range assign.FindAllStringSubmatchIndex(cmd, -1) {
		b.WriteString(expandRefs(cmd[last:loc[2]], vals))
		v := expandRefs(cmd[loc[4]:loc[5]], vals)
		vals[cmd[loc[2]:loc[3]]] = v
		b.WriteString(cmd[loc[2]:loc[4]])
		b.WriteString(v)
		last = loc[5]
	}
	b.WriteString(expandRefs(cmd[last:], vals))
	return b.String()
}

func expandRefs(s string, vals map[string]string) string {
	return varRef.ReplaceAllStringFunc(s, func(r string) string {
		if v, ok := vals[varRef.FindStringSubmatch(r)[1]]; ok {
			return v
		}
		return r
	})
}

var detached = regexp.MustCompile(`(?:^|[\s;&|(])(?:nohup|setsid|disown)\b|[^&]&\s*(?:$|[\n;)])`)

// Detached says cmd leaves work running after the shell returns, so
// the end of the tool call is not the end of the job.
func Detached(cmd string) bool {
	return detached.MatchString(message.ReplaceAllString(cmd, " ''"))
}

// KindOf is the slot kind for a class: e2e for browser and screenshot runs,
// build for builds, else test.
func KindOf(class string) string {
	c := strings.ToLower(class)
	switch {
	case strings.Contains(c, "e2e") || strings.Contains(c, "playwright") || strings.Contains(c, "screenshot") || strings.Contains(c, "layout") || strings.Contains(c, "chrome"):
		return "e2e"
	case strings.Contains(c, "build"):
		return "build"
	}
	return "test"
}

// Runners that start a worker per CPU of the host and read no variable for it: Playwright's test runner (`--workers`, `-j`) and turbo
// (`--concurrency`, default 10).
var (
	playwrightRun = regexp.MustCompile(`^(npx\s+|yarn\s+|pnpm\s+(exec\s+)?|bunx\s+)?playwright\s+test\b`)
	playwrightSet = regexp.MustCompile(`(\s--workers[=\s]|\s-j\s*\d)`)
	turboRun      = regexp.MustCompile(`^(npx\s+|yarn\s+|pnpm\s+(exec\s+)?|bunx\s+)?turbo\s+(run\s+)?[\w:-]`)
	turboSet      = regexp.MustCompile(`\s--concurrency[=\s]`)
)

// WorkerHint is the gate hook's notice for a command whose runner sizes its
// workers from the host's CPUs and ignores the job's cgroup: the flag to add,
// with workers as its value. "" when the command sets it or runs neither.
//
// the runner is the program of one of the commands the line
// runs (segments, as Match reads them), not a word anywhere in it: a commit
// whose heredoc message said "turbo 6" got the --concurrency hint.
func WorkerHint(command string, workers int) string {
	pw, tb := false, false
	for _, seg := range segments(message.ReplaceAllString(command, " ''")) {
		pw = pw || playwrightRun.MatchString(seg) && !playwrightSet.MatchString(seg)
		tb = tb || turboRun.MatchString(seg) && !turboSet.MatchString(seg)
	}
	var flags []string
	if pw {
		flags = append(flags, fmt.Sprintf("`--workers=%d` to `playwright test`", workers))
	}
	if tb {
		flags = append(flags, fmt.Sprintf("`--concurrency=%d` to `turbo`", workers))
	}
	if len(flags) == 0 {
		return ""
	}
	return "[Fyr] This runner starts a worker per CPU of the host and does not see the share this thread's job gets. " +
		"Next time add " + strings.Join(flags, " and ") + " (the share of this host's agents' cores Fyr gives a job)."
}
