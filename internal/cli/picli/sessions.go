package picli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/meros/fyr/internal/cli"
	"github.com/meros/fyr/internal/fsutil"
)

// Pi keeps a session as <agentDir>/sessions/--<cwd>--/<time>_<id>.jsonl,
// <cwd> without its leading separator and with /, \ and : as - (pi
// docs/session-format.md; proved against pi 1.8.0).

// SessionsDir is where pi keeps sessions for auth a. An API-key provider's
// sessions go where its folder's would (prepareDirs).
func SessionsDir(a cli.Auth) string { return filepath.Join(AgentDir(a.ConfigDir), "sessions") }

// cwdFolder is pi's folder name for a working directory.
func cwdFolder(cwd string) string {
	c := strings.TrimLeft(filepath.Clean(cwd), `/\`)
	return "--" + strings.NewReplacer("/", "-", `\`, "-", ":", "-").Replace(c) + "--"
}

// SessionDirFor is the folder of the sessions of cwd under a sessions dir.
func SessionDirFor(dir, cwd string) string { return filepath.Join(dir, cwdFolder(cwd)) }

// SessionFile finds session sid's file under a sessions dir: in cwd's
// folder first, then in any; "" when there is none.
func SessionFile(dir, cwd, sid string) string {
	if sid == "" || strings.ContainsAny(sid, `/\*?[`) {
		return ""
	}
	pat := "*_" + sid + ".jsonl"
	if cwd != "" {
		if m, _ := filepath.Glob(filepath.Join(SessionDirFor(dir, cwd), pat)); len(m) > 0 {
			return m[len(m)-1]
		}
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "*", pat)); len(m) > 0 {
		return m[len(m)-1]
	}
	return ""
}

// CopySession copies a session's file between two sessions dirs, into the
// same folder name.
func CopySession(src, fromDir, toDir, sid string) error {
	rel, err := filepath.Rel(fromDir, src)
	if err != nil || strings.HasPrefix(rel, "..") {
		rel = filepath.Join(filepath.Base(filepath.Dir(src)), filepath.Base(src))
	}
	dst := filepath.Join(toDir, rel)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	return fsutil.CopyFile(src, dst, 0o600)
}

// LoggedIn reports whether pi's folder holds a login: a credential in its
// auth.json that pi has not since said has ended. It reads the file's
// keys, never a credential's value.
func LoggedIn(a cli.Auth) bool {
	dir := AgentDir(a.ConfigDir)
	if signedOut(dir) { // V0.pi-account-plans: pi said the sign-in ended
		return false
	}
	b, err := os.ReadFile(filepath.Join(dir, "auth.json"))
	if err != nil {
		return false
	}
	var m map[string]json.RawMessage
	return json.Unmarshal(b, &m) == nil && len(m) > 0
}

func (Adapter) SessionsDir(a cli.Auth) string { return SessionsDir(a) }

func (Adapter) SessionFile(dir, cwd, sid string) string { return SessionFile(dir, cwd, sid) }

func (Adapter) CopySession(src, fromDir, toDir, sid string) error {
	return CopySession(src, fromDir, toDir, sid)
}

func (Adapter) LoggedIn(a cli.Auth) bool { return LoggedIn(a) }
