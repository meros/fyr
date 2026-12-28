package heavy

// most heavy work the guard froze unadmitted ran behind a
// name the gate cannot judge, a package.json script (`yarn smoke`, `yarn
// check`, `npm run typecheck`) or a make target. The gate looks inside: it
// reads the script or the recipe where the command runs and matches the heavy
// tools it starts (tsc, vitest, jest, turbo, playwright, eslint, go test,
// cargo,...). Files are read once per change (path, mtime and size), never
// run; `make -n` is not used, since it evaluates $(shell...).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Inner are the heavy tools a script or a recipe may start, matched besides
// the patterns (Defaults and the added ones) over what it runs. A tool here
// may be quick when an agent types it on one file; a script that runs it runs
// it over a package or a repo.
var Inner = []Pattern{
	{Name: "tsc", Re: `(?:\S*/)?tsc(?:\s|$)`},
	{Name: "vitest", Re: `(?:\S*/)?vitest(?:\s|$)`},
	{Name: "jest", Re: `(?:\S*/)?jest(?:\s|$)`},
	{Name: "eslint", Re: `(?:\S*/)?eslint(?:\s|$)`},
	{Name: "playwright test", Re: `(?:\S*/)?playwright\s+test\b`},
	{Name: "turbo", Re: `(?:\S*/)?turbo\s+(?:run\s+)?\w`},
	{Name: "next build", Re: `next\s+build\b`},
	{Name: "vite build", Re: `vite\s+build\b`},
	{Name: "webpack", Re: `(?:\S*/)?webpack(?:\s|$)`},
	{Name: "nx", Re: `nx\s+(?:run-many|affected|run)\b`},
	{Name: "lerna run", Re: `lerna\s+run\b`},
	{Name: "mocha", Re: `(?:\S*/)?mocha(?:\s|$)`},
	{Name: "cargo", Re: `cargo\s+(?:\+\S+\s+)?(?:test|build|clippy|nextest|check)\b`},
	{Name: "go test", Re: `go\s+test\b`},
	{Name: "pytest", Re: `pytest\b`},
	{Name: "nix build", Re: `nix` + nixFlags + `\s+build\b`},
	{Name: "nix flake check", Re: `nix` + nixFlags + `\s+flake` + nixFlags + `\s+check\b`},
	{Name: "nix-build", Re: `nix-build\b`},
	{Name: "yarn workspaces foreach", Re: `yarn\s+workspaces\s+foreach\b`},
	{Name: "pnpm -r", Re: `pnpm\s+(?:-r|--recursive)\b`},
}

var innerRules = func() []rule {
	var rs []rule
	for _, p := range Inner {
		rs = append(rs, rule{p.Name, regexp.MustCompile(`^(?:` + p.Re + `)`), false, false})
	}
	return rs
}()

// The calls whose work is in a file: a package manager's script, a make target.
var (
	yarnWorkspace = regexp.MustCompile(`^yarn\s+workspace\s+(\S+)\s+(?:run\s+)?([\w:.-]+)`)
	pmScript      = regexp.MustCompile(`^(yarn|pnpm|bun)\s+(?:run\s+)?(?:-\S+\s+)*([\w][\w:.-]*)`)
	npmScript     = regexp.MustCompile(`^npm\s+(?:(?:run|run-script)\s+(?:-\S+\s+)*([\w][\w:.-]*)|(test|t)\b)`)
	makeCall      = regexp.MustCompile(`^(?:g?make|\$\(MAKE\)|\$\{MAKE\})(?:\s|$)`)
	cdTo          = regexp.MustCompile(`^cd\s+(\S+)\s*$`)
)

// pm built-ins are no scripts: a call of one is not looked up.
var pmBuiltin = map[string]bool{"install": true, "add": true, "remove": true, "up": true, "upgrade": true, "info": true, "why": true,
	"dlx": true, "init": true, "config": true, "cache": true, "set": true, "plugin": true, "npm": true, "pack": true, "version": true,
	"workspaces": true, "workspace": true, "exec": true, "node": true, "bin": true, "dedupe": true, "link": true, "unlink": true}

// maxDepth bounds how deep scripts that call scripts are followed.
const maxDepth = 4

// Scripts reads package.json scripts and Makefile recipes, cached by file.
type Scripts struct {
	mu    sync.Mutex
	files map[string]scriptFile
}

type scriptFile struct {
	mod  time.Time
	size int64
	data any // map[string]string of a package.json's scripts; makefile of a Makefile; []string of a workspace's package dirs
}

type makefile struct {
	recipe map[string][]string
	deps   map[string][]string
}

func (s *Scripts) load(path string, parse func([]byte) any) any {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() > 1<<20 {
		return nil
	}
	s.mu.Lock()
	if f, ok := s.files[path]; ok && f.mod.Equal(st.ModTime()) && f.size == st.Size() {
		s.mu.Unlock()
		return f.data
	}
	s.mu.Unlock()
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	d := parse(raw)
	s.mu.Lock()
	if s.files == nil {
		s.files = map[string]scriptFile{}
	}
	s.files[path] = scriptFile{st.ModTime(), st.Size(), d}
	s.mu.Unlock()
	return d
}

type pkgJSON struct {
	Name       string            `json:"name"`
	Scripts    map[string]string `json:"scripts"`
	Workspaces json.RawMessage   `json:"workspaces"`
}

func parsePkg(raw []byte) any {
	var p pkgJSON
	if json.Unmarshal(raw, &p) != nil {
		return nil
	}
	return &p
}

func (s *Scripts) pkg(dir string) *pkgJSON {
	p, _ := s.load(filepath.Join(dir, "package.json"), parsePkg).(*pkgJSON)
	return p
}

// nearest is dir's package (the nearest package.json at or above it) and the
// folder it is in; nil when there is none within a few levels.
func (s *Scripts) nearest(dir string) (*pkgJSON, string) {
	for range 8 {
		if p := s.pkg(dir); p != nil {
			return p, dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return nil, ""
}

// workspace is the folder of the workspace package named name, looked up from
// the root package above dir.
func (s *Scripts) workspace(dir, name string) string {
	for range 8 {
		if p := s.pkg(dir); p != nil && len(p.Workspaces) > 0 {
			var globs []string
			if json.Unmarshal(p.Workspaces, &globs) != nil {
				var o struct {
					Packages []string `json:"packages"`
				}
				json.Unmarshal(p.Workspaces, &o)
				globs = o.Packages
			}
			for _, g := range globs {
				ms, _ := filepath.Glob(filepath.Join(dir, g))
				for _, m := range ms {
					if q := s.pkg(m); q != nil && q.Name == name {
						return m
					}
				}
			}
			return ""
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return ""
}

var (
	makeRule = regexp.MustCompile(`^([\w.%/ -]+?)\s*::?\s*([^=].*)?$`)
	makeVar  = regexp.MustCompile(`^\s*[\w.]+\s*[:?+!]?=`)
)

func parseMake(raw []byte) any {
	mf := makefile{recipe: map[string][]string{}, deps: map[string][]string{}}
	var cur []string
	lines := strings.Split(string(raw), "\n")
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		for strings.HasSuffix(ln, `\`) && i+1 < len(lines) {
			i++
			ln = strings.TrimSuffix(ln, `\`) + " " + strings.TrimSpace(lines[i])
		}
		if strings.HasPrefix(ln, "\t") {
			r := strings.TrimLeft(strings.TrimSpace(ln), "@-+")
			for _, t := range cur {
				mf.recipe[t] = append(mf.recipe[t], r)
			}
			continue
		}
		if strings.TrimSpace(ln) == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		cur = nil
		if makeVar.MatchString(ln) {
			continue
		}
		if m := makeRule.FindStringSubmatch(ln); m != nil {
			deps := strings.Fields(strings.SplitN(m[2], ";", 2)[0])
			for _, t := range strings.Fields(m[1]) {
				cur = append(cur, t)
				mf.deps[t] = append(mf.deps[t], deps...)
			}
			if r := strings.SplitN(m[2], ";", 2); len(r) == 2 {
				for _, t := range cur {
					mf.recipe[t] = append(mf.recipe[t], strings.TrimSpace(r[1]))
				}
			}
		}
	}
	return &mf
}

func (s *Scripts) makefile(dir string) *makefile {
	for _, n := range []string{"GNUmakefile", "makefile", "Makefile"} {
		if mf, _ := s.load(filepath.Join(dir, n), parseMake).(*makefile); mf != nil {
			return mf
		}
	}
	return nil
}

// Find is the class of the heavy work cmd runs through a script or a make
// target when it runs in cwd: the call as the agent wrote it (`yarn smoke`,
// `make web-layout`), and that text. "" when it runs none or cwd is unknown.
func (s *Scripts) Find(m *Matcher, cwd, cmd string) (class, text string) {
	if s == nil || m == nil || cwd == "" || !filepath.IsAbs(cwd) {
		return "", ""
	}
	cmd = message.ReplaceAllString(cmd, " ''")
	dir := cwd
	for _, seg := range segments(cmd) {
		if c := cdTo.FindStringSubmatch(seg); c != nil {
			dir = Chdir(dir, c[1])
			continue
		}
		if dir == "" {
			continue
		}
		if name, txt, ok := s.call(m, dir, seg, 0); ok {
			return name, txt
		}
	}
	return "", ""
}

// Chdir is where `cd to` in dir goes; "" when it cannot be told (a variable,
// `cd -`).
func Chdir(dir, to string) string {
	to = strings.Trim(to, `"'`)
	switch {
	case to == "" || to == "~" || strings.HasPrefix(to, "~/"):
		h, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		return filepath.Join(h, strings.TrimPrefix(strings.TrimPrefix(to, "~"), "/"))
	case strings.ContainsAny(to, "$`*?") || to == "-":
		return ""
	case filepath.IsAbs(to):
		return filepath.Clean(to)
	case dir == "":
		return ""
	}
	return filepath.Join(dir, to)
}

// call says whether seg, run in dir, is a script or make call whose work is
// heavy; name is its class and text the call as written.
func (s *Scripts) call(m *Matcher, dir, seg string, depth int) (name, text string, ok bool) {
	if depth >= maxDepth {
		return "", "", false
	}
	heavy := func(body, at string) bool { return s.heavyBody(m, at, body, depth+1) }
	if w := yarnWorkspace.FindStringSubmatch(seg); w != nil {
		if wd := s.workspace(dir, w[1]); wd != "" {
			if p := s.pkg(wd); p != nil {
				body, found := p.Scripts[w[2]]
				if !found {
					body = strings.TrimSpace(seg[len(w[0])-len(w[2]):])
				}
				if heavy(body, wd) {
					return "yarn workspace " + w[1] + " " + w[2], w[0], true
				}
			}
		}
		return "", "", false
	}
	if p := pmScript.FindStringSubmatch(seg); p != nil && !pmBuiltin[p[2]] {
		pkg, pdir := s.nearest(dir)
		if pkg == nil {
			return "", "", false
		}
		body, found := pkg.Scripts[p[2]]
		if !found {
			// yarn and pnpm run a package's binary by its name: `yarn tsc -p x`.
			body = strings.TrimSpace(seg[len(p[0])-len(p[2]):])
		}
		if heavy(body, pdir) {
			return p[1] + " " + p[2], p[0], true
		}
		return "", "", false
	}
	if p := npmScript.FindStringSubmatch(seg); p != nil {
		script := p[1]
		if script == "" {
			script = "test"
		}
		pkg, pdir := s.nearest(dir)
		if pkg == nil {
			return "", "", false
		}
		if body, found := pkg.Scripts[script]; found && heavy(body, pdir) {
			if p[1] == "" {
				return "npm test", p[0], true
			}
			return "npm run " + script, p[0], true
		}
		return "", "", false
	}
	if makeCall.MatchString(seg) {
		f := strings.Fields(seg)
		mdir := dir
		var targets []string
		for i := 1; i < len(f); i++ {
			a := f[i]
			switch {
			case a == "-C" && i+1 < len(f):
				i++
				mdir = Chdir(mdir, f[i])
			case strings.HasPrefix(a, "-C"):
				mdir = Chdir(mdir, a[2:])
			case a == "-f" || a == "-j" || a == "-l" || a == "-o" || a == "-W":
				i++
			case strings.HasPrefix(a, "-") || strings.Contains(a, "=") || strings.HasPrefix(a, "$"):
			case redirect.MatchString(a):
				i = len(f)
			default:
				targets = append(targets, a)
			}
		}
		if mdir == "" {
			return "", "", false
		}
		mf := s.makefile(mdir)
		if mf == nil {
			return "", "", false
		}
		for _, t := range targets {
			if s.heavyTarget(m, mdir, mf, t, depth+1, map[string]bool{}) {
				return "make " + t, strings.TrimSpace(seg), true
			}
		}
		return "", "", false
	}
	if name, text, ok := s.heavyGitPush(m, dir, seg, depth); ok {
		return name, text, true
	}
	if name, text, ok := s.heavyLocalScript(m, dir, seg, depth); ok {
		return name, text, true
	}
	return "", "", false
}

func (s *Scripts) heavyTarget(m *Matcher, dir string, mf *makefile, t string, depth int, seen map[string]bool) bool {
	if seen[t] || depth >= maxDepth+2 {
		return false
	}
	seen[t] = true
	for _, r := range mf.recipe[t] {
		if s.heavyBody(m, dir, strings.ReplaceAll(strings.ReplaceAll(r, "$(MAKE)", "make"), "${MAKE}", "make"), depth) {
			return true
		}
	}
	for _, d := range mf.deps[t] {
		if !strings.ContainsAny(d, "$%") && s.heavyTarget(m, dir, mf, d, depth+1, seen) {
			return true
		}
	}
	return false
}

// heavyBody says the shell text body, run in dir, starts heavy work: a
// pattern or an Inner tool, or a script or a target that does.
func (s *Scripts) heavyBody(m *Matcher, dir, body string, depth int) bool {
	if depth >= maxDepth+2 {
		return false
	}
	if c, _ := m.Match(body); c != "" {
		return true
	}
	for _, seg := range segments(body) {
		if c := cdTo.FindStringSubmatch(seg); c != nil {
			if dir = Chdir(dir, c[1]); dir == "" {
				return false
			}
			continue
		}
		for _, r := range innerRules {
			if r.re.MatchString(seg) {
				return true
			}
		}
		if _, _, ok := s.call(m, dir, seg, depth); ok {
			return true
		}
	}
	return false
}
