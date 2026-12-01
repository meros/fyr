package usage

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/meros/fyr/internal/cli"
)

// AccountID is the ledger's name for an account: the quota identity (V0.44:
// two providers on one login are one account), hashed so that no login
// folder or key source reaches a client.
func AccountID(identity string) string {
	sum := sha256.Sum256([]byte(identity))
	return "a_" + hex.EncodeToString(sum[:6])
}

// BillingOf is how a provider with this auth and endpoint is billed: a CLI
// login is a subscription; a key is billed per token, by the provider's API
// ("api-key") or by another endpoint ("endpoint"); anything else is "none".
func BillingOf(auth cli.Auth, endpoint cli.Endpoint) string {
	switch auth.Kind {
	case cli.CLILogin:
		return "subscription"
	case cli.APIKey:
		if endpoint.BaseURL != "" && !strings.Contains(endpoint.BaseURL, "anthropic.com") {
			return "endpoint"
		}
		return "api-key"
	}
	return "none"
}
