package core

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// V0.approval-rule-suggest: after the owner allowed the same command shape
// RuleSuggestAfter times in a row on a project, Fyr offers one line for the
// project's approval rules. It never adds one by itself.

// RuleSuggestAfter is how many owner allows in a row make the offer.
const RuleSuggestAfter = 5

// maxRuleTally bounds Project.RuleTally.
const maxRuleTally = 64

const (
	// KindApprovalAnswered counts the owner's answer to an escalated approval
	// with a shape: args {id, shape, allow}. Only Fyr sends it.
	KindApprovalAnswered = "project.approvalAnswered"
	// KindRuleSuggest is the owner's press on the offer: args {id, shape,
	// accept}. accept adds the line to the approval rules; false stops the
	// offer for that shape.
	KindRuleSuggest = "project.ruleSuggest"
)

// Closed values of a RuleTally.
const (
	RuleAdded     = "added"
	RuleDismissed = "dismissed"
)

// RuleTally is the owner's allows of one shape in a row on this host.
type RuleTally struct {
	Allows int `json:"allows"`
	// Closed is RuleAdded or RuleDismissed: the offer is not made again.
	Closed string `json:"closed,omitempty"`
}

// RuleShape is the shape of an escalated approval's command and the line
// an approval rule for it would be.
type RuleShape struct {
	Key  string `json:"key"`
	Rule string `json:"rule"`
}

const outsideSuffix = " +outside"

var (
	shapeProgram = regexp.MustCompile(`^[A-Za-z0-9._/+-]+$`)
	shapeWord    = regexp.MustCompile(`^[a-z][a-z0-9_:-]*$`)
	// shapeBreaks: a command with one of these is not one simple command
	// (chained, piped, backgrounded, redirected, expanded, continued).
	shapeBreaks = "\n\r;&|<>`$\\"
	// shapeSecrets: words that name a secret; a command with one has no shape.
	shapeSecrets = []string{"token", "secret", "password", "passwd", "credential", "api_key", "apikey", "private_key", ".env", ".ssh", ".netrc", "ghp_", "github_pat_", "sk-"}
	// shapeNoProgram: programs that run other code, reach other hosts or
	// delete: a line for one would cover far more than the allows seen.
	shapeNoProgram = map[string]bool{
		"sh": true, "bash": true, "zsh": true, "dash": true, "fish": true, "env": true, "sudo": true, "doas": true, "su": true, "pkexec": true,
		"eval": true, "exec": true, "source": true, "xargs": true, "nohup": true, "timeout": true, "time": true, "nice": true, "ionice": true,
		"watch": true, "setsid": true, "nix-shell": true, "ssh": true, "scp": true, "sftp": true, "rsync": true, "curl": true, "wget": true,
		"nc": true, "ncat": true, "socat": true, "telnet": true, "ftp": true, "python": true, "python3": true, "node": true, "perl": true,
		"ruby": true, "php": true, "deno": true, "bun": true, "npx": true, "pnpx": true, "uvx": true, "dd": true, "rm": true, "cd": true, "chmod": true, "chown": true,
	}
	// shapeNoSub: program and subcommand pairs whose line would cover pushes
	// to any branch, merges, reviews, any API call or repository settings.
	shapeNoSub = map[string]bool{
		"git push": true, "gh api": true, "gh pr merge": true, "gh pr review": true, "gh repo": true, "gh release": true,
		"gh secret": true, "gh auth": true, "gh workflow": true, "gh variable": true, "gh ssh-key": true, "gh gpg-key": true,
	}
)

// ApprovalShape is the shape of a tool call's command, or nil when it has
// none (V0.approval-rule-suggest (1)): one simple command, with no other
// host and no secret in it, of a program that runs no other code, and the
// plain words after it, at most three and at least one. One leading
// `cd <path> &&` (or `cd <path>;`) into roots (the thread's folder and its
// worktrees) is taken off first; any other cd has no shape.
func ApprovalShape(input map[string]any, roots ...string) *RuleShape {
	cmd, _ := input["command"].(string)
	if cmd == "" {
		cmd, _ = input["CommandLine"].(string)
	}
	cmd, ok := stripCd(strings.TrimSpace(cmd), roots)
	if !ok || cmd == "" || len(cmd) > 2000 || strings.ContainsAny(cmd, shapeBreaks) || strings.Contains(cmd, "://") || strings.Contains(cmd, "@") {
		return nil
	}
	low := strings.ToLower(cmd)
	for _, s := range shapeSecrets {
		if strings.Contains(low, s) {
			return nil
		}
	}
	f := strings.Fields(cmd)
	words := []string{f[0]}
	for _, w := range f[1:] {
		if len(words) == 4 || len(w) > 40 || !shapeWord.MatchString(w) {
			break
		}
		words = append(words, w)
	}
	key := strings.Join(words, " ")
	if outside(input) {
		key += outsideSuffix
	}
	rule, ok := ShapeRule(key)
	if !ok {
		return nil
	}
	return &RuleShape{Key: key, Rule: rule}
}

// stripCd takes one leading `cd <path> &&` or `cd <path>;` off cmd when
// path is a plain path inside one of roots: no quote, `$`, `~`, glob or
// `..`. ok is false for a cd it cannot take off.
func stripCd(cmd string, roots []string) (rest string, ok bool) {
	after, isCd := strings.CutPrefix(cmd, "cd ")
	if !isCd {
		return cmd, true
	}
	after = strings.TrimLeft(after, " \t")
	end := strings.IndexAny(after, " \t;&")
	if end <= 0 {
		return "", false
	}
	p, tail := after[:end], strings.TrimLeft(after[end:], " \t")
	switch {
	case strings.HasPrefix(tail, "&&"):
		tail = tail[2:]
	case strings.HasPrefix(tail, ";"):
		tail = tail[1:]
	default:
		return "", false
	}
	if strings.ContainsAny(p, "$~*?[]{}\"'`\\") || slices.Contains(strings.Split(p, "/"), "..") {
		return "", false
	}
	if !path.IsAbs(p) {
		if len(roots) == 0 || roots[0] == "" {
			return "", false
		}
		p = path.Join(roots[0], p)
	}
	p = path.Clean(p)
	for _, r := range roots {
		if r = path.Clean(r); r != "." && r != "/" && (p == r || strings.HasPrefix(p, r+"/")) {
			return strings.TrimSpace(tail), true
		}
	}
	return "", false
}

func outside(input map[string]any) bool {
	a, _ := input["BypassSandbox"].(bool)
	b, _ := input["dangerouslyDisableSandbox"].(bool)
	return a || b
}

// ShapeRule is the approval-rule line of a shape's key, and whether the key
// is one ApprovalShape can make.
func ShapeRule(key string) (string, bool) {
	words, out := strings.CutSuffix(key, outsideSuffix)
	w := strings.Split(words, " ")
	if len(w) < 2 || len(w) > 4 || !shapeProgram.MatchString(w[0]) || strings.HasPrefix(w[0], "-") || strings.Contains(w[0], "=") || shapeNoProgram[path.Base(w[0])] {
		return "", false
	}
	for _, x := range w[1:] {
		if len(x) > 40 || !shapeWord.MatchString(x) {
			return "", false
		}
	}
	base := path.Base(w[0])
	for i := 2; i <= len(w); i++ {
		if shapeNoSub[strings.Join(append([]string{base}, w[1:i]...), " ")] {
			return "", false
		}
	}
	where := "only inside the sandbox"
	if out {
		where = "also outside the sandbox"
	}
	return "Allow `" + words + "` with any further arguments when it runs alone, optionally after one `cd` into the thread's folder or one of its worktrees (nothing else chained, piped or redirected), " + where + ".", true
}

// SuggestsRule reports whether the project offers the line of shape key
// now: RuleSuggestAfter allows in a row, not added or dismissed, and the
// line is not in the rules yet.
func (p *Project) SuggestsRule(key string) bool {
	tl, ok := p.RuleTally[key]
	if !ok || tl.Allows < RuleSuggestAfter || tl.Closed != "" {
		return false
	}
	rule, ok := ShapeRule(key)
	return ok && !strings.Contains(p.ApprovalRules, rule)
}

func init() {
	RegisterKind(&InputKind{Name: KindApprovalAnswered, On: RecProject, From: observed, Reduce: reduceApprovalAnswered})
	RegisterKind(&InputKind{Name: KindRuleSuggest, On: RecProject, From: ownerOnly, Reduce: reduceRuleSuggest})
}

func reduceApprovalAnswered(r Rec, in Input, _ time.Time) (Result, error) {
	a := mapArgs(in)
	key := a.Str("shape")
	if _, ok := ShapeRule(key); !ok {
		return Result{}, reject(RejectBadArgs, "%q is not a command shape", key)
	}
	p := r.P
	p.RuleTally = maps.Clone(p.RuleTally)
	if p.RuleTally == nil {
		p.RuleTally = map[string]RuleTally{}
	}
	tl, had := p.RuleTally[key]
	if !had && len(p.RuleTally) >= maxRuleTally {
		dropRuleTally(p.RuleTally)
	}
	if allow, _ := a["allow"].(bool); allow {
		tl.Allows++
	} else {
		tl.Allows = 0
	}
	p.RuleTally[key] = tl
	return Result{Reply: map[string]any{"id": p.ID, "allows": tl.Allows}}, nil
}

// dropRuleTally makes room for one shape: it drops the open shape with the
// fewest allows (the first by key on a tie), else the first by key.
func dropRuleTally(m map[string]RuleTally) {
	keys := slices.Sorted(maps.Keys(m))
	drop := keys[0]
	best := -1
	for _, k := range keys {
		if tl := m[k]; tl.Closed == "" && (best < 0 || tl.Allows < best) {
			drop, best = k, tl.Allows
		}
	}
	delete(m, drop)
}

func reduceRuleSuggest(r Rec, in Input, now time.Time) (Result, error) {
	a := mapArgs(in)
	key := a.Str("shape")
	p := r.P
	if !p.SuggestsRule(key) {
		return Result{}, reject(RejectConflict, "Fyr offers no rule for %q on this project", key)
	}
	p.RuleTally = maps.Clone(p.RuleTally)
	tl := p.RuleTally[key]
	if accept, _ := a["accept"].(bool); !accept {
		tl.Closed = RuleDismissed
		p.RuleTally[key] = tl
		return Result{Reply: map[string]any{"id": p.ID}}, nil
	}
	rule, _ := ShapeRule(key)
	rules := rule
	if p.ApprovalRules != "" {
		rules = p.ApprovalRules + "\n" + rule
	}
	if utf8.RuneCountInString(rules) > MaxApprovalRules {
		return Result{}, reject(RejectConflict, "the approval rules would pass %d characters; shorten them on the project page first", MaxApprovalRules)
	}
	p.ApprovalRules = rules
	tl.Closed = RuleAdded
	p.RuleTally[key] = tl
	p.Edited = true
	// The rules are a shared value of a linked project (decision 0034): the
	// newest stamp wins, and the front sends it to the other members.
	if now.After(p.SharedAt) {
		p.SharedAt = now
	}
	return Result{Events: []Event{{"command", map[string]any{"action": in.Kind, "commandId": in.CmdID}}}, Reply: map[string]any{"id": p.ID, "rule": rule}}, nil
}
