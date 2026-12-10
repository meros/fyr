package picli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/core"
)

// pi 1.9.0's wordings (google-interactions classifyGoogleInteractionsError,
// google-ai-ultra SIGN_IN_AGAIN).
func TestNotice(t *testing.T) {
	at := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, in  string
		quota     bool
		reset     time.Duration
		signedOut bool
	}{
		{"ultra allowance", "429 Resource has been exhausted. Monthly Google AI Ultra allowance reached (resets in 3d 4h). Use a Gemini API key until then. Learn more: https://ai.dev/connect", true, 76 * time.Hour, false},
		{"google's own words", "429 You have reached your monthly Gemini allowance. Resets in 2h 5m. Learn more: https://ai.dev/connect", true, 2*time.Hour + 5*time.Minute, false},
		{"no reset", "429 Monthly Google AI Ultra allowance reached. Use a Gemini API key until then.", true, 0, false},
		{"ended sign-in", "Your Google AI Ultra plan sign-in is no longer valid. Run /login to sign in again.", false, 0, true},
		{"401", "401 Request had invalid authentication credentials. Run /login to sign in again.", false, 0, true},
		{"per-minute", "429 Resource has been exhausted (e.g. check quota).", false, 0, false},
		{"other", "500 internal error", false, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, out := Notice(tc.in)
			if out != tc.signedOut {
				t.Fatalf("signedOut = %v, want %v", out, tc.signedOut)
			}
			if got := core.QuotaNotice(text) != ""; got != tc.quota {
				t.Fatalf("quota = %v for %q", got, text)
			}
			if out && !strings.Contains(strings.ToLower(text), "login") {
				t.Fatalf("an ended sign-in must read as a login failure: %q", text)
			}
			if !tc.quota {
				return
			}
			r := core.QuotaReset(&core.Failure{Class: core.ClassQuota, Message: text, At: at})
			switch {
			case tc.reset == 0 && r != nil:
				t.Fatalf("reset %v, want none", r)
			case tc.reset != 0 && (r == nil || !r.Equal(at.Add(tc.reset))):
				t.Fatalf("reset %v, want %v", r, at.Add(tc.reset))
			}
		})
	}
}

func TestSignedOutMark(t *testing.T) {
	dir := t.TempDir()
	auth := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(auth, []byte(`{"google-ai-ultra":{"type":"oauth"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := cli.Auth{Kind: cli.CLILogin, ConfigDir: dir}
	if !LoggedIn(a) {
		t.Fatal("a folder with a login is logged in")
	}
	markSignedOut(dir)
	if LoggedIn(a) {
		t.Fatal("pi said the sign-in ended: not logged in")
	}
	later := time.Now().Add(time.Second)
	if err := os.Chtimes(auth, later, later); err != nil { // pi wrote a new login
		t.Fatal(err)
	}
	if !LoggedIn(a) {
		t.Fatal("a login after the mark is logged in again")
	}
}
