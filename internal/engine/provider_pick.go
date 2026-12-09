package engine

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/quota"
)

const (
	// Decision 0046 §3: PickProvider scoring and staleness constants.
	pickSessionStaleAge = 6 * time.Hour
	pickRecentEndWindow = 10 * time.Minute
	pickNeutralPressure = 50.0
	pickHotThreshold    = 85.0
	pickHotPenalty      = 25.0
	pickLoadWeight      = 15.0
	pickOutCoolLimit    = 95.0
)

// PickThread is the minimal thread snapshot PickProvider reads to compute
// live loadByAccount (decision 0046 §3.3).
type PickThread struct {
	ID         string
	Profile    string
	Running    bool
	Starting   *time.Time
	Handover   bool
	RunEndedAt *time.Time
	ArchivedAt *time.Time
}

// PickInput is everything pure PickProvider needs (decision 0046 §3).
type PickInput struct {
	Policy   core.ProviderPolicy
	Project  *core.Project
	Profiles []provider.Profile
	Quotas   []quota.Status
	Threads  []PickThread
	Now      time.Time
	// Accounts optionally maps profile ID -> opaque account hash when a
	// profile has no quota.Status entry on the wire.
	Accounts map[string]string
	// FormatClock optionally formats a reset time relative to now (used for
	// deterministic UTC formatting in parity tests; defaults to now's zone).
	FormatClock func(at, now time.Time) string
}

// PickResult is the outcome of PickProvider (decision 0046 §3.5).
type PickResult struct {
	Found         bool
	Entry         core.ProviderEntry
	ResolvedModel string
	Reason        string
}

var (
	pickWindowRE = regexp.MustCompile(`(?i)^\d+\s*(?:h|d|w|mo)(?:\s+(.+))?$`)
	pickOpenAIRE = regexp.MustCompile(`(?:^|[-/])o[134](?:$|-)`)
)

func defaultPickClock(at, now time.Time) string {
	loc := now.Location()
	if loc == nil {
		loc = time.Local
	}
	a, n := at.In(loc), now.In(loc)
	if a.Year() == n.Year() && a.YearDay() == n.YearDay() {
		return a.Format("15:04")
	}
	return a.Format("2 Jan 15:04")
}

func hasWord(s, word string) bool {
	for _, f := range strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	}) {
		if f == word {
			return true
		}
	}
	return false
}

// modelScopeKind classifies a quota window name's model scope, or returns ""
// for unscoped span windows ("5 h", "7 d", "1 d", "1 mo") and non-model scopes.
func modelScopeKind(windowName string) string {
	m := pickWindowRE.FindStringSubmatch(strings.TrimSpace(windowName))
	if m == nil || strings.TrimSpace(m[1]) == "" {
		return ""
	}
	sc := strings.ToLower(strings.TrimSpace(m[1]))
	switch {
	case strings.Contains(sc, "gemini"):
		return "gemini"
	case strings.Contains(sc, "claude") || strings.Contains(sc, "gpt") || sc == "3p":
		return "claude-gpt"
	case sc == "opus" || hasWord(sc, "opus"):
		return "opus"
	case sc == "sonnet" || hasWord(sc, "sonnet"):
		return "sonnet"
	case sc == "haiku" || hasWord(sc, "haiku"):
		return "haiku"
	default:
		return ""
	}
}

func windowMatchesModel(windowName, resolvedModel string) bool {
	kind := modelScopeKind(windowName)
	if kind == "" {
		return true
	}
	m := strings.ToLower(strings.TrimSpace(resolvedModel))
	if m == "" {
		return true
	}
	switch kind {
	case "gemini", "claude-gpt":
		switch {
		case strings.Contains(m, "gemini"):
			return kind == "gemini"
		case strings.Contains(m, "claude") || strings.Contains(m, "opus") || strings.Contains(m, "sonnet") ||
			strings.Contains(m, "haiku") || strings.Contains(m, "gpt") || strings.Contains(m, "openai") ||
			pickOpenAIRE.MatchString(m):
			return kind == "claude-gpt"
		default:
			return true // unclassifiable model keeps scoped windows conservatively
		}
	case "opus", "sonnet", "haiku":
		switch {
		case strings.Contains(m, "opus"):
			return kind == "opus"
		case strings.Contains(m, "sonnet"):
			return kind == "sonnet"
		case strings.Contains(m, "haiku"):
			return kind == "haiku"
		default:
			return true
		}
	default:
		return true
	}
}

func nonExpiredWindows(q *quota.Status, now time.Time) []quota.Window {
	if q == nil || len(q.Windows) == 0 {
		return nil
	}
	out := make([]quota.Window, 0, len(q.Windows))
	for _, w := range q.Windows {
		if w.ResetsAt != nil && !w.ResetsAt.After(now) {
			continue
		}
		if q.Source == quota.SourceSession && w.ResetsAt == nil && q.UpdatedAt != nil && now.Sub(*q.UpdatedAt) > pickSessionStaleAge {
			continue
		}
		out = append(out, w)
	}
	return out
}

// ApplicableWindows returns the non-expired quota windows on q that apply to
// resolvedModel at now (decision 0046 §3.1).
func ApplicableWindows(q *quota.Status, resolvedModel string, now time.Time) []quota.Window {
	nonExp := nonExpiredWindows(q, now)
	if len(nonExp) == 0 {
		return nil
	}
	out := make([]quota.Window, 0, len(nonExp))
	for _, w := range nonExp {
		if windowMatchesModel(w.Name, resolvedModel) {
			out = append(out, w)
		}
	}
	return out
}

func resolveEntryModel(entry core.ProviderEntry, prof provider.Profile) string {
	if entry.Model != "" {
		if len(prof.Models) == 0 || slices.Contains(prof.Models, entry.Model) {
			return entry.Model
		}
	}
	if prof.DefaultModel != "" {
		return prof.DefaultModel
	}
	if len(prof.Models) > 0 {
		return prof.Models[0]
	}
	return ""
}

type evaluatedEntry struct {
	index         int
	entry         core.ProviderEntry
	profName      string
	authKind      string
	resolvedModel string
	eligible      bool
	skipWhy       string
	pressureKnown bool
	pressure      float64
	load          int
	score         float64
}

func (c evaluatedEntry) label(disambiguateModel bool) string {
	name := c.profName
	if name == "" {
		name = c.entry.Profile
	}
	if disambiguateModel && c.resolvedModel != "" {
		return fmt.Sprintf("%s (%s)", name, c.resolvedModel)
	}
	return name
}

func loadText(n int) string {
	if n <= 0 {
		return "idle"
	}
	return fmt.Sprintf("%d active", n)
}

func roundPct(v float64) int {
	return int(math.Round(v))
}

func ineligibleSentence(label, skipWhy string) string {
	switch {
	case strings.HasPrefix(skipWhy, "out of quota"),
		strings.HasPrefix(skipWhy, "not on this host"),
		strings.HasPrefix(skipWhy, "not allowed"),
		skipWhy == "at 100%":
		return fmt.Sprintf("%s is %s", label, skipWhy)
	case skipWhy == "no balance left":
		return fmt.Sprintf("%s has no balance left", label)
	default:
		return fmt.Sprintf("%s cannot run (%s)", label, skipWhy)
	}
}

// PickProvider selects the best eligible provider entry for a new thread under
// policy (decision 0046 §3). Pure and deterministic; mirrors web/src/provider-pick.ts.
func PickProvider(in PickInput) PickResult {
	fmtClock := in.FormatClock
	if fmtClock == nil {
		fmtClock = defaultPickClock
	}
	profByID := make(map[string]provider.Profile, len(in.Profiles))
	for _, p := range in.Profiles {
		profByID[p.ID] = p
	}
	quotaByProfile := make(map[string]*quota.Status, len(in.Quotas))
	for i := range in.Quotas {
		q := in.Quotas[i]
		quotaByProfile[q.Profile] = &q
	}
	accountOf := func(profileID string) string {
		if q := quotaByProfile[profileID]; q != nil && q.Account != "" {
			return q.Account
		}
		if in.Accounts != nil {
			if a := in.Accounts[profileID]; a != "" {
				return a
			}
		}
		return profileID
	}

	// Latest quota UpdatedAt per account, for loadByAccount recent-turn check.
	updatedByAccount := map[string]*time.Time{}
	for _, q := range quotaByProfile {
		if q.UpdatedAt == nil {
			continue
		}
		acct := accountOf(q.Profile)
		if prev := updatedByAccount[acct]; prev == nil || q.UpdatedAt.After(*prev) {
			u := *q.UpdatedAt
			updatedByAccount[acct] = &u
		}
	}

	// Decision 0046 §3.3: distinct non-archived threads per account where
	// (Running || Starting != nil || Handover) or (RunEndedAt > q.UpdatedAt && now - RunEndedAt <= 10m).
	loadByAccount := map[string]int{}
	seenThreads := map[string]bool{}
	for _, th := range in.Threads {
		if th.ArchivedAt != nil || th.Profile == "" {
			continue
		}
		if th.ID != "" {
			if seenThreads[th.ID] {
				continue
			}
			seenThreads[th.ID] = true
		}
		acct := accountOf(th.Profile)
		if th.Running || th.Starting != nil || th.Handover {
			loadByAccount[acct]++
			continue
		}
		if th.RunEndedAt != nil {
			upd := updatedByAccount[acct]
			afterReading := upd == nil || th.RunEndedAt.After(*upd)
			recent := in.Now.Sub(*th.RunEndedAt) <= pickRecentEndWindow
			if afterReading && recent {
				loadByAccount[acct]++
			}
		}
	}

	evalList := func(entries []core.ProviderEntry) []evaluatedEntry {
		out := make([]evaluatedEntry, 0, len(entries))
		for i, entry := range entries {
			ev := evaluatedEntry{index: i, entry: entry}
			prof, ok := profByID[entry.Profile]
			if !ok {
				ev.skipWhy = "not on this host"
				out = append(out, ev)
				continue
			}
			ev.profName = prof.Name
			ev.authKind = prof.AuthKind
			ev.resolvedModel = resolveEntryModel(entry, prof)
			if prof.Unavailable != "" {
				ev.skipWhy = strings.TrimSuffix(strings.TrimSpace(prof.Unavailable), ".")
				out = append(out, ev)
				continue
			}
			if !AllowedProvider(prof, in.Project, in.Policy) {
				ev.skipWhy = "not allowed for this project"
				out = append(out, ev)
				continue
			}
			q := quotaByProfile[entry.Profile]
			nonExp := nonExpiredWindows(q, in.Now)
			var applicable []quota.Window
			var otherScoped []quota.Window
			for _, w := range nonExp {
				if windowMatchesModel(w.Name, ev.resolvedModel) {
					applicable = append(applicable, w)
				} else if modelScopeKind(w.Name) != "" {
					otherScoped = append(otherScoped, w)
				}
			}
			// Check applicable windows >= 100%.
			exhausted := false
			var exhaustReset *time.Time
			for _, w := range applicable {
				if w.UsedPct >= 100 {
					exhausted = true
					if w.ResetsAt != nil && (exhaustReset == nil || w.ResetsAt.After(*exhaustReset)) {
						r := *w.ResetsAt
						exhaustReset = &r
					}
				}
			}
			if exhausted {
				if exhaustReset != nil {
					ev.skipWhy = "out of quota until " + fmtClock(*exhaustReset, in.Now)
				} else {
					ev.skipWhy = "at 100%"
				}
				out = append(out, ev)
				continue
			}
			// Check api-key balance > 0.
			if prof.AuthKind == "api-key" && q != nil && q.Balance != nil && q.Balance.Amount != nil && *q.Balance.Amount <= 0 {
				ev.skipWhy = "no balance left"
				out = append(out, ev)
				continue
			}
			// Model-bucket-aware OutUntil (decision 0046 §3.2).
			if q != nil && q.OutUntil != nil && q.OutUntil.After(in.Now) {
				otherExhausted := false
				for _, w := range otherScoped {
					if w.UsedPct >= 100 {
						otherExhausted = true
						break
					}
				}
				allApplicableCool := len(applicable) > 0
				for _, w := range applicable {
					if w.UsedPct >= pickOutCoolLimit {
						allApplicableCool = false
						break
					}
				}
				if !(otherExhausted && allApplicableCool) {
					ev.skipWhy = "out of quota until " + fmtClock(*q.OutUntil, in.Now)
					out = append(out, ev)
					continue
				}
			}
			ev.eligible = true
			if len(applicable) > 0 {
				ev.pressureKnown = true
				ev.pressure = applicable[0].UsedPct
				for _, w := range applicable[1:] {
					if w.UsedPct > ev.pressure {
						ev.pressure = w.UsedPct
					}
				}
			} else {
				ev.pressure = pickNeutralPressure
			}
			ev.load = loadByAccount[accountOf(entry.Profile)]
			hot := 0.0
			if ev.pressureKnown && ev.pressure >= pickHotThreshold {
				hot = pickHotPenalty
			}
			ev.score = ev.pressure + hot + pickLoadWeight*float64(ev.load)
			out = append(out, ev)
		}
		return out
	}

	evalPrimary := evalList(in.Policy.Primary)
	var subPrimary, paidPrimary []evaluatedEntry
	for _, ev := range evalPrimary {
		if !ev.eligible {
			continue
		}
		if ev.authKind == "api-key" {
			paidPrimary = append(paidPrimary, ev)
		} else {
			subPrimary = append(subPrimary, ev)
		}
	}
	pool := subPrimary
	if len(pool) == 0 {
		pool = paidPrimary
	}
	if len(pool) > 0 {
		best := pool[0]
		if in.Policy.PickMode == core.PickModeBalance {
			for _, cand := range pool[1:] {
				if cand.score < best.score {
					best = cand
				}
			}
		} else {
			// PickMode == "order" (default): first eligible Primary with !(pressureKnown && pressure >= 85), else first eligible Primary.
			for _, cand := range pool {
				if !(cand.pressureKnown && cand.pressure >= pickHotThreshold) {
					best = cand
					break
				}
			}
		}
		reason := ""
		if best.index != 0 && len(evalPrimary) > 0 {
			first := evalPrimary[0]
			sameProf := first.entry.Profile == best.entry.Profile && first.resolvedModel != best.resolvedModel
			firstLabel := first.label(sameProf)
			bestLabel := best.label(sameProf)
			switch {
			case !first.eligible:
				reason = fmt.Sprintf("Skipped %s (%s)", firstLabel, first.skipWhy)
			case first.authKind == "api-key" && best.authKind != "api-key":
				reason = fmt.Sprintf("Preferred subscription %s over pay-per-token %s", bestLabel, firstLabel)
			case in.Policy.PickMode != core.PickModeBalance:
				reason = fmt.Sprintf("Skipped %s (%d%% used)", firstLabel, roundPct(first.pressure))
			default:
				switch {
				case best.pressureKnown && first.pressureKnown && roundPct(best.pressure) < roundPct(first.pressure):
					reason = fmt.Sprintf("Balanced to %s · %d%% vs %d%% on %s", bestLabel, roundPct(best.pressure), roundPct(first.pressure), firstLabel)
				case best.load < first.load:
					reason = fmt.Sprintf("Balanced to %s · %s vs %s on %s", bestLabel, loadText(best.load), loadText(first.load), firstLabel)
				case best.pressureKnown && !first.pressureKnown:
					reason = fmt.Sprintf("Balanced to %s · %d%% vs unknown on %s", bestLabel, roundPct(best.pressure), firstLabel)
				case !best.pressureKnown && first.pressureKnown:
					reason = fmt.Sprintf("Balanced to %s · unknown vs %d%% on %s", bestLabel, roundPct(first.pressure), firstLabel)
				default:
					reason = fmt.Sprintf("Balanced to %s", bestLabel)
				}
			}
		}
		return PickResult{
			Found:         true,
			Entry:         best.entry,
			ResolvedModel: best.resolvedModel,
			Reason:        reason,
		}
	}

	// Zero Primary entries eligible: pick first eligible Fallback entry in stored order.
	evalFallback := evalList(in.Policy.Fallback)
	for _, cand := range evalFallback {
		if !cand.eligible {
			continue
		}
		reason := ""
		if len(evalPrimary) > 0 {
			first := evalPrimary[0]
			sameProf := first.entry.Profile == cand.entry.Profile && first.resolvedModel != cand.resolvedModel
			reason = fmt.Sprintf("Skipped %s (%s)", first.label(sameProf), first.skipWhy)
		} else if cand.index > 0 {
			first := evalFallback[0]
			sameProf := first.entry.Profile == cand.entry.Profile && first.resolvedModel != cand.resolvedModel
			reason = fmt.Sprintf("Skipped %s (%s)", first.label(sameProf), first.skipWhy)
		}
		return PickResult{
			Found:         true,
			Entry:         cand.entry,
			ResolvedModel: cand.resolvedModel,
			Reason:        reason,
		}
	}

	reason := ""
	if len(evalPrimary) > 0 {
		reason = ineligibleSentence(evalPrimary[0].label(false), evalPrimary[0].skipWhy)
	} else if len(evalFallback) > 0 {
		reason = ineligibleSentence(evalFallback[0].label(false), evalFallback[0].skipWhy)
	}
	return PickResult{Found: false, Reason: reason}
}
