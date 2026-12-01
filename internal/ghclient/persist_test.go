package ghclient

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// memKV is the store's key-value table in memory: what survives a restart.
type memKV struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKV) GetKV(key string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m[key], nil
}

func (k *memKV) SetKV(key, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string]string{}
	}
	k.m[key] = v
	return nil
}

// V0.persist-runtime-state: a rate-limit wait outlives a restart; a new
// daemon does not spend its first poll on a refused call.
func TestBudgetRateLimitSurvivesRestart(t *testing.T) {
	now := at0
	kv := &memKV{}
	b := &Budget{Now: func() time.Time { return now }, KV: kv}
	b.SetRate(Rate{Limit: 5000, Remaining: 4000, Reset: at0.Add(40 * time.Minute), GraphQL: 4000})
	c := &counting{out: func([]string) ([]byte, error) {
		return nil, errors.New("gh api: exit status 1: API rate limit exceeded for user ID 1. (HTTP 403)")
	}}
	b.Runner(c.run, Poll)(context.Background(), "api", "repos/o/r/x")

	b2 := &Budget{Now: func() time.Time { return now }, KV: kv}
	c2 := &counting{}
	if _, err := b2.Runner(c2.run, Poll)(context.Background(), "api", "repos/o/r/x"); !errors.Is(err, ErrBudget) || len(c2.calls) != 0 {
		t.Fatalf("after a restart the poll ran: %v %v", err, c2.calls)
	}
	if p := b2.Paused(); p == nil || !p.Until.Equal(at0.Add(40*time.Minute)) {
		t.Fatalf("pause after restart %+v", p)
	}
	// Past the reset a restart keeps nothing.
	now = at0.Add(41 * time.Minute)
	b3 := &Budget{Now: func() time.Time { return now }, KV: kv}
	if _, err := b3.Runner(c2.run, Poll)(context.Background(), "api", "repos/o/r/x"); err != nil || b3.Paused() != nil {
		t.Fatalf("expired wait kept: %v %+v", err, b3.Paused())
	}
}
