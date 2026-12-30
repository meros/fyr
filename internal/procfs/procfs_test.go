package procfs

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// line is a stat line with all 52 fields of a current kernel.
func line(pid, comm, state, ppid, utime, stime, start string) string {
	f := []string{pid, "(" + comm + ")", state, ppid, "1", "1", "0", "-1", "0", "0", "0", "0", "0", utime, stime,
		"0", "0", "20", "0", "1", "0", start}
	for len(f) < 52 {
		f = append(f, "0")
	}
	s := ""
	for i, x := range f {
		if i > 0 {
			s += " "
		}
		s += x
	}
	return s + "\n"
}

func TestStatParsesTheFieldsAfterTheLastParenthesis(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "7", "stat"), line("7", "a) (b c", "S", "3", "40", "2", "900"))
	st, ok := ReadStat(root, 7)
	want := Stat{PID: 7, Comm: "a) (b c", State: 'S', PPID: 3, Ticks: 42, Start: 900}
	if !ok || st != want {
		t.Fatalf("ReadStat = %+v %v, want %+v", st, ok, want)
	}
	if st.Zombie() {
		t.Fatal("S is not a zombie")
	}
}

func TestStatTooShortOrMissingIsGone(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "7", "stat"), "7 (x) S 1 0 0")
	for _, pid := range []int{7, 8} {
		if _, ok := ReadStat(root, pid); ok {
			t.Fatalf("pid %d: a short or missing stat reads as a process", pid)
		}
		if !Zombie(root, pid) {
			t.Fatalf("pid %d: an unreadable stat counts as gone (Zombie)", pid)
		}
	}
	for _, s := range []string{"", "7 x S 1", "7 (x S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20"} {
		if _, ok := ParseStat(7, s); ok {
			t.Fatalf("ParseStat(%q) ok", s)
		}
	}
}

func TestZombieHasNoArgvEvenWithAComm(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "9", "stat"), line("9", "sleep", "Z", "1", "0", "0", "5"))
	write(t, filepath.Join(root, "9", "cmdline"), "")
	write(t, filepath.Join(root, "9", "comm"), "sleep\n")
	if !Zombie(root, 9) {
		t.Fatal("state Z is a zombie")
	}
	if a := Argv(root, 9); a != nil {
		t.Fatalf("Argv of a zombie = %q, want nil", a)
	}
}

func TestArgvSplitsAtNULDropsEmptyAndFallsBackToComm(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "1", "cmdline"), "bash\x00-c\x00\x00echo  hi \x00")
	write(t, filepath.Join(root, "2", "stat"), line("2", "kthreadd", "S", "0", "0", "0", "1"))
	write(t, filepath.Join(root, "2", "cmdline"), "")
	write(t, filepath.Join(root, "2", "comm"), "kthreadd\n")
	if a := Argv(root, 1); !reflect.DeepEqual(a, []string{"bash", "-c", "echo  hi "}) {
		t.Fatalf("Argv = %q", a)
	}
	if c := Cmdline(root, 1); c != "bash -c echo  hi " {
		t.Fatalf("Cmdline = %q: arguments keep their own spaces, joined by one", c)
	}
	if a := Argv(root, 2); !reflect.DeepEqual(a, []string{"kthreadd"}) {
		t.Fatalf("a kernel thread's Argv = %q, want its comm", a)
	}
	if _, full := ReadArgv(root, 1); !full {
		t.Fatal("a real command line reads as unknown")
	}
	if _, full := ReadArgv(root, 2); full {
		t.Fatal("a comm in place of the command line reads as the real one")
	}
	if a, c := Argv(root, 3), Cmdline(root, 3); a != nil || c != "" {
		t.Fatalf("a gone process: %q %q", a, c)
	}
}

func TestPIDsAreTheAllDigitNamesAboveZero(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"1", "42", "self", "+5", "-1", "0", "007x", "net"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ps, err := PIDs(root)
	slices.Sort(ps)
	if err != nil || !reflect.DeepEqual(ps, []int{1, 42}) {
		t.Fatalf("PIDs = %v %v", ps, err)
	}
	var seen []int
	if err := EachPID(root, func(p int) { seen = append(seen, p) }); err != nil || len(seen) != 2 {
		t.Fatalf("EachPID = %v %v", seen, err)
	}
	if err := EachPID(filepath.Join(root, "none"), func(int) { t.Fatal("called") }); err == nil {
		t.Fatal("an unreadable root is an error")
	}
}

func TestRootDefaultsToProc(t *testing.T) {
	if Root("") != "/proc" || Path("", 7, "cwd") != "/proc/7/cwd" || Path("/x", 7, "stat") != "/x/7/stat" {
		t.Fatal("Root/Path")
	}
}
