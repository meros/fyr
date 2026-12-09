package engine

import (
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/adapters"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/quota"
)

// Decision 0046 §5 (V0.auto-quota-fallback, #761): serialized per-host
// automatic mid-thread quota fallback worker. Drains queued thread IDs one at
// a time (concurrency = 1) so simultaneously quota-stopped threads spread
// cleanly across peer providers via PickProvider balance scoring instead of
// piling onto a single account.
type fallbackQueue struct {
	mu      sync.Mutex
	cond    *sync.Cond
	running bool
	queued  map[string]bool
	order   []string
}

func (e *Engine) enqueueAutoFallback(ids ...string) {
	if len(ids) == 0 {
		return
	}
	q := &e.fallback
	q.mu.Lock()
	if q.queued == nil {
		q.queued = map[string]bool{}
	}
	added := false
	for _, id := range ids {
		if id == "" || q.queued[id] {
			continue
		}
		q.queued[id] = true
		q.order = append(q.order, id)
		added = true
	}
	if added && !q.running && len(q.order) > 0 {
		q.running = true
		go e.drainAutoFallback()
	}
	q.mu.Unlock()
}

func (e *Engine) drainAutoFallback() {
	q := &e.fallback
	for {
		q.mu.Lock()
		if len(q.order) == 0 {
			q.running = false
			if q.cond != nil {
				q.cond.Broadcast()
			}
			q.mu.Unlock()
			return
		}
		id := q.order[0]
		q.order = q.order[1:]
		delete(q.queued, id)
		q.mu.Unlock()
		e.tryAutoFallback(id)
	}
}

// waitAutoFallback blocks until the serialized fallback worker has drained all
// queued threads. Used in tests for deterministic synchronization.
func (e *Engine) waitAutoFallback() {
	q := &e.fallback
	q.mu.Lock()
	if q.cond == nil {
		q.cond = sync.NewCond(&q.mu)
	}
	for q.running || len(q.order) > 0 {
		q.cond.Wait()
	}
	q.mu.Unlock()
}

// tryAutoFallback evaluates one queued thread against fresh state and policy
// and, if eligible, applies core.KindAutoFallback. Called without e.mu.
func (e *Engine) tryAutoFallback(threadID string) {
	t, ok := e.Thread(threadID)
	if !ok {
		return
	}
	if t.Asleep() || t.Running || t.Starting != nil || t.Handover != nil {
		return
	}
	if len(t.Decisions) > 0 || core.PendingRequest(&t) != nil || core.RunningRequest(&t) != nil {
		return
	}
	if t.RunningTasks() > 0 {
		return
	}
	if !core.QuotaStopped(&t) && len(t.Held) == 0 {
		return
	}
	if len(t.Outbox) > 0 && !core.QuotaStopped(&t) {
		return
	}
	if len(t.FallbackVisited) >= core.MaxAutoFallbacks {
		return
	}
	now := e.Now()
	reset := core.QuotaResetUntil(&t)
	if reset != nil && reset.Sub(now) <= core.FallbackMinWait {
		return // reset is <= 10m away (or already past); wait instead of moving
	}
	if !core.QuotaStopped(&t) && reset == nil {
		return // held message with no active reset wait releases on its own
	}
	proj := e.projectForThread(threadID)
	policy, _ := e.resolveProjectPolicy(proj)
	if policy.QuotaFallback != core.QuotaFallbackAuto {
		return
	}
	picked, srcProf, srcAcct, ok := e.pickAutoFallback(&t, proj, policy, now)
	if !ok {
		return
	}
	if e.ProfileExists != nil && !e.ProfileExists(picked.Profile) {
		return
	}
	if e.checkProviderAllowed(picked.Profile, proj) != "" {
		return
	}
	srcName := srcProf.Name
	if srcName == "" {
		srcName = t.Profile
	}
	reason := fmt.Sprintf("%s is out of quota", srcName)
	if reset != nil {
		reason = fmt.Sprintf("%s is out of quota until %s", srcName, reset.In(now.Location()).Format("15:04"))
	}
	var effPtr *string
	if picked.Effort != "" {
		eff := picked.Effort
		effPtr = &eff
	}
	args := core.AutoFallbackArgs{
		Profile:       picked.Profile,
		Model:         picked.Model,
		Effort:        effPtr,
		SourceAccount: srcAcct,
		TargetAccount: e.accountOf(picked.Profile),
		Reason:        reason,
		Until:         reset,
	}
	if _, err := e.Apply(core.Input{
		Source: core.Observer(core.ObsQuota),
		Kind:   core.KindAutoFallback,
		Thread: threadID,
		Args:   args,
	}); err != nil {
		log.Printf("thread %s: autoFallback to %s: %v", threadID, picked.Profile, err)
	}
}

func isPayPerTokenProfile(p provider.Profile) bool {
	return p.AuthKind == string(cli.APIKey) || p.Auth.Kind == cli.APIKey
}

// pickAutoFallback selects the best eligible fallback target for t under
// policy across the 4 ordered buckets (decision 0046 §5.4):
//  1. Eligible same-CLI Primary
//  2. Eligible same-CLI Fallback
//  3. Eligible cross-CLI Primary
//  4. Eligible cross-CLI Fallback
//
// Inside the first non-empty eligible bucket, PickProvider runs in balance mode
// so simultaneously stopped threads spread cleanly across peer accounts.
func (e *Engine) pickAutoFallback(t *core.Thread, proj *core.Project, policy core.ProviderPolicy, now time.Time) (core.ProviderEntry, provider.Profile, string, bool) {
	ps, hasProfiles := e.lookupProfiles()
	if !hasProfiles || len(ps) == 0 {
		return core.ProviderEntry{}, provider.Profile{}, "", false
	}
	byID := make(map[string]provider.Profile, len(ps))
	for _, p := range ps {
		byID[p.ID] = p
	}
	srcProf := byID[t.Profile]
	srcCLI := adapters.ID(srcProf.CLI)
	srcAcct := e.accountOf(t.Profile)

	visited := map[string]bool{srcAcct: true}
	for _, a := range t.FallbackVisited {
		visited[a] = true
	}

	var samePrim, sameFB, crossPrim, crossFB []core.ProviderEntry
	filterInto := func(entries []core.ProviderEntry, sameDst, crossDst *[]core.ProviderEntry) {
		for _, ent := range entries {
			if ent.Profile == "" || ent.Profile == t.Profile {
				continue
			}
			p, exists := byID[ent.Profile]
			if !exists {
				continue
			}
			if visited[e.accountOf(ent.Profile)] {
				continue
			}
			if isPayPerTokenProfile(p) && !policy.AllowPaidFallback {
				continue
			}
			if adapters.ID(p.CLI) == srcCLI {
				*sameDst = append(*sameDst, ent)
			} else {
				*crossDst = append(*crossDst, ent)
			}
		}
	}
	filterInto(policy.Primary, &samePrim, &crossPrim)
	filterInto(policy.Fallback, &sameFB, &crossFB)

	buckets := [][]core.ProviderEntry{samePrim, sameFB, crossPrim, crossFB}
	if len(samePrim) == 0 && len(sameFB) == 0 && len(crossPrim) == 0 && len(crossFB) == 0 {
		return core.ProviderEntry{}, srcProf, srcAcct, false
	}

	var snap []quota.Status
	if e.QuotaSnapshot != nil {
		snap = e.QuotaSnapshot()
	}
	quotas := e.EnrichQuota(snap)
	inQuotas := make(map[string]bool, len(quotas))
	for _, q := range quotas {
		inQuotas[q.Profile] = true
	}
	for _, p := range ps {
		if inQuotas[p.ID] {
			continue
		}
		if out := e.knownOut(p.ID, now); out != nil {
			u := out.Until.UTC()
			quotas = append(quotas, quota.Status{
				Profile:  p.ID,
				Account:  e.accountOf(p.ID),
				OutUntil: &u,
			})
		}
	}
	threads := e.threadPickSnapshots()
	accounts := make(map[string]string, len(ps)+len(threads))
	for _, p := range ps {
		accounts[p.ID] = e.accountOf(p.ID)
	}
	for _, th := range threads {
		if th.Profile != "" {
			if _, ok := accounts[th.Profile]; !ok {
				accounts[th.Profile] = e.accountOf(th.Profile)
			}
		}
	}

	for _, bucket := range buckets {
		if len(bucket) == 0 {
			continue
		}
		res := PickProvider(PickInput{
			Policy: core.ProviderPolicy{
				Primary:  bucket,
				PickMode: core.PickModeBalance,
				Strict:   policy.Strict,
			},
			Project:  proj,
			Profiles: ps,
			Quotas:   quotas,
			Threads:  threads,
			Now:      now,
			Accounts: accounts,
		})
		if res.Found {
			return res.Entry, srcProf, srcAcct, true
		}
	}
	return core.ProviderEntry{}, srcProf, srcAcct, false
}

// collectAutoFallbackPeers returns sorted IDs among threadIDs that are
// currently waiting on quota (QuotaStopped || len(Held) > 0) and awake.
// Call without e.mu.
func (e *Engine) collectAutoFallbackPeers(threadIDs []string) []string {
	var out []string
	e.mu.Lock()
	for _, id := range threadIDs {
		th := e.threads[id]
		if th == nil || th.Asleep() {
			continue
		}
		if core.QuotaStopped(th) || len(th.Held) > 0 {
			out = append(out, id)
		}
	}
	e.mu.Unlock()
	slices.Sort(out)
	return out
}
