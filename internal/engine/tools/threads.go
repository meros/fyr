package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/rowpr"
	"github.com/meros/fyr/internal/mcp"
)

// threadTools are the reads of the owner's other threads (V0.22) and
// issue_link.
func threadTools(s *mcp.Server, h Host) {
	s.Add(mcp.Tool{Name: "threads",
		Description: "List the user's Fyr threads (other agent sessions): id, pinned (the owner's pin), state, title, project, PR and age, newest first, at most 30. Use it to find related work before starting new work.",
		Schema:      Obj(map[string]any{"query": Str("Filter on title, project or PR."), "state": Str("Only this state: asking, failed, blocked, done, working, waiting, seen, snoozed, settled.")}),
		Call: func(_ context.Context, self string, a map[string]any) (string, error) {
			q := strings.ToLower(strings.TrimSpace(fmt.Sprint(orEmpty(a["query"]))))
			want, _ := a["state"].(string)
			var b strings.Builder
			n := 0
			for _, d := range h.Snapshot() {
				if d.ArchivedAt != nil || n >= 30 {
					continue
				}
				pr := "" // V0.threads-row-pr: the PR the inbox row shows, not the first one the thread got
				if l := rowpr.Text(api.Records(d.Changes), d.PR); l != "" {
					pr = " · " + l
				}
				pin := "" // V0.104: the owner's pin; agents read it, never set it
				if d.PinnedAt != nil {
					pin = "pinned · "
				}
				line := fmt.Sprintf("%s · %s%s · %s · %s%s · %s", d.ID, pin, d.Attention.State, d.Title, d.Project, pr, age(d.UpdatedAt))
				if q != "" && !strings.Contains(strings.ToLower(line), q) {
					continue
				}
				if want != "" && string(d.Attention.State) != want {
					continue
				}
				if d.ID == self {
					line += " (this thread)"
				}
				b.WriteString(line + "\n")
				n++
			}
			if n == 0 {
				return "No threads match.", nil
			}
			return b.String(), nil
		}})
	s.Add(mcp.Tool{Name: "thread_read",
		Description: "Read the last turns of another Fyr thread as plain text: the user's and the agent's words, with tool calls counted. At most 8,000 characters.",
		Schema:      Obj(map[string]any{"id": Str("The thread id from threads."), "last": map[string]any{"type": "integer", "description": "How many messages (the user's and the agent's words) to read, default 30, at most 500. Tool calls between them are counted, not limited."}}, "id"),
		Call: func(_ context.Context, _ string, a map[string]any) (string, error) {
			id, _ := a["id"].(string)
			t, ok := h.Thread(id)
			if !ok {
				return "", fmt.Errorf("no thread %q", id)
			}
			last := 30
			if f, ok := a["last"].(float64); ok && f >= 1 {
				last = min(int(f), 500)
			}
			text, more, err := h.ReadMessages(id, last)
			if err != nil {
				return "", err
			}
			head := fmt.Sprintf("Thread %s · %s · %s\n", t.ID, t.Title, t.Cwd)
			if more {
				// V0.thread-read-messages: say that older events were left out.
				head += fmt.Sprintf("(older events not read; this is the last %d messages, ask for more with last)\n", last)
			}
			return head + text, nil
		}})
	s.Add(mcp.Tool{Name: "issue_link",
		Description: "Link a GitHub issue to this Fyr thread, so the owner sees it in the thread's header beside its PRs with its title and state. Link the issue the work is about (the one the owner asked you to fix, or the one you file a follow-up in). Fyr links some by itself: an issue a PR of this thread closes (Closes #N), one you file with gh issue create, and one whose URL the owner wrote. unlink: true removes a link that was wrong.",
		Schema: Obj(map[string]any{"issue": Str("The issue's URL: https://github.com/owner/repo/issues/N."),
			"unlink": map[string]any{"type": "boolean", "description": "Remove the link instead."}}, "issue"),
		Call: func(_ context.Context, self string, a map[string]any) (string, error) {
			u, ok := core.CanonicalIssue(SArg(a, "issue"))
			if !ok {
				return "", errors.New("issue must be a GitHub issue URL: https://github.com/owner/repo/issues/N")
			}
			unlink, _ := a["unlink"].(bool)
			if _, err := h.Apply(core.Input{Source: core.FromAgent, Kind: core.KindIssueLink, Thread: self, Args: core.IssueLinkArgs{URL: u, Unlink: unlink}}); err != nil {
				return "", err
			}
			if unlink {
				return fmt.Sprintf("Unlinked %s.", u), nil
			}
			return fmt.Sprintf("Linked %s; the thread's header shows it, and Fyr reads its title and state at the next poll.", u), nil
		}})
}

func age(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d d", int(d.Hours()/24))
}
