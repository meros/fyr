package cli

import (
	"context"
	"time"
)

// QuotaReader is an adapter whose CLI reports the allowance left on its own
// login. Caps.LoginQuota names the quota kind; package quota reads a login
// of that kind through it, and keeps the windows, the waits and the HTTP
// readers of the other kinds itself.
type QuotaReader interface {
	// ReadQuota reads the windows of the login in q.ConfigDir. A failure the
	// owner should read is a *QuotaError.
	ReadQuota(ctx context.Context, q QuotaRead) ([]QuotaWindow, error)
	// QuotaWindowName is Fyr's window name for one of the CLI's own window
	// ids ("gemini-5h" is "5 h Gemini"), or "" for any other text.
	QuotaWindowName(id string) string
}

// QuotaRead is one quota read: the binary to run ("" is the adapter's), the
// login's config folder (expanded) and the home it is under.
type QuotaRead struct {
	Binary, ConfigDir, Home string
}

// QuotaWindow is one usage window as Fyr names it ("5 h", "7 d Gemini").
type QuotaWindow struct {
	Name     string
	UsedPct  float64
	ResetsAt *time.Time
}

// QuotaClass says how long a failed quota read waits before the next one.
type QuotaClass int

const (
	// QuotaOther: an error that waits the usual time.
	QuotaOther QuotaClass = iota
	// QuotaTransient: try again soon.
	QuotaTransient
	// QuotaLimited: the provider rate-limits the reads; back off.
	QuotaLimited
	// QuotaSlow: the read ran out of time; back off (V0.agy-quota-background).
	QuotaSlow
)

// QuotaError is a failed quota read for the owner's eyes: Msg never holds a
// secret; Detail is for the log, with secrets taken out.
type QuotaError struct {
	Class       QuotaClass
	Msg, Detail string
}

func (e *QuotaError) Error() string { return e.Msg }
