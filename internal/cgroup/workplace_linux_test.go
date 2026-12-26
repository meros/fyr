package cgroup

import (
	"os"
	"strconv"
	"testing"

	"github.com/meros/fyr/internal/proc"
)

// In the unit layout it is the self-deploy's group, still open after the
// call that placed the command.
func TestWorkPlaceInTheUnitLayoutIsNoThreadsGroup(t *testing.T) {
	t.Parallel()
	o, l := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	if tr == nil || tr.Layout() != LayoutUnit {
		t.Fatalf("layout %v: %v", tr, l.lines)
	}
	cmd := proc.Command(tr.WorkPlace()(t.Context()), "true")
	if a := cmd.SysProcAttr; !a.UseCgroupFD {
		t.Fatalf("not placed: %+v", a)
	}
	got, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(cmd.SysProcAttr.CgroupFD))
	if err != nil || got != tr.Deploy() {
		t.Fatalf("placed in %q %v, want %q", got, err, tr.Deploy())
	}
}
