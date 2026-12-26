package engine

// a Run card, playbook probe,
// or agent process runs in its folder's environment when the folder or a
// folder above it has an.envrc that direnv allows, so what the workspace's.envrc and shell.nix give (gcloud on PATH, CLOUDSDK_CONFIG, git identity)
// is there. Without direnv, an.envrc, or the owner's allow, commands run as
// before. A root run keeps its own PATH (rootArgv).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/launchenv"
	"github.com/meros/fyr/internal/proc"
)

// direnvPaths are where direnv lives when fyrd's PATH does not have it (a
// service's PATH is short): NixOS's per-user and system profiles, Nix's
// profile, Homebrew.
func direnvPaths(home, user string) []string {
	return []string{
		filepath.Join("/etc/profiles/per-user", user, "bin/direnv"),
		filepath.Join(home, ".nix-profile/bin/direnv"),
		"/run/current-system/sw/bin/direnv",
		"/nix/var/nix/profiles/default/bin/direnv",
		"/opt/homebrew/bin/direnv",
		"/usr/local/bin/direnv",
	}
}

// findDirenv is the direnv to run, or "".
func findDirenv() string {
	if p, err := exec.LookPath("direnv"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	user := os.Getenv("USER")
	if user == "" {
		user = os.Getenv("LOGNAME")
	}
	for _, p := range direnvPaths(home, user) {
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// hasEnvrc reports an .envrc in dir or a folder above it.
func hasEnvrc(dir string) bool {
	for d := filepath.Clean(dir); ; {
		if _, err := os.Stat(filepath.Join(d, ".envrc")); err == nil {
			return true
		}
		up := filepath.Dir(d)
		if up == d {
			return false
		}
		d = up
	}
}

// direnvStatus is what `direnv status --json` says of the folder's .envrc.
type direnvStatus struct {
	State struct {
		FoundRC *struct {
			Allowed int    `json:"allowed"` // 0: allowed, 1: not allowed, 2: denied
			Path    string `json:"path"`
		} `json:"foundRC"`
	} `json:"state"`
}

// allowedRC reports that status names an .envrc the owner allowed.
func allowedRC(status []byte) bool {
	var s direnvStatus
	if json.Unmarshal(status, &s) != nil {
		return false
	}
	return s.State.FoundRC != nil && s.State.FoundRC.Path != "" && s.State.FoundRC.Allowed == 0
}

// folderArgv wraps argv in `direnv exec dir` when dir has an allowed .envrc.
// status reads `direnv status --json` in dir.
func folderArgv(dir string, argv []string, direnv string, status func(direnv, dir string) ([]byte, error)) []string {
	if dir == "" || direnv == "" || !hasEnvrc(dir) {
		return argv
	}
	out, err := status(direnv, dir)
	if err != nil || !allowedRC(out) {
		return argv
	}
	return append([]string{direnv, "exec", dir}, argv...)
}

// FolderArgv is folderArgv with this host's direnv: what fyrd gives the
// engine as FolderEnv.
func FolderArgv(dir string, argv []string) []string {
	return folderArgv(dir, argv, findDirenv(), direnvStatusJSON)
}

// direnvStateVars are direnv's own bookkeeping variables. Stripping them when
// evaluating `direnv export json` keeps any direnv state inherited by fyrd
// from interfering with dir's .envrc.
var direnvStateVars = []string{"DIRENV_DIR", "DIRENV_FILE", "DIRENV_WATCHES", "DIRENV_DIFF"}

func direnvStatusJSON(direnv, dir string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, direnv, "status", "--json")
	cmd.Dir = dir
	return cmd.Output()
}

// direnvExportJSON runs the folder's .envrc, which may start anything (a dev
// shell's hook that starts a compile server), so ctx says where it runs.
func direnvExportJSON(ctx context.Context, direnv, dir string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := proc.Command(ctx, direnv, "export", "json")
	cmd.Dir = dir
	cmd.Env = launchenv.Without(os.Environ(), slices.Concat(launchenv.Names, direnvStateVars))
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // direnv ended well; a daemon its hook left holds the pipe
	}
	if err != nil {
		log.Printf("folderenv: direnv export json in %s: %v", dir, err)
		return nil, err
	}
	return out, nil
}

// parseDirenvJSON decodes the JSON map of `direnv export json` into sorted
// KEY=VALUE entries to set and sorted variable names to unset (null values).
func parseDirenvJSON(raw []byte) (set, unset []string) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, nil
	}
	var m map[string]*string
	if json.Unmarshal(raw, &m) != nil {
		return nil, nil
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if k == "" || strings.ContainsRune(k, '=') {
			continue
		}
		if v := m[k]; v == nil {
			unset = append(unset, k)
		} else {
			set = append(set, k+"="+*v)
		}
	}
	return set, unset
}

// folderVars reads the environment exported by an allowed .envrc in or above dir.
func folderVars(dir, direnv string, status, export func(direnv, dir string) ([]byte, error)) (set, unset []string) {
	if dir == "" || direnv == "" || !hasEnvrc(dir) {
		return nil, nil
	}
	out, err := status(direnv, dir)
	if err != nil || !allowedRC(out) {
		return nil, nil
	}
	raw, err := export(direnv, dir)
	if err != nil {
		return nil, nil
	}
	return parseDirenvJSON(raw)
}

// FolderVars reads the variables an allowed.envrc in or above dir sets and
// unsets: what fyrd gives agent.Config.FolderEnv. The .envrc runs where ctx
// says (WorkPlace).
func FolderVars(ctx context.Context, dir string) (set, unset []string) {
	return folderVars(dir, findDirenv(), direnvStatusJSON, func(direnv, dir string) ([]byte, error) {
		return direnvExportJSON(ctx, direnv, dir)
	})
}
