package usage

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/meros/fyr/internal/quota"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/tokens"
)

// V0.usage-quota: quota calibration, pacing and tokens-per-quota estimates.
// Combines live provider quota readings, historical quota_samples and exact
// ledger timestamps per account to estimate:
//   - tokens in the current window (5 h, 7 d, scoped windows)
//   - quota-weighted units per 1 % of quota, and raw tokens per 1 % / full window
//   - pacing vs. elapsed window time, projected utilization and estimated run-out time

// ModelWeight returns a coarse relative quota-cost multiplier for a model name.
// Mirrors store.weightedSQL so rollup totals and window estimates agree.
func ModelWeight(model string) float64 {
	low := strings.ToLower(model)
	switch {
	case strings.Contains(low, "opus"):
		return 1.67
	case strings.Contains(low, "haiku"), strings.Contains(low, "flash"), strings.Contains(low, "mini"):
		return 0.33
	default:
		return 1.0
	}
}

// Weighted converts raw token counts into input-equivalent quota weight units:
// input 1×, output (including thinking) 5×, 5m cache write 1.25×, 1h cache
// write 2×, cache read 0.1×.
func Weighted(c tokens.Count) float64 {
	return float64(c.Input) +
		5.0*float64(c.Output) +
		1.25*float64(c.CacheWrite5m) +
		2.0*float64(c.CacheWrite1h) +
		0.1*float64(c.CacheRead)
}

// WeightedModel applies both kind weights and model tier weights.
func WeightedModel(model string, c tokens.Count) float64 {
	return Weighted(c) * ModelWeight(model)
}

var winSpanRE = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*(h|d|w|mo)(?:\s+(.+))?$`)

// ParseWindow parses a canonical quota window name ("5 h", "7 d", "7 d Opus",
// "5 h Gemini", "7 d Claude & GPT") into its span in hours and optional model
// scope.
func ParseWindow(name string) (spanHours float64, scope string) {
	m := winSpanRE.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil {
		return 0, ""
	}
	k, err := strconv.ParseFloat(m[1], 64)
	if err != nil || k <= 0 {
		return 0, ""
	}
	switch strings.ToLower(m[2]) {
	case "h":
		spanHours = k
	case "d":
		spanHours = k * 24
	case "w":
		spanHours = k * 24 * 7
	case "mo":
		spanHours = k * 24 * 30
	}
	return spanHours, strings.TrimSpace(m[3])
}

// ModelMatchesScope reports whether a ledger model id counts toward a scoped
// quota window ("", "Opus", "Sonnet", "Haiku", "Gemini", "Claude & GPT").
func ModelMatchesScope(model, scope string) bool {
	sc := strings.ToLower(strings.TrimSpace(scope))
	if sc == "" {
		return true
	}
	low := strings.ToLower(model)
	switch sc {
	case "opus":
		return strings.Contains(low, "opus")
	case "sonnet":
		return strings.Contains(low, "sonnet")
	case "haiku":
		return strings.Contains(low, "haiku")
	case "gemini":
		return strings.Contains(low, "gemini")
	case "claude & gpt", "claude and gpt":
		return strings.Contains(low, "claude") || strings.Contains(low, "opus") ||
			strings.Contains(low, "sonnet") || strings.Contains(low, "haiku") ||
			strings.Contains(low, "gpt") || strings.Contains(low, "o1") ||
			strings.Contains(low, "o3") || strings.Contains(low, "o4")
	default:
		return strings.Contains(low, sc)
	}
}

// QuotaWindowEst is one quota window's live state, pacing and calibrated
// token capacity estimate.
type QuotaWindowEst struct {
	Name               string     `json:"name"`
	SpanHours          float64    `json:"spanHours"`
	Scope              string     `json:"scope,omitempty"`
	UsedPct            float64    `json:"usedPct"`
	ResetsAt           *time.Time `json:"resetsAt,omitempty"`
	ElapsedPct         float64    `json:"elapsedPct,omitempty"`
	ProjectedPct       float64    `json:"projectedPct,omitempty"`
	RunOutAt           *time.Time `json:"runOutAt,omitempty"`
	WindowTokens       int64      `json:"windowTokens,omitempty"`
	WindowWeighted     float64    `json:"windowWeighted,omitempty"`
	WindowReports      int64      `json:"windowReports,omitempty"`
	WindowObservedPct  float64    `json:"windowObservedPct,omitempty"`
	WeightedPerPct     float64    `json:"weightedPerPct,omitempty"`
	EstTokensPerPct    int64      `json:"estTokensPerPct,omitempty"`
	EstWindowTokens    int64      `json:"estWindowTokens,omitempty"`
	EstRemainingTokens int64      `json:"estRemainingTokens,omitempty"`
	Method             string     `json:"method,omitempty"`  // "samples" | "window" | "previous"
	Samples            int        `json:"samples,omitempty"` // intervals or cycles used
}

// QuotaAccount is one billing/login account's quota status and calibration.
type QuotaAccount struct {
	Account   string           `json:"account"`
	Label     string           `json:"label"`
	Providers []string         `json:"providers,omitempty"`
	Kind      string           `json:"kind"`
	Source    string           `json:"source,omitempty"`
	UpdatedAt *time.Time       `json:"updatedAt,omitempty"`
	Stale     bool             `json:"stale,omitempty"`
	Error     string           `json:"error,omitempty"`
	Balance   *quota.Balance   `json:"balance,omitempty"`
	Windows   []QuotaWindowEst `json:"windows,omitempty"`
}

// QuotaView is a host's answer to GET /api/usage/quota.
type QuotaView struct {
	Accounts []QuotaAccount `json:"accounts"`
}

const (
	minWindowPctForCalib   = 2.0
	minIntervalDeltaPct    = 2.0
	minPrevCyclePeakPct    = 5.0
	minElapsedForProjected = 5.0
	sampleHistoryLookback  = 30 * 24 * time.Hour
	resetMatchTolerance    = 5 * time.Minute
)

// RecordQuotaSamples persists fresh (non-stale) quota window readings for each
// account so calibration improves across cycles and survives resets.
func (m *Meter) RecordQuotaSamples(statuses []quota.Status, accountOf func(profile string) (account, billing string)) {
	if m == nil || accountOf == nil {
		return
	}
	seen := map[string]bool{}
	for _, st := range statuses {
		if st.Stale || len(st.Windows) == 0 {
			continue
		}
		acct, _ := accountOf(st.Profile)
		if acct == "" || seen[acct] {
			continue
		}
		seen[acct] = true
		at := time.Now().UTC()
		if st.UpdatedAt != nil && !st.UpdatedAt.IsZero() {
			at = st.UpdatedAt.UTC()
		}
		for _, w := range st.Windows {
			var res time.Time
			if w.ResetsAt != nil {
				res = w.ResetsAt.UTC()
			}
			if err := m.st.RecordQuotaSample(store.QuotaSample{
				Account: acct, Window: w.Name, At: at, UsedPct: w.UsedPct, ResetsAt: res,
			}); err != nil && m.Logf != nil {
				m.Logf("usage: quota sample %s/%s: %v", acct, w.Name, err)
			}
		}
	}
}

// QuotaEstimate combines the host's current quota statuses, stored quota
// samples and usage ledger into calibrated tokens-per-quota and pacing views
// per account.
func (m *Meter) QuotaEstimate(now time.Time, statuses []quota.Status, l Lookup) (QuotaView, error) {
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	var provNames map[string]string
	if l.Providers != nil {
		provNames = l.Providers()
	}

	// Group statuses by account (multiple profiles on one login share one account).
	type acctEntry struct {
		account   string
		st        quota.Status
		providers []string
		names     []string
	}
	var order []string
	byAcct := map[string]*acctEntry{}
	for _, st := range statuses {
		var acct string
		if l.AccountOf != nil {
			acct, _ = l.AccountOf(st.Profile)
		}
		if acct == "" {
			acct = st.Profile
		}
		e := byAcct[acct]
		if e == nil {
			e = &acctEntry{account: acct, st: st}
			byAcct[acct] = e
			order = append(order, acct)
		} else if len(e.st.Windows) == 0 && len(st.Windows) > 0 {
			e.st = st
		}
		e.providers = append(e.providers, st.Profile)
		name := st.Profile
		if n := provNames[st.Profile]; n != "" {
			name = n
		}
		e.names = append(e.names, name)
	}

	out := QuotaView{Accounts: make([]QuotaAccount, 0, len(order))}
	for _, acctID := range order {
		e := byAcct[acctID]
		sort.Strings(e.providers)
		sort.Strings(e.names)
		qa := QuotaAccount{
			Account:   e.account,
			Label:     strings.Join(e.names, " · "),
			Providers: e.providers,
			Kind:      e.st.Kind,
			Source:    e.st.Source,
			UpdatedAt: e.st.UpdatedAt,
			Stale:     e.st.Stale,
			Error:     e.st.Error,
			Balance:   e.st.Balance,
		}
		if len(e.st.Windows) > 0 {
			samples, err := m.st.QuotaSamples(e.account, now.Add(-sampleHistoryLookback))
			if err != nil {
				return QuotaView{}, err
			}
			since := now
			for _, w := range e.st.Windows {
				spanH, _ := ParseWindow(w.Name)
				if spanH > 0 {
					start := windowStart(now, w.ResetsAt, spanH)
					if start.Before(since) {
						since = start
					}
				}
			}
			for _, s := range samples {
				if s.At.Before(since) {
					since = s.At
				}
				if spanH, _ := ParseWindow(s.Window); spanH > 0 && !s.ResetsAt.IsZero() {
					cs := s.ResetsAt.Add(-time.Duration(spanH * float64(time.Hour)))
					if cs.Before(since) {
						since = cs
					}
				}
			}
			var rows []store.UsageAccountRow
			if since.Before(now) {
				rows, err = m.st.UsageAccountRows(e.account, since)
				if err != nil {
					return QuotaView{}, err
				}
			}
			byWin := map[string][]store.QuotaSample{}
			for _, s := range samples {
				byWin[s.Window] = append(byWin[s.Window], s)
			}
			qa.Windows = make([]QuotaWindowEst, 0, len(e.st.Windows))
			for _, w := range e.st.Windows {
				qa.Windows = append(qa.Windows, estimateWindow(now, w, rows, byWin[w.Name]))
			}
		}
		out.Accounts = append(out.Accounts, qa)
	}
	return out, nil
}

func windowStart(now time.Time, resetsAt *time.Time, spanHours float64) time.Time {
	span := time.Duration(spanHours * float64(time.Hour))
	if resetsAt != nil && resetsAt.After(now) {
		start := resetsAt.UTC().Add(-span)
		if !start.After(now) {
			return start
		}
	}
	return now.Add(-span)
}

func sumRows(rows []store.UsageAccountRow, from, to time.Time, scope string, inclusiveStart bool) (raw int64, weighted float64, reports int64) {
	seen := map[string]bool{}
	for _, r := range rows {
		if inclusiveStart {
			if r.At.Before(from) {
				continue
			}
		} else if !r.At.After(from) {
			continue
		}
		if r.At.After(to) {
			continue
		}
		if !ModelMatchesScope(r.Model, scope) {
			continue
		}
		raw += Total(r.Count)
		weighted += WeightedModel(r.Model, r.Count)
		if r.Report != "" && !seen[r.Report] {
			seen[r.Report] = true
			reports++
		}
	}
	return raw, weighted, reports
}

func sameCycle(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return false
	}
	d := a.Sub(b)
	if d < 0 {
		d = -d
	}
	return d <= resetMatchTolerance
}

func estimateWindow(now time.Time, w quota.Window, rows []store.UsageAccountRow, samples []store.QuotaSample) QuotaWindowEst {
	spanH, scope := ParseWindow(w.Name)
	est := QuotaWindowEst{
		Name:      w.Name,
		SpanHours: spanH,
		Scope:     scope,
		UsedPct:   w.UsedPct,
		ResetsAt:  w.ResetsAt,
	}
	if spanH <= 0 {
		return est
	}
	span := time.Duration(spanH * float64(time.Hour))
	start := windowStart(now, w.ResetsAt, spanH)

	// Pacing metrics (only when reset time is known and in the future).
	if w.ResetsAt != nil && w.ResetsAt.After(now) && !start.After(now) {
		elapsed := now.Sub(start)
		ep := (elapsed.Seconds() / span.Seconds()) * 100
		if ep < 0 {
			ep = 0
		}
		if ep > 100 {
			ep = 100
		}
		est.ElapsedPct = round1(ep)
		if ep >= minElapsedForProjected && w.UsedPct > 0 {
			proj := w.UsedPct / (ep / 100)
			est.ProjectedPct = round1(proj)
			if w.UsedPct < 100 && proj > 100 {
				// Linear run-out projection from window start.
				secsToFull := elapsed.Seconds() * (100.0 / w.UsedPct)
				runOut := start.Add(time.Duration(secsToFull * float64(time.Second)))
				if runOut.After(now) && runOut.Before(w.ResetsAt.UTC()) {
					est.RunOutAt = &runOut
				}
			}
		}
	}

	// Ledger tokens observed by Fyr inside this window.
	winRaw, winW, winRep := sumRows(rows, start, now, scope, true)
	est.WindowTokens = winRaw
	est.WindowWeighted = math.Round(winW)
	est.WindowReports = winRep

	// Tier 1: Calibrate from clean sample intervals in the same cycle.
	type ratio struct {
		wPerPct   float64
		rawPerW   float64
		rawPerPct float64
	}
	var ratios []ratio
	for i := 1; i < len(samples); i++ {
		prev, cur := samples[i-1], samples[i]
		if !cur.At.After(prev.At) || !sameCycle(prev.ResetsAt, cur.ResetsAt) {
			continue
		}
		dp := cur.UsedPct - prev.UsedPct
		if dp < minIntervalDeltaPct {
			continue
		}
		dr, dw, _ := sumRows(rows, prev.At, cur.At, scope, false)
		if dw <= 0 {
			continue
		}
		ratios = append(ratios, ratio{
			wPerPct:   dw / dp,
			rawPerW:   float64(dr) / dw,
			rawPerPct: float64(dr) / dp,
		})
	}

	var wPerPct, rawPerPct float64
	switch {
	case len(ratios) >= 2:
		sort.Slice(ratios, func(i, j int) bool { return ratios[i].wPerPct < ratios[j].wPerPct })
		// External usage pulls dw/dp downward, never upward: use median for 2-3
		// intervals and 70th percentile for >=4 to stay robust against external-use
		// intervals while not over-shooting on noisy spikes.
		idx := len(ratios) / 2
		if len(ratios) >= 4 {
			idx = int(math.Floor(0.7 * float64(len(ratios)-1)))
		}
		wPerPct = ratios[idx].wPerPct
		if winW > 0 {
			rawPerPct = wPerPct * (float64(winRaw) / winW)
		} else {
			rawPerPct = ratios[idx].rawPerPct
		}
		est.Method = "samples"
		est.Samples = len(ratios)

	case w.UsedPct >= minWindowPctForCalib && winW > 0:
		// Tier 2: Day-1 calibration directly from current window totals.
		wPerPct = winW / w.UsedPct
		rawPerPct = float64(winRaw) / w.UsedPct
		est.Method = "window"
		est.Samples = 1

	default:
		// Tier 3: Fall back to the most recent completed/active cycle in history
		// (for instance right after a window reset to 0 %).
		for i := len(samples) - 1; i >= 0; i-- {
			s := samples[i]
			if s.UsedPct < minPrevCyclePeakPct || s.ResetsAt.IsZero() {
				continue
			}
			cs := s.ResetsAt.Add(-span)
			cr, cw, _ := sumRows(rows, cs, s.At, scope, true)
			if cw <= 0 {
				continue
			}
			wPerPct = cw / s.UsedPct
			if winW > 0 {
				rawPerPct = wPerPct * (float64(winRaw) / winW)
			} else {
				rawPerPct = float64(cr) / s.UsedPct
			}
			est.Method = "previous"
			est.Samples = 1
			break
		}
	}

	if wPerPct > 0 {
		est.WeightedPerPct = math.Round(wPerPct)
		est.EstTokensPerPct = int64(math.Round(rawPerPct))
		est.EstWindowTokens = int64(math.Round(rawPerPct * 100))
		remPct := math.Max(0, 100-w.UsedPct)
		est.EstRemainingTokens = int64(math.Round(rawPerPct * remPct))
		if winW > 0 {
			est.WindowObservedPct = round1(winW / wPerPct)
		}
	}
	return est
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
