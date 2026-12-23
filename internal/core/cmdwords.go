package core

import (
	"path"
	"strings"
)

// V0.owner-words: a command the agent gave no description reads as what it
// does, never as its shell text. A row, a header and a push show this line to
// a person who asks "what is it doing?", and "Running SP=/tmp/x/…" does not
// say. The exact command stays in the conversation, one press away.

// CommandWords says in a few words what a shell command does: "Running
// tests", "Pushing", "Running replay.mjs". It names the program when it knows
// no better, and never shows an assignment, a folder or an argument.
func CommandWords(cmd string) string {
	some := ""
	for _, seg := range commandSegments(cmd) {
		words, weight := segmentWords(seg)
		if weight == wordsMain {
			return words
		}
		if weight == wordsSome && some == "" {
			some = words
		}
	}
	if some == "" {
		return "Running a command"
	}
	return some
}

// TaskWords is a background task's name for the owner: its description, or
// what its command does when the CLI had only the command to give.
func TaskWords(k Task) string {
	d := strings.TrimSpace(k.Description)
	if d == "" {
		return "a background task"
	}
	if k.Type == "local_bash" && looksLikeShell(d) {
		return CommandWords(d)
	}
	return d
}

// looksLikeShell tells a command from words about it. Only shell syntax that
// a sentence does not have counts, and a wrong no shows what showed before.
func looksLikeShell(s string) bool {
	if strings.ContainsAny(s, "\n|$`><=\\") || strings.Contains(s, "; ") || strings.Contains(s, "&&") {
		return true
	}
	f := strings.Fields(s)
	if len(f) == 0 {
		return false
	}
	if strings.Contains(f[0], "/") {
		return true
	}
	for _, w := range f[1:] {
		if strings.HasPrefix(w, "--") || len(w) == 2 && w[0] == '-' {
			return true
		}
	}
	return false
}

const (
	wordsNone = iota // plumbing: cd, echo, an assignment
	wordsSome        // says something, unless a later part says more
	wordsMain        // what the command is for: a test run, a push
)

// commandSegments splits a command at ; & | and new lines outside quotes, and
// each part into words with their quotes off. It stops at a here-document:
// what follows is data.
func commandSegments(cmd string) [][]string {
	var segs [][]string
	var seg []string
	var w strings.Builder
	word, quote := false, rune(0)
	endWord := func() {
		if word {
			seg = append(seg, w.String())
		}
		w.Reset()
		word = false
	}
	endSeg := func() {
		endWord()
		if len(seg) > 0 {
			segs = append(segs, seg)
		}
		seg = nil
	}
	rs := []rune(cmd)
	at := func(i int) rune {
		if i < 0 || i >= len(rs) {
			return 0
		}
		return rs[i]
	}
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
			w.WriteRune(c)
		case c == '\'' || c == '"':
			quote, word = c, true
		case c == '\\':
			i++
			if n := at(i); n != 0 && n != '\n' {
				w.WriteRune(n)
				word = true
			}
		case c == '<' && at(i+1) == '<':
			endSeg()
			return segs
		case c == '#' && !word:
			for at(i+1) != 0 && at(i+1) != '\n' {
				i++
			}
		case c == '&' && (at(i-1) == '>' || at(i+1) == '>'): // 2>&1, &>file
			w.WriteRune(c)
			word = true
		case strings.ContainsRune(";&|\n(){}", c):
			endSeg()
		case c == ' ' || c == '\t' || c == '\r':
			endWord()
		default:
			w.WriteRune(c)
			word = true
		}
	}
	endSeg()
	return segs
}

// wrappers run the command that follows them; the value is how many plain
// words of their own come first (timeout 60 go test).
var wrappers = map[string]int{
	"sudo": 0, "env": 0, "nohup": 0, "setsid": 0, "time": 0, "nice": 0, "ionice": 0, "exec": 0, "command": 0,
	"then": 0, "do": 0, "else": 0, "if": 0, "while": 0, "until": 0, "!": 0, "timeout": 1, "npx": 0, "bunx": 0, "uv": 1, "poetry": 1,
}

var plumbing = map[string]bool{
	"cd": true, "echo": true, "printf": true, "export": true, "set": true, "unset": true, "source": true, ".": true, "true": true,
	"false": true, "exit": true, "wait": true, "trap": true, "pushd": true, "popd": true, "local": true, "read": true, "test": true,
	"[": true, "[[": true, "for": true, "done": true, "fi": true, "case": true, "esac": true, "in": true, "mkdir": true, "shift": true,
}

func segmentWords(seg []string) (string, int) {
	i := 0
	for i < len(seg) {
		if isAssignment(seg[i]) || i > 0 && strings.HasPrefix(seg[i], "-") {
			i++
			continue
		}
		skip, wraps := wrappers[seg[i]]
		if !wraps {
			break
		}
		for i++; skip > 0 && i < len(seg); i++ {
			if !strings.HasPrefix(seg[i], "-") {
				skip--
			}
		}
	}
	if i >= len(seg) {
		return "", wordsNone
	}
	prog, args := path.Base(seg[i]), seg[i+1:]
	if plumbing[prog] {
		return "", wordsNone
	}
	if prog == "nix" {
		// nix develop --command make test runs make test.
		for j, a := range args {
			if (a == "--command" || a == "-c") && j+1 < len(args) {
				return segmentWords(args[j+1:])
			}
		}
	}
	return programWords(prog, args)
}

func isAssignment(s string) bool {
	name, _, ok := strings.Cut(s, "=")
	if !ok || name == "" {
		return false
	}
	for i, c := range name {
		letter := c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// plainArg is the n-th argument that is not a flag, or "".
func plainArg(args []string, n int) string {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		if n == 0 {
			return a
		}
		n--
	}
	return ""
}

// targetWords reads what a build tool's target is about from its name.
func targetWords(name string) string {
	switch n := strings.ToLower(name); {
	case strings.Contains(n, "test"), strings.Contains(n, "e2e"):
		return "Running tests"
	case strings.Contains(n, "lint"), strings.Contains(n, "typecheck"), strings.Contains(n, "vet"), n == "check", n == "clippy":
		return "Checking the code"
	case strings.Contains(n, "format"), n == "fmt":
		return "Formatting the code"
	case strings.Contains(n, "build"), n == "compile":
		return "Building"
	case n == "install", n == "ci", n == "add":
		return "Installing packages"
	}
	return ""
}

// gitVerb is git's subcommand, past the options that come before it.
func gitVerb(args []string) string {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-C" || args[i] == "-c":
			i++
		case !strings.HasPrefix(args[i], "-"):
			return args[i]
		}
	}
	return ""
}

func programWords(prog string, args []string) (string, int) {
	first := plainArg(args, 0)
	switch prog {
	case "go", "cargo", "make", "just", "gradle", "gradlew", "mvn", "dotnet", "npm", "yarn", "pnpm", "bun", "deno", "nix", "turbo", "nx":
		name := first
		if name == "run" && prog != "go" && prog != "cargo" && prog != "dotnet" {
			name = plainArg(args, 1)
		}
		if w := targetWords(name); w != "" {
			return w, wordsMain
		}
		if prog == "make" && name == "" {
			return "Building", wordsMain
		}
		return "Running " + prog, wordsSome
	case "pytest", "vitest", "jest", "playwright", "cypress", "phpunit", "rspec":
		return "Running tests", wordsMain
	case "tsc", "eslint", "golangci-lint", "shellcheck", "mypy", "ruff", "actionlint":
		return "Checking the code", wordsMain
	case "gofmt", "prettier":
		return "Formatting the code", wordsSome
	case "nix-build", "nixos-rebuild":
		return "Building", wordsMain
	case "git":
		switch gitVerb(args) {
		case "commit":
			return "Committing", wordsMain
		case "push":
			return "Pushing", wordsMain
		case "rebase", "merge", "cherry-pick":
			return "Merging branches", wordsMain
		case "fetch", "pull", "clone":
			return "Fetching from git", wordsSome
		case "add", "rm", "mv", "checkout", "switch", "restore", "reset", "worktree", "branch":
			return "Working in git", wordsSome
		}
		return "Reading git history", wordsSome
	case "gh":
		return "Working with GitHub", wordsSome
	case "grep", "rg", "ugrep", "find", "fd", "ls", "tree", "which", "locate":
		return "Searching files", wordsSome
	case "cat", "head", "tail", "sed", "awk", "less", "wc", "jq", "diff", "stat", "file", "sort", "uniq", "cut":
		return "Reading files", wordsSome
	case "cp", "mv", "rm", "touch", "chmod", "ln", "tar", "unzip", "zip", "rsync":
		return "Working with files", wordsSome
	case "curl", "wget":
		return "Fetching a page", wordsSome
	case "sleep":
		return "Waiting", wordsSome
	case "ps", "pgrep", "top", "free", "df", "du", "systemctl", "journalctl", "ss", "lsof":
		return "Checking the host", wordsSome
	case "kill", "pkill":
		return "Stopping a program", wordsSome
	case "python", "python3", "node", "bash", "sh", "zsh", "ruby", "perl", "tsx":
		if f := path.Base(first); strings.Contains(f, ".") && f != "." && plainName(f) {
			return "Running " + f, wordsSome
		}
		return "Running a script", wordsSome
	}
	if !plainName(prog) {
		return "Running a command", wordsSome
	}
	return "Running " + prog, wordsSome
}

// plainName is a program or a script name a person can read.
func plainName(s string) bool {
	if s == "" || len(s) > 40 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("._-+", c) && (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}
