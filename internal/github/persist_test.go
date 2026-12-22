package github

import (
	"context"
	"github.com/meros/fyr/internal/kvstore"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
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

// restart is a client on kv at clock *now, as fyrd's start makes one.
func restart(kv kvstore.Table, now *time.Time) *Client {
	return newClient(nil, nil, kv, func() time.Time { return *now })
}

// V0.persist-runtime-state: whether a repo has CI (#156's ciRepos) is
// known after a restart; a "no CI" answer expires after CIRecheck.
func TestCIReposSurviveRestart(t *testing.T) {
	now := at0
	kv := &memKV{}
	c := restart(kv, &now)
	noCI := &scripted{out: map[string]string{"api graphql": "0"}}
	if c.repoHasCI(context.Background(), noCI.run, "acme/none") {
		t.Fatal("acme/none has CI")
	}
	c.markCI("acme/ci")

	c = restart(kv, &now)
	if c.repoHasCI(context.Background(), noCI.run, "acme/none") || noCI.count("api graphql") != 1 {
		t.Fatalf("no-CI fact lost: %d reads", noCI.count("api graphql"))
	}
	if !c.repoHasCI(context.Background(), noCI.run, "acme/ci") || noCI.count("api graphql") != 1 {
		t.Fatalf("CI fact lost: %d reads", noCI.count("api graphql"))
	}
	now = at0.Add(CIRecheck + time.Minute)
	c = restart(kv, &now)
	c.repoHasCI(context.Background(), noCI.run, "acme/none")
	if noCI.count("api graphql") != 2 {
		t.Fatalf("an expired no-CI fact was kept: %d reads", noCI.count("api graphql"))
	}
	if v, ok := c.ciRepos.Load("acme/ci"); !ok || !v.(ciFact).has {
		t.Fatal("a CI fact younger than CIKeep was dropped")
	}
}

// V0.persist-runtime-state: base-branch rules, default branches, repos
// without deployments and final deployment statuses load after a restart
// until their expiry.
func TestRepoFactsSurviveRestart(t *testing.T) {
	now := at0
	kv := &memKV{}
	c := restart(kv, &now)
	c.baseRules.Store("acme/r@main", ruleSet{required: []string{"test"}, protected: true, at: now})
	c.saveBaseRules()
	c.defaultBranches.Store("acme/r", defaultBranchFact{branch: "main", at: now})
	c.saveDefaultBranches()
	c.markDeploys("acme/r", false)
	c.finalStatus.Store("acme/r#7", statusRead{State: "success", EnvURL: "https://example.com", at: now})
	c.saveFinalStatus()

	c = restart(kv, &now)
	if v, ok := c.baseRules.Load("acme/r@main"); !ok || !v.(ruleSet).protected || v.(ruleSet).required[0] != "test" {
		t.Fatalf("rules %v %v", v, ok)
	}
	if v, ok := c.defaultBranches.Load("acme/r"); !ok || v.(defaultBranchFact).branch != "main" {
		t.Fatalf("default branch %v %v", v, ok)
	}
	if has, known := c.repoHasDeploys("acme/r"); has || !known {
		t.Fatalf("deploys %v %v", has, known)
	}
	if v, ok := c.finalStatus.Load("acme/r#7"); !ok || v.(statusRead).State != "success" || v.(statusRead).EnvURL != "https://example.com" {
		t.Fatalf("final status %v %v", v, ok)
	}

	now = at0.Add(RulesRecheck + RepoDeploysRecheck + DefaultBranchRecheck + time.Minute)
	c = restart(kv, &now)
	if _, ok := c.baseRules.Load("acme/r@main"); ok {
		t.Error("expired rules kept")
	}
	if _, ok := c.defaultBranches.Load("acme/r"); ok {
		t.Error("expired default branch kept")
	}
	if _, known := c.repoHasDeploys("acme/r"); known {
		t.Error("expired no-deploys fact kept")
	}
	if _, ok := c.finalStatus.Load("acme/r#7"); !ok {
		t.Error("a final status younger than FinalStatusKeep was dropped")
	}
}

// V0.persist-runtime-state: the poller's deploy-watch times and cached
// failing-check annotations survive a restart.
func TestPollerStateSurvivesRestart(t *testing.T) {
	now := at0
	kv := &memKV{}
	p := &Poller{C: restart(kv, &now)}
	p.loadState()
	p.deployAt = map[string]time.Time{"acme/r@abc": now}
	p.saveDeployAt()
	p.notes = map[string]noteCache{"https://github.com/acme/r/pull/1": {sha: "abc", failed: 1, notes: []core.Annotation{{Path: "a.go"}}, at: now}}
	p.saveNotes()

	p2 := &Poller{C: restart(kv, &now)}
	p2.loadState()
	if !p2.deployAt["acme/r@abc"].Equal(at0) {
		t.Fatalf("deployAt %v", p2.deployAt)
	}
	got := p2.annotations(context.Background(), "https://github.com/acme/r/pull/1", core.PR{Head: "abc"}, 1)
	if len(got) != 1 || got[0].Path != "a.go" {
		t.Fatalf("annotations %v", got)
	}

	now = at0.Add(NotesKeep + time.Minute)
	p3 := &Poller{C: restart(kv, &now)}
	p3.loadState()
	if len(p3.deployAt) != 0 || len(p3.notes) != 0 {
		t.Fatalf("expired state kept: %v %v", p3.deployAt, p3.notes)
	}
}
