// an agent process starts with its folder's allowed direnv
// environment, with launcher and provider credential vars stripped so Fyr's
// profile configuration still wins.
package agent

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/agycli"
	"github.com/meros/fyr/internal/cli/claudecli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/launchenv"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/testkit/fakebin"
)

type captureAdapter struct {
	cli.Adapter
	got cli.Launch
}

func (a *captureAdapter) Start(l cli.Launch, _ cli.Handlers) (cli.Session, error) {
	a.got = l
	return &noopSession{events: make(chan cli.Batch), done: make(chan struct{})}, nil
}

type noopSession struct {
	events chan cli.Batch
	done   chan struct{}
}

func (s *noopSession) Events() <-chan cli.Batch { return s.events }
func (s *noopSession) Done() <-chan struct{}    { return s.done }
func (s *noopSession) Err() error               { return nil }
func (s *noopSession) Initialize(context.Context, cli.Checkpoints) (cli.Msg, error) {
	return cli.Msg{}, nil
}
func (s *noopSession) SendUser([]cli.Msg, string) error                    { return nil }
func (s *noopSession) Interrupt(context.Context) error                     { return nil }
func (s *noopSession) SetModel(context.Context, string) error              { return nil }
func (s *noopSession) CancelMessage(context.Context, string) (bool, error) { return false, nil }
func (s *noopSession) Close() error                                        { return nil }
func (s *noopSession) Kill()                                               {}

func TestAgentFolderEnvPrecedenceAndIsolation(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	ad := &captureAdapter{Adapter: claudecli.Adapter{}}
	var gotDir string
	m := New(fakeHost{th: core.Thread{ID: "t1", Profile: "claude", Cwd: cwd}}, Config{
		Prompt:   "-",
		Adapters: map[string]cli.Adapter{"claude": ad},
		Profile: func(string) provider.Profile {
			return provider.Profile{
				ID:  "claude",
				CLI: "claude",
				Env: []string{"SHARED=from-profile", "PROFILE_ONLY=1"},
			}
		},
		FolderEnv: func(dir string) ([]string, []string) {
			gotDir = dir
			return []string{
				"GIT_AUTHOR_EMAIL=dev@example.com",
				"CLOUDSDK_CONFIG=/acme/.gcloud",
				"SHARED=from-folder",
				"JOB_VAR=from-folder",
				"CLAUDE_CONFIG_DIR=/acme/.claude-home",
				"ANTHROPIC_API_KEY=from-envrc",
				launchenv.Runner + "=/evil.sock",
				launchenv.Launcher + "=1",
			}, []string{"AMBIENT_DROP"}
		},
		JobEnv: func() []string {
			return []string{"JOB_VAR=from-job", "SHARED=from-job"}
		},
	})

	sess, err := m.start(context.Background(), "t1", nil)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer sess.c.Kill()

	if gotDir != cwd {
		t.Fatalf("FolderEnv dir = %q, want %q", gotDir, cwd)
	}
	if !slices.Equal(ad.got.Unset, []string{"AMBIENT_DROP"}) {
		t.Fatalf("Unset = %v", ad.got.Unset)
	}
	// Launcher and credential vars from .envrc must never enter Launch.Env.
	for _, forbidden := range []string{"CLAUDE_CONFIG_DIR", "ANTHROPIC_API_KEY", launchenv.Runner, launchenv.Launcher} {
		for _, kv := range ad.got.Env {
			if k, _, _ := strings.Cut(kv, "="); k == forbidden {
				t.Fatalf("forbidden var %s leaked into Launch.Env: %v", forbidden, ad.got.Env)
			}
		}
	}
	// Precedence: folder < job < profile (last entry wins in execve).
	last := map[string]string{}
	for _, kv := range ad.got.Env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			last[k] = v
		}
	}
	if last["GIT_AUTHOR_EMAIL"] != "dev@example.com" || last["CLOUDSDK_CONFIG"] != "/acme/.gcloud" {
		t.Fatalf("folder vars missing: %v", last)
	}
	if last["JOB_VAR"] != "from-job" {
		t.Fatalf("JOB_VAR = %q, want from-job", last["JOB_VAR"])
	}
	if last["SHARED"] != "from-profile" || last["PROFILE_ONLY"] != "1" {
		t.Fatalf("profile override failed: %v", last)
	}
}

// verify both real adapters (claudecli and agycli) deliver
// folder direnv exports to the spawned OS process, drop folder-unset ambient
// variables, and block.envrc from overriding provider credential variables.
func TestAgentFolderEnvReachesSubprocess(t *testing.T) {
	t.Setenv("FYR_AMBIENT_UNSET", "stale-from-fyrd")
	t.Setenv("FYR_AMBIENT_KEEP", "kept-from-fyrd")

	readEnvFile := func(t *testing.T, path string) map[string]string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read env dump %s: %v", path, err)
		}
		out := map[string]string{}
		for _, line := range strings.Split(string(b), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				out[k] = v
			}
		}
		return out
	}

	t.Run("claude", func(t *testing.T) {
		dir := t.TempDir()
		dump := filepath.Join(dir, "env.txt")
		bin := filepath.Join(dir, "fake-claude")
		fakebin.Write(t, bin, `#!/bin/sh
env > "$FYR_DUMP_ENV"
while IFS= read -r line; do
  case "$line" in
    *'"subtype":"initialize"'*)
      id=$(printf '%s\n' "$line" | sed -n 's/.*"request_id":"\([^"]*\)".*/\1/p')
      printf '{"type":"control_response","response":{"subtype":"success","request_id":"%s","response":{}}}\n' "$id"
      ;;
  esac
done
`)
		m := New(fakeHost{th: core.Thread{ID: "t-c", Profile: "claude", Cwd: dir}}, Config{
			Prompt:      "-",
			InitTimeout: 5 * time.Second,
			Profile: func(string) provider.Profile {
				return provider.Profile{
					ID:     "claude",
					CLI:    claudecli.ID,
					Binary: bin,
					Auth:   cli.Auth{Kind: cli.CLILogin, ConfigDir: filepath.Join(dir, "fyr-claude")},
					Env:    []string{"FYR_DUMP_ENV=" + dump, "ORDER_TEST=from-profile"},
				}
			},
			FolderEnv: func(string) ([]string, []string) {
				return []string{
					"GIT_AUTHOR_EMAIL=dev@example.com",
					"CLOUDSDK_CONFIG=/acme/.gcloud",
					"CLAUDE_CONFIG_DIR=/acme/.claude-home",
					"ANTHROPIC_API_KEY=from-envrc",
					"ORDER_TEST=from-folder",
				}, []string{"FYR_AMBIENT_UNSET"}
			},
		})
		sess, err := m.start(context.Background(), "t-c", nil)
		if err != nil {
			t.Fatalf("start claude: %v", err)
		}
		defer func() {
			sess.c.Kill()
			<-sess.c.Done()
		}()
		got := readEnvFile(t, dump)
		if got["GIT_AUTHOR_EMAIL"] != "dev@example.com" {
			t.Errorf("GIT_AUTHOR_EMAIL = %q", got["GIT_AUTHOR_EMAIL"])
		}
		if got["CLOUDSDK_CONFIG"] != "/acme/.gcloud" {
			t.Errorf("CLOUDSDK_CONFIG = %q", got["CLOUDSDK_CONFIG"])
		}
		if got["ORDER_TEST"] != "from-profile" {
			t.Errorf("ORDER_TEST = %q, want from-profile", got["ORDER_TEST"])
		}
		if got["CLAUDE_CONFIG_DIR"] != filepath.Join(dir, "fyr-claude") {
			t.Errorf("CLAUDE_CONFIG_DIR = %q, want profile dir", got["CLAUDE_CONFIG_DIR"])
		}
		if _, ok := got["ANTHROPIC_API_KEY"]; ok {
			t.Errorf("ANTHROPIC_API_KEY leaked from folder env: %q", got["ANTHROPIC_API_KEY"])
		}
		if _, ok := got["FYR_AMBIENT_UNSET"]; ok {
			t.Errorf("FYR_AMBIENT_UNSET was not unset: %q", got["FYR_AMBIENT_UNSET"])
		}
		if got["FYR_AMBIENT_KEEP"] != "kept-from-fyrd" {
			t.Errorf("FYR_AMBIENT_KEEP = %q", got["FYR_AMBIENT_KEEP"])
		}
	})

	t.Run("agy", func(t *testing.T) {
		dir := t.TempDir()
		dump := filepath.Join(dir, "env.txt")
		bin := filepath.Join(dir, "fake-agy")
		fakebin.Write(t, bin, `#!/bin/sh
env > "$FYR_DUMP_ENV"
while IFS= read -r line; do
  id=$(printf '%s\n' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentCapabilities":{}}}\n' "$id"
      ;;
    *'"method":"session/new"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"s-1","models":{"currentModelId":"gemini-4-neon"}}}\n' "$id"
      ;;
    *'"method":"session/set_mode"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{}}\n' "$id"
      ;;
  esac
done
`)
		m := New(fakeHost{th: core.Thread{ID: "t-a", Profile: "agy", Cwd: dir}}, Config{
			Prompt:      "-",
			InitTimeout: 5 * time.Second,
			Profile: func(string) provider.Profile {
				return provider.Profile{
					ID:     "agy",
					CLI:    agycli.ID,
					Binary: bin,
					Auth:   cli.Auth{Kind: cli.CLILogin},
					Env:    []string{"FYR_DUMP_ENV=" + dump, "ORDER_TEST=from-profile"},
				}
			},
			FolderEnv: func(string) ([]string, []string) {
				return []string{
					"GIT_AUTHOR_EMAIL=dev@example.com",
					"CLOUDSDK_CONFIG=/acme/.gcloud",
					"GOOGLE_APPLICATION_CREDENTIALS=/acme/.gcloud/adc.json",
					"GEMINI_API_KEY=from-envrc",
					"AGY_ADC_AUTH=1",
					"ORDER_TEST=from-folder",
				}, []string{"FYR_AMBIENT_UNSET"}
			},
		})
		sess, err := m.start(context.Background(), "t-a", nil)
		if err != nil {
			t.Fatalf("start agy: %v", err)
		}
		defer func() {
			sess.c.Kill()
			<-sess.c.Done()
		}()
		got := readEnvFile(t, dump)
		if got["GIT_AUTHOR_EMAIL"] != "dev@example.com" {
			t.Errorf("GIT_AUTHOR_EMAIL = %q", got["GIT_AUTHOR_EMAIL"])
		}
		if got["CLOUDSDK_CONFIG"] != "/acme/.gcloud" {
			t.Errorf("CLOUDSDK_CONFIG = %q", got["CLOUDSDK_CONFIG"])
		}
		if got["GOOGLE_APPLICATION_CREDENTIALS"] != "/acme/.gcloud/adc.json" {
			t.Errorf("GOOGLE_APPLICATION_CREDENTIALS = %q", got["GOOGLE_APPLICATION_CREDENTIALS"])
		}
		if got["ORDER_TEST"] != "from-profile" {
			t.Errorf("ORDER_TEST = %q, want from-profile", got["ORDER_TEST"])
		}
		if _, ok := got["GEMINI_API_KEY"]; ok {
			t.Errorf("GEMINI_API_KEY leaked from folder env: %q", got["GEMINI_API_KEY"])
		}
		if _, ok := got["AGY_ADC_AUTH"]; ok {
			t.Errorf("AGY_ADC_AUTH leaked from folder env: %q", got["AGY_ADC_AUTH"])
		}
		if _, ok := got["FYR_AMBIENT_UNSET"]; ok {
			t.Errorf("FYR_AMBIENT_UNSET was not unset: %q", got["FYR_AMBIENT_UNSET"])
		}
		if got["FYR_AMBIENT_KEEP"] != "kept-from-fyrd" {
			t.Errorf("FYR_AMBIENT_KEEP = %q", got["FYR_AMBIENT_KEEP"])
		}
	})
}
