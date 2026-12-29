// Package provider keeps the host's providers (decision
// 0015): a provider is a CLI adapter + an auth + an endpoint + the models it
// offers. Fyr runs every provider through its adapter (the plain `claude`
// binary today), never through a wrapper. Secrets live in package secrets;
// a provider only names one.
package provider

import (
	"fmt"
	"github.com/meros/fyr/internal/cli/adapters"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/quota"
)

// KindEndpoint is the UI's kind for an api-key provider. A cli-login's kind
// is its CLI's cli.Caps.LoginKind ("claude-account", "agy-account").
const KindEndpoint = "endpoint"

// adapterFor is the built-in CLI adapter for cliID ("" is claude); an id
// the registry does not know is an error.
func adapterFor(cliID string) (cli.Adapter, error) { return adapters.Get(cliID) }

// defaultBinary is the adapter's binary; "" for an unknown CLI.
func defaultBinary(cliID string) string {
	if ad, ok := adapters.Lookup(cliID); ok {
		return ad.DefaultBinary()
	}
	return ""
}

// defaultConfigDir is the adapter's config folder; "" for an unknown CLI.
func defaultConfigDir(cliID string) string {
	if ad, ok := adapters.Lookup(cliID); ok {
		return ad.DefaultConfigDir()
	}
	return ""
}

// Statuses.
const (
	Ready      = "ready"
	NeedsLogin = "needs-login"
	NeedsKey   = "needs-key"
)

// Provider is what the store keeps. It never holds a secret value.
type Provider struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Color    string       `json:"color,omitempty"`
	CLI      string       `json:"cli"`
	Auth     cli.Auth     `json:"auth"`
	Endpoint cli.Endpoint `json:"endpoint"`
	// KeyRef: where an auto-imported key is read ("env:NAME" or
	// "file:/path") until the owner stores one.
	KeyRef        string      `json:"keyRef,omitempty"`
	Models        []cli.Model `json:"models"`
	DefaultModel  string      `json:"defaultModel,omitempty"`
	DefaultEffort string      `json:"defaultEffort,omitempty"`
	// TokenLogin: a cli-login that logs in with its stored token only; its
	// folder's login (maybe another account's) does not count, and it does
	// not start without the token.
	TokenLogin bool `json:"tokenLogin,omitempty"`
	// Projects limits the provider to these project ids on this host; empty
	// (with empty Groups) offers it to every project.
	Projects []string `json:"projects,omitempty"`
	// Groups limits the provider to projects in these group ids (decision 0047);
	// combined with Projects (union), empty with empty Projects offers it to all.
	Groups []string `json:"groups,omitempty"`
	// Link joins this record with the records of the same account on other
	// hosts (decision 0056); "" is a provider on this host alone. A front
	// writes it, at most one record of a link per host.
	Link string `json:"link,omitempty"`
	// QuotaKind: "" picks by auth and endpoint.
	QuotaKind string `json:"quotaKind,omitempty"`
	// Imported: where an imported provider came from ("" when made here).
	Imported  string    `json:"imported,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// what the provider reports (Models is the part that is on),
	// when a check last succeeded, why the last one failed ("" when it did
	// not), and when one last ran (the daily check's clock).
	Catalog    []CatalogModel `json:"catalog,omitempty"`
	CheckedAt  time.Time      `json:"checkedAt,omitzero"`
	CheckError string         `json:"checkError,omitempty"`
	// CheckNote: the last successful check is only Fyr's known list (the
	// CLI named its aliases only); "" when the provider gave its own list.
	CheckNote string    `json:"checkNote,omitempty"`
	TriedAt   time.Time `json:"triedAt,omitzero"`
}

// Kind is the UI's word for the auth and CLI.
func (p Provider) Kind() string {
	if p.Auth.Kind == cli.APIKey {
		return KindEndpoint
	}
	if ad, err := adapterFor(p.CLI); err == nil && ad.Caps().LoginKind != "" {
		return ad.Caps().LoginKind
	}
	def, _ := adapters.Lookup(adapters.Default)
	return def.Caps().LoginKind // a CLI this Fyr does not know shows as the default's account
}

// loginQuota is the quota kind a cli-login on the CLI reads; "" is none.
func loginQuota(cliID string) string {
	if ad, err := adapterFor(cliID); err == nil {
		return ad.Caps().LoginQuota
	}
	return ""
}

func (p Provider) binary() string { return defaultBinary(p.CLI) }

// SecretName is the provider's name in the secret store.
func SecretName(id string) string { return id + ".key" }

var idRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,47}$`)

// ValidID: ids name secrets and appear in URLs.
func ValidID(id string) bool { return idRE.MatchString(id) }

var envNameRE = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

func (p Provider) validate() error {
	if !ValidID(p.ID) {
		return fmt.Errorf("bad provider id %q", p.ID)
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("a provider needs a name")
	}
	switch p.Auth.Kind {
	case cli.CLILogin, cli.NoAuth:
	case cli.APIKey:
		if p.Endpoint.BaseURL != "" && !strings.HasPrefix(p.Endpoint.BaseURL, "https://") && !strings.HasPrefix(p.Endpoint.BaseURL, "http://") {
			return fmt.Errorf("the endpoint must be an http(s) URL")
		}
	default:
		return fmt.Errorf("unknown auth %q", p.Auth.Kind)
	}
	for k := range p.Endpoint.ModelEnv {
		if !envNameRE.MatchString(k) || secretName(k) {
			return fmt.Errorf("bad model variable %q", k)
		}
	}
	switch p.QuotaKind {
	case "", quota.KindAnthropic, quota.KindAgy, quota.KindDeepSeek, quota.KindOpenRouter, quota.KindNone:
	default:
		return fmt.Errorf("unknown quota kind %q", p.QuotaKind)
	}
	return nil
}

func isDefaultConfigDir(cliID, configDir, home string) bool {
	if configDir == "" {
		return true
	}
	def := defaultConfigDir(cliID)
	if def == "" {
		return false
	}
	return filepath.Clean(hostfs.ExpandHome(configDir, home)) == filepath.Clean(hostfs.ExpandHome(def, home))
}

// quotaSpec is where the provider's allowance is read.
func (p Provider) quotaSpec(home ...string) *quota.Spec {
	h := ""
	if len(home) > 0 {
		h = home[0]
	}
	kind := p.QuotaKind
	if kind == "" {
		switch {
		case p.Auth.Kind == cli.CLILogin && loginQuota(p.CLI) != "":
			if lq := loginQuota(p.CLI); lq == quota.KindAgy && !isDefaultConfigDir(p.CLI, p.Auth.ConfigDir, h) {
				kind = quota.KindNone
			} else {
				kind = lq
			}
		case strings.Contains(p.Endpoint.BaseURL, "openrouter.ai"):
			kind = quota.KindOpenRouter
		case strings.Contains(p.Endpoint.BaseURL, "deepseek.com"):
			kind = quota.KindDeepSeek
		default:
			kind = quota.KindNone
		}
	}
	s := &quota.Spec{Kind: kind}
	switch kind {
	case quota.KindAnthropic:
		s.ConfigDir = p.Auth.ConfigDir
		s.Token = p.TokenLogin // its own token, never the folder's login
	case quota.KindAgy:
		s.ConfigDir = p.Auth.ConfigDir
	}
	return s
}

// identity: two providers on one account share one quota entry.
func (p Provider) identity(home string) string {
	if p.TokenLogin {
		// The token is the account; the folder may be another account's.
		return "token:" + p.ID
	}
	if p.Auth.Kind == cli.CLILogin {
		dir := p.Auth.ConfigDir
		if dir == "" {
			dir = defaultConfigDir(p.CLI)
		}
		if loginQuota(p.CLI) != quota.KindAnthropic {
			return p.CLI + ":" + filepath.Clean(hostfs.ExpandHome(dir, home))
		}
		return quota.Identity(quota.Resolve(quota.Profile{Spec: &quota.Spec{Kind: quota.KindAnthropic, ConfigDir: dir}}, home))
	}
	src := "secret:" + p.Auth.Secret
	if p.KeyRef != "" {
		src = p.KeyRef
	}
	// The default CLI's endpoint keys carry no CLI: they predate other CLIs,
	// and a key that changed would lose the endpoint's quota data.
	if adapters.ID(p.CLI) != adapters.Default {
		return p.CLI + ":" + p.Kind() + ":" + src + "@" + p.Endpoint.BaseURL
	}
	return p.Kind() + ":" + src + "@" + p.Endpoint.BaseURL
}

// Profile is the launch config the agent runs (threads, handover and quota
// keep using profiles by id).
func (p Provider) Profile(key func() (string, error), permissionMode string) Profile {
	ids := make([]string, 0, len(p.Models))
	for _, m := range p.Models {
		ids = append(ids, m.ID)
	}
	def := p.DefaultModel
	if def == "" && len(ids) > 0 {
		def = ids[0]
	}
	return Profile{ID: p.ID, Name: p.Name, Binary: p.binary(), Color: p.Color, Models: ids, DefaultModel: def,
		PermissionMode: permissionMode, Quota: p.quotaSpec(), ConfigDir: p.Auth.ConfigDir,
		CLI: p.CLI, AuthKind: string(p.Auth.Kind), Auth: p.Auth, Endpoint: p.Endpoint, Key: key, KeyRequired: p.Auth.Kind == cli.APIKey || p.TokenLogin,
		ModelCaps: p.Models, DefaultEffort: p.DefaultEffort, Projects: p.Projects, Groups: p.Groups, Link: p.Link}
}

// modelsFor gives each id its name and effort levels: the catalog's, else a known model of the adapter; other ids get none.
func modelsFor(cliID string, ids []string, endpoint bool, catalog ...CatalogModel) []cli.Model {
	var known []cli.Model
	usesKnown := !endpoint
	if ad, err := adapterFor(cliID); err == nil {
		known = ad.Caps().Models
		usesKnown = usesKnown || ad.Caps().EndpointUsesModels
	}
	out := []cli.Model{}
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		m := cli.Model{ID: id}
		if c, ok := (Provider{Catalog: catalog}).catalogModel(id); ok && !c.Manual {
			m = cli.Model{ID: id, Name: c.Name, Efforts: c.Efforts}
		} else if usesKnown {
			for _, k := range known {
				if k.ID == id {
					m = k
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// secretName: an environment variable that holds a secret.
func secretName(k string) bool {
	for _, w := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "PASS", "AUTH"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}
