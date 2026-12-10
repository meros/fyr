// V0.run-folder-env (#355): a Run card runs through the folder's direnv when its .envrc is allowed.
package engine

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFolderArgvWrapsOnlyAnAllowedEnvrc(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := filepath.Join(root, "repo", "sub")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	argv := []string{"sh", "-c", "gcloud info"}
	allowed := func(string, string) ([]byte, error) {
		return []byte(`{"state":{"foundRC":{"allowed":0,"path":"/x/.envrc"}}}`), nil
	}
	// No .envrc: as before, and direnv is not asked.
	asked := false
	if got := folderArgv(dir, argv, "/bin/direnv", func(string, string) ([]byte, error) { asked = true; return nil, nil }); !slices.Equal(got, argv) || asked {
		t.Fatalf("no envrc: %v asked=%v", got, asked)
	}
	if err := os.WriteFile(filepath.Join(root, "repo", ".envrc"), []byte("export A=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// An .envrc above the folder, allowed: through direnv exec in the folder.
	want := append([]string{"/bin/direnv", "exec", dir}, argv...)
	if got := folderArgv(dir, argv, "/bin/direnv", allowed); !slices.Equal(got, want) {
		t.Fatalf("allowed: %v", got)
	}
	// Not allowed, denied, unreadable, a failed status or no direnv: as before.
	for _, st := range []string{`{"state":{"foundRC":{"allowed":1,"path":"/x/.envrc"}}}`, `{"state":{"foundRC":{"allowed":2,"path":"/x/.envrc"}}}`, `{"state":{"foundRC":null}}`, `junk`} {
		if got := folderArgv(dir, argv, "/bin/direnv", func(string, string) ([]byte, error) { return []byte(st), nil }); !slices.Equal(got, argv) {
			t.Fatalf("%s: %v", st, got)
		}
	}
	if got := folderArgv(dir, argv, "/bin/direnv", func(string, string) ([]byte, error) { return nil, errors.New("x") }); !slices.Equal(got, argv) {
		t.Fatalf("status failed: %v", got)
	}
	if got := folderArgv(dir, argv, "", allowed); !slices.Equal(got, argv) {
		t.Fatalf("no direnv: %v", got)
	}
}

// With a real direnv: a variable the .envrc exports reaches the script once the folder is allowed.
func TestFolderArgvRealDirenv(t *testing.T) {
	direnv, err := exec.LookPath("direnv")
	if err != nil {
		t.Skip("no direnv")
	}
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data")) // direnv's allow list, kept out of the owner's
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("DIRENV_DIR", "")
	work := filepath.Join(dir, "w")
	os.MkdirAll(work, 0o755)
	os.WriteFile(filepath.Join(work, ".envrc"), []byte("export FYR_FOLDER_ENV=yes\n"), 0o644)
	run := func() string {
		argv := FolderArgv(work, []string{"sh", "-c", "echo v=$FYR_FOLDER_ENV"})
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = work
		out, _ := cmd.Output()
		return strings.TrimSpace(string(out))
	}
	if got := run(); got != "v=" {
		t.Fatalf("not allowed yet: %q", got)
	}
	allow := exec.Command(direnv, "allow", work)
	allow.Dir = work
	if out, err := allow.CombinedOutput(); err != nil {
		t.Fatalf("allow: %v %s", err, out)
	}
	if got := run(); !strings.HasSuffix(got, "v=yes") {
		t.Fatalf("allowed: %q", got)
	}
}

// V0.agent-folder-env: FolderVars exports only an allowed .envrc and returns
// both sets and unsets cleanly, falling back to nil on any refusal or error.
func TestFolderVarsExportsOnlyAnAllowedEnvrc(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := filepath.Join(root, "repo", "sub")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	allowed := func(string, string) ([]byte, error) {
		return []byte(`{"state":{"foundRC":{"allowed":0,"path":"/x/.envrc"}}}`), nil
	}
	exported := func(string, string) ([]byte, error) {
		return []byte(`{"CLOUDSDK_CONFIG":"/acme/.gcloud","GIT_AUTHOR_EMAIL":"dev@example.com","OLD_VAR":null}`), nil
	}

	// No .envrc: neither status nor export is called.
	called := false
	if set, unset := folderVars(dir, "/bin/direnv",
		func(string, string) ([]byte, error) { called = true; return nil, nil },
		func(string, string) ([]byte, error) { called = true; return nil, nil },
	); len(set) != 0 || len(unset) != 0 || called {
		t.Fatalf("no envrc: set=%v unset=%v called=%v", set, unset, called)
	}

	if err := os.WriteFile(filepath.Join(root, "repo", ".envrc"), []byte("export A=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Allowed .envrc above dir: sorted sets and unsets.
	set, unset := folderVars(dir, "/bin/direnv", allowed, exported)
	wantSet := []string{"CLOUDSDK_CONFIG=/acme/.gcloud", "GIT_AUTHOR_EMAIL=dev@example.com"}
	wantUnset := []string{"OLD_VAR"}
	if !slices.Equal(set, wantSet) || !slices.Equal(unset, wantUnset) {
		t.Fatalf("allowed: set=%v unset=%v", set, unset)
	}

	// Empty export output (no diff): nil, nil.
	if set, unset := folderVars(dir, "/bin/direnv", allowed, func(string, string) ([]byte, error) { return []byte("  \n"), nil }); len(set) != 0 || len(unset) != 0 {
		t.Fatalf("empty export: set=%v unset=%v", set, unset)
	}

	// Not allowed, denied, unreadable, failed status, failed export, invalid JSON, or no direnv: nil, nil.
	for _, st := range []string{`{"state":{"foundRC":{"allowed":1,"path":"/x/.envrc"}}}`, `{"state":{"foundRC":{"allowed":2,"path":"/x/.envrc"}}}`, `{"state":{"foundRC":null}}`, `junk`} {
		exportCalled := false
		set, unset := folderVars(dir, "/bin/direnv",
			func(string, string) ([]byte, error) { return []byte(st), nil },
			func(string, string) ([]byte, error) { exportCalled = true; return nil, nil },
		)
		if len(set) != 0 || len(unset) != 0 || exportCalled {
			t.Fatalf("%s: set=%v unset=%v exportCalled=%v", st, set, unset, exportCalled)
		}
	}
	if set, unset := folderVars(dir, "/bin/direnv", func(string, string) ([]byte, error) { return nil, errors.New("status fail") }, exported); len(set) != 0 || len(unset) != 0 {
		t.Fatalf("status failed: %v %v", set, unset)
	}
	if set, unset := folderVars(dir, "/bin/direnv", allowed, func(string, string) ([]byte, error) { return nil, errors.New("export fail") }); len(set) != 0 || len(unset) != 0 {
		t.Fatalf("export failed: %v %v", set, unset)
	}
	if set, unset := folderVars(dir, "/bin/direnv", allowed, func(string, string) ([]byte, error) { return []byte("not-json"), nil }); len(set) != 0 || len(unset) != 0 {
		t.Fatalf("bad json: %v %v", set, unset)
	}
	if set, unset := folderVars(dir, "", allowed, exported); len(set) != 0 || len(unset) != 0 {
		t.Fatalf("no direnv: %v %v", set, unset)
	}
}

// V0.agent-folder-env: with a real direnv, FolderVars reads exports and unsets
// from an allowed ancestor .envrc (including from a nested worktree) even if
// fyrd itself inherited stale DIRENV_* state from another folder.
func TestFolderVarsRealDirenv(t *testing.T) {
	direnv, err := exec.LookPath("direnv")
	if err != nil {
		t.Skip("no direnv")
	}
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("DIRENV_DIR", "-/some/other/dir")
	t.Setenv("DIRENV_FILE", "/some/other/dir/.envrc")
	t.Setenv("FYR_TO_UNSET", "from-host")

	root := filepath.Join(dir, "acme")
	work := filepath.Join(root, "repo", ".claude", "worktrees", "wt1")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	envrc := "export GIT_AUTHOR_EMAIL=dev@example.com\nexport CLOUDSDK_CONFIG=\"$PWD/.gcloud\"\nunset FYR_TO_UNSET\nPATH_add /tmp/acme-bin\n"
	if err := os.WriteFile(filepath.Join(root, ".envrc"), []byte(envrc), 0o644); err != nil {
		t.Fatal(err)
	}

	if set, unset := FolderVars(work); len(set) != 0 || len(unset) != 0 {
		t.Fatalf("before allow: set=%v unset=%v", set, unset)
	}

	allow := exec.Command(direnv, "allow", root)
	allow.Dir = root
	if out, err := allow.CombinedOutput(); err != nil {
		t.Fatalf("allow: %v %s", err, out)
	}

	set, unset := FolderVars(work)
	envMap := map[string]string{}
	for _, kv := range set {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	if envMap["GIT_AUTHOR_EMAIL"] != "dev@example.com" {
		t.Fatalf("GIT_AUTHOR_EMAIL = %q (set=%v)", envMap["GIT_AUTHOR_EMAIL"], set)
	}
	if envMap["CLOUDSDK_CONFIG"] != filepath.Join(root, ".gcloud") {
		t.Fatalf("CLOUDSDK_CONFIG = %q, want %q", envMap["CLOUDSDK_CONFIG"], filepath.Join(root, ".gcloud"))
	}
	if !strings.HasPrefix(envMap["PATH"], "/tmp/acme-bin:") {
		t.Fatalf("PATH = %q, want /tmp/acme-bin prefix", envMap["PATH"])
	}
	if !slices.Contains(unset, "FYR_TO_UNSET") {
		t.Fatalf("unset = %v, want FYR_TO_UNSET", unset)
	}
}
