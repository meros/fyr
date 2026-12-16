package engine

import (
	"context"
	"errors"
	"fmt"
	"github.com/meros/fyr/internal/gitwt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/github"
	"github.com/meros/fyr/internal/mcp"
)

// The change tools of SPEC 0.5 V0.59 (5), decision 0018: one family for every
// change an agent makes or asks for. Git and GitHub are observed without
// them; the tools add intent, grouping and asks.

// mergeAskReadWait is how long a merge ask waits for its fresh read of the PR
// (V0.199); after it, the ask goes by the last read.
const mergeAskReadWait = 10 * time.Second

// readPRForMergeAsk reads the thread's PRs before an agent's merge ask is
// judged (V0.199). An agent asks right after it pushes, and the poller's last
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

// The tool descriptions of decision 0024 section 7 (SPEC V0.101), code only
// since V0.changes-code-only.
const (
	ChangeOpenDesc    = "Start a code change in its own git worktree (workspace: true, branch, repo?, after?): Fyr makes the worktree, returns its path and watches it. Or give Fyr a card for a code change it cannot see by itself: a branch you pushed some other way, or a PR you did not open with gh pr create. Fyr makes cards for your pushes and PRs itself. The same key, PR or branch returns the same change. Only code: a write the owner must approve (an apply, a deploy, a migration) is run_request; a document or a design to approve is ask."
	ChangeUpdateDesc  = "Tell Fyr what only you know about a code change. Send only what changed; send nothing when nothing moved. Fyr reads PR state, checks, reviews, conflicts and the pushed head itself; if you send one of these, Fyr replies with the value it reads. abandoned takes the card off the board."
	ChangeRequestDesc = "Ask the owner for an effect Fyr runs: the one way to ask for a merge or a Fyr deploy. It returns at once; the answer comes later as a [Fyr] line. The same open ask made again returns the one already open. ask \"merge\" {change: the change, or the PR URL, args?: {method: squash|merge|rebase, head?: <commit SHA, default the head Fyr reads now>, sensitive?: <why, in a few words>, done?: <what you did for its precondition, with proof>}}: ask right after you push; Fyr shows the ask to the owner when CI is green on that head, closes it and tells you when CI fails or GitHub cannot merge, and merges the head the owner saw; never run gh pr merge. Give sensitive (for example \"promotes to production\") when the merge needs the owner's deliberate press, such as a production promotion, a migration or a release: Fyr then never merges it by the repo's auto-merge setting and shows the reason in red; a PR with the GitHub label \"sensitive\" counts the same. A merge you mark sensitive also needs done: do its precondition first (a backup, a migration check; run_request when the owner must run it), then ask with done saying what you did and its proof, for example \"DB backup taken: Run card <id> exited 0\"; without done Fyr refuses the ask and shows nothing. With a merge ask give brief, so the owner can decide from the card alone: what (one line in the owner's terms, not the code's), risk (low, medium or high) and riskWhy (one line), lookAt (1-3 places in the diff worth reading: file, lines, why; Fyr folds those hunks into the card), verified (what you actually ran: the tests, the app locally, dev) and evidence (attachments from show, for a UI change before/after shots: label \"before\" or \"after\", pair \"desktop\" or \"phone\"). Fyr adds what it reads itself (CI, review, diff size, kinds of files, sensitive paths): do not repeat those. A low risk brief makes a one-line card; asking again with a newer brief updates the open card. Every merge ask requires exactly one post-merge intent: settle: true when the PR is your last work and nothing is left once it lands (Fyr then does what settle_request would when it lands, and does not wake you for the merge's success; a merge that fails, is declined or closes on red CI or a review still wakes you and drops it); then: \"<stage>\" (a stage of the project's playbook) when your next step after the merge is a check on that stage (the merge's success does not wake you, and Fyr wakes you once when the change reaches the stage, fails there, or after 1 h; a merge that does not happen drops it and wakes you as before); or after: \"<short next step>\" when you have concrete follow-up work right after the PR lands (for example \"cut release tag and verify next build\" or \"open cleanup PR\"; Fyr wakes you on merge and shows why the thread stays open). A declined merge says why: Not yet (wait for the owner or a new head) or a change the owner wants (make it, then ask again on the new head); never post a card or ask after a decline to ask why. ask \"fyr.deploy\" {args: {} or {dir: <Fyr checkout>, tests?: true}}, only from a thread on Fyr's own repo, no change needed: Fyr updates itself when CI publishes a green commit on main, so do not ask after a merge; args {} installs the newest CI release now; dir builds that checkout and switches to it to try it, which waits for the owner's press."
	PRCreateDesc      = "Open a GitHub pull request for a pushed branch in this thread's repo or one of its change worktrees, and link it to the change card immediately. Preferred over shelling out to gh pr create (never blocked by CLI permission classifiers and needs no temp files). Call change_request {change, ask: \"merge\", settle: true} (or then / after) right after when the PR is ready to merge."
)

func (e *Engine) changeTools(s *mcp.Server) {
	s.Add(mcp.Tool{Name: "change_update",
		Description: ChangeUpdateDesc,
		Schema: obj(map[string]any{
			"change": str(changeRef),
			"phase":  map[string]any{"type": "string", "enum": core.Phases()},
			"label":  str("A word for where it is that Fyr cannot read, for example \"waits for the API PR\"."),
			"conditions": map[string]any{"type": "array", "items": obj(map[string]any{
				"type":   str("What the fact is about: tests, lint, a local check, …"),
				"status": map[string]any{"type": "string", "enum": core.CondStatuses()},
				"reason": str("One line, mainly for fail and pending."),
			}, "type", "status")},
			"revision": revisionSchema(),
			"evidence": evidenceSchema(),
		}, "change"),
		Call: func(_ context.Context, th string, a map[string]any) (string, error) {
			out, err := e.changeInput(th, core.KindChangeUpdate, core.ChangeUpdateArgs{Change: sArg(a, "change"), Update: updateArg(a), Revision: revisionArg(a["revision"]), Evidence: evidenceArg(a)})
			if err != nil {
				return "", err
			}
			return updateReply(out), nil
		}})
	s.Add(mcp.Tool{Name: "change_open",
		Description: ChangeOpenDesc,
		Schema: obj(map[string]any{
			"key":       str("A stable name, unique in this thread, for example \"api:retry-backoff\". The same key returns the same change. With pr, the PR names it."),
			"kind":      map[string]any{"type": "string", "enum": core.OpenKinds(), "description": "code, the default: Fyr tracks no other changes."},
			"title":     str("One line for the owner: what changes."),
			"targets":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Where it lands, as kind:name, for example \"repo:github.com/o/r\"."},
			"branch":    str("The git branch. A branch or a pr is required."),
			"pr":        str("A GitHub PR URL; Fyr watches its checks and reviews."),
			"group":     str("A name shared by changes that belong together, for example one feature across several repos."),
			"after":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Changes this one builds on (a stack), by id or key. With workspace, the new branch starts from the first one's branch."},
			"workspace": map[string]any{"type": "boolean", "description": "true: Fyr makes a git worktree of repo on branch for this change and returns its path. Work there, and give that path to a subagent that works on the change."},
			"repo":      str("With workspace: the folder of the repo, absolute or relative to the thread's folder. Default: the thread's folder."),
			"revision":  revisionSchema(),
		}, "title"),
		Call: func(ctx context.Context, th string, a map[string]any) (string, error) {
			o := core.ChangeOpen{Key: sArg(a, "key"), Kind: core.ChangeKind(sArg(a, "kind")), Title: sArg(a, "title"), Branch: sArg(a, "branch"), Group: sArg(a, "group"),
				Targets: listArg(a, "targets"), After: listArg(a, "after"), Revision: revisionArg(a["revision"])}
			pr := sArg(a, "pr")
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
				if o.Key == "" { // V0.101: the PR names the change
					o.Key = core.PRKey(prRepo, prN)
				}
			}
			if a["workspace"] == true {
				if err := e.openWorkspace(ctx, th, sArg(a, "repo"), &o); err != nil {
					return "", err
				}
			}
			r, err := e.changeInput(th, core.KindChangeOpen, core.ChangeOpenArgs{Open: o, PR: pr})
			if err != nil {
				return "", err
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
			if a["workspace"] == true && c.Workspace != nil {
				out += " " + workspaceText(c.Workspace)
			}
			return out, nil
		}})

	s.Add(mcp.Tool{Name: "change_request",
		Description: ChangeRequestDesc,
		Schema: obj(map[string]any{
			"change": str(changeRef + " Not needed for fyr.deploy."),
			"ask":    map[string]any{"type": "string", "enum": core.Names(core.ChangeAsks())},
			"args":   map[string]any{"type": "object"},
			"reason": str("One sentence for the owner: why now."),
			"settle": map[string]any{"type": "boolean", "description": "Only with ask \"merge\" (pass exactly one of settle, then, or after): true when nothing is left for you once the PR lands; Fyr then acts as if you called settle_request at the landing, and the merge's success does not wake you."},
			"then":   str("Only with ask \"merge\" (pass exactly one of settle, then, or after): the playbook stage (for example \"dev\") whose check is your next step once the PR lands. The merge's success then does not wake you; Fyr wakes you once, when the change reaches that stage, fails there, or after 1 h."),
			"after":  str("Only with ask \"merge\" (pass exactly one of settle, then, or after): a short description of what you will do right after the PR lands, for example \"cut release tag and verify next build\" or \"open cleanup PR\". Fyr wakes you on merge and shows why the thread stays open."),
			"brief":  briefSchema(),
		}, "ask"),
		Call: func(ctx context.Context, th string, a map[string]any) (string, error) {
			ask := core.ChangeAsk(sArg(a, "ask"))
			args, _ := a["args"].(map[string]any)
			if args == nil {
				args = map[string]any{}
			}
			if err := canonicalArgs(args); err != nil {
				return "", err
			}
			if ask == core.AskMerge {
				e.readPRForMergeAsk(ctx, th)
			}
			settle, _ := a["settle"].(bool)
			then, err := e.thenStage(th, sArg(a, "then"))
			if err != nil {
				return "", err
			}
			after := sArg(a, "after")
			brief := briefArg(a["brief"])
			var facts *core.MergeFacts
			if ask == core.AskMerge {
				facts = e.mergeFacts(ctx, th, sArg(a, "change"), args, brief)
			}
			out, err := e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindChangeRequest, Thread: th,
				Args: core.ChangeRequest{ID: NewID("d_"), Change: sArg(a, "change"), Ask: ask, Args: args, Reason: sArg(a, "reason"),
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
			if o := r.Elsewhere; o != nil { // V0.merge-ask-one-per-pr (5)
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
		}})

	s.Add(mcp.Tool{Name: "pr_create",
		Description: PRCreateDesc,
		Schema: obj(map[string]any{
			"title":     str("Pull request title."),
			"body":      str("Pull request description (Markdown)."),
			"change":    str("Optional: the change id or key to link this PR to; defaults dir to its worktree and head to its branch."),
			"dir":       str("Optional: repo or worktree directory (absolute or relative to the thread's folder). Defaults to the change's worktree or the thread's folder."),
			"head":      str("Optional: pushed branch name. Defaults to the change's branch or the checkout's current branch."),
			"base":      str("Optional: target base branch. Defaults to the repo's default branch."),
			"draft":     map[string]any{"type": "boolean", "description": "Open as a draft pull request."},
			"labels":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional labels to apply."},
			"reviewers": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional GitHub logins to request review from."},
		}, "title", "body"),
		Call: func(ctx context.Context, th string, a map[string]any) (string, error) {
			if e.CreatePR == nil {
				return "", errors.New("this host cannot open GitHub pull requests")
			}
			t, ok := e.Thread(th)
			if !ok {
				return "", errors.New("no such thread")
			}
			var ch *core.Change
			if ref := sArg(a, "change"); ref != "" {
				ch = core.FindChange(&t, ref)
				if ch == nil {
					return "", noChange(map[string]any{"change": ref})
				}
			}
			rawDir := sArg(a, "dir")
			if rawDir == "" && ch != nil && ch.Workspace != nil {
				rawDir = ch.Workspace.Path
			}
			dir, err := allowedPRDir(t, rawDir)
			if err != nil {
				return "", err
			}
			head := sArg(a, "head")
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
			draft, _ := a["draft"].(bool)
			req := github.CreatePRReq{
				Dir:       dir,
				Title:     sArg(a, "title"),
				Body:      sArg(a, "body"),
				Head:      head,
				Base:      sArg(a, "base"),
				Draft:     draft,
				Labels:    listArg(a, "labels"),
				Reviewers: listArg(a, "reviewers"),
			}
			url, err := e.CreatePR(ctx, req)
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
		}})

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

func noChange(a map[string]any) error { return core.NoChange(sArg(a, "change")) }

func listArg(a map[string]any, k string) []string { return listOf[string](a, k) }

// listOf reads a list of strings into a typed list.
func listOf[T ~string](a map[string]any, k string) []T {
	raw, _ := a[k].([]any)
	var out []T
	for _, x := range raw {
		if s, ok := x.(string); ok {
			out = append(out, T(s))
		}
	}
	return out
}

func revisionSchema() map[string]any {
	return obj(map[string]any{
		"id":      str("A commit SHA."),
		"summary": str("One line: what this version changes."),
		"url":     str("A link to this version."),
	}, "id")
}

// briefSchema is change_request's brief (V0.merge-brief).
func briefSchema() map[string]any {
	return map[string]any{"type": "object", "description": "Only with ask \"merge\": what the owner needs to decide from the card alone. All fields optional.",
		"properties": map[string]any{
			"what":     str("One line in the owner's terms, not the code's: what changes for them."),
			"risk":     map[string]any{"type": "string", "enum": []string{core.RiskLow, core.RiskMedium, core.RiskHigh}, "description": "How much could go wrong if this is wrong."},
			"riskWhy":  str("One line: why that risk."),
			"lookAt":   map[string]any{"type": "array", "maxItems": 3, "description": "1-3 places in the diff worth the owner's reading; Fyr shows their hunks on the card.", "items": obj(map[string]any{"file": str("The file's path in the repo."), "lines": str("A line or a range of the new file, for example 40-62."), "why": str("One line: why look here.")}, "file")},
			"verified": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "What you actually ran, one item each: \"go test ./internal/core\", \"the app locally on desktop and phone\", \"dev after deploy\"."},
			"evidence": map[string]any{"type": "array", "maxItems": 8, "description": "Attachments from show. For a UI change, before/after shots of the same screen.", "items": obj(map[string]any{
				"attachment": str("A Fyr attachment id (from show's result)."),
				"url":        str("A link, when it is not an attachment."),
				"label":      str("before or after (or a short word)."),
				"pair":       str("What pairs a before with its after: desktop, phone, or a screen's name."),
				"title":      str("A short label."),
			})},
		}}
}

// briefArg reads change_request's brief; nil when none was given.
func briefArg(raw any) *core.MergeBrief {
	m, ok := raw.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	b := &core.MergeBrief{What: sArg(m, "what"), Risk: sArg(m, "risk"), RiskWhy: sArg(m, "riskWhy"), Verified: listArg(m, "verified")}
	if s, ok := m["verified"].(string); ok && s != "" { // a single line is fine too
		b.Verified = []string{s}
	}
	for _, x := range anyList(m["lookAt"]) {
		l, _ := x.(map[string]any)
		lines := sArg(l, "lines")
		if n, ok := l["lines"].(float64); ok {
			lines = fmt.Sprint(int(n))
		}
		b.LookAt = append(b.LookAt, core.LookAt{File: sArg(l, "file"), Lines: lines, Why: sArg(l, "why")})
	}
	for _, x := range anyList(m["evidence"]) {
		e, _ := x.(map[string]any)
		b.Evidence = append(b.Evidence, core.BriefShot{Attachment: sArg(e, "attachment"), URL: sArg(e, "url"), Label: sArg(e, "label"), Pair: sArg(e, "pair"), Title: sArg(e, "title")})
	}
	return b
}

func anyList(v any) []any { l, _ := v.([]any); return l }

// mergeFacts reads the PR a merge ask names (V0.merge-brief): its facts for
// the card and, for the brief's lookAt, the hunks. nil when Fyr cannot read
// it; the ask goes on without them.
func (e *Engine) mergeFacts(ctx context.Context, th, ref string, args map[string]any, b *core.MergeBrief) *core.MergeFacts {
	if e.MergeFacts == nil {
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
	f, diff, err := e.MergeFacts(c, url, b != nil && len(b.LookAt) > 0)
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
// picture (V0.merge-brief (3)); "" otherwise. It never blocks.
func briefNudge(f *core.MergeFacts, b *core.MergeBrief) string {
	if !f.TouchesUI() || b.HasImage() {
		return ""
	}
	return " " + core.UINudge
}

func evidenceSchema() map[string]any {
	return map[string]any{"type": "array", "items": obj(map[string]any{
		"kind":       str("log, preview, pr, other"),
		"url":        str("A link."),
		"attachment": str("A Fyr attachment id (from show)."),
		"title":      str("A short label."),
	}, "kind")}
}

func evidenceArg(a map[string]any) []core.Evidence {
	var evs []core.Evidence
	raw, _ := a["evidence"].([]any)
	for _, x := range raw {
		m, _ := x.(map[string]any)
		evs = append(evs, core.Evidence{Kind: sArg(m, "kind"), URL: sArg(m, "url"), Attachment: sArg(m, "attachment"), Title: sArg(m, "title")})
	}
	return evs
}

// updateArg reads the report of change_update.
func updateArg(a map[string]any) core.ChangeUpdate {
	u := core.ChangeUpdate{Phase: core.Phase(sArg(a, "phase"))}
	if v, ok := a["label"].(string); ok {
		u.Label = &v
	}
	if raw, ok := a["conditions"].([]any); ok {
		for _, x := range raw {
			m, _ := x.(map[string]any)
			u.Conditions = append(u.Conditions, core.Condition{Type: core.CondType(sArg(m, "type")), Status: core.CondStatus(sArg(m, "status")), Reason: sArg(m, "reason")})
		}
	}
	return u
}

// updateReply is the change and what Fyr reads instead of an observed
// value the agent sent (V0.101).
func updateReply(r core.ChangeReply) string {
	out := fmt.Sprintf("%q · %s.", r.Change.Title, phaseText(r.Change))
	if len(r.Notes) > 0 {
		out += " " + strings.Join(r.Notes, " ")
	}
	return out
}

func revisionArg(v any) *core.Revision {
	m, _ := v.(map[string]any)
	if m == nil || sArg(m, "id") == "" {
		return nil
	}
	return &core.Revision{ID: sArg(m, "id"), Summary: sArg(m, "summary"), URL: sArg(m, "url"), By: core.ByAgent}
}

// onFyrRepo reports that the thread works on Fyr's own repo
// (V0.one-tool-vocabulary): its folder, or its project's, is a Fyr checkout.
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

// heldReply is the tool's answer when the merge ask id waits for CI
// (V0.136), or "".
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
		return fmt.Sprintf("Recorded. Fyr shows it to the owner when CI is green on %s, and tells you in a [Fyr] message if CI fails or GitHub cannot merge it. Do not ask again or merge another way; continue with other work or end your turn.", head)
	}
	return ""
}

// openWorkspace makes the worktree of change_open {workspace: true}
// (V0.change-worktree, decision 0019) and puts it on o. The branch is
// required; the key defaults to it. A change of the thread with this key
// that already has a worktree keeps it. With after, a new branch starts from
// the branch of the first change it builds on.
func (e *Engine) openWorkspace(ctx context.Context, th, repo string, o *core.ChangeOpen) error {
	if o.Branch == "" {
		return errors.New("workspace needs the branch to make, for example \"feat/retry\"")
	}
	if o.Kind != "" && o.Kind != core.KindCode {
		return errors.New("workspace is for a code change")
	}
	if o.Key == "" {
		o.Key = o.Branch
	}
	t, ok := e.Thread(th)
	if !ok {
		return core.NoChange(o.Key)
	}
	if c := core.FindChange(&t, o.Key); c != nil && c.Workspace != nil && c.Workspace.Path != "" {
		if _, err := os.Stat(c.Workspace.Path); err == nil {
			return nil
		}
	}
	dir := t.Cwd
	if repo != "" {
		dir = repo
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(t.Cwd, repo)
		}
	}
	from := ""
	if len(o.After) > 0 {
		b := core.FindChange(&t, o.After[0])
		if b == nil {
			return core.NoChange(o.After[0])
		}
		if b.Branch == "" {
			return fmt.Errorf("change %s has no branch to build on", b.ID)
		}
		from = b.Branch
	}
	ws, err := gitwt.MakeWorktree(ctx, gitwt.WorktreeReq{Dir: dir, Branch: o.Branch, From: from})
	if err != nil {
		return err
	}
	o.Workspace = &ws
	if ws.Repo != "" {
		o.Targets = append(o.Targets, "repo:"+ws.Repo)
	}
	return nil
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
	return fmt.Sprintf("Fyr made its worktree at %s on branch %s%s: work there (cd into it), and give that path to a subagent that works on this change. Fyr removes it only once nothing in it is uncommitted or unpushed.", w.Path, w.Branch, from)
}

// allowedPRDir resolves rawDir for pr_create and ensures it stays inside the
// thread's working directory or one of its tracked change worktrees
// (V0.pr-create-tool).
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

// settleNote tells the agent what its settle: true on a merge ask does
// (V0.merge-settle).
func settleNote(settle bool) string {
	if !settle {
		return ""
	}
	return " When it lands Fyr acts as if you called settle_request, and the merge's success does not wake you; a failed, declined or closed merge still does. Do not call settle_request for it."
}

// thenStage resolves change_request's then against the thread's project's
// playbook (V0.merge-then-stage): nil for none, an error naming the stages
// for an unknown one.
func (e *Engine) thenStage(th, name string) (*core.ThenOnLand, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var p *core.Project
	if t := e.threads[th]; t != nil {
		p = e.projects[t.ProjectID]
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
		// V0.then-stage-live: a repo that never reports the stage.
		live = ", when it goes live (if its repo never reports " + then.Stage + ", that is the wake, and it says so)"
	}
	return fmt.Sprintf(" When it lands Fyr arms your watch on %s, and the merge's success does not wake you: Fyr wakes you when it reaches %s, fails there%s, or after 1 h; a failed, declined or closed merge still wakes you. Do not arm a watch for it.", then.Stage, then.Stage, live)
}

// afterNote tells the agent what its after on a merge ask does
// (V0.merge-post-intent).
func afterNote(after string) string {
	if after == "" {
		return ""
	}
	return fmt.Sprintf(" When it lands Fyr wakes you to continue (%s).", after)
}

// otherMergeAsks are the open and held merge asks of the host's other
// threads, for a merge ask from th (V0.merge-ask-one-per-pr (5)): an ask on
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
