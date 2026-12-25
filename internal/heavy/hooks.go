package heavy

// inspect git pre-push hooks and local shell scripts
// for heavy work without executing them, cached by file mtime and size like
// package.json and Makefile in scripts.go.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

func trimQuotes(s string) string { return strings.Trim(s, `"'`) }

func parseGitDir(raw []byte) any {
	for _, ln := range strings.Split(string(raw), "\n") {
		ln = strings.TrimSpace(ln)
		if p, ok := strings.CutPrefix(ln, "gitdir:"); ok {
			return strings.TrimSpace(p)
		}
	}
	return ""
}

func parseTrimmed(raw []byte) any { return strings.TrimSpace(string(raw)) }

// parseGitHooksPath reads core.hooksPath from a git config file.
func parseGitHooksPath(raw []byte) any {
	inCore := false
	val := ""
	for _, ln := range strings.Split(string(raw), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || ln[0] == '#' || ln[0] == ';' {
			continue
		}
		if ln[0] == '[' {
			end := strings.IndexByte(ln, ']')
			if end < 0 {
				continue
			}
			inCore = strings.EqualFold(strings.TrimSpace(ln[1:end]), "core")
			continue
		}
		if !inCore {
			continue
		}
		k, v, ok := strings.Cut(ln, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "hookspath") {
			continue
		}
		val = parseGitConfigValue(v)
	}
	return val
}

func parseGitConfigValue(v string) string {
	v = strings.TrimSpace(v)
	var b strings.Builder
	quoted := false
	for i := 0; i < len(v); i++ {
		c := v[i]
		if !quoted && (c == '#' || c == ';') {
			break
		}
		if c == '"' {
			quoted = !quoted
			continue
		}
		if c == '\\' && i+1 < len(v) {
			i++
			b.WriteByte(v[i])
			continue
		}
		b.WriteByte(c)
	}
	return strings.TrimSpace(b.String())
}

var shellNames = map[string]bool{
	"sh": true, "bash": true, "dash": true, "zsh": true, "ash": true, "ksh": true,
}

func shellShebangOK(firstLine string) bool {
	if !strings.HasPrefix(firstLine, "#!") {
		return true
	}
	f := strings.Fields(strings.TrimSpace(firstLine[2:]))
	if len(f) == 0 {
		return false
	}
	prog := filepath.Base(f[0])
	if prog == "env" {
		for _, a := range f[1:] {
			if strings.HasPrefix(a, "-") || strings.Contains(a, "=") {
				continue
			}
			prog = filepath.Base(a)
			break
		}
	}
	return shellNames[prog]
}

// parseShellScript strips comments and heredoc bodies from a shell script and
// joins backslash continuations. Binaries and non-shell interpreters return "".
func parseShellScript(raw []byte) any {
	if len(raw) == 0 || bytes.IndexByte(raw[:min(len(raw), 512)], 0) >= 0 {
		return ""
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) > 0 && strings.HasPrefix(lines[0], "#!") && !shellShebangOK(lines[0]) {
		return ""
	}
	var keep []string
	end := ""
	for i := 0; i < len(lines); i++ {
		ln := strings.TrimSuffix(lines[i], "\r")
		if end != "" {
			if strings.TrimSpace(ln) == end {
				end = ""
			}
			continue
		}
		for strings.HasSuffix(ln, `\`) && i+1 < len(lines) {
			i++
			ln = strings.TrimSuffix(ln, `\`) + " " + strings.TrimSpace(strings.TrimSuffix(lines[i], "\r"))
		}
		if m := heredoc.FindStringSubmatch(ln); m != nil {
			end = m[1]
		}
		ln = stripShellComment(ln)
		if ln != "" {
			keep = append(keep, ln)
		}
	}
	return strings.Join(keep, "\n")
}

func stripShellComment(ln string) string {
	ln = strings.TrimSpace(ln)
	if ln == "" || ln[0] == '#' {
		return ""
	}
	single, double := false, false
	for i := 0; i < len(ln); i++ {
		c := ln[i]
		switch {
		case c == '\\' && !single:
			i++
		case c == '\'' && !double:
			single = !single
		case c == '"' && !single:
			double = !double
		case c == '#' && !single && !double && (i == 0 || ln[i-1] == ' ' || ln[i-1] == '\t'):
			return strings.TrimSpace(ln[:i])
		}
	}
	return ln
}

func (s *Scripts) gitRepo(dir, gitDirOverride, workTreeOverride string) (workTree, gitDir, commonDir string) {
	if gitDirOverride != "" {
		gitDir = gitDirOverride
		workTree = workTreeOverride
		if workTree == "" {
			workTree = dir
		}
	} else {
		cur := dir
		for range 16 {
			dotGit := filepath.Join(cur, ".git")
			if st, err := os.Stat(dotGit); err == nil {
				if st.IsDir() {
					workTree, gitDir, commonDir = cur, dotGit, dotGit
					break
				}
				if target, _ := s.load(dotGit, parseGitDir).(string); target != "" {
					if !filepath.IsAbs(target) {
						target = filepath.Join(cur, target)
					}
					workTree = cur
					gitDir = filepath.Clean(target)
					break
				}
			}
			up := filepath.Dir(cur)
			if up == cur {
				break
			}
			cur = up
		}
	}
	if workTreeOverride != "" {
		workTree = workTreeOverride
	}
	if gitDir == "" {
		return "", "", ""
	}
	if commonDir == "" {
		if cd, _ := s.load(filepath.Join(gitDir, "commondir"), parseTrimmed).(string); cd != "" {
			if !filepath.IsAbs(cd) {
				cd = filepath.Join(gitDir, cd)
			}
			commonDir = filepath.Clean(cd)
		} else {
			commonDir = gitDir
		}
	}
	return workTree, gitDir, commonDir
}

func (s *Scripts) gitHooksDir(workTree, gitDir, commonDir, hooksPathOverride string) string {
	hp := hooksPathOverride
	if hp == "" && gitDir != commonDir {
		hp, _ = s.load(filepath.Join(gitDir, "config.worktree"), parseGitHooksPath).(string)
	}
	if hp == "" {
		hp, _ = s.load(filepath.Join(commonDir, "config"), parseGitHooksPath).(string)
	}
	if hp == "" {
		return filepath.Join(commonDir, "hooks")
	}
	base := workTree
	if base == "" {
		base = gitDir
	}
	return Chdir(base, hp)
}

func parseCoreHooksPathArg(kv string) (string, bool) {
	k, v, ok := strings.Cut(trimQuotes(kv), "=")
	if !ok || !strings.EqualFold(strings.TrimSpace(k), "core.hookspath") {
		return "", false
	}
	return trimQuotes(strings.TrimSpace(v)), true
}

// heavyGitPush says whether seg is a `git push` that runs a heavy pre-push hook.
func (s *Scripts) heavyGitPush(m *Matcher, dir, seg string, depth int) (name, text string, ok bool) {
	f := strings.Fields(seg)
	if len(f) < 2 {
		return "", "", false
	}
	prog := trimQuotes(f[0])
	if prog != "git" && !strings.HasSuffix(prog, "/git") {
		return "", "", false
	}
	gdir := dir
	gitDirOverride := ""
	workTreeOverride := ""
	hooksPathOverride := ""
	subIdx := -1
	for i := 1; i < len(f); i++ {
		a := f[i]
		switch {
		case a == "-C" && i+1 < len(f):
			i++
			gdir = Chdir(gdir, f[i])
		case strings.HasPrefix(a, "-C") && len(a) > 2:
			gdir = Chdir(gdir, a[2:])
		case a == "-c" && i+1 < len(f):
			i++
			if hp, found := parseCoreHooksPathArg(f[i]); found {
				hooksPathOverride = hp
			}
		case strings.HasPrefix(a, "-c") && len(a) > 2:
			if hp, found := parseCoreHooksPathArg(a[2:]); found {
				hooksPathOverride = hp
			}
		case a == "--git-dir" && i+1 < len(f):
			i++
			gitDirOverride = Chdir(gdir, f[i])
		case strings.HasPrefix(a, "--git-dir="):
			gitDirOverride = Chdir(gdir, strings.TrimPrefix(a, "--git-dir="))
		case a == "--work-tree" && i+1 < len(f):
			i++
			workTreeOverride = Chdir(gdir, f[i])
		case strings.HasPrefix(a, "--work-tree="):
			workTreeOverride = Chdir(gdir, strings.TrimPrefix(a, "--work-tree="))
		case a == "--namespace" || a == "--config-env" || a == "--super-prefix" || a == "--attr-source":
			i++
		case redirect.MatchString(a):
			return "", "", false
		case strings.HasPrefix(a, "-"):
		default:
			subIdx = i
		}
		if subIdx >= 0 {
			break
		}
	}
	if subIdx < 0 || trimQuotes(f[subIdx]) != "push" || gdir == "" {
		return "", "", false
	}
	verify := true
	for i := subIdx + 1; i < len(f); i++ {
		a := trimQuotes(f[i])
		if a == "--" || redirect.MatchString(a) {
			break
		}
		switch a {
		case "-h", "--help":
			return "", "", false
		case "--no-verify":
			verify = false
		case "--verify":
			verify = true
		}
	}
	if !verify {
		return "", "", false
	}
	workTree, gitDir, commonDir := s.gitRepo(gdir, gitDirOverride, workTreeOverride)
	if gitDir == "" {
		return "", "", false
	}
	hooksDir := s.gitHooksDir(workTree, gitDir, commonDir, hooksPathOverride)
	if hooksDir == "" {
		return "", "", false
	}
	hookPath := filepath.Join(hooksDir, "pre-push")
	st, err := os.Stat(hookPath)
	if err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		return "", "", false
	}
	runDir := workTree
	if runDir == "" {
		runDir = gdir
	}
	parts := make([]string, subIdx+1)
	for i := 0; i <= subIdx; i++ {
		parts[i] = trimQuotes(f[i])
	}
	matchedText := strings.Join(parts, " ")
	if body, _ := s.load(hookPath, parseShellScript).(string); body != "" && s.heavyBody(m, runDir, body, depth+1) {
		return "git push", matchedText, true
	}
	// Husky v9 sets core.hooksPath to .husky/_ where _/pre-push delegates to
	// .husky/pre-push (which does not require +x).
	if filepath.Base(hooksDir) == "_" {
		huskyHook := filepath.Join(filepath.Dir(hooksDir), "pre-push")
		if body, _ := s.load(huskyHook, parseShellScript).(string); body != "" && s.heavyBody(m, runDir, body, depth+1) {
			return "git push", matchedText, true
		}
	}
	return "", "", false
}

var nonShellExt = map[string]bool{
	".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".mts": true, ".cts": true,
	".py": true, ".rb": true, ".pl": true, ".json": true, ".md": true, ".yaml": true, ".yml": true, ".toml": true,
}

// heavyLocalScript says whether seg invokes a local shell script whose body
// runs heavy work (e.g. `./.githooks/pre-push`, `bash scripts/check.sh`).
func (s *Scripts) heavyLocalScript(m *Matcher, dir, seg string, depth int) (name, text string, ok bool) {
	f := strings.Fields(seg)
	if len(f) == 0 {
		return "", "", false
	}
	prog := trimQuotes(f[0])
	base := filepath.Base(prog)
	scriptIdx := -1
	needExec := false
	if shellNames[base] || prog == "source" || prog == "." {
		for i := 1; i < len(f); i++ {
			a := trimQuotes(f[i])
			if redirect.MatchString(a) {
				return "", "", false
			}
			if a == "--" {
				if i+1 < len(f) {
					scriptIdx = i + 1
				}
				break
			}
			if strings.HasPrefix(a, "-") && len(a) > 1 {
				if a[1] != '-' && strings.ContainsAny(a[1:], "csn") {
					// -c / -s reads a command string or stdin, not a file; -n only
					// checks the syntax (V0.format-not-heavy). A long option (--norc)
					// is none of them.
					return "", "", false
				}
				if a == "-o" || a == "+o" {
					i++
				}
				continue
			}
			scriptIdx = i
			break
		}
	} else if strings.Contains(prog, "/") {
		scriptIdx = 0
		needExec = true
	} else {
		return "", "", false
	}
	if scriptIdx < 0 || scriptIdx >= len(f) {
		return "", "", false
	}
	arg := trimQuotes(f[scriptIdx])
	if arg == "" || strings.ContainsAny(arg, "$`*?") {
		return "", "", false
	}
	p := Chdir(dir, arg)
	if p == "" {
		return "", "", false
	}
	if needExec {
		if nonShellExt[strings.ToLower(filepath.Ext(p))] {
			return "", "", false
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
			return "", "", false
		}
	}
	body, _ := s.load(p, parseShellScript).(string)
	if body == "" || !s.heavyBody(m, dir, body, depth+1) {
		return "", "", false
	}
	parts := make([]string, scriptIdx+1)
	for i := 0; i <= scriptIdx; i++ {
		parts[i] = trimQuotes(f[i])
	}
	return strings.TrimPrefix(arg, "./"), strings.Join(parts, " "), true
}
