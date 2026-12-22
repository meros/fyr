package agycli

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

const agyFixtureUsage = `{
  "conversation_id": "",
  "status": "SUCCESS",
  "duration_seconds": 0,
  "num_turns": 0,
  "command": {
    "name": "usage",
    "data": {
      "groups": [
        {
          "name": "Gemini Models",
          "buckets": [
            {"id": "gemini-weekly", "name": "Weekly Limit Remaining", "window": "weekly", "remaining_fraction": 0.62, "reset_time": "2026-11-20T14:00:00Z"},
            {"id": "gemini-5h", "name": "Five Hour Limit Remaining", "window": "5h", "remaining_fraction": 0.25, "reset_time": "2026-11-14T13:30:00Z"}
          ]
        },
        {
          "name": "Claude and GPT models",
          "buckets": [
            {"id": "3p-weekly", "name": "Weekly Limit Remaining", "window": "weekly", "remaining_fraction": 1, "reset_time": "1970-01-01T00:00:00Z"},
            {"id": "3p-5h", "name": "Five Hour Limit Remaining", "window": "5h", "remaining_fraction": 1, "reset_time": "1970-01-01T00:00:00Z"},
            {"id": "disabled-bucket", "name": "Disabled", "window": "daily", "remaining_fraction": 0, "disabled": true}
          ]
        }
      ]
    }
  }
}`

const fakeToken = "sk-ant-oat01-FIXTURE-TOKEN-DO-NOT-LEAK"

// withUsage makes readUsage answer with fn for one test (not parallel).
func withUsage(t *testing.T, fn func(ctx context.Context, binary, configDir string) ([]byte, error)) {
	t.Helper()
	old := readUsage
	readUsage = fn
	t.Cleanup(func() { readUsage = old })
}

func TestAgyReadQuota(t *testing.T) {
	withUsage(t, func(_ context.Context, binary, configDir string) ([]byte, error) {
		if binary != "agy-wrap" || configDir != "/home/u/.gemini" {
			t.Errorf("unexpected args: binary=%q configDir=%q", binary, configDir)
		}
		return []byte(agyFixtureUsage), nil
	})
	ws, err := Adapter{}.ReadQuota(context.Background(), cli.QuotaRead{Binary: "agy-wrap", ConfigDir: "/home/u/.gemini", Home: "/home/u"})
	if err != nil || len(ws) != 4 {
		t.Fatalf("got %+v, %v", ws, err)
	}
	// Group order preserved (Gemini before Claude & GPT); 5 h before 7 d inside each group.
	var summary []string
	for _, w := range ws {
		summary = append(summary, fmt.Sprintf("%s=%g", w.Name, w.UsedPct))
	}
	if got := strings.Join(summary, ","); got != "5 h Gemini=75,7 d Gemini=38,5 h Claude & GPT=0,7 d Claude & GPT=0" {
		t.Fatalf("windows = %s", got)
	}
	if ws[0].ResetsAt == nil || ws[0].ResetsAt.Format(time.RFC3339) != "2026-11-14T13:30:00Z" {
		t.Fatalf("5 h Gemini reset = %v", ws[0].ResetsAt)
	}
	if ws[1].ResetsAt == nil || ws[1].ResetsAt.Format(time.RFC3339) != "2026-11-20T14:00:00Z" {
		t.Fatalf("7 d Gemini reset = %v", ws[1].ResetsAt)
	}
	// Unix epoch 0 on unused buckets must become nil ResetsAt.
	if ws[2].ResetsAt != nil || ws[3].ResetsAt != nil {
		t.Fatalf("unused buckets must have nil reset: %+v %+v", ws[2], ws[3])
	}
}

func TestAgyQuotaErrors(t *testing.T) {
	for _, c := range []struct {
		name    string
		raw     string
		err     error
		wantSub string
		class   cli.QuotaClass
	}{
		{"auth", `{"status":"ERROR","error":"authentication required ` + fakeToken + `"}`, errors.New("exit 1"), "No Antigravity login found", cli.QuotaOther},
		{"rate", `{"status":"ERROR","error":"HTTP 429 rate limit exceeded"}`, errors.New("exit 1"), "Rate limited", cli.QuotaLimited},
		{"missing", "", exec.ErrNotFound, "Antigravity CLI (agy) not found", cli.QuotaOther},
		{"timeout", "", context.DeadlineExceeded, "did not report its usage in time", cli.QuotaSlow},
	} {
		withUsage(t, func(context.Context, string, string) ([]byte, error) { return []byte(c.raw), c.err })
		_, err := Adapter{}.ReadQuota(context.Background(), cli.QuotaRead{})
		var qe *cli.QuotaError
		if !errors.As(err, &qe) || !strings.Contains(qe.Msg, c.wantSub) || qe.Class != c.class {
			t.Fatalf("%s: %#v, want %q class %v", c.name, err, c.wantSub, c.class)
		}
		if strings.Contains(qe.Msg+qe.Detail, fakeToken) {
			t.Fatalf("%s: the token leaked: %+v", c.name, qe)
		}
	}
	// A non-default config dir is refused without running agy.
	hits := 0
	withUsage(t, func(context.Context, string, string) ([]byte, error) { hits++; return []byte(agyFixtureUsage), nil })
	_, err := Adapter{}.ReadQuota(context.Background(), cli.QuotaRead{ConfigDir: "/home/u/.gemini-acme", Home: "/home/u"})
	if hits != 0 || err == nil || !strings.Contains(err.Error(), "default ~/.gemini login") {
		t.Fatalf("non-default dir: hits=%d err=%v", hits, err)
	}
}

func TestAgyQuotaWindowName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"gemini-5h":     "5 h Gemini",
		"gemini-weekly": "7 d Gemini",
		"3p-5h":         "5 h Claude & GPT",
		"3p-weekly":     "7 d Claude & GPT",
		"5h gemini":     "",
		"weekly":        "",
	} {
		if got := (Adapter{}).QuotaWindowName(in); got != want {
			t.Errorf("QuotaWindowName(%q) = %q, want %q", in, got, want)
		}
	}
}
