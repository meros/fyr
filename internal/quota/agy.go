package quota

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/meros/fyr/internal/proc"
)

type agyUsageReply struct {
	Status  string `json:"status"`
	Error   string `json:"error"`
	Command *struct {
		Name string `json:"name"`
		Data *struct {
			Groups []agyGroup `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

type agyGroup struct {
	Name    string      `json:"name"`
	Buckets []agyBucket `json:"buckets"`
}

type agyBucket struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
	Disabled          bool     `json:"disabled"`
}

var (
	agySpanRE    = regexp.MustCompile(`^(\d+)\s*(h|hr|hours?|d|days?|w|wk|weeks?|mo|months?)$`)
	agyModelsSuf = regexp.MustCompile(`(?i)\s+models?$`)
	agyAndWord   = regexp.MustCompile(`(?i)\s+and\s+`)
	agyLongRE    = regexp.MustCompile(`[A-Za-z0-9_\-#/]{40,}`)
)

// fetchAgy reads an Antigravity account's quota windows through `agy -p /usage
// --output-format json` (V0.agy-quota). It spends no quota and starts no turn.
func (s *Service) fetchAgy(ctx context.Context, t target) result {
	if s.home != "" && t.spec.ConfigDir != "" {
		def := filepath.Clean(filepath.Join(s.home, ".gemini"))
		if filepath.Clean(t.spec.ConfigDir) != def {
			return result{err: &fail{class: errOther, msg: "Antigravity quota is only supported for the default ~/.gemini login"}}
		}
	}
	read := s.ReadAgyUsage
	if read == nil {
		read = defaultReadAgyUsage
	}
	bin := t.binary
	if bin == "" {
		bin = "agy"
	}
	raw, err := read(ctx, bin, t.spec.ConfigDir)
	if len(raw) > 0 {
		ws, errMsg, f := parseAgyUsage(raw)
		if f == nil {
			return result{windows: ws}
		}
		if errMsg != "" {
			return result{err: classifyAgyError(errMsg)}
		}
		if err == nil {
			return result{err: f}
		}
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return result{err: &fail{class: errOther, msg: "Antigravity CLI (agy) not found"}}
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return result{err: &fail{class: errSlow, msg: "Antigravity did not report its usage in time"}}
		}
		return result{err: classifyAgyError(err.Error())}
	}
	return result{err: &fail{class: errTransient, msg: "The provider sent an unreadable reply"}}
}

func defaultReadAgyUsage(ctx context.Context, binary, _ string) ([]byte, error) {
	// proc.Command: agy starts the MCP servers of the user's config for
	// every run; on timeout the whole group goes, not only agy (V0.agy-quota-background).
	cmd := proc.Command(ctx, binary, "-p", "/usage", "--output-format", "json")
	cmd.Dir = os.TempDir()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if out := bytes.TrimSpace(stdout.Bytes()); len(out) > 0 {
			return out, err
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, err
	}
	return bytes.TrimSpace(stdout.Bytes()), nil
}

// parseAgyUsage decodes the JSON reply of `agy -p /usage --output-format json`
// into Fyr's windows. Group order from the CLI is kept (Gemini before Claude &
// GPT) with shorter spans first inside each group (5 h before 7 d).
func parseAgyUsage(raw []byte) ([]Window, string, *fail) {
	var r agyUsageReply
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, "", &fail{class: errTransient, msg: "The provider sent an unreadable reply"}
	}
	if r.Error != "" {
		return nil, r.Error, &fail{class: errOther, msg: "Could not read Antigravity usage"}
	}
	if r.Status != "" && !strings.EqualFold(r.Status, "SUCCESS") {
		return nil, "status " + r.Status, &fail{class: errOther, msg: "Could not read Antigravity usage"}
	}
	if r.Command == nil || r.Command.Data == nil {
		return nil, "", &fail{class: errOther, msg: "The provider sent an unexpected reply"}
	}
	var ws []Window
	for _, g := range r.Command.Data.Groups {
		scope := agyScopeName(g.Name)
		var gws []Window
		for _, b := range g.Buckets {
			if b.Disabled || b.RemainingFraction == nil {
				continue
			}
			name := agyWindowName(b, scope)
			if name == "" {
				continue
			}
			rem := math.Max(0, math.Min(1, *b.RemainingFraction))
			w := Window{Name: name, UsedPct: pct((1 - rem) * 100)}
			if b.ResetTime != "" {
				if at, err := time.Parse(time.RFC3339Nano, b.ResetTime); err == nil && at.After(time.Unix(86400, 0)) {
					// Unused buckets report Unix epoch 0 (1970-01-01T00:00:00Z): no active reset window.
					utc := at.UTC()
					w.ResetsAt = &utc
				}
			}
			gws = append(gws, w)
		}
		sortWindows(gws)
		ws = append(ws, gws...)
	}
	if len(ws) == 0 {
		return nil, "", &fail{class: errOther, msg: "The provider sent no usage windows"}
	}
	return ws, "", nil
}

func agyScopeName(group string) string {
	s := strings.TrimSpace(group)
	if s == "" {
		return ""
	}
	s = agyModelsSuf.ReplaceAllString(s, "")
	s = agyAndWord.ReplaceAllString(s, " & ")
	return strings.TrimSpace(s)
}

func agySpanName(window, name string) string {
	w := strings.ToLower(strings.TrimSpace(window))
	switch strings.ReplaceAll(w, " ", "") {
	case "5h", "five_hour", "5_hour", "5hours", "5hour":
		return "5 h"
	case "weekly", "week", "1w", "7d", "seven_day", "7_day", "7days", "7day":
		return "7 d"
	case "daily", "day", "1d", "one_day":
		return "1 d"
	case "hourly", "hour", "1h", "one_hour":
		return "1 h"
	case "monthly", "month", "1mo", "one_month":
		return "1 mo"
	}
	if m := agySpanRE.FindStringSubmatch(w); m != nil {
		u := m[2]
		switch {
		case strings.HasPrefix(u, "mo"):
			u = "mo"
		case strings.HasPrefix(u, "h"):
			u = "h"
		case strings.HasPrefix(u, "d"):
			u = "d"
		case strings.HasPrefix(u, "w"):
			u = "w"
		}
		return m[1] + " " + u
	}
	low := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.Contains(low, "five hour") || strings.Contains(low, "5-hour") || strings.Contains(low, "5 hour"):
		return "5 h"
	case strings.Contains(low, "weekly") || strings.Contains(low, "7-day") || strings.Contains(low, "7 day"):
		return "7 d"
	case strings.Contains(low, "daily"):
		return "1 d"
	}
	if window != "" {
		return strings.TrimSpace(window)
	}
	return strings.TrimSpace(name)
}

func agyWindowName(b agyBucket, scope string) string {
	span := agySpanName(b.Window, b.Name)
	if span == "" {
		span = strings.TrimSpace(b.ID)
	}
	if span == "" {
		return ""
	}
	if scope != "" && !strings.Contains(strings.ToLower(span), strings.ToLower(scope)) {
		return span + " " + scope
	}
	return span
}

func normalizeAgyWindow(s string) string {
	low := strings.ToLower(strings.TrimSpace(s))
	switch low {
	case "gemini-5h":
		return "5 h Gemini"
	case "gemini-weekly", "gemini-7d":
		return "7 d Gemini"
	case "3p-5h":
		return "5 h Claude & GPT"
	case "3p-weekly", "3p-7d":
		return "7 d Claude & GPT"
	}
	// Handle "<span-token> <scope>" spellings like "5h gemini", "weekly gemini", "7 d claude and gpt".
	fields := strings.Fields(s)
	if len(fields) >= 2 {
		if span := agySpanName(fields[0], ""); windowHours(span) < math.MaxFloat64 {
			if scope := agyScopeName(strings.Join(fields[1:], " ")); scope != "" {
				return span + " " + scope
			}
		}
		if len(fields) >= 3 {
			if span := agySpanName(fields[0]+" "+fields[1], ""); windowHours(span) < math.MaxFloat64 {
				if scope := agyScopeName(strings.Join(fields[2:], " ")); scope != "" {
					return span + " " + scope
				}
			}
		}
	}
	return ""
}

func classifyAgyError(text string) *fail {
	clean := agyLongRE.ReplaceAllString(secretLike.ReplaceAllString(text, "[token]"), "[token]")
	clean = strings.Join(strings.Fields(clean), " ")
	if r := []rune(clean); len(r) > 200 {
		clean = string(r[:200]) + "…"
	}
	low := strings.ToLower(text)
	switch {
	case strings.Contains(low, "rate limit") || strings.Contains(low, "429") || strings.Contains(low, "too many requests"):
		return &fail{class: errLimited, msg: "Rate limited by the provider; trying again later", detail: clean}
	case strings.Contains(low, "authentication required") || strings.Contains(low, "not logged in") || strings.Contains(low, "not signed in") || strings.Contains(low, "no credentials") || strings.Contains(low, "unauthenticated"):
		return &fail{class: errOther, msg: "No Antigravity login found; run this provider once", detail: clean}
	case strings.Contains(low, "expired") || strings.Contains(low, "invalid_grant") || strings.Contains(low, "unauthorized") || strings.Contains(low, "401"):
		return &fail{class: errOther, msg: loginExpired, detail: clean}
	case strings.Contains(low, "timeout") || strings.Contains(low, "deadline") || strings.Contains(low, "connection refused") || strings.Contains(low, "dial tcp") || strings.Contains(low, "no such host") || strings.Contains(low, "unavailable") || strings.Contains(low, "502") || strings.Contains(low, "503") || strings.Contains(low, "504"):
		return &fail{class: errTransient, msg: "Could not reach the provider", detail: clean}
	default:
		return &fail{class: errOther, msg: "Could not read Antigravity usage", detail: clean}
	}
}
