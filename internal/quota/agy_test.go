package quota

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

func TestAgyResolveAndIdentity(t *testing.T) {
	cases := []struct {
		p      Profile
		want   Spec
		wantID string
	}{
		{
			Profile{ID: "agy", Binary: "agy"},
			Spec{Kind: KindAgy, ConfigDir: "/home/u/.gemini"},
			"agy:/home/u/.gemini",
		},
		{
			Profile{ID: "agy-key", Binary: "agy", Env: []string{"GEMINI_API_KEY=k"}},
			Spec{Kind: KindNone},
			"",
		},
		{
			Profile{ID: "agy-explicit", Binary: "agy", Spec: &Spec{Kind: KindAgy, ConfigDir: "~/.gemini"}},
			Spec{Kind: KindAgy, ConfigDir: "/home/u/.gemini"},
			"agy:/home/u/.gemini",
		},
	}
	for _, tc := range cases {
		got := Resolve(tc.p, "/home/u")
		if got != tc.want {
			t.Errorf("%s: Resolve = %+v, want %+v", tc.p.ID, got, tc.want)
		}
		if tc.wantID != "" && Identity(got) != tc.wantID {
			t.Errorf("%s: Identity = %q, want %q", tc.p.ID, Identity(got), tc.wantID)
		}
	}
}

func TestAgyUsageAndResetOf(t *testing.T) {
	var hits atomic.Int32
	c, log := newClock(), &bytes.Buffer{}
	s := svc(c, log, Profile{ID: "agy", Binary: "agy", Spec: &Spec{Kind: KindAgy}})
	s.ReadAgyUsage = func(ctx context.Context, binary, configDir string) ([]byte, error) {
		hits.Add(1)
		if binary != "agy" || configDir != "/home/u/.gemini" {
			t.Errorf("unexpected args: binary=%q configDir=%q", binary, configDir)
		}
		return []byte(agyFixtureUsage), nil
	}

	sts := s.Get(context.Background())
	if len(sts) != 1 || sts[0].Error != "" || sts[0].Kind != KindAgy {
		t.Fatalf("got %+v", sts)
	}
	ws := sts[0].Windows
	if len(ws) != 4 {
		t.Fatalf("expected 4 windows, got %+v", ws)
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

	// Cached for TTL.
	c.add(4 * time.Minute)
	s.Get(context.Background())
	if hits.Load() != 1 {
		t.Fatalf("fetched again within TTL: %d", hits.Load())
	}

	// ResetOf accepts canonical and shorthand Antigravity window spellings.
	for _, spell := range []string{"5 h Gemini", "5h gemini", "gemini-5h", "5 h gemini models"} {
		win, at, err := s.ResetOf(context.Background(), "agy", spell)
		if err != nil || win != "5 h Gemini" || at.Format(time.RFC3339) != "2026-11-14T13:30:00Z" {
			t.Fatalf("ResetOf(%q) = %q %v %v", spell, win, at, err)
		}
	}
	if win, at, err := s.ResetOf(context.Background(), "agy", "gemini-weekly"); err != nil || win != "7 d Gemini" || at.Format(time.RFC3339) != "2026-11-20T14:00:00Z" {
		t.Fatalf("ResetOf(gemini-weekly) = %q %v %v", win, at, err)
	}
	if _, _, err := s.ResetOf(context.Background(), "agy", "3p-5h"); err == nil || !strings.Contains(err.Error(), "no known reset time") {
		t.Fatalf("expected no reset time for unused 3p-5h, got %v", err)
	}
	// Without a window name, ResetOf picks the soonest active future reset.
	if win, at, err := s.ResetOf(context.Background(), "agy", ""); err != nil || win != "5 h Gemini" || at.Format(time.RFC3339) != "2026-11-14T13:30:00Z" {
		t.Fatalf("ResetOf('') = %q %v %v", win, at, err)
	}
}

func TestAgyErrorsAndNonDefaultDir(t *testing.T) {
	c, log := newClock(), &bytes.Buffer{}
	s := svc(c, log,
		Profile{ID: "auth", Binary: "agy", Spec: &Spec{Kind: KindAgy}, Identity: "id-auth"},
		Profile{ID: "rate", Binary: "agy", Spec: &Spec{Kind: KindAgy}, Identity: "id-rate"},
		Profile{ID: "missing", Binary: "agy", Spec: &Spec{Kind: KindAgy}, Identity: "id-missing"},
		Profile{ID: "timeout", Binary: "agy", Spec: &Spec{Kind: KindAgy}, Identity: "id-timeout"},
		Profile{ID: "other", Binary: "agy", Spec: &Spec{Kind: KindAgy, ConfigDir: "~/.gemini-acme"}, Identity: "id-other"},
	)
	var called atomic.Int32
	s.ReadAgyUsage = func(ctx context.Context, binary, configDir string) ([]byte, error) {
		n := called.Add(1)
		switch n {
		case 1:
			return []byte(`{"status":"ERROR","error":"authentication required ` + fakeToken + `"}`), errors.New("exit 1")
		case 2:
			return []byte(`{"status":"ERROR","error":"HTTP 429 rate limit exceeded"}`), errors.New("exit 1")
		case 3:
			return nil, exec.ErrNotFound
		default:
			return nil, context.DeadlineExceeded
		}
	}

	// Fetch individually via dedicated services so goroutine ordering is deterministic.
	check := func(id string, fn func(context.Context, string, string) ([]byte, error), wantSub string, wantRetry bool) {
		t.Helper()
		c2, l2 := newClock(), &bytes.Buffer{}
		s2 := svc(c2, l2, Profile{ID: id, Binary: "agy", Spec: &Spec{Kind: KindAgy}})
		s2.ReadAgyUsage = fn
		sts := s2.Get(context.Background())
		if len(sts) != 1 || !strings.Contains(sts[0].Error, wantSub) {
			t.Fatalf("%s: got %+v, want error containing %q", id, sts, wantSub)
		}
		if wantRetry && sts[0].RetryAt == nil {
			t.Fatalf("%s: expected RetryAt on rate limit", id)
		}
		noLeak(t, sts, l2)
	}

	check("auth", func(context.Context, string, string) ([]byte, error) {
		return []byte(`{"status":"ERROR","error":"authentication required ` + fakeToken + `"}`), errors.New("exit 1")
	}, "No Antigravity login found", false)
	check("rate", func(context.Context, string, string) ([]byte, error) {
		return []byte(`{"status":"ERROR","error":"HTTP 429 rate limit exceeded"}`), errors.New("exit 1")
	}, "Rate limited", true)
	check("missing", func(context.Context, string, string) ([]byte, error) {
		return nil, exec.ErrNotFound
	}, "Antigravity CLI (agy) not found", false)
	check("timeout", func(context.Context, string, string) ([]byte, error) {
		return nil, context.DeadlineExceeded
	}, "did not report its usage in time", false)

	// Non-default config dir must be refused without invoking ReadAgyUsage.
	var otherHits atomic.Int32
	c3, l3 := newClock(), &bytes.Buffer{}
	s3 := svc(c3, l3, Profile{ID: "work", Binary: "agy", Spec: &Spec{Kind: KindAgy, ConfigDir: "~/.gemini-acme"}})
	s3.ReadAgyUsage = func(context.Context, string, string) ([]byte, error) {
		otherHits.Add(1)
		return []byte(agyFixtureUsage), nil
	}
	sts := s3.Get(context.Background())
	if otherHits.Load() != 0 || !strings.Contains(sts[0].Error, "default ~/.gemini login") {
		t.Fatalf("non-default dir: hits=%d sts=%+v", otherHits.Load(), sts)
	}
	_ = s
}

func TestNormalizeAgyWindow(t *testing.T) {
	cases := map[string]string{
		"gemini-5h":            "5 h Gemini",
		"gemini-weekly":        "7 d Gemini",
		"3p-5h":                "5 h Claude & GPT",
		"3p-weekly":            "7 d Claude & GPT",
		"5h gemini":            "5 h gemini",
		"weekly gemini models": "7 d gemini",
		"7 d claude and gpt":   "7 d claude & gpt",
		"5 h Claude and GPT":   "5 h Claude & GPT",
		"weekly":               "7 d",
	}
	for in, want := range cases {
		if got := NormalizeWindow(in); got != want {
			t.Errorf("NormalizeWindow(%q) = %q, want %q", in, got, want)
		}
	}
}
