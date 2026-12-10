package picli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// V0.pi-account-plans: pi ends a turn with the provider's error as its
// errorMessage. Two of them are not the owner's move but Fyr's:
//
//   - a plan's allowance is used up ("429 … Monthly Google AI Ultra
//     allowance reached (resets in 3d 4h)…"): Fyr's quota wait and
//     fallback read a notice that opens with "Usage limit reached";
//   - the account's sign-in has ended ("… Run /login to sign in again."):
//     the account needs a fresh Log in, so Fyr marks its folder signed out
//     until pi writes a new login.
//
// The patterns are pi 1.9.0's own (its non-retryable provider limit
// pattern, less the pay-per-use ones, and its sign-in-again hints).

var planLimitRE = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`monthly google ai ultra allowance reached`,
	`reached (?:your monthly|today's) .*?(?:allowance|limit)`,
	`monthly usage limit reached`,
	`GoUsageLimitError`,
	`FreeUsageLimitError`,
	`subscription_sharing_(?:workplace_individual_)?usage_limit_exceeded`,
	`usage_limit_reached`,
}, "|"))

var signedOutRE = regexp.MustCompile(`(?i)run /login to sign in again|sign-in is no longer valid|sign in again`)

// statusRE is the HTTP status pi puts before a provider's message.
var statusRE = regexp.MustCompile(`^\d{3}\s+`)

// Notice reads a pi turn's error: the text Fyr shows for it, and whether it
// says the account's sign-in has ended.
func Notice(err string) (text string, signedOut bool) {
	msg := strings.TrimSpace(statusRE.ReplaceAllString(strings.TrimSpace(err), ""))
	switch {
	case msg == "":
		return err, false
	case planLimitRE.MatchString(msg):
		return "Usage limit reached · " + msg, false
	case signedOutRE.MatchString(msg):
		return "The pi login of this account has ended: press Log in on its page in Settings → Providers. (" + msg + ")", true
	}
	return err, false
}

// signedOutFile marks a pi folder whose sign-in pi said has ended. A login
// after it (pi writes auth.json) makes it stale.
const signedOutFile = ".fyr-signed-out"

// markSignedOut marks agentDir signed out; it never touches pi's own files.
func markSignedOut(agentDir string) {
	if agentDir == "" {
		return
	}
	_ = os.WriteFile(filepath.Join(agentDir, signedOutFile), []byte("pi said the sign-in has ended\n"), 0o600)
}

// signedOut reports a mark newer than the folder's auth.json.
func signedOut(agentDir string) bool {
	m, err := os.Stat(filepath.Join(agentDir, signedOutFile))
	if err != nil {
		return false
	}
	a, err := os.Stat(filepath.Join(agentDir, "auth.json"))
	return err != nil || !a.ModTime().After(m.ModTime())
}
