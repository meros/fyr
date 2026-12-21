package core

// Adapters (decision 0053): core speaks of work and its delivery; each
// place work lives says what of it is open and what it waits on. Core's
// rules (workDone, settle when merged, a delivery, the row's claims) ask
// the adapters and never read a pull request, a branch or a Run card
// themselves. TestForgeStaysBehindItsSeam keeps the forge's part in the
// forge files.

import (
	"slices"
	"time"
)

// The adapters' names: the Source of an OpenItem.
const (
	SourceForge = "forge" // pull requests, checks, reviews and merges on the forge (GitHub)
	SourceGit   = "git"   // branches git reads on this host
	SourceRun   = "run"   // Run cards: a command the owner runs on this host
)

// Adapter is one place a thread's work lives.
type Adapter interface {
	// Name is the adapter's Source.
	Name() string
	// Open lists the adapter's open work on t (OpenWork).
	Open(t *Thread) []OpenItem
	// Claims lists what t waits on in this adapter, each a kind of
	// ClaimOrder; on is the auto-merge setting (Claims).
	Claims(t *Thread, now time.Time, on func(repo string) bool) []Claim
}

// adapters are the adapters core asks, in the order OpenWork lists their
// items.
var adapters = []Adapter{forgeAdapter{}, gitAdapter{}, runAdapter{}}

// Adapters are the adapters core asks.
func Adapters() []Adapter { return slices.Clone(adapters) }

// adapterClaims are every adapter's claims on t.
func adapterClaims(t *Thread, now time.Time, on func(repo string) bool) []Claim {
	var out []Claim
	for _, a := range adapters {
		out = append(out, a.Claims(t, now, on)...)
	}
	return out
}

// claimRank is a kind's place in ClaimOrder.
func claimRank(kind string) int { return slices.Index(ClaimOrder, kind) }

// gitAdapter is git on this host: a pushed branch with no PR that has not
// landed is open work. It waits on nothing the row names.
type gitAdapter struct{}

func (gitAdapter) Name() string                                         { return SourceGit }
func (gitAdapter) Open(t *Thread) []OpenItem                            { return openBranchItems(t) }
func (gitAdapter) Claims(*Thread, time.Time, func(string) bool) []Claim { return nil }

// runAdapter is the Run cards: a command the agent asked the owner to run
// waits for the owner, and one the owner pressed Run on is work going on.
// A Run card is never open work: its wait is a claim.
type runAdapter struct{}

func (runAdapter) Name() string            { return SourceRun }
func (runAdapter) Open(*Thread) []OpenItem { return nil }
func (runAdapter) Claims(t *Thread, _ time.Time, _ func(string) bool) []Claim {
	var out []Claim
	if a := PendingRequest(t); a != nil {
		// V0.149 (5): a command the agent asked the owner to run.
		out = append(out, Claim{Kind: ClaimRunRequest, Side: SideYours, State: Blocked, Group: GroupApprove,
			Reason: "Run: " + a.Why, Word: "Run", Subject: a.Why})
	}
	if a := RunningRequest(t); a != nil {
		// V0.waiting-for-command: the command the owner pressed Run on runs.
		out = append(out, Claim{Kind: ClaimCommand, Side: SideMoving, State: Waiting, Reason: "Waiting for command: " + a.Why})
	}
	return out
}

// openBranch reports a change with no PR whose branch has commits of its
// own that git has not shown on its base: it follows a host record still in
// flight (V0.local-merge-landed (4)). In a project that merges without PRs
// it is what an open PR is elsewhere: git's part of OpenWork. The agent's
// own landed does not end it; the owner's done, dismiss or end does, and so
// does the agent's abandon.
func (c *Change) openBranch(t *Thread) bool {
	if c.HasForgeItem() || c.Observed == "" || c.Dismissed || c.IsDone() || c.Phase.Ended() {
		return false
	}
	if c.Phase.Reached(PhaseLanded) && c.PhaseBy != ByAgent {
		return false
	}
	i := slices.IndexFunc(t.Refs, func(x Ref) bool { return x.ID == c.Observed })
	return i >= 0 && !t.Refs[i].Ended
}
