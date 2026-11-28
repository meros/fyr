package engine

import (
	"log"
	"time"

	"github.com/meros/fyr/internal/core"
)

// V0.quota-account-out: a quota stop with a reset marks the account out on
// every thread that runs on it, so they read one reset, keep the owner's
// messages for it, and can be handed over together.

// accountOf is the account a profile runs on. Call it without e.mu.
func (e *Engine) accountOf(profile string) string {
	if e.AccountOf != nil {
		if a := e.AccountOf(profile); a != "" {
			return a
		}
	}
	return profile
}

// markAccountOut runs after a reduce: when it left the thread stopped by the
// quota with a reset its account record does not know yet, every thread on
// the account (this one too) learns the account is out until then.
func (e *Engine) markAccountOut(p *applied) {
	if p.dto == nil || p.dto.Thread == nil || !core.QuotaStopped(p.dto.Thread) {
		return
	}
	t := p.dto.Thread
	reset := core.QuotaReset(t.Failure)
	now := e.Now()
	if reset == nil || !reset.After(now) {
		return
	}
	if q := t.QuotaOut; q != nil && q.Profile == t.Profile && !reset.After(q.Until) {
		return // known already, as late or later
	}
	acct := e.accountOf(t.Profile)
	type target struct{ id, profile string }
	var on []target
	e.mu.Lock()
	all := make([]target, 0, len(e.threads))
	for id, th := range e.threads {
		if th.ArchivedAt == nil {
			all = append(all, target{id, th.Profile})
		}
	}
	e.mu.Unlock()
	seen := map[string]string{} // profile → account, one AccountOf call each
	for _, x := range all {
		a, ok := seen[x.profile]
		if !ok {
			a = e.accountOf(x.profile)
			seen[x.profile] = a
		}
		if a == acct {
			on = append(on, x)
		}
	}
	for _, x := range on {
		out := core.QuotaOut{Account: acct, Profile: x.profile, Until: *reset, From: t.ID}
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsQuota), Kind: core.KindQuotaOut, Thread: x.id, Args: core.QuotaOutArgs{Out: out}}); err != nil {
			log.Printf("thread %s: quota.out: %v", x.id, err)
		}
	}
}

// knownOut is the out record a new thread on profile starts with: the latest
// one a thread on its account holds, or nil. Call it without e.mu.
func (e *Engine) knownOut(profile string, now time.Time) *core.QuotaOut {
	acct := e.accountOf(profile)
	var best *core.QuotaOut
	e.mu.Lock()
	for _, th := range e.threads {
		if q := th.QuotaOut; q != nil && q.Account == acct && q.Until.After(now) && (best == nil || q.Until.After(best.Until)) {
			c := *q
			best = &c
		}
	}
	e.mu.Unlock()
	if best != nil {
		best.Profile = profile
	}
	return best
}
