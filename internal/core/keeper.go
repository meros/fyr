package core

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Keeper (decision 0044, V0.keeper-return-cards): Fyr's own agent that gives
// the owner the right context at the right time. Its first surface is the
// return card: when a run hands the thread back to the owner (it is done, or
// a merge, a failure or a settle offer waits: not a question, which has its
// own card), the keeper job writes why the thread exists, what it did, what
// it means for the work around it, the one thing worth a look and a
// suggested decision. Facts come only from Fyr's records, rendered here from
// templates; the model writes only the lines marked inferred.

const (
	// JobKeeper writes the return cards and the tracks' lines (V0.115).
	JobKeeper = "keeper"
	// JobKeeperLane writes the briefs and answers the lane (V0.keeper-lane).
	JobKeeperLane = "keeperLane"

	// EffectKeeper asks the engine for a return card; Text is the return it
	// is for (ReturnSig), Run the thread's run count.
	EffectKeeper EffectKind = "keeper"
	// KindKeeperMade lands the keeper job's card, or why there is none.
	KindKeeperMade = "keeper.made"
	// KindKeeperDismiss is the owner's dismiss of the card.
	KindKeeperDismiss = "thread.dismissKeeper"
	// ObsKeeper is the observer that reports a made card.
	ObsKeeper = "keeper"

	// LineFact is a sentence Fyr rendered from its records; LineInferred is
	// one the model wrote (the hollow dot).
	LineFact     = "fact"
	LineInferred = "inferred"

	// keeperLines caps each part of a card.
	keeperLines    = 3
	keeperLineMax  = 240
	keeperRefsLine = 4
)

// KeeperRef is the evidence behind a line: a PR, a check run, a diff line, a
// file the thread showed, or another thread.
type KeeperRef struct {
	Kind   string `json:"kind"` // pr, check, diff, file, thread
	Label  string `json:"label"`
	URL    string `json:"url,omitempty"`
	Path   string `json:"path,omitempty"`
	Line   int    `json:"line,omitempty"`
	ID     string `json:"id,omitempty"`
	Thread string `json:"thread,omitempty"`
}

// KeeperLine is one sentence of a card, a brief or an answer.
type KeeperLine struct {
	Text string      `json:"text"`
	Kind string      `json:"kind"`
	Refs []KeeperRef `json:"refs,omitempty"`
}

// KeeperDecision is the card's suggestion, wired to an action Fyr has: the
// open merge ask (decision), Merge (a ready PR's merge), Retry, Settle, Open
// PR or Open (the card in the conversation). Text is first person when the
// model wrote it (inferred); a template's (fact) when it did not.
type KeeperDecision struct {
	KeeperLine
	Action   string `json:"action"` // decision, merge, retry, settle, pr, open, ""
	Label    string `json:"label,omitempty"`
	Change   string `json:"change,omitempty"`
	Decision string `json:"decision,omitempty"`
	URL      string `json:"url,omitempty"`
}

// KeeperCard is a thread's return card. For is the return it was written for
// (ReturnSig) and Run the run count then: when the thread moves on (a new
// run, another return) the card is Stale, and the next return writes a new
// one.
type KeeperCard struct {
	Why       []KeeperLine    `json:"why,omitempty"`
	Did       []KeeperLine    `json:"did,omitempty"`
	Means     []KeeperLine    `json:"means,omitempty"`
	Look      *KeeperLine     `json:"look,omitempty"`
	Decision  *KeeperDecision `json:"decision,omitempty"`
	For       string          `json:"for"`
	Run       int             `json:"run"`
	At        time.Time       `json:"at"`
	Stale     bool            `json:"stale,omitempty"`
	Dismissed bool            `json:"dismissed,omitempty"`
	// Error is why the model wrote nothing: the card then has Fyr's facts
	// only.
	Error string `json:"error,omitempty"`
}

// KeeperWords is what the model wrote, as the engine parsed it: prose only.
type KeeperWords struct {
	Why      []KeeperLine `json:"why,omitempty"`
	Did      []KeeperLine `json:"did,omitempty"`
	Means    []KeeperLine `json:"means,omitempty"`
	Look     *KeeperLine  `json:"look,omitempty"`
	Decision string       `json:"decision,omitempty"`
}

// KeeperMade is the keeper job's result for one return.
type KeeperMade struct {
	For   string      `json:"for"`
	Run   int         `json:"run"`
	Words KeeperWords `json:"words"`
	// Related are Fyr's facts about the threads around this one (same group,
	// stack or lineage), which the engine reads from the host's records.
	Related []KeeperLine `json:"related,omitempty"`
	// Lineage is the why fact of a thread another thread started.
	Lineage []KeeperLine `json:"lineage,omitempty"`
	Error   string       `json:"error,omitempty"`
}

// ReturnSig names what the thread hands back to the owner now, or "" when it
// hands back nothing a card is for: it runs, waits on something else, or
// asks a question (the question card covers that). The words are the
// claim's, so the same return reads the same at every reduce.
func ReturnSig(t *Thread, now time.Time) string {
	if t == nil || t.ID == "" || t.Running || t.Starting != nil || t.Settle.At != nil || t.ArchivedAt != nil || t.RunEnds == 0 {
		return ""
	}
	c := firstClaim(Claims(t, now, nil))
	if c == nil {
		return "done"
	}
	if c.Side != SideYours || c.Kind == ClaimNoProgress || c.Kind == ClaimUnresponsive {
		return ""
	}
	if c.Kind == ClaimAsk {
		var ids []string
		for _, d := range t.Decisions {
			if d.Kind == DecisionAsk {
				return "" // a question: its own card
			}
			ids = append(ids, d.ID)
		}
		return "ask:" + strings.Join(ids, ",")
	}
	return c.Kind + ":" + c.Word + ":" + c.Subject
}

// keeperAfter is the reduce's step for the return card: a card goes stale
// when the thread moves on, and a new return asks the engine for one (once
// per return and run).
func keeperAfter(before, t *Thread, now time.Time) ([]Event, []Effect) {
	sig := ReturnSig(t, now)
	var evs []Event
	if k := t.Keeper; k != nil && !k.Stale && (t.Running || sig != k.For) {
		k.Stale = true
		evs = append(evs, Event{"keeper.stale", map[string]any{"for": k.For}})
	}
	if sig == "" {
		return evs, nil
	}
	due := sig + "@" + strconv.Itoa(t.RunEnds)
	if t.KeeperDue == due {
		return evs, nil
	}
	if sig == ReturnSig(before, now) && before.RunEnds == t.RunEnds && before.KeeperDue != "" {
		return evs, nil
	}
	t.KeeperDue = due
	return evs, []Effect{{Kind: EffectKeeper, Text: sig, Run: t.RunEnds}}
}

func init() {
	RegisterKind(&InputKind{Name: KindKeeperMade, From: observed, Untouched: true, Reduce: reduceKeeperMade})
	register(&Action{Name: KindKeeperDismiss, Label: "Dismiss the return card",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.Keeper == nil || t.Keeper.Dismissed {
				return "No return card"
			}
			return ""
		},
		Apply: func(t *Thread, _ *View, _ Args, _ time.Time) ([]Effect, error) {
			t.Keeper.Dismissed = true
			return nil, nil
		}})
}

// reduceKeeperMade lands a card for the return it was written for; a result
// for a return the thread has left lands nothing (the next return asks
// again).
func reduceKeeperMade(r Rec, in Input, now time.Time) (Result, error) {
	x, err := argsOf[KeeperMade](in)
	if err != nil {
		return Result{}, err
	}
	t := r.T
	if x.For == "" || x.For != ReturnSig(t, now) || x.Run != t.RunEnds {
		return Result{}, nil
	}
	c := BuildKeeperCard(t, x, now)
	t.Keeper = c
	return Result{Events: []Event{{"keeper.card", c}}}, nil
}

// BuildKeeperCard joins Fyr's facts and the model's words into a card. The
// facts come first in each part and are never the model's.
func BuildKeeperCard(t *Thread, x KeeperMade, now time.Time) *KeeperCard {
	c := &KeeperCard{For: x.For, Run: x.Run, At: now, Error: x.Error}
	known := keeperKnownRefs(t)
	c.Why = capLines(append(append(keeperWhyFacts(t), x.Lineage...), inferred(x.Words.Why, known)...), keeperLines)
	c.Did = capLines(append(KeeperFacts(t), inferred(x.Words.Did, known)...), keeperLines+1)
	c.Means = capLines(append(slices.Clone(x.Related), inferred(x.Words.Means, known)...), keeperLines)
	if x.Words.Look != nil {
		if l := inferred([]KeeperLine{*x.Words.Look}, known); len(l) > 0 {
			c.Look = &l[0]
		}
	}
	c.Decision = KeeperSuggest(t, now)
	if s := cleanLine(x.Words.Decision); s != "" && c.Decision != nil {
		c.Decision.Text, c.Decision.Kind = s, LineInferred
	}
	return c
}

// inferred keeps the model's lines as inferred, each cut to one sentence of
// at most keeperLineMax, with only the evidence that names something real:
// a PR of the thread, a check it ran, a path:line, a file it showed.
func inferred(ls []KeeperLine, known map[string]KeeperRef) []KeeperLine {
	var out []KeeperLine
	for _, l := range ls {
		s := cleanLine(l.Text)
		if s == "" {
			continue
		}
		var refs []KeeperRef
		for _, r := range l.Refs {
			if k, ok := keeperRef(r, known); ok && len(refs) < keeperRefsLine {
				refs = append(refs, k)
			}
		}
		out = append(out, KeeperLine{Text: s, Kind: LineInferred, Refs: refs})
	}
	return out
}

var diffRef = regexp.MustCompile(`^([\w./@+-]+\.[\w]+):(\d+)$`)

// keeperRef checks one of the model's refs against what Fyr knows. The model
// sends refs as {kind, label}: "#12", "check:test", "path/file.go:42",
// "file:<id>".
func keeperRef(r KeeperRef, known map[string]KeeperRef) (KeeperRef, bool) {
	l := strings.TrimSpace(r.Label)
	if k, ok := known[l]; ok {
		return k, true
	}
	if m := diffRef.FindStringSubmatch(l); m != nil && !strings.Contains(m[1], "..") && !strings.HasPrefix(m[1], "/") {
		n, _ := strconv.Atoi(m[2])
		return KeeperRef{Kind: "diff", Label: l, Path: m[1], Line: n}, true
	}
	return KeeperRef{}, false
}

// keeperKnownRefs are the refs the model may name: the thread's PRs ("#N")
// and their failed checks ("check:<name>").
func keeperKnownRefs(t *Thread) map[string]KeeperRef {
	out := map[string]KeeperRef{}
	for _, c := range t.Changes {
		p := c.PR
		if p == nil || p.Number == 0 {
			continue
		}
		n := "#" + strconv.Itoa(p.Number)
		out[n] = KeeperRef{Kind: "pr", Label: PRLabel(p.Repo, p.Number), URL: p.URL}
		for _, f := range p.FailedChecks {
			out["check:"+f] = KeeperRef{Kind: "check", Label: f, URL: p.URL + "/checks"}
		}
	}
	return out
}

func cleanLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > keeperLineMax {
		s = string(r[:keeperLineMax-1]) + "…"
	}
	return s
}

func capLines(ls []KeeperLine, n int) []KeeperLine {
	if len(ls) > n {
		return ls[:n]
	}
	return ls
}

func fact(text string, refs ...KeeperRef) KeeperLine {
	return KeeperLine{Text: text, Kind: LineFact, Refs: refs}
}

func prRef(p *PR) KeeperRef {
	return KeeperRef{Kind: "pr", Label: PRLabel(p.Repo, p.Number), URL: p.URL}
}

// PRLabel is a PR's chip words: the repo's short name and the number
// ("web #12"), or "#12" when the repo is not known (V0.keeper-now (2)).
func PRLabel(repo string, n int) string {
	num := "#" + strconv.Itoa(n)
	repo = strings.TrimSuffix(strings.TrimSpace(repo), ".git")
	if i := strings.LastIndexByte(repo, '/'); i >= 0 {
		repo = repo[i+1:]
	}
	if repo == "" {
		return num
	}
	return repo + " " + num
}

// keeperChanges are the changes a card speaks of: the thread's own code
// changes that are not dismissed or ended, newest last.
func keeperChanges(t *Thread) []*Change {
	var out []*Change
	for i := range t.Changes {
		c := &t.Changes[i]
		if c.Dismissed || c.Phase.Ended() || c.Observed != "" {
			continue
		}
		out = append(out, c)
	}
	return out
}

// keeperWhyFacts: what Fyr knows of why the thread exists: the change group
// and the stack it belongs to.
func keeperWhyFacts(t *Thread) []KeeperLine {
	var out []KeeperLine
	seen := map[string]bool{}
	for _, c := range keeperChanges(t) {
		if g := strings.TrimSpace(c.Group); g != "" && !seen["g:"+g] {
			seen["g:"+g] = true
			out = append(out, fact(fmt.Sprintf("Part of the group %q.", g)))
		}
		for _, a := range c.After {
			if seen["a:"+a] {
				continue
			}
			seen["a:"+a] = true
			if b := FindChange(t, a); b != nil && b.Title != "" {
				out = append(out, fact(fmt.Sprintf("Builds on %q.", b.Title)))
			}
		}
	}
	return out
}

// KeeperFacts are the facts of what the thread did and where it stands, from
// its records: each PR's state and checks, a failure, an offer to settle, a
// command it waits for.
func KeeperFacts(t *Thread) []KeeperLine {
	var out []KeeperLine
	for _, c := range keeperChanges(t) {
		p := c.PR
		if p == nil || p.Number == 0 {
			continue
		}
		r := prRef(p)
		n := "#" + strconv.Itoa(p.Number)
		switch {
		case c.Phase == PhaseLive:
			out = append(out, fact(n+" is live.", r))
		case p.State == "MERGED" || c.Phase == PhaseLanded:
			out = append(out, fact(n+" is merged.", r))
		case p.State == "CLOSED":
			out = append(out, fact(n+" was closed without a merge.", r))
		case p.Conflict:
			out = append(out, fact(n+" has a merge conflict.", r))
		case p.Checks == ChecksFail:
			refs := []KeeperRef{r}
			for _, f := range p.FailedChecks {
				if len(refs) < keeperRefsLine {
					refs = append(refs, KeeperRef{Kind: "check", Label: f, URL: p.URL + "/checks"})
				}
			}
			names := strings.Join(p.FailedChecks, ", ")
			if names == "" {
				names = "a check"
			}
			out = append(out, fact(fmt.Sprintf("%s: CI failed (%s).", n, names), refs...))
		case p.Checks == ChecksPass && p.ChecksTotal > 0:
			out = append(out, fact(fmt.Sprintf("%s: %d of %d checks green.", n, p.ChecksTotal, p.ChecksTotal), r))
		case p.Checks == ChecksPass:
			out = append(out, fact(n+": checks green.", r))
		case p.Checks == ChecksPending && p.ChecksTotal > 0:
			out = append(out, fact(fmt.Sprintf("%s: CI running, %d of %d checks done.", n, p.ChecksDone, p.ChecksTotal), r))
		case p.Draft:
			out = append(out, fact(n+" is a draft.", r))
		default:
			out = append(out, fact(n+" is open.", r))
		}
	}
	if f := t.Failure; f != nil {
		out = append(out, fact("The run failed: "+cleanLine(f.Message)))
	}
	if a := t.SettleAsk; a != nil {
		out = append(out, fact("The agent says the work is done: "+cleanLine(settleWhy(a))+"."))
	}
	if a := PendingRequest(t); a != nil {
		out = append(out, fact("It asks you to run a command: "+cleanLine(a.Why)+"."))
	}
	return out
}

// KeeperSuggest is the action the card's decision is wired to, with a
// template line Fyr says when the model writes none.
func KeeperSuggest(t *Thread, now time.Time) *KeeperDecision {
	d := func(action, label, text string) *KeeperDecision {
		return &KeeperDecision{KeeperLine: fact(text), Action: action, Label: label}
	}
	c := firstClaim(Claims(t, now, nil))
	switch {
	case c == nil:
		for _, ch := range keeperChanges(t) {
			if p := ch.PR; p != nil && p.State == "OPEN" {
				x := d("pr", "Open #"+strconv.Itoa(p.Number), "#"+strconv.Itoa(p.Number)+" is still open.")
				x.URL, x.Change = p.URL, ch.ID
				return x
			}
		}
		return d("settle", "Settle", "The run is finished.")
	case c.Kind == ClaimAsk:
		for _, q := range t.Decisions {
			if q.Kind == DecisionEffect && q.Effect != nil && q.Effect.Action == FyrMerge {
				x := d("decision", "Merge", "The agent asks to merge.")
				if ch := FindChange(t, askFor(t, q)); ch != nil && ch.PR != nil {
					x.Label = "Merge #" + strconv.Itoa(ch.PR.Number)
					x.Text = "The agent asks to merge #" + strconv.Itoa(ch.PR.Number) + "."
					x.URL, x.Change = ch.PR.URL, ch.ID
				}
				x.Decision = q.ID
				return x
			}
		}
		if len(t.Decisions) > 0 {
			x := d("open", "Open", "An approval waits for you.")
			x.Decision = t.Decisions[0].ID
			return x
		}
	case c.Kind == ClaimFailure:
		return d("retry", "Retry", "The run failed.")
	case c.Kind == ClaimSettleOffer:
		return d("settle", "Settle", "The agent offers to settle.")
	case c.Kind == ClaimRunRequest:
		return d("open", "Open", "A command waits for your press.")
	case c.Kind == ClaimNeed:
		if ch, n := threadNeed(t, nil); ch != nil && n != nil {
			if n.Cause == CauseReady && ch.PR != nil {
				x := d("merge", "Merge #"+strconv.Itoa(ch.PR.Number), "#"+strconv.Itoa(ch.PR.Number)+" is ready to merge.")
				x.URL, x.Change = ch.PR.URL, ch.ID
				return x
			}
			x := d("pr", "Open the PR", n.Text)
			if ch.PR != nil {
				x.URL = ch.PR.URL
			}
			x.Change = ch.ID
			return x
		}
	}
	return d("open", "Open", c.Reason)
}

// KindKeeperSet is the owner's host command for Keeper's own record: a
// project's grant, a track's name, a thread joining or leaving a track, the
// view seen, a proposal's answer (decision 0044). Only the owner sends it.
const (
	KindKeeperSet              = "host.keeper"
	EffectKeeperSet EffectKind = "keeper.set"
)

func init() {
	RegisterKind(&InputKind{Name: KindKeeperSet, On: RecHost, From: ownerOnly, Await: true, Reduce: func(_ Rec, in Input, _ time.Time) (Result, error) {
		a := mapArgs(in)
		switch a.Str("op") {
		case "grant", "rename", "join", "leave", "seen", "proposal", "clearLane":
		default:
			return Result{}, reject(RejectBadArgs, "unknown Keeper op %q", a.Str("op"))
		}
		args := map[string]any{}
		for k, v := range a {
			args[k] = v
		}
		return Result{Effects: []Effect{{Kind: EffectKeeperSet, Request: &EffectReq{Action: KindKeeperSet, Args: args}}}}, nil
	}})
}
