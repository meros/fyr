package core

// The forge's actions (decision 0053): the owner's PR commands from the PR
// tab (merge, re-run), their guards, and the built-in offers a change with
// a PR keeps (Merge, Re-run failed checks, Fix CI, Address review, Rebase).

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// noPRText is why a merge ask on c cannot be made, and what to do instead: its repository has no GitHub remote, or it has no
// pull request yet.
func noPRText(c *Change) string {
	if repo := RecordRepo(c); repo != "" && !strings.HasPrefix(repo, "github.com/") {
		return fmt.Sprintf("%q has no GitHub pull request to merge: its repository (%s) has no GitHub remote, so Fyr cannot merge it. Do not merge it yourself: say the work is done and the owner lands the branch; for a command they must run, call mcp__fyr__run_request.", c.Title, repo)
	}
	return fmt.Sprintf("%q has no GitHub pull request yet. Push the branch and open one (gh pr create), then ask again; Fyr links it by itself. If this project has no GitHub remote, Fyr cannot merge here: say the work is done and the owner lands the branch.", c.Title)
}

func needPR(a map[string]any) error {
	if pr, _ := a["pr"].(string); pr == "" {
		return errors.New("args.pr must be a GitHub pull request URL")
	}
	return nil
}

// prGuard is why a PR effect cannot run on args.pr now, or "".
// The change that has the PR decides (#32); a PR Fyr has no record of is left
// to GitHub, which the runner reads again.
func prGuard(merge bool) func(*Thread, map[string]any) string {
	return prGuardOpts(merge, true)
}

// prGuardOpts is prGuard with checkAfter controlling whether host-projected
// CondAfter blocks: true for every merge execution/press/availability check,
// false only when an agent submits a merge ask (so mergeGate holds CondPending
// asks in HeldAsks and closes CondFail asks with the dependency next step).
func prGuardOpts(merge, checkAfter bool) func(*Thread, map[string]any) string {
	return func(t *Thread, a map[string]any) string {
		if t.ArchivedAt != nil {
			return "The thread is archived"
		}
		url, _ := a["pr"].(string)
		if url == "" {
			return "No PR"
		}
		open, landed, conflict, changes, afterWhy := true, false, false, false, ""
		if c := changeByPR(t, url); c != nil {
			fails := func(typ CondType) bool { k := condition(c, typ); return k != nil && k.Status == CondFail }
			// unresolved threads alone do not stop the
			// owner's merge; the base's rules do that, read in the merge ask.
			open, conflict, changes = c.Phase.InFlight(), fails(CondConflict), fails(CondReview) && !threadsOnly(condition(c, CondReview))
			landed = c.landed()
			if merge && checkAfter {
				afterWhy = afterBlock(c)
			}
		}
		switch {
		case !open && landed:
			return AlreadyMergedPR
		case !open:
			return "The PR is not open"
		case merge && conflict:
			return "The PR has merge conflicts"
		case merge && changes:
			return "Changes requested"
		case merge && afterWhy != "":
			return afterWhy
		case merge:
			return headMoved(t, a)
		}
		return ""
	}
}

// The owner's PR commands from the PR tab are FyrEffects on a PR
// of the thread (#32): optional args.pr or args.change picks the PR, defaulting
// to the main PR. Their Available is the effect's guard across the thread's PRs.
func init() {
	for _, id := range []string{FyrMerge, FyrRerun} {
		fx := FyrEffects[id]
		args := func(t *Thread, a Args) (map[string]any, error) {
			ref := strings.TrimSpace(a.Str("pr"))
			if ref == "" {
				ref = strings.TrimSpace(a.Str("change"))
			}
			c := t.PRChange(ref)
			if ref != "" && (c == nil || c.PR == nil) {
				return nil, fmt.Errorf("%w: no such PR on this thread", ErrBadArgs)
			}
			if c != nil && c.PR != nil {
				return map[string]any{"pr": c.PR.URL}, nil
			}
			return map[string]any{}, nil
		}
		register(&OwnerCommand{Name: id, Label: fx.Label,
			Available: func(t *Thread, _ *View, _ time.Time) string {
				first := ""
				if c := t.PRChange(""); c != nil && c.PR != nil {
					if why := fx.Blocked(t, map[string]any{"pr": c.PR.URL}); why == "" {
						return ""
					} else {
						first = why
					}
				}
				for i := range t.Changes {
					c := &t.Changes[i]
					if c.PR == nil || c.Dismissed {
						continue
					}
					if why := fx.Blocked(t, map[string]any{"pr": c.PR.URL}); why == "" {
						return ""
					} else if first == "" {
						first = why
					}
				}
				if first != "" {
					return first
				}
				return "No PR"
			},
			Apply: func(t *Thread, _ *View, a Args, _ time.Time) (Result, error) {
				req, err := args(t, a)
				if err != nil {
					return Result{}, err
				}
				if m, ok := a["method"].(string); ok && id == FyrMerge {
					req["method"] = m
				}
				if h, ok := a["head"].(string); ok && id == FyrMerge {
					req["head"] = h // the head the PR tab showed
				}
				if err := fx.Check(req); err != nil {
					return Result{}, fmt.Errorf("%w: %v", ErrBadArgs, err)
				}
				if why := fx.Blocked(t, req); why != "" {
					return Result{}, &Rejection{Code: RejectUnavailable, Reason: why}
				}
				return Result{Effects: []Effect{{Kind: EffectRun, Allow: true, ByOwner: true, RunFx: &RunFx{Request: &EffectReq{Action: id, Args: req}}}}}, nil
			}})
	}
}

// armBuiltins arms the Rule that keeps the built-in actions of a change with
// a PR (#46): each time the change moves, change.builtins sets them again.
func armBuiltins(t *Thread, c *Change, now time.Time) {
	id := "builtins:" + c.ID
	if c.PR == nil || FindRule(t, id) != nil {
		return
	}
	ArmRule(t, Rule{ID: id, Purpose: PurposeBuiltins, About: c.ID, When: When{Kind: WhenMoved, Change: c.ID},
		Then: Then{Kind: KindBuiltins, Args: map[string]any{"change": c.ID}}, After: AfterKeep, CreatedBy: BySystem}, now)
}

// syncBuiltins is change.builtins: it sets the built-in actions of a code
// change with a PR from what Fyr observed: Merge while open; Re-run failed
// and Fix CI while checks fail; Address review while changes are requested;
// Rebase on a conflict; Investigate a failed production deploy.
func syncBuiltins(c *Change) {
	c.Offers = slices.DeleteFunc(c.Offers, func(a ActionSpec) bool { return a.By == ByObserved })
	add := func(a ActionSpec) {
		a.By = ByObserved
		a.Digest = a.digest()
		c.Offers = append(c.Offers, a)
	}
	is := func(typ CondType, status CondStatus) bool {
		k := condition(c, typ)
		return k != nil && k.Status == status
	}
	// a failed production deploy of a landed change.
	if c.Phase == PhaseLanded && is(CondDeploy, CondFail) {
		add(ActionSpec{ID: "fyr.deployfail", Label: "Investigate the failed deploy", Run: RunAgent, In: "this", Primary: true, Prompt: deployPrompt(c)})
	}
	pr := c.PRURL()
	if pr == "" || c.Phase != PhaseReview {
		return
	}
	failing, changesAsked, conflict := is(CondChecks, CondFail), is(CondReview, CondFail), is(CondConflict, CondFail)
	if failing {
		add(ActionSpec{ID: "fyr.rerun", Label: "Re-run failed checks", Run: RunFyr, Effect: FyrRerun})
		add(ActionSpec{ID: "fyr.fixci", Label: "Fix CI", Run: RunAgent, In: "this", Primary: true,
			Prompt: "CI failed on " + pr + ". Read the failed jobs (gh run view --log-failed), fix the cause and push; Fyr reads the new checks itself."})
	}
	if changesAsked {
		what := "The review of " + pr + " asks for changes."
		if k := condition(c, CondReview); threadsOnly(k) {
			what = pr + " has " + k.Reason + "."
		}
		add(ActionSpec{ID: "fyr.review", Label: "Address review", Run: RunAgent, In: "this", Primary: !failing,
			Prompt: what + " Read the unresolved review threads, address each one, push, and reply on each thread."})
	}
	if conflict {
		add(ActionSpec{ID: "fyr.rebase", Label: "Rebase", Run: RunAgent, In: "this",
			Prompt: "The PR " + pr + " has a merge conflict with its base. Rebase on the base, resolve the conflicts, run the tests, and push."})
	}
	if is(CondChecks, CondPending) {
		return // no Merge on the card while CI runs; the PR tab says why it waits
	}
	add(ActionSpec{ID: "fyr.merge", Label: "Merge", Run: RunFyr, Effect: FyrMerge, Primary: !failing && !changesAsked && !conflict})
}

// thread.dismissPR: the owner dismisses a closed or merged PR (#32).
func init() {
	register(&OwnerCommand{Name: "thread.dismissPR", Label: "Dismiss PR",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			hasPR := false
			for i := range t.Changes {
				c := &t.Changes[i]
				if c.PR == nil || c.Dismissed {
					continue
				}
				hasPR = true
				if !c.PR.Open() {
					return ""
				}
			}
			if !hasPR {
				return "No PR"
			}
			return "The PR is still open"
		},
		// #32: the change keeps its record and is never shown as an
		// active PR again. Optional pr/change selects which PR to dismiss; if
		// it was the main change, another non-dismissed PR becomes main.
		Apply: func(t *Thread, _ *View, a Args, _ time.Time) (Result, error) {
			ref := strings.TrimSpace(a.Str("pr"))
			if ref == "" {
				ref = strings.TrimSpace(a.Str("change"))
			}
			c := t.PRChange(ref)
			if c == nil || c.PR == nil {
				return Result{}, reject(RejectUnavailable, "No PR")
			}
			if c.Dismissed {
				return Result{}, reject(RejectUnavailable, "The PR is already dismissed")
			}
			if c.PR.Open() {
				return Result{}, reject(RejectUnavailable, "The PR is still open")
			}
			c.Dismissed = true
			if t.MainChange == c.ID {
				if next := t.nextPRChange(c.ID); next != nil {
					t.MainChange = next.ID
				} else {
					t.MainChange = ""
				}
			}
			return Result{}, nil
		}})
}
