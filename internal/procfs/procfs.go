// Package procfs reads Linux /proc: one process's stat line and command line,
// and the pids present. Every reader in Fyr that decides
// what is frozen, moved or killed goes through it, so they agree on the edge
// cases:
//
//   - a pid is a directory whose name is only decimal digits and is > 0;
//   - a stat line whose fields after the comm are fewer than a real kernel
//     writes (20 up to starttime) is unreadable, as a process that is gone;
//   - the command line is split at NUL and empty arguments are dropped, so no
//     trailing or doubled space comes out of it;
//   - a process with an empty command line has its comm as its only argument
//     (a kernel thread, or one caught in exec), except a zombie, which has
//     none: a zombie runs nothing;
//   - kernel threads are listed and read like any process; callers that only
//     want user processes filter by ancestry or cgroup.
//
// Each function takes the root of the proc file system; "" is /proc, so a
// test points it at a fake tree.
package procfs

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Default is the real proc file system.
const Default = "/proc"

// Root is root, or Default when it is "".
func Root(root string) string {
	if root == "" {
		return Default
	}
	return root
}

// Path is the file name of pid under root, such as Path("", 7, "cwd").
func Path(root string, pid int, name string) string {
	return filepath.Join(Root(root), strconv.Itoa(pid), name)
}

// Stat is what /proc/<pid>/stat gives that Fyr uses.
type Stat struct {
	PID   int
	Comm  string // the name between the parentheses
	State byte   // R, S, D, Z, T, ...
	PPID  int
	Ticks uint64 // utime + stime, in USER_HZ ticks
	Start uint64 // starttime, ticks after boot
}

// Zombie reports a process that has exited and waits for its parent.
func (s Stat) Zombie() bool { return s.State == 'Z' }

// ReadStat reads pid's stat line; false when the process is gone or the line
// cannot be parsed.
func ReadStat(root string, pid int) (Stat, bool) {
	b, err := os.ReadFile(Path(root, pid, "stat"))
	if err != nil {
		return Stat{}, false
	}
	return ParseStat(pid, string(b))
}

// ParseStat parses one stat line. The comm may hold spaces and parentheses,
// so it runs from the first '(' to the last ')'.
func ParseStat(pid int, s string) (Stat, bool) {
	open := strings.IndexByte(s, '(')
	end := strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return Stat{}, false
	}
	f := strings.Fields(s[end+1:])
	// f[0] is field 3 (state): ppid is f[1], utime and stime f[11] and f[12],
	// starttime f[19].
	if len(f) < 20 || len(f[0]) != 1 {
		return Stat{}, false
	}
	n := func(i int) uint64 { v, _ := strconv.ParseUint(f[i], 10, 64); return v }
	ppid, err := strconv.Atoi(f[1])
	if err != nil {
		return Stat{}, false
	}
	return Stat{PID: pid, Comm: s[open+1 : end], State: f[0][0], PPID: ppid, Ticks: n(11) + n(12), Start: n(19)}, true
}

// Zombie reports pid as a zombie, or as gone when its stat cannot be read.
func Zombie(root string, pid int) bool {
	st, ok := ReadStat(root, pid)
	return !ok || st.Zombie()
}

// Argv is pid's command line, its arguments split at NUL with empty ones
// dropped. An empty command line gives the comm, or nil for a zombie or a
// process that is gone.
func Argv(root string, pid int) []string {
	a, _ := ReadArgv(root, pid)
	return a
}

// ReadArgv is Argv, and whether it is the real command line. false is the comm
// (or nothing) in its place: a process caught in exec has its new comm before
// its new command line, so its arguments are not known yet.
func ReadArgv(root string, pid int) ([]string, bool) {
	b, _ := os.ReadFile(Path(root, pid, "cmdline"))
	if a := strings.FieldsFunc(string(b), func(r rune) bool { return r == 0 }); len(a) > 0 {
		return a, true
	}
	if st, ok := ReadStat(root, pid); ok && st.Zombie() {
		return nil, false
	}
	c, _ := os.ReadFile(Path(root, pid, "comm"))
	if s := strings.TrimSpace(string(c)); s != "" {
		return []string{s}, false
	}
	return nil, false
}

// Cmdline is Argv joined with single spaces; "" when it has none.
func Cmdline(root string, pid int) string {
	return strings.Join(Argv(root, pid), " ")
}

// PIDs are the pids under root in directory order. The error is the one
// reading root, so a caller can tell an unreadable /proc (another OS, no
// mount) from an empty one.
func PIDs(root string) ([]int, error) {
	es, err := os.ReadDir(Root(root))
	if err != nil {
		return nil, err
	}
	out := make([]int, 0, len(es))
	for _, e := range es {
		if pid, ok := pidName(e.Name()); ok {
			out = append(out, pid)
		}
	}
	return out, nil
}

// EachPID calls fn for each pid under root; see PIDs.
func EachPID(root string, fn func(pid int)) error {
	ps, err := PIDs(root)
	for _, p := range ps {
		fn(p)
	}
	return err
}

func pidName(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n > 0
}
