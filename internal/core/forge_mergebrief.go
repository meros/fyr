package core

// V0.merge-brief: a merge ask carries the agent's brief (what, risk, where to
// look, what it ran, before/after shots) beside the facts Fyr reads of the PR
// (diff size, kinds of files, sensitive paths). The card keeps the two apart:
// what Fyr knows and what the agent says.

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Risk levels of a brief.
const (
	RiskLow    = "low"
	RiskMedium = "medium"
	RiskHigh   = "high"
)

// Limits of a brief, so a card stays a card.
const (
	briefMaxLookAt   = 3
	briefMaxVerified = 6
	briefMaxEvidence = 8
	briefMaxLine     = 240
	// HunkMaxLines is the most lines of one lookAt hunk Fyr keeps.
	HunkMaxLines = 80
)

// MergeBrief is what the agent says of a merge ask. Every field is optional;
// a call without a brief is as valid as before.
type MergeBrief struct {
	// What changes, in one line in the owner's terms, not the code's.
	What string `json:"what,omitempty"`
	// Risk is low, medium or high; RiskWhy one line why.
	Risk    string `json:"risk,omitempty"`
	RiskWhy string `json:"riskWhy,omitempty"`
	// LookAt are 1-3 places in the diff worth reading.
	LookAt []LookAt `json:"lookAt,omitempty"`
	// Verified is what the agent actually ran: tests, the app locally, dev.
	Verified []string `json:"verified,omitempty"`
	// Evidence are attachments from show: before/after shots, a log.
	Evidence []BriefShot `json:"evidence,omitempty"`
}

// LookAt is one place in the diff the agent names. Hunk is the diff text of
// that range, filled by Fyr at the ask, not by the agent.
type LookAt struct {
	File  string `json:"file"`
	Lines string `json:"lines,omitempty"` // "40-62" or "40"
	Why   string `json:"why,omitempty"`
	Hunk  string `json:"hunk,omitempty"`
}

// BriefShot is one piece of evidence on a merge card. Label is before or
// after (or free text); Pair groups a before with its after ("phone",
// "desktop"). Source is who made it: "agent" now; Fyr's own screenshots are
// a later phase and say "fyr".
type BriefShot struct {
	Attachment string `json:"attachment,omitempty"`
	URL        string `json:"url,omitempty"`
	Label      string `json:"label,omitempty"`
	Pair       string `json:"pair,omitempty"`
	Title      string `json:"title,omitempty"`
	Source     string `json:"source,omitempty"`
}

// Image reports a shot the card can show as a picture.
func (s BriefShot) Image() bool { return s.Attachment != "" }

// HasImage reports a brief with at least one picture.
func (b *MergeBrief) HasImage() bool {
	return b != nil && slices.ContainsFunc(b.Evidence, BriefShot.Image)
}

// Check trims the brief and says what is wrong with it, if anything.
func (b *MergeBrief) Check() error {
	if b == nil {
		return nil
	}
	b.What = briefLine(b.What)
	b.RiskWhy = briefLine(b.RiskWhy)
	b.Risk = strings.ToLower(strings.TrimSpace(b.Risk))
	if b.Risk != "" && !slices.Contains([]string{RiskLow, RiskMedium, RiskHigh}, b.Risk) {
		return errors.New("brief.risk must be low, medium or high")
	}
	if len(b.LookAt) > briefMaxLookAt {
		return fmt.Errorf("brief.lookAt names at most %d places: pick the ones worth the owner's time", briefMaxLookAt)
	}
	for i := range b.LookAt {
		l := &b.LookAt[i]
		l.File, l.Lines, l.Why = strings.TrimSpace(l.File), strings.TrimSpace(l.Lines), briefLine(l.Why) // Hunk is Fyr's, filled by the engine
		if l.File == "" {
			return errors.New("brief.lookAt needs a file in each place")
		}
		if l.Lines != "" {
			if _, _, ok := ParseLines(l.Lines); !ok {
				return fmt.Errorf("brief.lookAt lines %q: give a line or a range, for example 40-62", l.Lines)
			}
		}
	}
	if len(b.Verified) > briefMaxVerified {
		b.Verified = b.Verified[:briefMaxVerified]
	}
	v := b.Verified[:0]
	for _, s := range b.Verified {
		if s = briefLine(s); s != "" {
			v = append(v, s)
		}
	}
	b.Verified = v
	if len(b.Evidence) > briefMaxEvidence {
		return fmt.Errorf("brief.evidence holds at most %d items", briefMaxEvidence)
	}
	for i := range b.Evidence {
		e := &b.Evidence[i]
		e.Label, e.Pair, e.Title = strings.ToLower(strings.TrimSpace(e.Label)), strings.ToLower(strings.TrimSpace(e.Pair)), briefLine(e.Title)
		if e.Attachment == "" && e.URL == "" {
			return errors.New("brief.evidence needs an attachment (from show) or a url in each item")
		}
		if e.Source == "" {
			e.Source = "agent"
		}
	}
	return nil
}

func briefLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > briefMaxLine {
		s = string(r[:briefMaxLine-1]) + "…"
	}
	return s
}

var linesRE = regexp.MustCompile(`^(\d+)(?:\s*[-–:]\s*(\d+))?$`)

// ParseLines reads "40" or "40-62".
func ParseLines(s string) (from, to int, ok bool) {
	m := linesRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, 0, false
	}
	fmt.Sscan(m[1], &from)
	to = from
	if m[2] != "" {
		fmt.Sscan(m[2], &to)
	}
	return from, to, from > 0 && to >= from
}

// DiffFile is one file of a PR's diff, as GitHub lists it.
type DiffFile struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// MergeFacts is what Fyr reads of the PR at the ask: the card's "what Fyr
// knows". A computed risk is a later phase; Kinds and Sensitive are plain
// facts of the paths.
type MergeFacts struct {
	Head      string `json:"head,omitempty"`
	Files     int    `json:"files"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	// Kinds of files touched, in a fixed order: ui, tests, docs, migrations,
	// workflows, deps, code.
	Kinds []string `json:"kinds,omitempty"`
	// Sensitive are the touched paths a careful reader looks at first
	// (workflows, migrations, secrets, deploy), at most a few.
	Sensitive []string `json:"sensitive,omitempty"`
	// More: GitHub listed only part of the files (a large PR).
	More bool `json:"more,omitempty"`
}

// The kinds of files, in the order the card names them.
const (
	FileUI         = "ui"
	FileTests      = "tests"
	FileDocs       = "docs"
	FileMigrations = "migrations"
	FileWorkflows  = "workflows"
	FileDeps       = "deps"
	FileCode       = "code"
)

var fileKindOrder = []string{FileUI, FileTests, FileDocs, FileMigrations, FileWorkflows, FileDeps, FileCode}

const maxSensitive = 5

// FileKind is the kind of one path.
func FileKind(p string) string {
	l := strings.ToLower(p)
	base := path.Base(l)
	ext := path.Ext(base)
	switch {
	case strings.HasPrefix(l, ".github/workflows/") || strings.HasPrefix(l, ".gitlab-ci") || strings.HasPrefix(l, ".circleci/"):
		return FileWorkflows
	case strings.Contains(l, "migration") || strings.Contains(l, "/migrate/") || ext == ".sql":
		return FileMigrations
	case strings.HasSuffix(base, "_test.go") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") ||
		strings.HasPrefix(l, "test/") || strings.Contains(l, "/test/") || strings.Contains(l, "/tests/") || strings.Contains(l, "/e2e/") || strings.HasPrefix(l, "e2e/") || strings.Contains(l, "testdata/"):
		return FileTests
	case ext == ".md" || ext == ".mdx" || ext == ".rst" || strings.HasPrefix(l, "docs/") || strings.Contains(l, "/docs/"):
		return FileDocs
	case slices.Contains([]string{"go.mod", "go.sum", "package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lockb", "flake.lock", "flake.nix", "cargo.toml", "cargo.lock", "requirements.txt", "poetry.lock", "gemfile.lock"}, base):
		return FileDeps
	case slices.Contains([]string{".tsx", ".jsx", ".css", ".scss", ".sass", ".less", ".html", ".vue", ".svelte", ".swift", ".xib", ".storyboard"}, ext):
		return FileUI
	}
	return FileCode
}

var sensitiveRE = regexp.MustCompile(`(^|/)(\.github/workflows|migrations?|deploy|infra|terraform|k8s|helm)(/|$)|secret|credential|password|token|auth|\.env($|\.)|dockerfile|(^|/)codeowners$`)

// SensitivePath reports a path a reader looks at before merging.
func SensitivePath(p string) bool {
	l := strings.ToLower(p)
	return sensitiveRE.MatchString(l) || FileKind(p) == FileMigrations || FileKind(p) == FileWorkflows
}

// ReadFacts sums up a PR's files.
func ReadFacts(head string, files []DiffFile, total, add, del int) MergeFacts {
	f := MergeFacts{Head: head, Files: total, Additions: add, Deletions: del}
	if f.Files < len(files) {
		f.Files = len(files)
	}
	f.More = len(files) < f.Files
	seen := map[string]bool{}
	for _, x := range files {
		seen[FileKind(x.Path)] = true
		if SensitivePath(x.Path) && len(f.Sensitive) < maxSensitive {
			f.Sensitive = append(f.Sensitive, x.Path)
		}
	}
	for _, k := range fileKindOrder {
		if seen[k] {
			f.Kinds = append(f.Kinds, k)
		}
	}
	return f
}

// TouchesUI reports facts whose diff touches UI files.
func (f *MergeFacts) TouchesUI() bool { return f != nil && slices.Contains(f.Kinds, FileUI) }

// UINudge is the hint in change_request's result for a merge ask whose diff
// touches UI files and carries no picture (V0.merge-brief (3)); it does not
// block the ask.
const UINudge = "Tip: this diff touches UI files and the brief has no picture. The owner decides a UI change fastest from before/after shots: take them with show (url of the app running locally, once on main and once on this branch; size phone and desktop), then ask again with brief.evidence [{attachment, label: \"before\"|\"after\", pair: \"desktop\"|\"phone\"}]. The ask is open as it is."

// HunkOf cuts the part of a unified diff that covers lines from..to of the
// new file path (the hunks that overlap the range), at most HunkMaxLines
// lines. "" when the diff does not touch that range.
func HunkOf(diff, file string, from, to int) string {
	var out []string
	in := false // inside the file's section
	keep := false
	for _, l := range strings.Split(diff, "\n") {
		if strings.HasPrefix(l, "diff --git ") {
			in = strings.HasSuffix(l, " b/"+file)
			keep = false
			continue
		}
		if !in {
			continue
		}
		if strings.HasPrefix(l, "@@") {
			var a, b, c, d int
			if n, _ := fmt.Sscanf(l, "@@ -%d,%d +%d,%d", &a, &b, &c, &d); n < 4 {
				d = 1
				fmt.Sscanf(l, "@@ -%d +%d,%d", &a, &c, &d)
				if c == 0 {
					fmt.Sscanf(l, "@@ -%d,%d +%d", &a, &b, &c)
				}
			}
			keep = from == 0 || (c <= to && c+d-1 >= from)
			if keep {
				out = append(out, l)
			}
			continue
		}
		if !keep { // the file's header lines come before its first @@
			continue
		}
		out = append(out, l)
		if len(out) >= HunkMaxLines {
			out = append(out, "…")
			break
		}
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}
