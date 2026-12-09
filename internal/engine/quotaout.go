package engine

import (
	"log"
	"slices"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/quota"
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
	stamped := make([]string, 0, len(on))
	for _, x := range on {
		out := core.QuotaOut{Account: acct, Profile: x.profile, Until: *reset, From: t.ID}
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsQuota), Kind: core.KindQuotaOut, Thread: x.id, Args: core.QuotaOutArgs{Out: out}}); err != nil {
			log.Printf("thread %s: quota.out: %v", x.id, err)
			continue
		}
		stamped = append(stamped, x.id)
	}
	// Decision 0046 §5: enqueue only peers actively waiting on quota
	// (QuotaStopped || len(Held) > 0), never idle bystanders.
	if peers := e.collectAutoFallbackPeers(stamped); len(peers) > 0 {
		e.enqueueAutoFallback(peers...)
	}
}

// knownOut is the out record a new thread on profile starts with: the latest
// one a thread on its account holds, or nil. Call it without e.mu.
func (e *Engine) knownOut(profile string, now time.Time) *core.QuotaOut {
	acct := e.accountOf(profile)
	var best *core.QuotaOut
	e.mu.Lock()
	for _, th := range e.threads {
		if q := th.QuotaOut; q != nil && (q.Account == acct || (q.Account == "" && q.Profile == profile)) && q.Until.After(now) && (best == nil || q.Until.After(best.Until)) {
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

// EnrichQuota stamps Account (when missing) and the latest active OutUntil
// (> now) observed on this host onto a copy of sts (decision 0046).
// Call without e.mu.
func (e *Engine) EnrichQuota(sts []quota.Status) []quota.Status {
	if len(sts) == 0 {
		return sts
	}
	now := e.Now()
	outByAccount := map[string]time.Time{}
	outByProfile := map[string]time.Time{}
	e.mu.Lock()
	for _, th := range e.threads {
		if q := th.QuotaOut; q != nil && q.Until.After(now) {
			if q.Account != "" && q.Until.After(outByAccount[q.Account]) {
				outByAccount[q.Account] = q.Until
			}
			if q.Profile != "" && q.Until.After(outByProfile[q.Profile]) {
				outByProfile[q.Profile] = q.Until
			}
		}
		if core.QuotaStopped(th) {
			if r := core.QuotaReset(th.Failure); r != nil && r.After(now) {
				if th.Profile != "" && r.After(outByProfile[th.Profile]) {
					outByProfile[th.Profile] = *r
				}
			}
		}
	}
	e.mu.Unlock()
	for prof, until := range outByProfile {
		if acct := e.accountOf(prof); acct != "" && until.After(outByAccount[acct]) {
			outByAccount[acct] = until
		}
	}
	out := make([]quota.Status, len(sts))
	for i, st := range sts {
		st.Windows = append([]quota.Window(nil), st.Windows...)
		if st.Account == "" && e.AccountOf != nil {
			st.Account = e.AccountOf(st.Profile)
		}
		acct := st.Account
		if acct == "" {
			acct = e.accountOf(st.Profile)
		}
		var until time.Time
		if u := outByAccount[acct]; u.After(until) {
			until = u
		}
		if u := outByProfile[st.Profile]; u.After(until) {
			until = u
		}
		if st.OutUntil != nil && st.OutUntil.After(until) {
			until = *st.OutUntil
		}
		if until.After(now) {
			u := until.UTC()
			st.OutUntil = &u
		} else {
			st.OutUntil = nil
		}
		out[i] = st
	}
	return out
}

// ThreadMove is one thread of HandoverThreads: its id, and the model and
// effort it goes to ("" and nil: the target's default and the thread's
// effort, as the host picks for a handover alone).
type ThreadMove struct {
	ID     string
	Model  string
	Effort *string
}

// MoveResult says which threads HandoverThreads started to move, and why the
// others did not move.
type MoveResult struct {
	Moved   []string          `json:"moved"`
	Skipped map[string]string `json:"skipped,omitempty"`
}

// HandoverThreads moves a set of threads to one provider (V0.quota-account-out
// (3)): each goes down the one path as its own thread.handover from src, so
// each gets the guard, the rung and the record it would get alone. A thread
// already on profile stays. cmdID makes each thread's command idempotent.
// The owner's bulk Hand over calls it; an automatic move to a fallback
// provider can call it with its own source. Call it without e.mu.
func (e *Engine) HandoverThreads(src core.Source, actor, front, cmdID, profile string, moves []ThreadMove) MoveResult {
	res := MoveResult{Moved: []string{}}
	skip := func(id, why string) {
		if res.Skipped == nil {
			res.Skipped = map[string]string{}
		}
		res.Skipped[id] = why
	}
	for _, m := range moves {
		t, ok := e.Thread(m.ID)
		if !ok {
			skip(m.ID, "no such thread")
			continue
		}
		if t.Profile == profile {
			skip(m.ID, "it already runs on "+profile)
			continue
		}
		args := core.Args{"profile": profile}
		if m.Model != "" {
			args["model"] = m.Model
		}
		if m.Effort != nil {
			args["effort"] = *m.Effort
		}
		r := e.submit(core.Input{Source: src, Kind: "thread.handover", Thread: m.ID, Args: args, CmdID: cmdID + "/" + m.ID, Actor: actor, Front: front})
		if !r.OK {
			skip(m.ID, r.Error)
			continue
		}
		res.Moved = append(res.Moved, m.ID)
	}
	return res
}

// threadsHandover is the owner's threads.handover: the args read, then
// HandoverThreads.
func (e *Engine) threadsHandover(in core.Input, a core.Args) api.Reply {
	profile := a.Str("profile")
	if profile == "" {
		return api.Reply{Error: "profile is required", Status: 400}
	}
	raw, _ := a["threads"].([]any)
	var moves []ThreadMove
	for _, x := range raw {
		m, _ := x.(map[string]any)
		id, _ := m["id"].(string)
		if id == "" {
			return api.Reply{Error: "each of threads needs an id", Status: 400}
		}
		mv := ThreadMove{ID: id}
		mv.Model, _ = m["model"].(string)
		if eff, ok := m["effort"].(string); ok {
			mv.Effort = &eff
		}
		moves = append(moves, mv)
	}
	if len(moves) == 0 {
		return api.Reply{Error: "threads is required", Status: 400}
	}
	res := e.HandoverThreads(in.Source, in.Actor, in.Front, in.CmdID, profile, moves)
	return api.Reply{OK: true, Status: 200, Result: res}
}

// QuotaWaiters are the threads that wait on account's quota now
// (core.QuotaAccountOf), the set one Hand over moves. Call it without e.mu.
func (e *Engine) QuotaWaiters(account string) []string {
	now := e.Now()
	var out []string
	e.mu.Lock()
	for id, t := range e.threads {
		if account != "" && core.QuotaAccountOf(t, now) == account {
			out = append(out, id)
		}
	}
	e.mu.Unlock()
	slices.Sort(out)
	return out
}
