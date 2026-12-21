// A quota kind a CLI reads itself (cli.QuotaReader, V0.agy-quota): cached for
// TTL, its ids and Fyr's spellings name its windows for a quota wake, a slow
// read backs off, and the read runs where Place says (V0.agy-quota-background).
package quota

import (
	"bytes"
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
)

type fakeReader struct {
	read func(context.Context, cli.QuotaRead) ([]cli.QuotaWindow, error)
}

func (f fakeReader) ReadQuota(ctx context.Context, q cli.QuotaRead) ([]cli.QuotaWindow, error) {
	return f.read(ctx, q)
}

func (fakeReader) QuotaWindowName(id string) string {
	if id == "gemini-5h" {
		return "5 h Gemini"
	}
	return ""
}

func at(s string) *time.Time { t, _ := time.Parse(time.RFC3339, s); return &t }

var geminiWindows = []cli.QuotaWindow{
	{Name: "5 h Gemini", UsedPct: 75, ResetsAt: at("2026-11-14T13:30:00Z")},
	{Name: "7 d Gemini", UsedPct: 38, ResetsAt: at("2026-11-20T14:00:00Z")},
	{Name: "5 h Claude & GPT"},
}

func cliSvc(t *testing.T, read func(context.Context, cli.QuotaRead) ([]cli.QuotaWindow, error)) (*Service, *clock) {
	t.Helper()
	c, log := newClock(), &bytes.Buffer{}
	s := svc(c, log, Profile{ID: "agy", Binary: "agy", Spec: &Spec{Kind: KindAgy}})
	s.Readers = map[string]cli.QuotaReader{KindAgy: fakeReader{read}}
	return s, c
}

func TestCLIReaderWindowsAndResetOf(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	s, c := cliSvc(t, func(_ context.Context, q cli.QuotaRead) ([]cli.QuotaWindow, error) {
		hits.Add(1)
		if q.Binary != "agy" || q.ConfigDir != "/home/u/.gemini" || q.Home != "/home/u" {
			t.Errorf("read %+v", q)
		}
		return geminiWindows, nil
	})
	sts := s.Get(context.Background())
	if len(sts) != 1 || sts[0].Error != "" || sts[0].Kind != KindAgy || len(sts[0].Windows) != 3 {
		t.Fatalf("got %+v", sts)
	}
	c.add(4 * time.Minute)
	s.Get(context.Background())
	if hits.Load() != 1 {
		t.Fatalf("fetched again within TTL: %d", hits.Load())
	}
	for _, spell := range []string{"5 h Gemini", "5h gemini", "gemini-5h", "5 h gemini models"} {
		win, at, err := s.ResetOf(context.Background(), "agy", spell)
		if err != nil || win != "5 h Gemini" || at.Format(time.RFC3339) != "2026-11-14T13:30:00Z" {
			t.Fatalf("ResetOf(%q) = %q %v %v", spell, win, at, err)
		}
	}
	if _, _, err := s.ResetOf(context.Background(), "agy", "5 h Claude & GPT"); err == nil || !strings.Contains(err.Error(), "no known reset time") {
		t.Fatalf("expected no reset time for an unused window, got %v", err)
	}
	if win, _, err := s.ResetOf(context.Background(), "agy", ""); err != nil || win != "5 h Gemini" {
		t.Fatalf("ResetOf('') = %q %v", win, err)
	}
}

func TestCLIReaderErrorReachesTheStatus(t *testing.T) {
	t.Parallel()
	s, _ := cliSvc(t, func(context.Context, cli.QuotaRead) ([]cli.QuotaWindow, error) {
		return nil, &cli.QuotaError{Class: cli.QuotaLimited, Msg: "Rate limited by the provider; trying again later", Detail: "429"}
	})
	st := s.Get(context.Background())[0]
	if !strings.Contains(st.Error, "Rate limited") || st.RetryAt == nil {
		t.Fatalf("%+v", st)
	}
}

func TestCLISlowReadBacksOff(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	var slow atomic.Bool
	slow.Store(true)
	s, c := cliSvc(t, func(context.Context, cli.QuotaRead) ([]cli.QuotaWindow, error) {
		hits.Add(1)
		if slow.Load() {
			return nil, &cli.QuotaError{Class: cli.QuotaSlow, Msg: "Antigravity did not report its usage in time"}
		}
		return geminiWindows, nil
	})
	get := func(want int32, step string) Status {
		t.Helper()
		st := s.Get(context.Background())[0]
		if n := hits.Load(); n != want {
			t.Fatalf("%s: %d reads, want %d", step, n, want)
		}
		return st
	}
	if st := get(1, "first"); !strings.Contains(st.Error, "in time") {
		t.Fatalf("first: %+v", st)
	}
	c.add(retryShort)
	get(1, "a minute after a slow read") // not another 20 s run a minute later
	c.add(TTL - retryShort)
	get(2, "after TTL")
	c.add(Backoff[0])
	get(2, "the second wait is longer")
	c.add(Backoff[1] - Backoff[0])
	get(3, "after the second wait")
	slow.Store(false)
	c.add(Backoff[2])
	if st := get(4, "answers again"); st.Error != "" || len(st.Windows) == 0 {
		t.Fatalf("after recovery: %+v", st)
	}
	c.add(TTL)
	get(5, "back on TTL") // a success resets the wait
	slow.Store(true)
	c.add(TTL)
	get(6, "slow again")
	c.add(TTL)
	get(7, "the wait starts over at TTL")
}

type placeKey struct{}

func TestCLIReadRunsWherePlaceSays(t *testing.T) {
	t.Parallel()
	var got atomic.Value
	s, _ := cliSvc(t, func(ctx context.Context, _ cli.QuotaRead) ([]cli.QuotaWindow, error) {
		got.Store(ctx.Value(placeKey{}))
		if _, ok := ctx.Deadline(); !ok {
			t.Error("the placed context lost its time limit")
		}
		return geminiWindows, nil
	})
	s.Place = func(ctx context.Context) context.Context { return context.WithValue(ctx, placeKey{}, "background") }
	if st := s.Get(context.Background())[0]; st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if got.Load() != "background" {
		t.Fatalf("the read ran in %v, not where Place said", got.Load())
	}
}

// Fyr's own "<span> <scope>" spellings, which no CLI owns.
func TestNormalizeWindowSpanScope(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"5h gemini":            "5 h gemini",
		"weekly gemini models": "7 d gemini",
		"7 d claude and gpt":   "7 d claude & gpt",
		"5 h Claude and GPT":   "5 h Claude & GPT",
		"weekly":               "7 d",
		"gemini-5h":            "gemini-5h",
	} {
		if got := NormalizeWindow(in); got != want {
			t.Errorf("NormalizeWindow(%q) = %q, want %q", in, got, want)
		}
	}
}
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
