package github

// V0.persist-runtime-state: the client's facts of repos and deployments
// outlive a fyrd restart in its KV, each with an explicit expiry.

import (
	"encoding/json"
	"sort"
	"time"
)

const (
	// CIKeep is how long Fyr remembers that a repo has CI across restarts.
	CIKeep = 7 * 24 * time.Hour
	// DefaultBranchRecheck is how long a repo's default branch is kept.
	DefaultBranchRecheck = 24 * time.Hour
	// RepoDeploysKeep is how long Fyr remembers that a repo uses deployments.
	RepoDeploysKeep = 7 * 24 * time.Hour
	// FinalStatusKeep is how long a terminal deployment status is kept.
	FinalStatusKeep = 7 * 24 * time.Hour
	finalStatusMax  = 500
	// DeployAtKeep bounds persisted deploy-watch poll timestamps (the longest
	// DeployEvery interval).
	DeployAtKeep = 30 * time.Minute
	// NotesKeep is how long cached failing-check annotations survive restarts.
	NotesKeep = 24 * time.Hour

	ciReposKey         = "github.ciRepos"
	baseRulesKey       = "github.baseRules"
	defaultBranchesKey = "github.defaultBranches"
	repoDeploysKey     = "github.repoDeploys"
	finalStatusKey     = "github.finalStatus"
	deployAtKey        = "github.deployAt"
	notesKey           = "github.notes"
)

// load fills the facts from KV, the ones that have not expired.
func (c *Client) load() {
	if c.kv == nil {
		return
	}
	now := c.now()
	c.loadCIRepos(now)
	c.loadBaseRules(now)
	c.loadDefaultBranches(now)
	c.loadRepoDeploys(now)
	c.loadFinalStatus(now)
}

type savedCIFact struct {
	Has bool      `json:"has"`
	At  time.Time `json:"at"`
}

func (f ciFact) valid(now time.Time) bool {
	if f.has {
		return f.at.IsZero() || now.Sub(f.at) < CIKeep
	}
	return !f.at.IsZero() && now.Sub(f.at) < CIRecheck
}

func (c *Client) loadCIRepos(now time.Time) {
	raw, _ := c.kv.GetKV(ciReposKey)
	if raw == "" {
		return
	}
	var m map[string]savedCIFact
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	for k, v := range m {
		f := ciFact{has: v.Has, at: v.At}
		if f.valid(now) {
			c.ciRepos.Store(k, f)
		}
	}
}

func (c *Client) saveCIRepos() {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	if c.kv == nil {
		return
	}
	now := c.now()
	m := map[string]savedCIFact{}
	c.ciRepos.Range(func(k, v any) bool {
		f := v.(ciFact)
		if f.valid(now) {
			m[k.(string)] = savedCIFact{Has: f.has, At: f.at}
		} else {
			c.ciRepos.Delete(k)
		}
		return true
	})
	if len(m) == 0 {
		c.kv.SetKV(ciReposKey, "")
		return
	}
	if b, err := json.Marshal(m); err == nil {
		c.kv.SetKV(ciReposKey, string(b))
	}
}

type savedRuleSet struct {
	Types     []string  `json:"types,omitempty"`
	Required  []string  `json:"required,omitempty"`
	Protected bool      `json:"protected,omitempty"`
	Approvals int       `json:"approvals,omitempty"`
	Threads   bool      `json:"threads,omitempty"`
	At        time.Time `json:"at"`
}

func (c *Client) loadBaseRules(now time.Time) {
	raw, _ := c.kv.GetKV(baseRulesKey)
	if raw == "" {
		return
	}
	var m map[string]savedRuleSet
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	for k, v := range m {
		if !v.At.IsZero() && now.Sub(v.At) < RulesRecheck {
			c.baseRules.Store(k, ruleSet{
				types: v.Types, required: v.Required, protected: v.Protected,
				approvals: v.Approvals, threads: v.Threads, at: v.At,
			})
		}
	}
}

func (c *Client) saveBaseRules() {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	if c.kv == nil {
		return
	}
	now := c.now()
	m := map[string]savedRuleSet{}
	c.baseRules.Range(func(k, v any) bool {
		rs := v.(ruleSet)
		if !rs.at.IsZero() && now.Sub(rs.at) < RulesRecheck {
			m[k.(string)] = savedRuleSet{
				Types: rs.types, Required: rs.required, Protected: rs.protected,
				Approvals: rs.approvals, Threads: rs.threads, At: rs.at,
			}
		} else {
			c.baseRules.Delete(k)
		}
		return true
	})
	if len(m) == 0 {
		c.kv.SetKV(baseRulesKey, "")
		return
	}
	if b, err := json.Marshal(m); err == nil {
		c.kv.SetKV(baseRulesKey, string(b))
	}
}

type defaultBranchFact struct {
	branch string
	at     time.Time
}

func (f defaultBranchFact) valid(now time.Time) bool {
	return f.branch != "" && (f.at.IsZero() || now.Sub(f.at) < DefaultBranchRecheck)
}

type savedDefaultBranch struct {
	Branch string    `json:"branch"`
	At     time.Time `json:"at"`
}

func (c *Client) loadDefaultBranches(now time.Time) {
	raw, _ := c.kv.GetKV(defaultBranchesKey)
	if raw == "" {
		return
	}
	var m map[string]savedDefaultBranch
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	for k, v := range m {
		f := defaultBranchFact{branch: v.Branch, at: v.At}
		if f.valid(now) {
			c.defaultBranches.Store(k, f)
		}
	}
}

func (c *Client) saveDefaultBranches() {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	if c.kv == nil {
		return
	}
	now := c.now()
	m := map[string]savedDefaultBranch{}
	c.defaultBranches.Range(func(k, v any) bool {
		f := v.(defaultBranchFact)
		if f.valid(now) {
			m[k.(string)] = savedDefaultBranch{Branch: f.branch, At: f.at}
		} else {
			c.defaultBranches.Delete(k)
		}
		return true
	})
	if len(m) == 0 {
		c.kv.SetKV(defaultBranchesKey, "")
		return
	}
	if b, err := json.Marshal(m); err == nil {
		c.kv.SetKV(defaultBranchesKey, string(b))
	}
}

type savedDeploysFact struct {
	Has bool      `json:"has"`
	At  time.Time `json:"at"`
}

func (f deploysFact) valid(now time.Time) bool {
	if f.has {
		return f.at.IsZero() || now.Sub(f.at) < RepoDeploysKeep
	}
	return !f.at.IsZero() && now.Sub(f.at) < RepoDeploysRecheck
}

func (c *Client) loadRepoDeploys(now time.Time) {
	raw, _ := c.kv.GetKV(repoDeploysKey)
	if raw == "" {
		return
	}
	var m map[string]savedDeploysFact
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	for k, v := range m {
		f := deploysFact{has: v.Has, at: v.At}
		if f.valid(now) {
			c.repoDeploys.Store(k, f)
		}
	}
}

func (c *Client) saveRepoDeploys() {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	if c.kv == nil {
		return
	}
	now := c.now()
	m := map[string]savedDeploysFact{}
	c.repoDeploys.Range(func(k, v any) bool {
		f := v.(deploysFact)
		if f.valid(now) {
			m[k.(string)] = savedDeploysFact{Has: f.has, At: f.at}
		} else {
			c.repoDeploys.Delete(k)
		}
		return true
	})
	if len(m) == 0 {
		c.kv.SetKV(repoDeploysKey, "")
		return
	}
	if b, err := json.Marshal(m); err == nil {
		c.kv.SetKV(repoDeploysKey, string(b))
	}
}

type savedStatusRead struct {
	State  string `json:"state"`
	EnvURL string `json:"envURL,omitempty"`
	LogURL string `json:"logURL,omitempty"`
	// Checked: a failure's run was read (V0.deploy-cancelled-not-failed).
	Checked bool      `json:"checked,omitempty"`
	At      time.Time `json:"at"`
}

func (s statusRead) valid(now time.Time) bool {
	return s.State != "" && (s.at.IsZero() || now.Sub(s.at) < FinalStatusKeep)
}

func (c *Client) loadFinalStatus(now time.Time) {
	raw, _ := c.kv.GetKV(finalStatusKey)
	if raw == "" {
		return
	}
	var m map[string]savedStatusRead
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	for k, v := range m {
		s := statusRead{State: v.State, EnvURL: v.EnvURL, LogURL: v.LogURL, Checked: v.Checked, at: v.At}
		if s.valid(now) {
			c.finalStatus.Store(k, s)
		}
	}
}

func (c *Client) saveFinalStatus() {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	if c.kv == nil {
		return
	}
	now := c.now()
	type item struct {
		k string
		v savedStatusRead
	}
	var items []item
	c.finalStatus.Range(func(k, v any) bool {
		s := v.(statusRead)
		if s.valid(now) {
			items = append(items, item{k: k.(string), v: savedStatusRead{State: s.State, EnvURL: s.EnvURL, LogURL: s.LogURL, Checked: s.Checked, At: s.at}})
		} else {
			c.finalStatus.Delete(k)
		}
		return true
	})
	if len(items) > finalStatusMax {
		sort.Slice(items, func(i, j int) bool { return items[i].v.At.After(items[j].v.At) })
		for _, drop := range items[finalStatusMax:] {
			c.finalStatus.Delete(drop.k)
		}
		items = items[:finalStatusMax]
	}
	if len(items) == 0 {
		c.kv.SetKV(finalStatusKey, "")
		return
	}
	m := make(map[string]savedStatusRead, len(items))
	for _, it := range items {
		m[it.k] = it.v
	}
	if b, err := json.Marshal(m); err == nil {
		c.kv.SetKV(finalStatusKey, string(b))
	}
}
