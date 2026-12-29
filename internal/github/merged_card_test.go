package github

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/ghclient"
)

// V0.merged-card-goes: a PR merged on GitHub closes its card soon.

// A press on Merge after the PR merged on GitHub is no failure, also when it
// merged with a later head than the one the owner saw; a closed PR is one.
func TestMergeOfAnAlreadyMergedPRIsDone(t *testing.T) {
	url := "https://github.com/acme/app/pull/88"
	for _, head := range []string{headA, "ffff0000ffff0000ffff0000ffff0000ffff0000"} {
		s := &scripted{out: map[string]string{"pr view": `{"state":"MERGED","headRefOid":"` + head + `"}`}}
		out, err := testClient().mergeChecked(context.Background(), s.run, url, "squash", headA)
		if err != nil || out != "The PR was already merged on GitHub." || s.count("pr merge") != 0 {
			t.Errorf("merged with %s: %q %v", head[:7], out, err)
		}
	}
	s := &scripted{out: map[string]string{"pr view": `{"state":"CLOSED","headRefOid":"` + headA + `"}`}}
	if _, err := testClient().mergeChecked(context.Background(), s.run, url, "squash", headA); err == nil {
		t.Error("a closed PR merged")
	}
}

// cardSrc is a poller's source that hears each observation.
type cardSrc struct {
	mu  sync.Mutex
	ts  []PRThread
	got map[string]int
}

func (s *cardSrc) Snapshot() []PRThread { return s.ts }
func (s *cardSrc) Observe(id string, pr core.PR) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.got == nil {
		s.got = map[string]int{}
	}
	if pr.Merged() {
		s.got[id]++
	}
}

// mergedGh answers every batched read with merged PRs.
func mergedGh(calls *[]string) ghclient.Runner {
	return func(_ context.Context, args ...string) ([]byte, error) {
		j := strings.Join(args, " ")
		if !strings.HasPrefix(j, "api graphql") {
			return nil, errors.New("unexpected " + j)
		}
		*calls = append(*calls, j)
		var ps []string
		for i := range strings.Count(j, "pullRequest(number:") {
			ps = append(ps, fmt.Sprintf(`"p%d":{"state":"MERGED","headRefOid":"h"}`, i))
		}
		return []byte(`{"data":{"repository":{` + strings.Join(ps, ",") + `}}}`), nil
	}
}

// More kicks than the old queue of 16 held are all read, those of one repo in
// one query, and a kick reads the same PR on the other threads that show it.
func TestKicksAreNeverDropped(t *testing.T) {
	var calls []string
	src := &cardSrc{}
	p := &Poller{C: clientOn(mergedGh(&calls), nil), Src: src}
	for i := range 20 {
		id := fmt.Sprintf("t%d", i)
		src.ts = append(src.ts, PRThread{ID: id, URL: fmt.Sprintf("https://github.com/acme/app/pull/%d", i+1)})
		p.Kick(id)
		p.Kick(id) // asked twice, read once
	}
	p.serveKicks(context.Background())
	if len(src.got) != 20 || src.got["t19"] != 1 || len(calls) != 1 {
		t.Fatalf("read %d of 20 threads in %d queries: %v", len(src.got), len(calls), src.got)
	}
	src.ts = []PRThread{{ID: "a", URL: "https://github.com/acme/app/pull/1"}, {ID: "b", URL: "https://github.com/Acme/app/pull/1/files"}, {ID: "c", URL: "https://github.com/acme/app/pull/2"}}
	src.got = nil
	p.Kick("a")
	p.serveKicks(context.Background())
	if src.got["a"] != 1 || src.got["b"] != 1 || src.got["c"] != 0 {
		t.Fatalf("the PR's other thread: %v", src.got)
	}
}

// The owner's read runs while the budget holds the polls back; a poll's kick
// does not.
func TestOwnerKickRunsWhilePollsWait(t *testing.T) {
	var calls []string
	held := func(context.Context, ...string) ([]byte, error) { return nil, ghclient.ErrBudget }
	src := &cardSrc{ts: []PRThread{{ID: "t1", URL: "https://github.com/acme/app/pull/1"}}}
	p := &Poller{C: newClient(mergedGh(&calls), held, nil, nil), Src: src}
	p.Kick("t1")
	p.serveKicks(context.Background())
	if src.got["t1"] != 0 {
		t.Fatal("a poll ran past the budget")
	}
	p.KickOwner("t1")
	p.serveKicks(context.Background())
	if src.got["t1"] != 1 {
		t.Fatal("the owner's read was held back")
	}
}

// A kick during a long poll is read between the poll's queries, not after it.
func TestKickIsServedDuringAPoll(t *testing.T) {
	var calls []string
	src := &cardSrc{ts: []PRThread{{ID: "t1", URL: "https://github.com/acme/a/pull/1"}, {ID: "t2", URL: "https://github.com/acme/b/pull/1"}, {ID: "t3", URL: "https://github.com/acme/c/pull/1"}}}
	gh := mergedGh(&calls)
	var p *Poller
	p = &Poller{Src: src, C: clientOn(func(ctx context.Context, args ...string) ([]byte, error) {
		if len(calls) == 0 {
			p.Kick("t3") // the owner comes back while the first repo is read
		}
		return gh(ctx, args...)
	}, func() time.Time { return at0 })}
	p.pollAll(context.Background())
	if len(calls) < 2 || !strings.Contains(calls[1], "name=c") {
		t.Fatalf("the kicked thread was not next: %v", calls)
	}
}
