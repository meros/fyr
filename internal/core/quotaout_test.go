package core

import (
	"testing"
	"time"
)

// V0.quota-account-out: a thread whose own notice named an earlier reset waits
// for its account's later one, and the invariant reads that time too.
func TestQuotaWaitReadsTheAccountsReset(t *testing.T) {
	at := time.Date(2026, 11, 28, 13, 29, 0, 0, time.Local)
	th := &Thread{ID: "t_d", Profile: "agy", ActivityAt: at, Conversation: Conversation{
		Failure:  &Failure{Class: ClassQuota, Message: "Individual quota reached. Resets in 12m.", At: at},
		QuotaOut: &QuotaOut{Account: "a_1", Profile: "agy", Until: at.Add(28 * time.Minute), From: "t_a"},
	}}
	v := &View{SeenAt: at}
	now := at.Add(20 * time.Minute) // its own reset has passed, the account's has not
	if w := QuotaWaitText(th, now); w != "Out of quota until "+wakeClock(at.Add(28*time.Minute), now)+" · nothing to do" {
		t.Fatalf("wait %q", w)
	}
	if r := QuotaResumeAt(th); r == nil || !r.Equal(at.Add(28*time.Minute+QuotaResumeBuffer)) {
		t.Fatalf("resume %v", r)
	}
	th.Decisions = []Decision{{ID: "d1", Kind: DecisionAsk}} // not auto-continuable: the branch that read the own reset
	if p := checkQuotaMisclassified(th, v, now); p != "" {
		t.Fatalf("invariant: %s", p)
	}
}

// V0.quota-account-out (2): an idle thread on an out account holds its
// notices until the reset, then takes them.
func TestAccountOutHoldsNotices(t *testing.T) {
	at := time.Date(2026, 11, 28, 13, 29, 0, 0, time.Local)
	th := &Thread{ID: "t_b", Profile: "agy", ActivityAt: at, Conversation: Conversation{
		QuotaOut: &QuotaOut{Account: "a_1", Profile: "agy", Until: at.Add(28 * time.Minute)},
	}}
	if th.wakeableAt(at.Add(time.Minute)) {
		t.Fatal("a thread on an out account is wakeable")
	}
	if !th.wakeableAt(at.Add(29 * time.Minute)) {
		t.Fatal("still held after the reset")
	}
	if c := NextCheck(th, &View{}, at.Add(time.Minute)); c == nil || !c.Equal(at.Add(28*time.Minute+QuotaResumeBuffer)) {
		t.Fatalf("no clock to forget the record: %v", c)
	}
}
