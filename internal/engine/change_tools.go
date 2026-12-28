package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// The change tools (decision 0018): one family for every
// change an agent makes or asks for. Git and GitHub are observed without
// them; the tools add intent, grouping and asks.

// mergeAskReadWait is how long a merge ask waits for its fresh read of the PR; after it, the ask goes by the last read.
const mergeAskReadWait = 10 * time.Second

// readPRForMergeAsk reads the thread's PRs before an agent's merge ask is
// judged. An agent asks right after it pushes, and the poller's last
// read can be from before the push: a conflict the push resolved, and the old
// head the ask would be bound to.
func (e *Engine) readPRForMergeAsk(ctx context.Context, th string) {
	if e.RefreshPR == nil {
		return
	}
	c, cancel := context.WithTimeout(ctx, mergeAskReadWait)
	defer cancel()
	e.RefreshPR(c, th)
}

const changeRef = "The change: its id (c_…), its key, its PR URL, owner/repo#N, or #N when one change of this thread has that PR."

// The tool descriptions of decision 0024 section 7 (code changes only).
const (
	ChangeOpenDesc    = "Start a code change in its own git worktree (worktree: true, branch, repo?, project?, after?): Fyr makes the worktree, returns its path and watches it. Or give Fyr a card for a code change it cannot see by itself: a branch you pushed some other way, or a PR you did not open with gh pr create. Fyr makes cards for your pushes and PRs itself. The same key, PR or branch returns the same change. Only code: a write the owner must approve (an apply, a deploy, a migration) is run_request; a document or a design to approve is ask."
	ChangeUpdateDesc  = "Tell Fyr what only you know about a code change. Send only what changed; send nothing when nothing moved. Fyr reads PR state, checks, reviews, conflicts and the pushed head itself; if you send one of these, Fyr replies with the value it reads. abandoned takes the card off the board."
	ChangeRequestDesc = "Ask the owner for an effect Fyr runs: the one way to ask for a merge or a Fyr deploy. It returns at once; the answer comes later as a [Fyr] line. The same open ask made again returns the one already open. ask \"merge\" {change: the change, or the PR URL, args?: {method: squash|merge|rebase, head?: <commit SHA, default the head Fyr reads now>, sensitive?: <why, in a few words>, done?: <what you did for its precondition, with proof>}}: ask right after you push; Fyr shows the ask to the owner when CI is green on that head, closes it and tells you when CI fails or GitHub cannot merge, and merges the head the owner saw; never run gh pr merge. Give sensitive (for example \"promotes to production\") when the merge needs the owner's deliberate press, such as a production promotion, a migration or a release: Fyr then never merges it by the repo's auto-merge setting and shows the reason in red; a PR with the GitHub label \"sensitive\" counts the same. A merge you mark sensitive also needs done: do its precondition first (a backup, a migration check; run_request when the owner must run it), then ask with done saying what you did and its proof, for example \"DB backup taken: Run card <id> exited 0\"; without done Fyr refuses the ask and shows nothing. With a merge ask give brief, so the owner can decide from the card alone: what (one line in the owner's terms, not the code's), risk (low, medium or high) and riskWhy (one line), lookAt (1-3 places in the diff worth reading: file, lines, why; Fyr folds those hunks into the card), verified (what you actually ran: the tests, the app locally, dev) and evidence (attachments from show, for a UI change before/after shots: label \"before\" or \"after\", pair \"desktop\" or \"phone\"). Fyr adds what it reads itself (CI, review, diff size, kinds of files, sensitive paths): do not repeat those. A low risk brief makes a one-line card; asking again with a newer brief updates the open card. Every merge ask requires exactly one post-merge intent: settle: true when the PR is your last work and nothing is left once it lands (Fyr then does what settle_request would when it lands, and does not wake you for the merge's success; a merge that fails, is declined or closes on red CI or a review still wakes you and drops it); then: \"<stage>\" (a stage of the project's playbook) when your next step after the merge is a check on that stage (the merge's success does not wake you, and Fyr wakes you once when the change reaches the stage, fails there, or after 1 h; a merge that does not happen drops it and wakes you as before); or after: \"<short next step>\" when you have concrete follow-up work right after the PR lands (for example \"cut release tag and verify next build\" or \"open cleanup PR\"; Fyr wakes you on merge and shows why the thread stays open). A declined merge says why: Not yet (wait for the owner or a new head) or a change the owner wants (make it, then ask again on the new head); never post a card or ask after a decline to ask why. ask \"fyr.deploy\" {args: {} or {dir: <Fyr checkout>, tests?: true}}, only from a thread on Fyr's own repo, no change needed: Fyr updates itself when CI publishes a green commit on main, so do not ask after a merge; args {} installs the newest CI release now; dir builds that checkout and switches to it to try it, which waits for the owner's press."
	PRCreateDesc      = "Open a GitHub pull request for a pushed branch in this thread's repo or one of its change worktrees, and link it to the change card immediately. Preferred over shelling out to gh pr create (never blocked by CLI permission classifiers and needs no temp files). Call change_request {change, ask: \"merge\", settle: true} (or then / after) right after when the PR is ready to merge."
)

// revisionArgs is a change's revision as change_update and change_open take it.
type revisionArgs struct {
	ID      string `json:"id" mcp:"required" desc:"A commit SHA."`
	Summary string `json:"summary" desc:"One line: what this version changes."`
	URL     string `json:"url" desc:"A link to this version."`
}

// evidenceArgs is one item of change_update's evidence.
type evidenceArgs struct {
	Kind       string `json:"kind" mcp:"required" desc:"log, preview, pr, other"`
	URL        string `json:"url" desc:"A link."`
	Attachment string `json:"attachment" desc:"A Fyr attachment id (from show)."`
	Title      string `json:"title" desc:"A short label."`
}

type changeUpdateArgs struct {
	Change     string  `json:"change" mcp:"required"`
	Phase      string  `json:"phase"`
	Label      *string `json:"label" mcp:"raw" desc:"A word for where it is that Fyr cannot read, for example \"waits for the API PR\"."`
	Conditions []struct {
		Type   string `json:"type" mcp:"required" desc:"What the fact is about: tests, lint, a local check, …"`
		Status string `json:"status" mcp:"required"`
		Reason string `json:"reason" desc:"One line, mainly for fail and pending."`
	} `json:"conditions"`
	Revision *revisionArgs  `json:"revision"`
	Evidence []evidenceArgs `json:"evidence"`
}

type changeOpenArgs struct {
	Key       string        `json:"key" desc:"A stable name, unique in this thread, for example \"api:retry-backoff\". The same key returns the same change. With pr, the PR names it."`
	Kind      string        `json:"kind" desc:"code, the default: Fyr tracks no other changes."`
	Title     string        `json:"title" mcp:"required" desc:"One line for the owner: what changes."`
	Targets   []string      `json:"targets" desc:"Where it lands, as kind:name, for example \"repo:github.com/o/r\"."`
	Branch    string        `json:"branch" desc:"The git branch. A branch or a pr is required."`
	PR        string        `json:"pr" desc:"A GitHub PR URL; Fyr watches its checks and reviews."`
	Group     string        `json:"group" desc:"A name shared by changes that belong together, for example one feature across several repos."`
	After     []string      `json:"after" desc:"Changes this one builds on: by id or key in this thread (with worktree, a same-repo change starts the new branch from its branch), or a workspace reference (<thread>/<change>, <project>:<branch>, or <owner/repo>#<N>) to enforce cross-repo/cross-thread merge order."`
	Worktree  bool          `json:"worktree" desc:"true: Fyr makes a git worktree of repo (or project) on branch for this change and returns its path. Work there, and give that path to a subagent that works on the change."`
	Workspace bool          `json:"workspace" mcp:"hidden"`
	Repo      string        `json:"repo" desc:"With worktree: the folder of the repo, absolute or relative to the thread's folder. Default: the thread's folder."`
	Project   string        `json:"project" desc:"With worktree: a project name or id on this host whose folder is the target repo (alternative to repo)."`
	Revision  *revisionArgs `json:"revision"`
}

type changeRequestArgs struct {
	Change string         `json:"change"`
	Ask    string         `json:"ask" mcp:"required"`
	Args   map[string]any `json:"args"`
	Reason string         `json:"reason" desc:"One sentence for the owner: why now."`
	Settle bool           `json:"settle" desc:"Only with ask \"merge\" (pass exactly one of settle, then, or after): true when nothing is left for you once the PR lands; Fyr then acts as if you called settle_request at the landing, and the merge's success does not wake you."`
	Then   string         `json:"then" desc:"Only with ask \"merge\" (pass exactly one of settle, then, or after): the playbook stage (for example \"dev\") whose check is your next step once the PR lands. The merge's success then does not wake you; Fyr wakes you once, when the change reaches that stage, fails there, or after 1 h."`
	After  string         `json:"after" desc:"Only with ask \"merge\" (pass exactly one of settle, then, or after): a short description of what you will do right after the PR lands, for example \"cut release tag and verify next build\" or \"open cleanup PR\". Fyr wakes you on merge and shows why the thread stays open."`
	Brief  *briefArgs     `json:"brief" desc:"Only with ask \"merge\": what the owner needs to decide from the card alone. All fields optional."`
}

type prCreateArgs struct {
	Title     string   `json:"title" mcp:"required" desc:"Pull request title."`
	Body      string   `json:"body" mcp:"required" desc:"Pull request description (Markdown)."`
	Change    string   `json:"change" desc:"Optional: the change id or key to link this PR to; defaults dir to its worktree and head to its branch."`
	Dir       string   `json:"dir" desc:"Optional: repo or worktree directory (absolute or relative to the thread's folder). Defaults to the change's worktree or the thread's folder."`
	Head      string   `json:"head" desc:"Optional: pushed branch name. Defaults to the change's branch or the checkout's current branch."`
	Base      string   `json:"base" desc:"Optional: target base branch. Defaults to the repo's default branch."`
	Draft     bool     `json:"draft" desc:"Open as a draft pull request."`
	Labels    []string `json:"labels" desc:"Optional labels to apply."`
	Reviewers []string `json:"reviewers" desc:"Optional GitHub logins to request review from."`
}

func (e *Engine) changeTools(s *mcp.Server) {
	s.Add(mcp.Typed(toolname.ChangeUpdate, ChangeUpdateDesc, func(_ context.Context, th string, a changeUpdateArgs) (string, error) {
		out, err := e.changeInput(th, core.KindChangeUpdate, core.ChangeUpdateArgs{Change: a.Change, Update: updateArg(a), Revision: revisionArg(a.Revision), Evidence: evidenceArg(a.Evidence)})
		if err != nil {
			return "", err
		}
		return updateReply(out), nil
	}, mcp.Describe("change", changeRef), mcp.Enum("phase", core.Phases()...), mcp.Enum("conditions.status", core.CondStatuses()...)))
	s.Add(mcp.Typed(toolname.ChangeOpen, ChangeOpenDesc, func(ctx context.Context, th string, a changeOpenArgs) (string, error) {
		o := core.ChangeOpen{Key: a.Key, Kind: core.ChangeKind(a.Kind), Title: a.Title, Branch: a.Branch, Group: a.Group,
			Targets: nonEmpty(a.Targets), After: nonEmpty(a.After), Revision: revisionArg(a.Revision)}
		pr := a.PR
		if pr != "" {
			var ok bool
			if pr, ok = core.CanonicalPR(pr); !ok {
				return "", errors.New("pr must be a GitHub pull request URL")
			}
			prRepo, prN, _ := core.ParsePR(pr)
			o.Evidence = append(o.Evidence, core.Evidence{Kind: "pr", URL: pr, Title: fmt.Sprintf("#%d", prN)})
			if prRepo != "" && strings.Count(prRepo, "/") == 1 {
				o.Targets = append(o.Targets, "repo:github.com/"+prRepo)
			}
			if o.Key == "" { // the PR names the change
				o.Key = core.PRKey(prRepo, prN)
			}
		}
		wantWorktree := a.Worktree || a.Workspace
		var crossDeps []core.ChangeRef
		var stackFrom string
		var targetDir string
		if t, ok := e.Thread(th); ok {
			var dirErr error
			targetDir, dirErr = resolveChangeDir(e, t.Cwd, a.Repo, a.Project)
			if dirErr != nil && (wantWorktree || a.Project != "" || a.Repo != "") {
				return "", dirErr
			}
			inWorkspace := e.goalOf(th) != nil
			if len(o.After) > 0 {
				resolvedAfter := make([]string, 0, len(o.After))
				for i, ref := range o.After {
					if b := core.FindChange(&t, ref); b != nil {
						sameRepo := changeInSameRepo(&t, b, targetDir)
						if i == 0 && wantWorktree && sameRepo {
							if b.Branch == "" {
								return "", fmt.Errorf("change %s has no branch to build on", b.ID)
							}
							stackFrom = b.Branch
						}
						if !sameRepo && inWorkspace {
							crossDeps = append(crossDeps, core.ChangeRef{Thread: th, Change: b.ID})
						}
						resolvedAfter = append(resolvedAfter, b.ID)
						continue
					}
					if inWorkspace {
						depRef, err := resolveWorkspaceChange(e, th, ref, false)
						if err != nil {
							return "", err
						}
						crossDeps = append(crossDeps, depRef)
						resolvedAfter = append(resolvedAfter, depRef.String())
						continue
					}
					if wantWorktree && i == 0 {
						return "", core.NoChange(ref)
					}
					resolvedAfter = append(resolvedAfter, ref)
				}
				o.After = resolvedAfter
			}
		}
		if wantWorktree {
			if err := openWorkspaceFrom(e, ctx, th, a.Repo, a.Project, stackFrom, &o); err != nil {
				return "", err
			}
		} else if a.Project != "" || a.Repo != "" {
			if t, ok := e.Thread(th); ok {
				if o.Key == "" && o.Branch != "" {
					o.Key = defaultChangeKey(&t, targetDir, a.Repo, a.Project, o.Branch)
				}
			}
		}
		r, err := e.changeInput(th, core.KindChangeOpen, core.ChangeOpenArgs{Open: o, PR: pr})
		if err != nil {
			return "", err
		}
		if len(crossDeps) > 0 {
			if gid, _, ok := e.GoalOf(th); ok {
				for _, up := range crossDeps {
					if err := e.ApplyGoal(th, gid, core.KindGoalDep, core.Args{
						"fromThread":  th,
						"fromChange":  r.Change.ID,
						"afterThread": up.Thread,
						"afterChange": up.Change,
					}); err != nil {
						return "", err
					}
				}
			}
		}
		if pr != "" && e.OnPR != nil {
			e.OnPR(th)
		}
		c, made := r.Change, r.New
		verb := "Opened"
		if !made {
			verb = "Found"
		}
		out := fmt.Sprintf("%s change %s %q · %s. Fyr shows it in the thread's Changes tab. Report what only you know with change_update, and ask the owner with change_request.", verb, c.ID, c.Title, phaseText(c))
		if wantWorktree && c.Workspace != nil {
			out += " " + workspaceText(c.Workspace)
		}
		return out, nil
	}, mcp.Enum("kind", core.OpenKinds()...)))

	s.Add(mcp.Typed(toolname.ChangeRequest, ChangeRequestDesc, func(ctx context.Context, th string, a changeRequestArgs) (string, error) {
		ask := core.ChangeAsk(a.Ask)
		args := a.Args
		if args == nil {
			args = map[string]any{}
		}
		if err := canonicalArgs(args); err != nil {
			return "", err
		}
		if ask == core.AskMerge {
			e.readPRForMergeAsk(ctx, th)
		}
		settle := a.Settle
		then, err := e.thenStage(th, a.Change, a.Then)
		if err != nil {
			return "", err
		}
		after := a.After
		brief := briefArg(a.Brief)
		var facts *core.MergeFacts
		if ask == core.AskMerge {
			facts = e.mergeFacts(ctx, th, a.Change, args, brief)
		}
		out, err := e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindChangeRequest, Thread: th,
			Args: core.ChangeRequest{ID: NewID("d_"), Change: a.Change, Ask: ask, Args: args, Reason: a.Reason,
				FyrRepo: ask == core.AskFyrDeploy && e.onFyrRepo(th), Settle: settle, SettleAuto: settle && e.SettlesOnRequest(th), Then: then, After: after,
				Elsewhere: e.otherMergeAsks(th, ask), Brief: brief, Facts: facts}})
		if err != nil {
			return "", err
		}
		r := out.(core.ChangeRequestReply)
		afterText := ""
		if r.Change != nil {
			afterText = r.Change.AfterOnLand
		}
		if s := e.heldReply(th, r.ID); s != "" {
			return s + settleNote(settle) + thenNote(then) + afterNote(afterText), nil
		}
		what := "deploy Fyr"
		if r.Change != nil {
			what = fmt.Sprintf("%s %q", ask, r.Change.Title)
		}
		if o := r.Elsewhere; o != nil {
			return fmt.Sprintf("Not asked again: thread %s already asks the owner to merge this PR at %s (ask %s), and one card is enough. The owner's answer goes to that thread; Fyr tells you here when the PR merges, its CI fails or its head moves. Do not ask again or merge another way.", o.Thread, shortHead(o.Head), o.ID), nil
		}
		nudge := briefNudge(facts, brief)
		if r.Again {
			if r.Rebriefed {
				return fmt.Sprintf("Already asked: the owner has your ask to %s, and its card now shows your newer brief. The answer arrives in a later message starting with [Fyr]; do not ask again or do it another way.", what) + settleNote(settle) + thenNote(then) + afterNote(afterText) + nudge, nil
			}
			return fmt.Sprintf("Already asked: the owner has your ask to %s. The answer arrives in a later message starting with [Fyr]; do not ask again or do it another way.", what) + settleNote(settle) + thenNote(then) + afterNote(afterText) + nudge, nil
		}
		return fmt.Sprintf("Asked the owner to %s. The answer arrives in a later message starting with [Fyr]. Continue with other work or end your turn; do not do it another way meanwhile.", what) + settleNote(settle) + thenNote(then) + afterNote(afterText) + nudge, nil
	}, mcp.Describe("change", changeRef+" Not needed for fyr.deploy."), mcp.Enum("ask", core.ChangeAsks()...), mcp.Enum("brief.risk", core.RiskLow, core.RiskMedium, core.RiskHigh)))

	s.Add(mcp.Typed(toolname.PRCreate, PRCreateDesc, func(ctx context.Context, th string, a prCreateArgs) (string, error) {
		if e.Forge == nil {
			return "", errors.New("this host cannot open GitHub pull requests")
		}
		t, ok := e.Thread(th)
		if !ok {
			return "", errors.New("no such thread")
		}
		var ch *core.Change
		if ref := a.Change; ref != "" {
			ch = core.FindChange(&t, ref)
			if ch == nil {
				return "", core.NoChange(ref)
			}
		}
		rawDir := a.Dir
		if rawDir == "" && ch != nil && ch.Workspace != nil {
			rawDir = ch.Workspace.Path
		}
		dir, err := allowedPRDir(t, rawDir)
		if err != nil {
			return "", err
		}
		head := a.Head
		if head == "" && ch != nil {
			head = ch.Branch
		}
		// If no change was named explicitly, match a change whose worktree is dir.
		if ch == nil {
			for i := range t.Changes {
				if ws := t.Changes[i].Workspace; ws != nil && filepath.Clean(ws.Path) == dir {
					ch = &t.Changes[i]
					if head == "" {
						head = ch.Branch
					}
					break
				}
			}
		}
		req := PRCreate{
			Dir:       dir,
			Title:     a.Title,
			Body:      a.Body,
			Head:      head,
			Base:      a.Base,
			Draft:     a.Draft,
			Labels:    nonEmpty(a.Labels),
			Reviewers: nonEmpty(a.Reviewers),
		}
		url, err := e.Forge.CreatePR(ctx, req)
		if err != nil {
			return "", err
		}
		prRepo, prN, _ := core.ParsePR(url)
		o := core.ChangeOpen{
			Kind:   core.KindCode,
			Title:  req.Title,
			Branch: head,
			Evidence: []core.Evidence{
				{Kind: "pr", URL: url, Title: fmt.Sprintf("#%d", prN)},
			},
		}
		if prRepo != "" && strings.Count(prRepo, "/") == 1 {
			o.Targets = append(o.Targets, "repo:github.com/"+prRepo)
		}
		if ch != nil {
			o.Key = ch.Key
		} else {
			o.Key = core.PRKey(prRepo, prN)
		}
		r, err := e.changeInput(th, core.KindChangeOpen, core.ChangeOpenArgs{Open: o, PR: url})
		if err != nil {
			return "", fmt.Errorf("PR opened at %s, but linking failed: %w", url, err)
		}
		if e.OnPR != nil {
			e.OnPR(th)
		}
		return fmt.Sprintf("Opened pull request %s (change %s %q). Fyr is watching its checks; call change_request {change: %q, ask: \"merge\"} now if it is ready to merge.", url, r.Change.ID, r.Change.Title, r.Change.ID), nil
	}))
}

// changeInput sends a change tool's Input and returns the change it
// touched.
func (e *Engine) changeInput(th, kind string, args any) (core.ChangeReply, error) {
	out, err := e.Apply(core.Input{Source: core.FromAgent, Kind: kind, Thread: th, Args: args})
	if err != nil {
		return core.ChangeReply{}, err
	}
	return out.(core.ChangeReply), nil
}

func phaseText(c core.Change) string {
	s := string(c.Phase)
	if c.PhaseBy == core.ByAgent && c.Phase != core.PhaseWorking {
		s += " (reported)"
	}
	if c.Label != "" {
		s += ", " + c.Label
	}
	for _, k := range c.Conditions {
		if k.Status == core.CondFail {
			s += " · " + string(k.Type) + " failed"
			if k.Reason != "" {
				s += ": " + k.Reason
			}
		}
	}
	return s
}

// briefArgs is change_request's brief. n counts the keys
// it was given: a brief of none is no brief.
type briefArgs struct {
	What    string `json:"what" desc:"One line in the owner's terms, not the code's: what changes for them."`
	Risk    string `json:"risk" desc:"How much could go wrong if this is wrong."`
	RiskWhy string `json:"riskWhy" desc:"One line: why that risk."`
	LookAt  []struct {
		File  string     `json:"file" mcp:"required" desc:"The file's path in the repo."`
		Lines briefLines `json:"lines" desc:"A line or a range of the new file, for example 40-62."`
		Why   string     `json:"why" desc:"One line: why look here."`
	} `json:"lookAt" maxItems:"3" desc:"1-3 places in the diff worth the owner's reading; Fyr shows their hunks on the card."`
	Verified briefVerified `json:"verified" desc:"What you actually ran, one item each: \"go test ./internal/core\", \"the app locally on desktop and phone\", \"dev after deploy\"."`
	Evidence []struct {
		Attachment string `json:"attachment" desc:"A Fyr attachment id (from show's result)."`
		URL        string `json:"url" desc:"A link, when it is not an attachment."`
		Label      string `json:"label" desc:"before or after (or a short word)."`
		Pair       string `json:"pair" desc:"What pairs a before with its after: desktop, phone, or a screen's name."`
		Title      string `json:"title" desc:"A short label."`
	} `json:"evidence" maxItems:"8" desc:"Attachments from show. For a UI change, before/after shots of the same screen."`
	n int
}

// UnmarshalJSON reads a brief leniently, as the other arguments are read: a
// value that is not an object is no brief, a field of the wrong type is left
// empty.
func (b *briefArgs) UnmarshalJSON(raw []byte) error {
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil {
		return nil
	}
	type plain briefArgs
	json.Unmarshal(raw, (*plain)(b))
	b.n = len(keys)
	return nil
}

// briefLines is a lookAt's lines: a string, or a number for one line.
type briefLines string

func (l *briefLines) UnmarshalJSON(raw []byte) error {
	var v any
	json.Unmarshal(raw, &v)
	switch x := v.(type) {
	case string:
		*l = briefLines(strings.TrimSpace(x))
	case float64:
		*l = briefLines(fmt.Sprint(int(x)))
	}
	return nil
}

// briefVerified is a brief's verified: a list of strings, or a single line.
type briefVerified []string

func (v *briefVerified) UnmarshalJSON(raw []byte) error {
	var x any
	json.Unmarshal(raw, &x)
	switch x := x.(type) {
	case string:
		if x != "" {
			*v = briefVerified{x}
		}
	case []any:
		var out []string
		for _, s := range x {
			if s, ok := s.(string); ok {
				out = append(out, s)
			}
		}
		*v = out
	}
	return nil
}

// briefArg is change_request's brief as core takes it; nil when none was
// given.
func briefArg(a *briefArgs) *core.MergeBrief {
	if a == nil || a.n == 0 {
		return nil
	}
	tr := strings.TrimSpace
	b := &core.MergeBrief{What: tr(a.What), Risk: tr(a.Risk), RiskWhy: tr(a.RiskWhy), Verified: []string(a.Verified)}
	for _, l := range a.LookAt {
		b.LookAt = append(b.LookAt, core.LookAt{File: tr(l.File), Lines: string(l.Lines), Why: tr(l.Why)})
	}
	for _, e := range a.Evidence {
		b.Evidence = append(b.Evidence, core.BriefShot{Attachment: tr(e.Attachment), URL: tr(e.URL), Label: tr(e.Label), Pair: tr(e.Pair), Title: tr(e.Title)})
	}
	return b
}

// nonEmpty is a list argument as change tools keep it: nil when empty.
func nonEmpty(xs []string) []string {
	if len(xs) == 0 {
		return nil
	}
	return xs
}

// mergeFacts reads the PR a merge ask names: its facts for
// the card and, for the brief's lookAt, the hunks. nil when Fyr cannot read
// it; the ask goes on without them.
func (e *Engine) mergeFacts(ctx context.Context, th, ref string, args map[string]any, b *core.MergeBrief) *core.MergeFacts {
	if e.Forge == nil {
		return nil
	}
	url, _ := args["pr"].(string)
	if url == "" {
		if t, ok := e.Thread(th); ok {
			if c := core.FindChange(&t, ref); c != nil {
				url = c.PRURL()
			} else if u, ok := core.CanonicalPR(ref); ok {
				url = u
			}
		}
	}
	if url == "" {
		return nil
	}
	c, cancel := context.WithTimeout(ctx, mergeAskReadWait)
	defer cancel()
	f, diff, err := e.Forge.MergeFacts(c, url, b != nil && len(b.LookAt) > 0)
	if err != nil {
		return nil
	}
	if b != nil {
		for i := range b.LookAt {
			l := &b.LookAt[i]
			from, to, _ := core.ParseLines(l.Lines)
			l.Hunk = core.HunkOf(diff, strings.TrimPrefix(strings.TrimSpace(l.File), "./"), from, to)
		}
	}
	return &f
}

// briefNudge is the hint for a merge ask that touches UI files and shows no
// picture; "" otherwise. It never blocks.
func briefNudge(f *core.MergeFacts, b *core.MergeBrief) string {
	if !f.TouchesUI() || b.HasImage() {
		return ""
	}
	return " " + core.UINudge
}

func evidenceArg(in []evidenceArgs) []core.Evidence {
	var evs []core.Evidence
	tr := strings.TrimSpace
	for _, m := range in {
		evs = append(evs, core.Evidence{Kind: tr(m.Kind), URL: tr(m.URL), Attachment: tr(m.Attachment), Title: tr(m.Title)})
	}
	return evs
}

// updateArg reads the report of change_update.
func updateArg(a changeUpdateArgs) core.ChangeUpdate {
	u := core.ChangeUpdate{Phase: core.Phase(a.Phase), Label: a.Label}
	tr := strings.TrimSpace
	for _, m := range a.Conditions {
		u.Conditions = append(u.Conditions, core.Condition{Type: core.CondType(tr(m.Type)), Status: core.CondStatus(tr(m.Status)), Reason: tr(m.Reason)})
	}
	return u
}

// updateReply is the change and what Fyr reads instead of an observed
// value the agent sent.
func updateReply(r core.ChangeReply) string {
	out := fmt.Sprintf("%q · %s.", r.Change.Title, phaseText(r.Change))
	if len(r.Notes) > 0 {
		out += " " + strings.Join(r.Notes, " ")
	}
	return out
}

func revisionArg(m *revisionArgs) *core.Revision {
	if m == nil || strings.TrimSpace(m.ID) == "" {
		return nil
	}
	tr := strings.TrimSpace
	return &core.Revision{ID: tr(m.ID), Summary: tr(m.Summary), URL: tr(m.URL), By: core.ByAgent}
}

// onFyrRepo reports that the thread works on Fyr's own repo: its folder, or its project's, is a Fyr checkout.
// Only such a thread may ask to deploy Fyr.
func (e *Engine) onFyrRepo(th string) bool {
	t, ok := e.Thread(th)
	if !ok {
		return false
	}
	if t.Cwd != "" && isFyrCheckout(t.Cwd) {
		return true
	}
	e.mu.Lock()
	p := e.projects[t.ProjectID]
	e.mu.Unlock()
	return p != nil && p.Folder != "" && isFyrCheckout(p.Folder)
}

// heldReply is the tool's answer when the merge ask id waits for CI, or "".
func (e *Engine) heldReply(th, id string) string {
	t, ok := e.Thread(th)
	if !ok {
		return ""
	}
	for _, d := range t.HeldAsks {
		if d.ID != id {
			continue
		}
		head, _ := d.Effect.Args["head"].(string)
		if len(head) > 7 {
			head = head[:7]
		}
		if cID, _ := d.Effect.Args["change"].(string); cID != "" {
			if c := core.FindChange(&t, cID); c != nil {
				for _, k := range c.Conditions {
					if k.Type == core.CondAfter && k.Status == core.CondPending {
						why := k.Reason
						if why == "" {
							why = "Waiting for upstream dependency"
						}
						return fmt.Sprintf("Recorded. Fyr holds this merge ask (%s) until upstream dependencies land and CI is green on %s, and tells you in a [Fyr] message if anything fails. Do not ask again or merge another way; continue with other work or end your turn.", why, head)
					}
				}
			}
		}
		return fmt.Sprintf("Recorded. Fyr shows it to the owner when CI is green on %s, and tells you in a [Fyr] message if CI fails or GitHub cannot merge it. Do not ask again or merge another way; continue with other work or end your turn.", head)
	}
	return ""
}

// openWorkspace makes the worktree of change_open {worktree: true}
// (decision 0019, V0.multi-repo-hygiene) and puts it on o. The branch is
// required; when repo/project is given or the thread already has a code
// change in another repo, key defaults to "<repoBase>:<branch>" so parallel
// repos with the same branch name never collide. A change of the thread with
// this key that already has a worktree keeps it. With after, a new branch
// starts from the branch of the first change it builds on.
func (e *Engine) openWorkspace(ctx context.Context, th, repo, project string, o *core.ChangeOpen) error {
	from := ""
	if len(o.After) > 0 {
		if t, ok := e.Thread(th); ok {
			b := core.FindChange(&t, o.After[0])
			if b == nil {
				return core.NoChange(o.After[0])
			}
			if b.Branch == "" {
				return fmt.Errorf("change %s has no branch to build on", b.ID)
			}
			from = b.Branch
		}
	}
	return openWorkspaceFrom(e, ctx, th, repo, project, from, o)
}

func openWorkspaceFrom(e *Engine, ctx context.Context, th, repo, project, from string, o *core.ChangeOpen) error {
	if o.Branch == "" {
		return errors.New("worktree needs the branch to make, for example \"feat/retry\"")
	}
	if o.Kind != "" && o.Kind != core.KindCode {
		return errors.New("worktree is for a code change")
	}
	t, ok := e.Thread(th)
	if !ok {
		return core.NoChange(o.Key)
	}
	dir, err := resolveChangeDir(e, t.Cwd, repo, project)
	if err != nil {
		return err
	}
	if o.Key == "" {
		if existing := findChangeInRepo(&t, dir, o.Branch); existing != nil {
			o.Key = existing.Key
		} else {
			o.Key = defaultChangeKey(&t, dir, repo, project, o.Branch)
		}
	}
	if c := core.FindChange(&t, o.Key); c != nil && c.Workspace != nil && c.Workspace.Path != "" {
		if _, err := os.Stat(c.Workspace.Path); err == nil {
			return nil
		}
	}
	ns := ""
	if g := e.goalOf(th); g != nil {
		ns = goalShort(g.ID)
	}
	ws, err := makeWorktree(e.Place.In(ctx), dir, o.Branch, from, ns, func(path string) bool {
		return worktreeOwnedByOther(e, th, path)
	})
	if err != nil {
		return err
	}
	o.Workspace = &ws
	if ws.Repo != "" {
		o.Targets = append(o.Targets, "repo:"+ws.Repo)
	}
	return nil
}

// changeInSameRepo reports whether change b on thread t lives in the same
// repository root as targetDir (so git branch stacking applies).
func changeInSameRepo(t *core.Thread, b *core.Change, targetDir string) bool {
	if b == nil {
		return false
	}
	if b.Workspace != nil && b.Workspace.Path != "" && targetDir != "" {
		return repoRoot(b.Workspace.Path) == repoRoot(targetDir)
	}
	if t != nil && t.Cwd != "" && targetDir != "" {
		return repoRoot(t.Cwd) == repoRoot(targetDir)
	}
	return true
}

// resolveChangeDir resolves the target repository folder for change_open from
// project (name or id) and/or repo (absolute or relative), defaulting to cwd.
func resolveChangeDir(e *Engine, cwd, repo, project string) (string, error) {
	dir := cwd
	if project != "" {
		p, ok := e.findProject(project)
		if !ok {
			return "", fmt.Errorf("no project %q on this host", project)
		}
		if p.Folder == "" {
			return "", fmt.Errorf("project %q has no folder", p.Name)
		}
		dir = p.Folder
		if repo != "" {
			if filepath.IsAbs(repo) {
				dir = repo
			} else {
				dir = filepath.Join(p.Folder, repo)
			}
		}
	} else if repo != "" {
		dir = repo
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(cwd, repo)
		}
	}
	return filepath.Clean(dir), nil
}

// canonicalDir resolves symlinks where possible so paths from git worktree
// list match thread folders and stored worktree paths.
func canonicalDir(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// repoRoot returns the main checkout root for p (stripping /.claude/worktrees/...
// when p is a Fyr worktree).
func repoRoot(p string) string {
	p = canonicalDir(p)
	slash := filepath.ToSlash(p)
	if i := strings.Index(slash, "/.claude/worktrees/"); i >= 0 {
		return filepath.FromSlash(slash[:i])
	}
	return p
}

// threadHasOtherRepo reports whether t already tracks a non-ended code change
// in a different repository root than dir.
func threadHasOtherRepo(t *core.Thread, dir string) bool {
	want := repoRoot(dir)
	for i := range t.Changes {
		c := &t.Changes[i]
		if c.Kind != core.KindCode || c.Phase.Ended() || c.IsDone() {
			continue
		}
		if c.Workspace != nil && c.Workspace.Path != "" && repoRoot(c.Workspace.Path) != want {
			return true
		}
	}
	return false
}

// findChangeInRepo finds an existing non-ended code change of t on branch in
// the same repository root as dir, so idempotent re-calls keep the original key.
func findChangeInRepo(t *core.Thread, dir, branch string) *core.Change {
	want := repoRoot(dir)
	for i := range t.Changes {
		c := &t.Changes[i]
		if c.Kind == core.KindCode && c.Branch == branch && !c.Phase.Ended() && !c.IsDone() &&
			c.Workspace != nil && c.Workspace.Path != "" && repoRoot(c.Workspace.Path) == want {
			return c
		}
	}
	return nil
}

// defaultChangeKey computes the default key for a change when the caller left
// key empty: "<repoBase>:<branch>" whenever repo/project was specified or the
// thread already has a code change in another repo, else bare branch.
func defaultChangeKey(t *core.Thread, dir, repo, project, branch string) string {
	if branch == "" {
		return ""
	}
	if repo != "" || project != "" || threadHasOtherRepo(t, dir) {
		if base := filepath.Base(filepath.Clean(dir)); base != "" && base != "." && base != string(filepath.Separator) {
			return base + ":" + branch
		}
	}
	return branch
}

// goalShort is a short folder-safe prefix derived from a goal id.
func goalShort(id string) string {
	s := strings.TrimPrefix(strings.TrimPrefix(id, "goal_"), "ws_")
	if len(s) > 8 {
		s = s[:8]
	}
	return s
}

// worktreeOwnedByOther reports whether path is the working directory or an
// active change worktree of another non-asleep thread on this host.
func worktreeOwnedByOther(e *Engine, self, path string) bool {
	if path == "" {
		return false
	}
	want := canonicalDir(path)
	e.mu.Lock()
	defer e.mu.Unlock()
	for id, t := range e.threads {
		if id == self || t.Asleep() {
			continue
		}
		if t.Cwd != "" && canonicalDir(t.Cwd) == want {
			return true
		}
		for _, c := range t.Changes {
			if c.Workspace != nil && c.Workspace.Path != "" && !c.IsDone() && !c.Phase.Ended() && canonicalDir(c.Workspace.Path) == want {
				return true
			}
		}
	}
	return false
}

// workspaceText tells the agent where to work.
func workspaceText(w *core.Workspace) string {
	if !w.MadeByFyr {
		return fmt.Sprintf("The branch %s is already checked out at %s: work there.", w.Branch, w.Path)
	}
	from := ""
	if w.Base != "" {
		from = " from " + w.Base
	}
	hook := ""
	if hookRunning(w.Path) {
		hook = " The checkout is complete, but the repo's post-checkout hook still runs there: what it sets up (for example node_modules) may be missing for a while. Read and edit now; do not install it yourself."
	}
	return fmt.Sprintf("Fyr made its worktree at %s on branch %s%s: work there (cd into it), and give that path to a subagent that works on this change. Fyr removes it only once nothing in it is uncommitted or unpushed.%s", w.Path, w.Branch, from, hook)
}

// allowedPRDir resolves rawDir for pr_create and ensures it stays inside the
// thread's working directory or one of its tracked change worktrees.
func allowedPRDir(t core.Thread, rawDir string) (string, error) {
	cwd := filepath.Clean(t.Cwd)
	if cwd == "" || cwd == "." {
		return "", errors.New("thread has no working directory")
	}
	dir := cwd
	if strings.TrimSpace(rawDir) != "" {
		dir = rawDir
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(cwd, dir)
		}
		dir = filepath.Clean(dir)
	}
	within := func(root, target string) bool {
		if root == "" {
			return false
		}
		root = filepath.Clean(root)
		rel, err := filepath.Rel(root, target)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	ok := within(cwd, dir)
	if !ok {
		for _, c := range t.Changes {
			if c.Workspace != nil && within(c.Workspace.Path, dir) {
				ok = true
				break
			}
		}
	}
	if !ok {
		return "", errors.New("dir must be inside the thread's folder or one of its change worktrees")
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("dir %q is not an existing directory", dir)
	}
	return dir, nil
}

// settleNote tells the agent what its settle: true on a merge ask does.
func settleNote(settle bool) string {
	if !settle {
		return ""
	}
	return " When it lands Fyr acts as if you called settle_request, and the merge's success does not wake you; a failed, declined or closed merge still does. Do not call settle_request for it."
}

// thenStage resolves change_request's then against the change's project's
// playbook (falling back to the thread's project): nil for none, an error
// naming the stages for an unknown one (V0.multi-repo-hygiene).
func (e *Engine) thenStage(th, changeRef, name string) (*core.ThenOnLand, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var p *core.Project
	if t := e.threads[th]; t != nil {
		var c *core.Change
		if changeRef != "" {
			c = core.FindChange(t, changeRef)
			if c == nil {
				if u, ok := core.CanonicalPR(changeRef); ok {
					if repo, _, _ := core.ParsePR(u); repo != "" {
						c = &core.Change{PR: &core.PR{Repo: repo}}
					}
				}
			}
		}
		p = e.projectForChange(t, c)
	}
	var names []string
	for _, s := range p.Stages() {
		if s.Name == name {
			typ := core.CondDeployTo(s.Name)
			if s.IsLive() {
				typ = core.CondDeploy
			}
			return &core.ThenOnLand{Stage: s.Name, Type: typ}, nil
		}
		names = append(names, s.Name)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("then names a playbook stage, and this project's playbook has none: arm mcp__fyr__watch after the merge instead, or record the stage with project_learn")
	}
	return nil, fmt.Errorf("then: %q is not a stage of this project's playbook; its stages are %s", name, strings.Join(names, ", "))
}

// thenNote tells the agent what its then on a merge ask does.
func thenNote(then *core.ThenOnLand) string {
	if then == nil {
		return ""
	}
	live := ""
	if then.Type != core.CondDeploy {
		// a repo that never reports the stage.
		live = ", when it goes live (if its repo never reports " + then.Stage + ", that is the wake, and it says so)"
	}
	return fmt.Sprintf(" When it lands Fyr arms your watch on %s, and the merge's success does not wake you: Fyr wakes you when it reaches %s, fails there%s, or after 1 h; a failed, declined or closed merge still wakes you. Do not arm a watch for it.", then.Stage, then.Stage, live)
}

// afterNote tells the agent what its after on a merge ask does.
func afterNote(after string) string {
	if after == "" {
		return ""
	}
	return fmt.Sprintf(" When it lands Fyr wakes you to continue (%s).", after)
}

// otherMergeAsks are the open and held merge asks of the host's other
// threads, for a merge ask from th: an ask on
// the same PR and head is not shown twice.
func (e *Engine) otherMergeAsks(th string, ask core.ChangeAsk) []core.OtherAsk {
	if ask != core.AskMerge {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []core.OtherAsk
	for id, t := range e.threads {
		if id == th || t.ArchivedAt != nil {
			continue
		}
		for _, d := range slices.Concat(t.Decisions, t.HeldAsks) {
			if d.Kind != core.DecisionEffect || d.Effect == nil || d.Effect.Action != core.FyrMerge {
				continue
			}
			pr, _ := d.Effect.Args["pr"].(string)
			head, _ := d.Effect.Args["head"].(string)
			out = append(out, core.OtherAsk{Thread: id, ID: d.ID, PR: pr, Head: head})
		}
	}
	return out
}

// shortHead is a head as the owner reads it: 7 characters.
func shortHead(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}
