package agent

import (
	"testing"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

type rlHost struct{}

func (rlHost) Apply(core.Input) (any, error) { return nil, nil }
func (rlHost) Thread(id string) (core.Thread, bool) {
	return core.Thread{ID: id, Profile: "claude"}, true
}

// V0.44: the CLI's rate_limit_event reaches OnRateLimit with the thread's
// profile, resolved as the session resolves it.
func TestRateLimitEventReachesQuota(t *testing.T) {
	t.Parallel()
	var gotProfile string
	var got cli.RateLimit
	m := New(rlHost{}, Config{
		Profile:     func(string) provider.Profile { return provider.Profile{ID: "claudeAlt"} },
		OnRateLimit: func(p string, r cli.RateLimit) { gotProfile, got = p, r },
	})
	s := &session{thread: "t1", digest: newDigest()}
	m.handle(s, map[string]any{"type": "rate_limit_event", "rate_limit_info": map[string]any{"status": "allowed", "utilization": 0.4}})
	if gotProfile != "claudeAlt" || len(got.Windows) != 1 || got.Windows[0].Used != 0.4 || got.Status != "allowed" {
		t.Fatalf("got %q %+v", gotProfile, got)
	}
}
