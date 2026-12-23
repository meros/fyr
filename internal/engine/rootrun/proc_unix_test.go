//go:build unix

package rootrun

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// V0.procfs-reader: the owner's process names come from the shared /proc
// reader: the program's base name, empty arguments dropped, zombies left out.
func TestProcessNamesFromAFakeProc(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	put := func(pid, name, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, pid), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, pid, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stat := func(pid, state string) string {
		return pid + " (x) " + state + " 1" + strings.Repeat(" 0", 18) + "\n"
	}
	put("10", "cmdline", "/usr/libexec/polkit-agent\x00--x\x00\x00")
	put("10", "stat", stat("10", "S"))
	put("11", "cmdline", "")
	put("11", "comm", "sh\n")
	put("11", "stat", stat("11", "Z"))
	put("self", "cmdline", "nope\x00")
	got := processNames(root, os.Getuid())
	if want := []string{"polkit-agent --x"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("processNames = %q, want %q", got, want)
	}
	if got := processNames(root, os.Getuid()+1); got != nil {
		t.Fatalf("another uid's processes: %q", got)
	}
}
