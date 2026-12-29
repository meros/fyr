package claudecli

import (
	"encoding/json"

	"github.com/meros/fyr/internal/cli"
)

// AccountFile is the CLI's user config, where it notes the account of its
// login.
func (a Adapter) AccountFile(auth cli.Auth, home string) string {
	return a.MCPConfigFile(cli.Launch{Auth: auth}, home)
}

// ParseAccount is the account and its organization: one person's login in two
// organizations is two accounts with a quota each. Both are random UUIDs.
func (Adapter) ParseAccount(b []byte) string {
	var c struct {
		OAuth struct {
			Account string `json:"accountUuid"`
			Org     string `json:"organizationUuid"`
		} `json:"oauthAccount"`
	}
	if json.Unmarshal(b, &c) != nil || c.OAuth.Account == "" || c.OAuth.Org == "" {
		return ""
	}
	return c.OAuth.Account + "/" + c.OAuth.Org
}
