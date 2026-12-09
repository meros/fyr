package usage

import "github.com/meros/fyr/internal/quota"

// AccountID is the ledger's name for an account: the quota identity (V0.44:
// two providers on one login are one account), hashed so that no login
// folder or key source reaches a client.
func AccountID(identity string) string {
	return quota.AccountID(identity)
}
