package cgroup

import (
	"path/filepath"
	"testing"
)

func TestDesktopIOReadsTheOwnersApps(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	fs := DesktopIO(root, 1000)
	if want := filepath.Join(root, "user.slice/user-1000.slice/user@1000.service/app.slice/io.pressure"); fs[0] != want {
		t.Fatalf("first %s, want %s", fs[0], want)
	}
	if want := filepath.Join(root, "user.slice/io.pressure"); fs[1] != want {
		t.Fatalf("then %s, want %s", fs[1], want)
	}
}
