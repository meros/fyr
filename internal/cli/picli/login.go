package picli

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/hostfs"
)

// Login runs `pi auth login <provider>` in the account's folder: pi prints a
// sign-in link and reads the redirect URL or code pasted back (proved
// against pi 1.8.0). Which of pi's providers it signs in to is the account's
// PI_PROVIDER.

// LoginArgs are the arguments of a login to provider in configDir.
func LoginArgs(provider, configDir string) []string {
	args := []string{"auth", "login", provider}
	if configDir != "" {
		args = append(args, "--agent-dir", hostfs.ExpandHome(configDir, ""))
	}
	return args
}

// LoginSpec is a login with no provider named: it cannot run (LoginNeed says
// what to do); LoginSpecFor is the one Fyr uses.
func (a Adapter) LoginSpec(base []string, configDir string, token bool) cli.LoginSpec {
	return a.LoginSpecFor(base, configDir, token, cli.Endpoint{})
}

// LoginSpecFor is the login of the account's PI_PROVIDER.
func (Adapter) LoginSpecFor(base []string, configDir string, _ bool, e cli.Endpoint) cli.LoginSpec {
	p := e.ModelEnv[ProviderVar]
	if p == "" {
		p = "anthropic"
	}
	return cli.LoginSpec{Binary: "pi", Args: LoginArgs(p, configDir), Terminal: true, Env: cli.LoginEnv(base, CredentialVars)}
}

var (
	urlRE  = regexp.MustCompile(`https://\S+`)
	longRE = regexp.MustCompile(`[A-Za-z0-9_\-#/=%.]{40,}`)
)

// loginErrorWords mark a line of a login worth showing.
var loginErrorWords = []string{"invalid", "error", "failed", "cancelled", "canceled", "expired", "unknown"}

func (Adapter) ParseLogin(buf []byte, _ bool) cli.LoginOut {
	text := cli.Plain(buf)
	var o cli.LoginOut
	if ms := urlRE.FindAllString(text, -1); len(ms) > 0 {
		o.URL = strings.TrimRight(ms[0], ".,)")
	}
	o.Prompt = strings.Contains(strings.ToLower(text), "paste")
	o.Line = cli.LastErrorLine(text, loginErrorWords, Redact)
	return o
}

// Redact removes anything token-like from a line meant for a person.
func Redact(s string) string { return longRE.ReplaceAllString(s, "••••") }

func (Adapter) RedactLogin(s string) string { return Redact(s) }

func (a Adapter) LoginNeed(configDir string, token bool) string {
	return a.LoginNeedFor(configDir, token, cli.Endpoint{})
}

// LoginNeedFor says how to sign in to the account's PI_PROVIDER.
func (Adapter) LoginNeedFor(configDir string, _ bool, e cli.Endpoint) string {
	p := e.ModelEnv[ProviderVar]
	if p == "" {
		p = "<provider>"
	}
	cmd := "pi " + strings.Join(LoginArgs(p, configDir), " ")
	return "Press Log in to sign in here. Or run `" + cmd + "` in a terminal on this host."
}

// ListModels asks pi which models its folder (or key) can use: `get_available_models`.
func (a Adapter) ListModels(ctx context.Context, l cli.Launch) (cli.Listing, error) {
	l.MCPConfigFile, l.AllowedTools, l.Resume, l.Session, l.Model, l.Effort, l.SystemPrompt, l.Runner = "", nil, false, "", "", "", "", nil
	if l.Dir == "" {
		l.Dir = os.TempDir()
	}
	s, err := a.start(l, cli.Handlers{}, "")
	if err != nil {
		return cli.Listing{}, err
	}
	sess := s.(*session)
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()
	res, err := sess.command(ctx, cli.Msg{"type": "get_available_models"})
	if err != nil {
		if ctx.Err() != nil {
			return cli.Listing{}, fmt.Errorf("pi did not list its models in time")
		}
		return cli.Listing{}, fmt.Errorf("pi: %v", err)
	}
	raw, _ := res["models"].([]any)
	only := ""
	if l.Auth.Kind == cli.APIKey {
		only = providerOf(l)
	}
	ms := parseModels(raw, only)
	// V0.pi-account-plans: an account that signs in to one plan lists that
	// plan's models, or all of its folder's when the plan lists none yet.
	if p := l.Endpoint.ModelEnv[ProviderVar]; only == "" && p != "" {
		if mine := parseModels(raw, p); len(mine) > 0 {
			ms = mine
		}
	}
	if len(ms) == 0 {
		if only != "" {
			return cli.Listing{}, fmt.Errorf("pi lists no %s models for this key", only)
		}
		return cli.Listing{}, fmt.Errorf("pi lists no models: sign in to a provider in this folder")
	}
	out := cli.Listing{Models: ms}
	for _, m := range ms {
		out.Reported = append(out.Reported, m.ID)
	}
	return out, nil
}

// parseModels reads pi's model objects: id "<provider>/<id>", the reasoning
// levels for a reasoning model; only, when set, keeps one provider's.
func parseModels(raw []any, only string) []cli.Model {
	var out []cli.Model
	seen := map[string]bool{}
	for _, x := range raw {
		m, _ := x.(map[string]any)
		prov, _ := m["provider"].(string)
		id, _ := m["id"].(string)
		if prov == "" || id == "" || (only != "" && prov != only) {
			continue
		}
		full := prov + "/" + id
		if seen[full] {
			continue
		}
		seen[full] = true
		name, _ := m["name"].(string)
		md := cli.Model{ID: full, Name: name}
		if r, _ := m["reasoning"].(bool); r {
			md.Efforts = reasoningEfforts
		}
		out = append(out, md)
	}
	return out
}
