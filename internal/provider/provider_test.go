package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/cli/claudecli"
	"github.com/meros/fyr/internal/quota"
	"github.com/meros/fyr/internal/secrets"
	"github.com/meros/fyr/internal/store"
)

const (
	routerKey = "sk-or-v1-ROUTERSECRET-9a8b"
	dsKey     = "sk-deepseek-FILESECRET-77aa"
	wrapTok   = "sk-ant-oat01-WRAPPERTOKEN-zzzz"
)

// fixture is a home with ~/.claude logged in, ~/.claude-empty without a
// login, and an OpenRouter key in fyrd's environment.
type fixture struct {
	home string
	env  map[string]string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	f := fixture{home: filepath.Join(t.TempDir(), "home"), env: map[string]string{"OPENROUTER_API_KEY": routerKey}}
	for _, d := range []string{".claude", ".claude-empty"} {
		os.MkdirAll(filepath.Join(f.home, d), 0o700)
	}
	os.WriteFile(filepath.Join(f.home, ".claude", ".credentials.json"), []byte(`{}`), 0o600)
	return f
}

func (f fixture) host() Host {
	return Host{Home: f.home, Getenv: func(k string) string { return f.env[k] }}
}

func byID(fs []Found) map[string]Found {
	m := map[string]Found{}
	for _, f := range fs {
		m[f.ID] = f
	}
	return m
}

// SPEC 0.5 V0.50 (3): detection on a fixture home reads, runs nothing and
// keeps no secret value.
func TestDetect(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	fs := Detect(f.host())
	m := byID(fs)
	a, r := m["claude"], m["openrouter"]
	if a.Kind != "claude-account" || a.ConfigDir != "" || a.Status != Ready || !a.LoggedIn {
		t.Fatalf("main: %+v", a)
	}
	if r.Kind != KindEndpoint || r.KeyRef != "env:OPENROUTER_API_KEY" || r.Status != Ready {
		t.Fatalf("openrouter: %+v", r)
	}
	if _, ok := m["claude-empty"]; ok {
		t.Fatal("a folder without a login is not a find")
	}
	if len(a.Models[0].Efforts) == 0 {
		t.Fatal("claude models carry efforts")
	}
	b, _ := json.Marshal(fs)
	for _, f := range fs {
		b = append(b, f.KeyRef+" "+f.Note+" "+f.KeyFrom...)
	}
	if strings.Contains(string(b), routerKey) {
		t.Fatal("secret in finds")
	}
}

func newReg(t *testing.T, f fixture) *Registry {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "fyr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r := &Registry{DB: st, Secrets: secrets.Files(filepath.Join(t.TempDir(), "secrets")), Home: f.home,
		Getenv: func(k string) string { return f.env[k] }, Detect: func() []Found { return Detect(f.host()) }}
	if err := r.Load(); err != nil {
		t.Fatal(err)
	}
	return r
}

// seed stores providers as an import would and reloads the registry.
func seed(t *testing.T, r *Registry, ps ...Provider) {
	t.Helper()
	for i, p := range ps {
		if p.CLI == "" {
			p.CLI = claudecli.ID
		}
		if p.Models == nil {
			p.Models = []cli.Model{}
		}
		if err := r.put(p, i); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Load(); err != nil {
		t.Fatal(err)
	}
}

func cmd(action string, args map[string]any) api.Cmd {
	return api.Cmd{CommandID: action + "-" + time.Now().Format("150405.000000000"), Action: action, Args: args}
}

// (1)(3) A key lives only in the secret store: not in the database, a DTO
// or a reply. Import on click copies a found key.
func TestKeysNeverLeave(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	r := newReg(t, f)
	rep := r.Run(cmd("provider.create", map[string]any{"name": "My Router", "kind": "endpoint", "baseURL": "https://openrouter.ai/api/",
		"key": routerKey, "models": []any{"anthropic/claude-opus", "z-ai/glm"}, "modelEnv": map[string]any{"ANTHROPIC_DEFAULT_HAIKU_MODEL": "z-ai/glm"}}))
	if !rep.OK {
		t.Fatal(rep.Error)
	}
	id := rep.Result.(map[string]string)["id"]
	if id != "my-router" {
		t.Fatal(id)
	}
	if !r.Secrets.Has(SecretName(id)) {
		t.Fatal("key not stored")
	}
	rows, _ := r.DB.Providers()
	list, _ := json.Marshal(r.List())
	repb, _ := json.Marshal(rep)
	for _, b := range append(rows, list, repb) {
		if strings.Contains(string(b), routerKey) || strings.Contains(string(b), "ROUTERSECRET") {
			t.Fatalf("key leaked: %s", b)
		}
	}
	d := r.List()[0]
	if !d.KeySet || d.KeyLast4 != "9a8b" || d.Status != Ready || d.Quota != quota.KindOpenRouter || d.BaseURL != "https://openrouter.ai/api" {
		t.Fatalf("%+v", d)
	}
	// Replace and clear the key.
	if rep := r.Run(cmd("provider.setKey", map[string]any{"id": id, "key": ""})); !rep.OK {
		t.Fatal(rep.Error)
	}
	if d := r.List()[0]; d.KeySet || d.Status != NeedsKey {
		t.Fatalf("%+v", d)
	}
	// Import the OpenRouter key from fyrd's environment on click.
	if rep := r.Run(cmd("provider.import", map[string]any{"foundId": "openrouter"})); !rep.OK {
		t.Fatal(rep.Error)
	}
	if v, _ := r.Secrets.Get(SecretName("openrouter")); v != routerKey {
		t.Fatal("import did not copy the key")
	}
	if rep := r.Run(cmd("provider.import", map[string]any{"foundId": "openrouter"})); rep.OK || rep.Status != 409 {
		t.Fatal("double import")
	}
}

func TestUpdateDeleteAndQuotaIdentity(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	r := newReg(t, f)
	seed(t, r, Provider{ID: "claudeAlt", Name: "Claude", Auth: cli.Auth{Kind: cli.CLILogin}},
		Provider{ID: "claudeAcme", Name: "Claude (acme)", Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: "~/.claude-acme"}})
	r.Run(cmd("provider.create", map[string]any{"name": "Claude again", "kind": "claude-account", "configDir": f.home + "/.claude"}))
	qs := r.QuotaProfiles()
	if len(qs) != 3 || qs[0].Identity != qs[2].Identity || qs[0].Identity == qs[1].Identity {
		t.Fatalf("identities: %q %q %q", qs[0].Identity, qs[1].Identity, qs[2].Identity)
	}
	svc := quota.New(qs, f.home)
	if len(svc.Snapshot()) != 3 {
		t.Fatal("one status per profile")
	}
	// V0.120: turning the default off needs another star in the same update.
	if rep := r.Run(cmd("provider.update", map[string]any{"id": "claudeAcme", "models": []any{"claude-sonnet-5-5", "my-custom"}, "defaultModel": "claude-sonnet-5-5", "defaultEffort": "high"})); !rep.OK {
		t.Fatal(rep.Error)
	}
	p, _ := r.get("claudeAcme")
	if len(p.Models) != 2 || p.DefaultModel != "claude-sonnet-5-5" || p.DefaultEffort != "high" || len(p.Models[1].Efforts) != 0 {
		t.Fatalf("%+v", p)
	}
	r.InUse = func(id string) int { return map[string]int{"claudeAlt": 2}[id] }
	if rep := r.Run(cmd("provider.delete", map[string]any{"id": "claudeAlt"})); rep.OK || rep.Status != 409 {
		t.Fatal("deleted a provider in use")
	}
	if rep := r.Run(cmd("provider.delete", map[string]any{"id": "claudeAcme"})); !rep.OK {
		t.Fatal(rep.Error)
	}
	if rep := r.Run(cmd("provider.create", map[string]any{"name": "x", "kind": "endpoint", "id": "../evil", "baseURL": "https://e"})); rep.OK {
		t.Fatal("bad id accepted")
	}
}

// SPEC 0.5 V0.50 (found live 14 Nov): an account that logs in with a token
// never shares the quota of the login folder it points at, and it is not
// offered for new threads or Hand over until its token is set.
func TestTokenLoginOwnIdentityAndUnavailable(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	r := newReg(t, f)
	main := Provider{ID: "claudeAlt", Auth: cli.Auth{Kind: cli.CLILogin}}
	tok := Provider{ID: "claudeAcme", Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: "~/.claude"}, TokenLogin: true}
	if main.identity(f.home) == tok.identity(f.home) {
		t.Fatalf("token account shares the folder's quota: %q", tok.identity(f.home))
	}
	if s := tok.quotaSpec(); !s.Token {
		t.Fatalf("token account reads the folder's login for quota: %+v", s)
	}
	seed(t, r, main, Provider{ID: "claudeAcme", Auth: cli.Auth{Kind: cli.CLILogin, ConfigDir: "~/.claude-acme"}, TokenLogin: true})
	for _, pr := range r.Profiles() {
		if pr.ID == "claudeAcme" && pr.Unavailable == "" {
			t.Fatal("a token account without its token is offered")
		}
		if pr.ID == "claudeAlt" && pr.Unavailable != "" {
			t.Fatalf("a ready account is unavailable: %q", pr.Unavailable)
		}
	}
}
