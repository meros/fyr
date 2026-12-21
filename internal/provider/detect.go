package provider

import (
	"github.com/meros/fyr/internal/cli/adapters"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/quota"
)

// Found is a login, endpoint or key found on this host (V0.50). Detection
// reads; it never changes anything, never runs a program and never keeps
// a secret value: a key is known by where it is (KeyRef), not by value.
type Found struct {
	ID        string            `json:"id"` // the provider id an import creates
	Name      string            `json:"name"`
	Kind      string            `json:"kind"`
	CLI       string            `json:"cli,omitempty"`
	Source    string            `json:"source"` // where it was found, for the owner
	ConfigDir string            `json:"configDir,omitempty"`
	BaseURL   string            `json:"baseURL,omitempty"`
	ModelEnv  map[string]string `json:"modelEnv,omitempty"`
	Models    []cli.Model       `json:"models"`
	Default   string            `json:"defaultModel,omitempty"`
	Color     string            `json:"color,omitempty"`
	QuotaKind string            `json:"quotaKind,omitempty"`
	// KeyFrom says where the key is, without the key ("OPENROUTER_API_KEY
	// in fyrd's environment", "/run/secrets/x").
	KeyFrom  string `json:"keyFrom,omitempty"`
	KeyRef   string `json:"-"`
	LoggedIn bool   `json:"loggedIn,omitempty"`
	// TokenLogin: the account logs in with a token (CLAUDE_CODE_OAUTH_TOKEN),
	// not with its folder's login, which may be another account's.
	TokenLogin bool `json:"tokenLogin,omitempty"`
	// Status is what the provider would be after the import.
	Status   string `json:"status"`
	Note     string `json:"note,omitempty"`
	Imported bool   `json:"imported"`
}

// Host is what detection looks at.
type Host struct {
	Home   string
	Getenv func(string) string
}

// Detect lists what can be imported: each built-in CLI's logins (its
// cli.Caps.Logins), then the endpoint keys in fyrd's environment
// (cli.Caps.EnvKeys) (V0.cli-caps).
func Detect(h Host) []Found {
	if h.Getenv == nil {
		h.Getenv = os.Getenv
	}
	var out []Found
	for _, ad := range adapters.All() {
		out = append(out, detectLogins(h, ad)...)
	}
	for _, ad := range adapters.All() {
		caps := ad.Caps()
		for _, k := range caps.EnvKeys {
			if h.Getenv(k.Env) == "" {
				continue
			}
			f := Found{ID: k.ID, Name: k.Name, Kind: KindEndpoint, CLI: ad.ID(), Source: k.Env + " in fyrd's environment",
				BaseURL: k.BaseURL, KeyFrom: k.Env + " in fyrd's environment", KeyRef: "env:" + k.Env, Status: Ready,
				QuotaKind: quotaKind(k.Quota), Models: []cli.Model{}}
			if caps.EndpointUsesModels {
				f.Models = modelsFor(ad.ID(), ids(caps.Models), true)
				if len(f.Models) > 0 {
					f.Default = f.Models[0].ID
				}
			} else {
				f.Note = "Add the model ids this endpoint should offer."
			}
			out = append(out, f)
		}
	}
	return out
}

// detectLogins finds a CLI's logged-in folders: ~/<Folder> and
// ~/<Folder>-*.
func detectLogins(h Host, ad cli.Adapter) []Found {
	caps := ad.Caps()
	lf := caps.Logins
	if lf == nil {
		return nil
	}
	dirs := []string{filepath.Join(h.Home, lf.Folder)}
	if m, _ := filepath.Glob(filepath.Join(h.Home, lf.Folder+"-*")); len(m) > 0 {
		sort.Strings(m)
		dirs = append(dirs, m...)
	}
	var out []Found
	for _, d := range dirs {
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			continue
		}
		// The folder under the home: ".claude", or ".pi/agent" (V0.pi-adapter).
		base, err := filepath.Rel(h.Home, d)
		if err != nil {
			base = filepath.Base(d)
		}
		base = filepath.ToSlash(base)
		f := Found{Kind: caps.LoginKind, CLI: ad.ID(), Source: "~/" + base, Models: modelsFor(ad.ID(), ids(caps.Models), false)}
		if base == lf.Folder {
			f.ID, f.Name = lf.ID, lf.Name
		} else {
			suffix := strings.TrimPrefix(base, lf.Folder+"-")
			f.ID, f.Name, f.ConfigDir = lf.ID+"-"+slug(suffix), lf.Name+" ("+suffix+")", "~/"+base
		}
		f.LoggedIn = ad.LoggedIn(cli.Auth{Kind: cli.CLILogin, ConfigDir: d})
		if !f.LoggedIn {
			continue // a folder without a login is nothing to import
		}
		qk := quotaKind(caps.LoginQuota)
		if qk == quota.KindAgy && f.ConfigDir != "" {
			// `agy -p /usage` reads the default ~/.gemini login only; secondary folders have no quota reader.
			qk = quota.KindNone
		}
		f.Status, f.QuotaKind = Ready, qk
		if len(f.Models) > 0 {
			f.Default = f.Models[0].ID
		}
		out = append(out, f)
	}
	return out
}

// quotaKind is a capability's quota kind, "" being none.
func quotaKind(k string) string {
	if k == "" {
		return quota.KindNone
	}
	return k
}

func ids(ms []cli.Model) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.ID
	}
	return out
}

func (h Host) dirFor(cliID, d string) string {
	if d == "" {
		d = defaultConfigDir(cliID)
	}
	return filepath.Clean(hostfs.ExpandHome(d, h.Home))
}

func slug(s string) string {
	s = regexp.MustCompile(`[^A-Za-z0-9_-]+`).ReplaceAllString(s, "-")
	if s == "" || !ValidID("x"+s) {
		return "x"
	}
	return s
}

// tildeHomeFor writes a path under home as ~/…; defDir is the CLI's default "".
func tildeHomeFor(p, home, defDir string) string {
	p = strings.ReplaceAll(strings.ReplaceAll(p, "${HOME}", home), "$HOME", home)
	if home != "" && strings.HasPrefix(p, home+"/") {
		p = "~" + p[len(home):]
	}
	if defDir != "" && (p == defDir || p == defDir+"/") {
		return ""
	}
	return p
}
