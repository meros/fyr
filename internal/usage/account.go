package usage

import (
	"crypto/sha256"
	"encoding/hex"
)

// AccountID is the ledger's name for an account: the quota identity (V0.44:
// two providers on one login are one account), hashed so that no login
// folder or key source reaches a client.
func AccountID(identity string) string {
	sum := sha256.Sum256([]byte(identity))
	return "a_" + hex.EncodeToString(sum[:6])
}
