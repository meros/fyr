package core

import (
	"slices"
	"strings"
	"time"
)

// Merged to live (SPEC 0.5 V0.66): GitHub Deployments of a merged PR's merge
// commit move its change to live, and failed checks' annotations ride on the
// change while the PR is open.

// Annotation is a check run's annotation on the PR's head commit.
type Annotation struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	EndLine int    `json:"endLine,omitempty"`
	Level   string `json:"level"` // failure, warning, notice
	Message string `json:"message"`
	Title   string `json:"title,omitempty"`
	Check   string `json:"check"`
}

// Deployment is the newest deployment of one environment and its newest
// status: success, inactive, failure, error, cancelled (its run was
// cancelled and no later deploy holding the change has ended:
// V0.deploy-cancelled-not-failed), or a pending state.
type Deployment struct {
	Env        string
	Production bool
	State      string
	URL        string // the environment URL
	LogURL     string
}

// DeployObs is one read of a merge commit's deployments. None: the repo has
// no deployment at all.
type DeployObs struct {
	None        bool
	Deployments []Deployment
	// Probe: the read is a stage probe's (V0.project-playbook), not
	// GitHub's.
	Probe bool
}

// DeployRef is one watched merge commit for the poller. First: read the
// repo's newest deployments, so a repo without any costs one call.
type DeployRef struct {
	Change, Repo, SHA string
	First             bool
	// Since is the merge; the poller reads less often as the watch ages
	// (V0.173).
	Since time.Time
}

const (
	watchNoDeploy = 24 * time.Hour
	watchMax      = 7 * 24 * time.Hour
)

// The deploy watch (#46) is a Rule of the thread about a landed change: the
// deployments observer reads its merge commit while it is armed, and it
// ends when the change is live, the production deploy failed, the change
// ended (#48), or its time limit passes: 24 hours without a deployment of
// the commit, 7 days with one. A repo without any deployment ends it at the
// first read.
func deployRuleID(changeID string) string { return PurposeDeploy + ":" + changeID }

func deployLimit(since time.Time, seen bool) When {
	limit := watchNoDeploy
	if seen {
		limit = watchMax
	}
	at := since.Add(limit)
	return When{Kind: WhenAt, At: &at}
}

func deployWhen(c *Change, since time.Time, seen bool) When {
	return Any(When{Kind: WhenReached, Change: c.ID, Phase: PhaseLive},
		When{Kind: WhenCondition, Change: c.ID, Type: CondDeploy, Status: CondFail},
		deployLimit(since, seen),
		When{Kind: WhenEnded, Change: c.ID})
}

// deploySeen reports a deployment of the change observed: a deploy
// condition.
func deploySeen(c *Change) bool {
	return slices.ContainsFunc(c.Conditions, func(k Condition) bool {
		return k.Type == CondDeploy || strings.HasPrefix(string(k.Type), condDeployPrefix)
	})
}

// DeployWatches are the merge commits of the thread to read deployments of:
// its armed deploy Rules that do not end at now.
func DeployWatches(t *Thread, now time.Time) []DeployRef { return deployWatches(t, now, false) }

// ProbeWatches are the merge commits a project's stage probes are run for
// (V0.project-playbook): every armed deploy Rule, also one whose repo has no
// GitHub deployment.
func ProbeWatches(t *Thread, now time.Time) []DeployRef { return deployWatches(t, now, true) }

func deployWatches(t *Thread, now time.Time, probes bool) []DeployRef {
	var out []DeployRef
	for _, r := range RulesOf(t, PurposeDeploy) {
		if r.Status != RuleArmed || r.Observe == nil || r.When.eval(t, r.Armed, now) == yes {
			continue
		}
		if r.Observe.NoRemote && !probes {
			continue
		}
		out = append(out, DeployRef{Change: r.About, Repo: r.Observe.Repo, SHA: r.Observe.SHA, First: !r.Observe.Read, Since: r.Observe.Since})
	}
	return out
}

// IsProduction reports a production environment by the deployment's flag or
// its name.
func IsProduction(env string, flag bool) bool {
	e := strings.ToLower(strings.TrimSpace(env))
	return flag || e == "production" || e == "prod"
}

// ChangeDeployObserved writes one read of deployments into the change.
// probes: the project has stage probes, so a repo without any deployment
// keeps the watch for them and is not read again (V0.project-playbook).
func ChangeDeployObserved(t *Thread, changeID string, d DeployObs, probes bool, now time.Time) {
	c := FindChange(t, changeID)
	r := FindRule(t, deployRuleID(changeID))
	if c == nil || r == nil || r.Observe == nil || c.Phase != PhaseLanded {
		return
	}
	if d.None {
		r.Observe.Read = true
		if probes {
			r.Observe.NoRemote = true
			return
		}
		DropRules(t, func(x Rule) bool { return x.ID == r.ID })
		return
	}
	if !d.Probe {
		r.Observe.Read = true
	}
	if len(d.Deployments) > 0 && !deploySeen(c) { // seen: the limit is 7 days
		r.When = deployWhen(c, r.Observe.Since, true)
	}
	for _, x := range d.Deployments {
		prod := IsProduction(x.Env, x.Production)
		typ := CondDeploy
		if !prod {
			typ = CondDeployTo(x.Env)
		}
		switch x.State {
		case "success", "inactive":
			setCondition(c, typ, CondOK, "", ByObserved, now)
			// V0.project-playbook: every stage's address is kept, so the
			// change says where it can be looked at.
			if u := firstOf(x.URL, x.LogURL); u != "" && (prod || x.URL != "") {
				addEvidence(c, Evidence{Kind: "deployment", URL: u, Title: x.Env})
			}
			if prod {
				setPhase(t, c, PhaseLive, ByObserved, now)
			}
		case "failure", "error":
			if prod {
				if k := condition(c, typ); k == nil || k.Status != CondFail {
					t.ActivityAt = now
				}
				if x.LogURL != "" {
					addEvidence(c, Evidence{Kind: "deploy-log", URL: x.LogURL, Title: x.Env})
				}
			}
			setCondition(c, typ, CondFail, "deploy to "+x.Env+" failed", ByObserved, now)
		case "cancelled":
			// V0.deploy-cancelled-not-failed: GitHub cancelled the run for
			// a newer one; the next deploy that holds the change decides.
			setCondition(c, typ, CondPending, "deploy to "+x.Env+" cancelled for a newer one", ByObserved, now)
		default:
			setCondition(c, typ, CondPending, "deploying to "+x.Env, ByObserved, now)
		}
	}
	c.UpdatedAt = now
}

func firstOf(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// SelfDeployCandidates are the thread's landed code changes in repo (the
// git observer's form, github.com/owner/name) with a merged PR's merge
// commit: what a self-deploy of repo may have made live (V0.82). The host
// asks git which of them the build holds.
func SelfDeployCandidates(t *Thread, repo string) []DeployRef {
	var out []DeployRef
	for i := range t.Changes {
		c := &t.Changes[i]
		if selfDeployable(c, repo) {
			sha, _ := c.LandedCommit()
			out = append(out, DeployRef{Change: c.ID, Repo: repo, SHA: sha})
		}
	}
	return out
}

func selfDeployable(c *Change, repo string) bool {
	if sha, _ := c.LandedCommit(); c.Kind != KindCode || c.Phase != PhaseLanded || sha == "" || repo == "" {
		return false
	}
	return slices.ContainsFunc(c.Targets, func(x string) bool {
		r, ok := strings.CutPrefix(x, "repo:")
		return ok && strings.EqualFold(r, repo)
	})
}

// ChangesSelfDeployed moves the changes a self-deploy's build holds to live
// (V0.82): observed, with the condition deploy ok and the build as
// evidence. A change that is no longer landed, or that the owner ended,
// stays.
func ChangesSelfDeployed(t *Thread, a SelfDeployedArgs, now time.Time) {
	for _, id := range a.Changes {
		c := FindChange(t, id)
		if c == nil || c.Kind != KindCode || c.Phase != PhaseLanded || CanWrite(FieldChangePhase, ByObserved, c.PhaseBy, "") != nil {
			continue
		}
		setCondition(c, CondDeploy, CondOK, "", ByObserved, now)
		if a.Build != "" {
			addEvidence(c, Evidence{Kind: "build", Title: a.Build})
		}
		setPhase(t, c, PhaseLive, ByObserved, now)
		c.UpdatedAt = now
	}
}

const (
	KindDeployObserved = "deploy.observed"
	KindSelfDeployed   = "deploy.self" // V0.82
)

type (
	DeployObservedArgs struct {
		Change string
		Obs    DeployObs
		// Probes: the thread's project has stage probes Fyr runs
		// (V0.project-playbook), so a repo without any GitHub deployment
		// keeps its watch.
		Probes bool
	}
	// SelfDeployedArgs are the changes of a thread whose merge commit is in
	// the build a self-deploy made live (V0.82).
	SelfDeployedArgs struct {
		Build   string
		Changes []string
	}
)

func init() {
	RegisterKind(&InputKind{Name: KindDeployObserved, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
		a, err := argsOf[DeployObservedArgs](in)
		if err == nil {
			ChangeDeployObserved(r.T, a.Change, a.Obs, a.Probes, now)
		}
		return Result{}, err
	}})
	RegisterKind(&InputKind{Name: KindSelfDeployed, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
		a, err := argsOf[SelfDeployedArgs](in)
		if err == nil {
			ChangesSelfDeployed(r.T, a, now)
		}
		return Result{}, err
	}})
}
