package agycli

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/quota"
)

// Antigravity's quota (V0.agy-quota): `agy -p /usage --output-format json`
// lists an account's buckets in groups (Gemini, Claude & GPT); each bucket is
// a window Fyr names "<span> <scope>". The read spends no quota and starts no
// turn. Package quota keeps the windows; this file only reads them.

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
	agyLongRE = regexp.MustCompile(`[A-Za-z0-9_\-#/]{40,}`)
)

// readUsage runs agy's /usage (ReadUsage); tests replace it.
var readUsage = ReadUsage

// ReadQuota reads an Antigravity login's windows (cli.QuotaReader). Only the
// default ~/.gemini login can be read: /usage takes no config folder.
func (Adapter) ReadQuota(ctx context.Context, q cli.QuotaRead) ([]cli.QuotaWindow, error) {
	if q.Home != "" && q.ConfigDir != "" {
		def := filepath.Clean(filepath.Join(q.Home, ".gemini"))
		if filepath.Clean(q.ConfigDir) != def {
			return nil, &cli.QuotaError{Msg: "Antigravity quota is only supported for the default ~/.gemini login"}
		}
	}
	raw, err := readUsage(ctx, q.Binary, q.ConfigDir)
	if len(raw) > 0 {
		ws, errMsg, f := parseAgyUsage(raw)
		if f == nil {
			return ws, nil
		}
		if errMsg != "" {
			return nil, classifyAgyError(errMsg)
		}
		if err == nil {
			return nil, f
		}
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, &cli.QuotaError{Msg: "Antigravity CLI (agy) not found"}
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, &cli.QuotaError{Class: cli.QuotaSlow, Msg: "Antigravity did not report its usage in time"}
		}
		return nil, classifyAgyError(err.Error())
	}
	return nil, &cli.QuotaError{Class: cli.QuotaTransient, Msg: "The provider sent an unreadable reply"}
}

// parseAgyUsage decodes the JSON reply of `agy -p /usage --output-format json`
// into Fyr's windows. Group order from the CLI is kept (Gemini before Claude &
// GPT) with shorter spans first inside each group (5 h before 7 d).
func parseAgyUsage(raw []byte) ([]cli.QuotaWindow, string, *cli.QuotaError) {
	var r agyUsageReply
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, "", &cli.QuotaError{Class: cli.QuotaTransient, Msg: "The provider sent an unreadable reply"}
	}
	if r.Error != "" {
		return nil, r.Error, &cli.QuotaError{Msg: "Could not read Antigravity usage"}
	}
	if r.Status != "" && !strings.EqualFold(r.Status, "SUCCESS") {
		return nil, "status " + r.Status, &cli.QuotaError{Msg: "Could not read Antigravity usage"}
	}
	if r.Command == nil || r.Command.Data == nil {
		return nil, "", &cli.QuotaError{Msg: "The provider sent an unexpected reply"}
	}
	var ws []cli.QuotaWindow
	for _, g := range r.Command.Data.Groups {
		scope := agyScopeName(g.Name)
		var gws []cli.QuotaWindow
		for _, b := range g.Buckets {
			if b.Disabled || b.RemainingFraction == nil {
				continue
			}
			name := agyWindowName(b, scope)
			if name == "" {
				continue
			}
			rem := math.Max(0, math.Min(1, *b.RemainingFraction))
			w := cli.QuotaWindow{Name: name, UsedPct: math.Round(math.Max(0, (1-rem)*100)*10) / 10}
			if b.ResetTime != "" {
				if at, err := time.Parse(time.RFC3339Nano, b.ResetTime); err == nil && at.After(time.Unix(86400, 0)) {
					// Unused buckets report Unix epoch 0 (1970-01-01T00:00:00Z): no active reset window.
					utc := at.UTC()
					w.ResetsAt = &utc
				}
			}
			gws = append(gws, w)
		}
		sort.SliceStable(gws, func(i, j int) bool { return quota.LessWindow(gws[i].Name, gws[j].Name) })
		ws = append(ws, gws...)
	}
	if len(ws) == 0 {
		return nil, "", &cli.QuotaError{Msg: "The provider sent no usage windows"}
	}
	return ws, "", nil
}

func agyScopeName(group string) string { return quota.ScopeName(group) }

// agySpanName is Fyr's span for a bucket: its window, else the words of its
// name ("Five Hour Limit Remaining"), else what it says.
func agySpanName(window, name string) string {
	if n := quota.SpanName(window); n != "" {
		return n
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

// QuotaWindowName is Fyr's name for one of agy's bucket ids
// (cli.QuotaReader), so a quota wake can name "gemini-5h".
func (Adapter) QuotaWindowName(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "gemini-5h":
		return "5 h Gemini"
	case "gemini-weekly", "gemini-7d":
		return "7 d Gemini"
	case "3p-5h":
		return "5 h Claude & GPT"
	case "3p-weekly", "3p-7d":
		return "7 d Claude & GPT"
	}
	return ""
}

var agySecretLike = regexp.MustCompile(`sk-ant-[A-Za-z0-9_\-]+`)

func classifyAgyError(text string) *cli.QuotaError {
	clean := agyLongRE.ReplaceAllString(agySecretLike.ReplaceAllString(text, "[token]"), "[token]")
	clean = strings.Join(strings.Fields(clean), " ")
	if r := []rune(clean); len(r) > 200 {
		clean = string(r[:200]) + "…"
	}
	low := strings.ToLower(text)
	switch {
	case strings.Contains(low, "rate limit") || strings.Contains(low, "429") || strings.Contains(low, "too many requests"):
		return &cli.QuotaError{Class: cli.QuotaLimited, Msg: "Rate limited by the provider; trying again later", Detail: clean}
	case strings.Contains(low, "authentication required") || strings.Contains(low, "not logged in") || strings.Contains(low, "not signed in") || strings.Contains(low, "no credentials") || strings.Contains(low, "unauthenticated"):
		return &cli.QuotaError{Msg: "No Antigravity login found; run this provider once", Detail: clean}
	case strings.Contains(low, "expired") || strings.Contains(low, "invalid_grant") || strings.Contains(low, "unauthorized") || strings.Contains(low, "401"):
		return &cli.QuotaError{Msg: quota.LoginExpired, Detail: clean}
	case strings.Contains(low, "timeout") || strings.Contains(low, "deadline") || strings.Contains(low, "connection refused") || strings.Contains(low, "dial tcp") || strings.Contains(low, "no such host") || strings.Contains(low, "unavailable") || strings.Contains(low, "502") || strings.Contains(low, "503") || strings.Contains(low, "504"):
		return &cli.QuotaError{Class: cli.QuotaTransient, Msg: "Could not reach the provider", Detail: clean}
	default:
		return &cli.QuotaError{Msg: "Could not read Antigravity usage", Detail: clean}
	}
}
