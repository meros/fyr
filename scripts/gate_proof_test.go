package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/meros/fyr/internal/testkit/fakebin"
)

// V0.fast-to-installed: main skips its gate only for a tree that a green
// pr.yml run on a branch of this repository tested. gh is a fake that answers
// from files, through the real jq.
func TestGateProof(t *testing.T) {
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	script, err := filepath.Abs("gate-proof.sh")
	if err != nil {
		t.Fatal(err)
	}
	const ours = `{"artifacts":[{"expired":false,"workflow_run":{"id":7,"repository_id":1,"head_repository_id":1}}]}`
	const green = `{"path":".github/workflows/pr.yml","event":"pull_request","conclusion":"success"}`
	for _, c := range []struct {
		name, artifacts, run string
		want                 bool
	}{
		{"a green gate of this repository", ours, green, true},
		{"no artifact", `{"artifacts":[]}`, green, false},
		{"an expired artifact", `{"artifacts":[{"expired":true,"workflow_run":{"id":7,"repository_id":1,"head_repository_id":1}}]}`, green, false},
		{"a fork's artifact", `{"artifacts":[{"expired":false,"workflow_run":{"id":7,"repository_id":1,"head_repository_id":2}}]}`, green, false},
		{"a red run", ours, `{"path":".github/workflows/pr.yml","event":"pull_request","conclusion":"failure"}`, false},
		{"a run that still goes", ours, `{"path":".github/workflows/pr.yml","event":"pull_request","conclusion":null}`, false},
		{"another workflow", ours, `{"path":".github/workflows/x.yml","event":"pull_request","conclusion":"success"}`, false},
		{"another event", ours, `{"path":".github/workflows/pr.yml","event":"push","conclusion":"success"}`, false},
		{"GitHub does not answer", "", green, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if c.artifacts != "" {
				write(t, filepath.Join(dir, "artifacts"), c.artifacts)
			}
			write(t, filepath.Join(dir, "run"), c.run)
			bin := filepath.Join(dir, "bin")
			if err := os.Mkdir(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			fakebin.Write(t, filepath.Join(bin, "gh"), `#!/bin/sh
case "$2" in
"repos/o/r/actions/artifacts?name=gate-abc&per_page=20") exec jq -r "$4" "$FAKE/artifacts" ;;
repos/o/r/actions/runs/7) exec jq -r "$4" "$FAKE/run" ;;
esac
exit 1
`)
			cmd := exec.Command("bash", script, "abc")
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "FAKE="+dir, "GITHUB_REPOSITORY=o/r")
			out, err := cmd.CombinedOutput()
			if (err == nil) != c.want {
				t.Fatalf("proof %v, want %v\n%s", err == nil, c.want, out)
			}
		})
	}
}
