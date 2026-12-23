package fakeclaude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The session transcript the fake keeps under CLAUDE_CONFIG_DIR, as the CLI
// does (V0.45).

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// transcript is the session's transcript file, or "" without a config dir.
func (f *fake) transcript() string {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "projects", nonAlnum.ReplaceAllString(mustWd(), "-"), f.session+".jsonl")
}

func (f *fake) record(role, text string) {
	p := f.transcript()
	if p == "" {
		return
	}
	os.MkdirAll(filepath.Join(strings.TrimSuffix(p, ".jsonl"), "tool-results"), 0o700)
	os.WriteFile(filepath.Join(strings.TrimSuffix(p, ".jsonl"), "tool-results", "fake.txt"), []byte("saved tool output"), 0o600)
	file, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	b, _ := json.Marshal(msg{"type": role, "sessionId": f.session, "message": msg{"role": role, "content": text}})
	file.Write(append(b, '\n'))
}

// firstUser is the first user text of the transcript.
func (f *fake) firstUser() string {
	b, err := os.ReadFile(f.transcript())
	if err != nil {
		return "no transcript"
	}
	for _, l := range strings.Split(string(b), "\n") {
		var m struct {
			Type    string `json:"type"`
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(l), &m) == nil && m.Type == "user" {
			return m.Message.Content
		}
	}
	return "empty transcript"
}

func mustWd() string { d, _ := os.Getwd(); return d }
