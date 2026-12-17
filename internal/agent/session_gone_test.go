package agent

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"testing"
)

// V0.session-gone (1): only a failure for want of resources waits for the machine.
func TestResourceErr(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{fmt.Errorf("initialize: %w (signal: killed)", context.DeadlineExceeded), true},
		{errors.New("initialize: process exited before initialize was answered (signal: killed)"), true},
		{fmt.Errorf("fork/exec claude: %w", syscall.EAGAIN), true},
		{fmt.Errorf("fork/exec claude: %w", syscall.ENOMEM), true},
		{errors.New("initialize: process exited before initialize was answered (exit status 1: No conversation found with session ID: x)"), false},
		{errors.New("Claude needs a key: add it in Settings → Providers"), false},
		{&exec.Error{Name: "claude", Err: exec.ErrNotFound}, false},
		{fmt.Errorf("fork/exec /x/missing: %w", syscall.ENOENT), false},
		{nil, false},
	} {
		if got := resourceErr(c.err); got != c.want {
			t.Errorf("resourceErr(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}
