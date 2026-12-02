package provider

import (
	"strings"

	"github.com/meros/fyr/internal/cli"
)

// V0.typed-events-tokens: from internal/usage, which no longer imports the
// CLI seam (decision 0045 (4)); the ledger stores the word it returns.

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
