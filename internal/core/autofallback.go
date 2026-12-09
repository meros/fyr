package core

import (
	"slices"
	"time"
)

// Decision 0046 §5 (V0.auto-quota-fallback, #761): automatic mid-thread quota
// fallback. Opt-in per project/group (QuotaFallback == "auto"), off by default.
const (
	// KindAutoFallback is the dedicated observed input kind for automatic
	// mid-thread quota fallback. Unlike owner thread.handover, it is Untouched
	// and never unsnoozes, never advances SeenAt, and never revives settled or
	// archived threads.
	KindAutoFallback = "thread.autoFallback"
	// MaxAutoFallbacks bounds consecutive automatic fallback hops without a
	// non-quota turn completion or owner action.
	MaxAutoFallbacks = 2
	// FallbackMinWait is the minimum quota reset wait before automatic fallback
	// moves a thread; shorter waits stay put for the reset.
	FallbackMinWait = 10 * time.Minute
)

// AutoFallbackArgs are KindAutoFallback's typed arguments.
type AutoFallbackArgs struct {
	Profile       string
	Model         string
	Effort        *string
	SourceAccount string
	TargetAccount string
	Reason        string
	Until         *time.Time
}

// QuotaResetUntil returns the effective reset time of a quota-stopped or
// held-for-quota thread: max(QuotaReset(t.Failure), t.QuotaOut.Until) when
// t.QuotaOut applies to t.Profile, or nil when no reset time is known.
// Using max across both ensures threads revived by holdSend (which clears
// t.Failure and keeps the reset in t.QuotaOut.Until) still respect FallbackMinWait.
func QuotaResetUntil(t *Thread) *time.Time {
	var best *time.Time
	if r := QuotaReset(t.Failure); r != nil {
		u := *r
		best = &u
	}
	if q := t.QuotaOut; q != nil && q.Profile == t.Profile && !q.Until.IsZero() {
		if best == nil || q.Until.After(*best) {
			u := q.Until
			best = &u
		}
	}
	return best
}

func init() {
	RegisterKind(&InputKind{
		Name:      KindAutoFallback,
		From:      observed,
		Untouched: true,
		Reduce:    reduceAutoFallback,
	})
}

func reduceAutoFallback(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[AutoFallbackArgs](in)
	if err != nil {
		return Result{}, err
	}
	t := r.T
	if t.Asleep() {
		return Result{}, reject(RejectUnavailable, "the thread is asleep")
	}
	if t.Running || t.Starting != nil || t.Handover != nil {
		return Result{}, reject(RejectUnavailable, "the thread is already active")
	}
	if len(t.Decisions) > 0 || PendingRequest(t) != nil || RunningRequest(t) != nil {
		return Result{}, reject(RejectUnavailable, "the thread has an open owner request")
	}
	if t.RunningTasks() > 0 {
		return Result{}, reject(RejectUnavailable, "the thread has running background tasks")
	}
	if !QuotaStopped(t) && len(t.Held) == 0 {
		return Result{}, reject(RejectUnavailable, "the thread is not waiting on quota")
	}
	if len(t.Outbox) > 0 && !QuotaStopped(t) {
		return Result{}, reject(RejectUnavailable, "the thread has unread messages")
	}
	if len(t.FallbackVisited) >= MaxAutoFallbacks {
		return Result{}, reject(RejectUnavailable, "automatic fallback limit reached")
	}
	if a.Profile == "" {
		return Result{}, reject(RejectBadArgs, "profile is required")
	}
	if a.Profile == t.Profile {
		return Result{}, reject(RejectBadArgs, "the thread already runs on %s", a.Profile)
	}
	srcAcct := a.SourceAccount
	if srcAcct == "" {
		srcAcct = t.Profile
	}
	dstAcct := a.TargetAccount
	if dstAcct == "" {
		dstAcct = a.Profile
	}
	if dstAcct == srcAcct || slices.Contains(t.FallbackVisited, dstAcct) {
		return Result{}, reject(RejectConflict, "target account already visited")
	}
	if !slices.Contains(t.FallbackVisited, srcAcct) {
		t.FallbackVisited = append(t.FallbackVisited, srcAcct)
	}
	t.Handover = &Handover{
		To:     a.Profile,
		Model:  a.Model,
		Effort: a.Effort,
		At:     now,
		Auto:   true,
	}
	ef := Effect{
		Kind:           EffectHandover,
		Profile:        a.Profile,
		Model:          a.Model,
		Effort:         a.Effort,
		AutoFallback:   true,
		NoBrief:        true,
		FallbackReason: a.Reason,
	}
	if a.Until != nil {
		u := a.Until.UTC()
		ef.FallbackUntil = &u
	}
	return Result{Effects: []Effect{ef}}, nil
}
