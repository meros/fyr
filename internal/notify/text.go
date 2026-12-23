package notify

// The words of a push (V0.notification-polish). This file mirrors
// web/src/approvals.ts and the inbox row's words in web/src/rows.ts: a change
// to one goes to the other, so the lock screen and the list say the same.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/toolname"
)

// AttentionDetail is the meta word and the text of a push. They are the
// inbox row's bold word and line (web/src/rows.ts rowState and rowMeta,
// design/mobile rule 12, SPEC 0.5 V0.20), so the owner reads the same words
// on the lock screen and in the list (V0.notification-polish).
func AttentionDetail(d api.Thread) (meta, detail string) {
	switch d.Attention.State {
	case core.Failed:
		// V0.thread-claims: the row's words, which rewrite a quota failure's
		// stale countdown; the raw message when there is no reason.
		if d.Attention.Reason == "" && d.Failure != nil {
			return "Failed", d.Failure.Message
		}
		return "Failed", d.Attention.Reason
	case core.Done:
		if d.Attention.Group == core.GroupStopped { // V0.hold-and-stopped
			return "Stopped", d.Summary
		}
		return "Finished", d.Summary // V0.thread-claims: the section's word
	case core.Waiting:
		// V0.quota-wait: the reason says what it waits on, as Blocked's does.
		return "", d.Attention.Reason
	case core.Blocked:
		// Every cause is its own sentence ("Add login: Merge", "Run: …",
		// "Agent not responding since 08:58: …"), and the row shows it
		// without the word Blocked.
		return "", d.Attention.Reason
	}
	if x := firstAsk(d.Decisions); x != nil {
		switch {
		case x.Kind == core.DecisionAsk && len(x.Questions) > 0:
			meta = "1 question"
			if n := len(x.Questions); n > 1 {
				meta = fmt.Sprintf("%d questions", n)
			}
			return meta, questionFirst(x.Questions[0].Question)
		case x.Kind == core.DecisionEffect && x.Effect != nil:
			return effectText(x.Effect)
		case x.Kind == core.DecisionApproval:
			in, _ := x.Input.(map[string]any)
			return "Approval", approvalDetail(x.Tool, in, d.Cwd)
		}
	}
	return "", d.Attention.Reason
}

// firstAsk is the decision a push is about: a question when there is one,
// since a thread with a question and a merge ask is in Answer
// (V0.your-move), else the oldest.
func firstAsk(ds []core.Decision) *core.Decision {
	for i := range ds {
		if ds[i].Kind == core.DecisionAsk {
			return &ds[i]
		}
	}
	if len(ds) > 0 {
		return &ds[0]
	}
	return nil
}

var prNumber = regexp.MustCompile(`/pull/(\d+)`)

// homePrefix is a path's home folder, shortened to "~" as approvals.ts shortHome does.
var homePrefix = regexp.MustCompile(`^(/home/[^/]+|/Users/[^/]+)(/|$)`)

// questionMax is how long a question may be and still show as written.
const questionMax = 120

var sentenceEnd = regexp.MustCompile(`[.?!]["')\]]?\s+`)

// questionFirst puts the sentence that asks before its background, as
// web/src/rows.ts questionFirst does (V0.owner-words): a row and a lock screen
// cut the end, and most long questions ask in their last sentence.
func questionFirst(q string) string {
	q = strings.Join(strings.Fields(q), " ")
	if len([]rune(q)) <= questionMax {
		return q
	}
	from := 0
	for _, m := range append(sentenceEnd.FindAllStringIndex(q, -1), []int{len(q), len(q)}) {
		s := strings.TrimSpace(q[from:m[1]])
		if strings.HasSuffix(strings.TrimRight(s, `"')]`), "?") {
			if from == 0 {
				return q
			}
			return strings.TrimSpace(s + " " + strings.TrimSpace(q[:from]) + " " + strings.TrimSpace(q[m[1]:]))
		}
		from = m[1]
	}
	return q
}

// mergeWhy is what a merge ask changes: the brief's line, else the agent's
// reason, after the risk when it is one to stop at (V0.owner-words).
func mergeWhy(e *core.EffectReq) string {
	why := strings.TrimSpace(e.Reason)
	risk := ""
	if e.Brief != nil {
		if w := strings.TrimSpace(e.Brief.What); w != "" {
			why = w
		}
		if e.Brief.Risk == core.RiskHigh {
			risk = "High risk: "
		}
	}
	if s, _ := e.Args["sensitive"].(string); strings.TrimSpace(s) != "" {
		risk = "Sensitive: "
	}
	if why == "" {
		return ""
	}
	return risk + why
}

// effectText is an effect ask in words, as web/src/effects.ts describeEffect
// has it: the short name, then the agent's reason, or what is asked when it
// gave none. Never the action's id ("pr.merge").
func effectText(e *core.EffectReq) (meta, detail string) {
	why := strings.TrimSpace(e.Reason)
	or := func(s string) string {
		if why != "" {
			return why
		}
		return s
	}
	switch e.Action {
	case "fyr.deploy":
		return "Update Fyr", or("Update Fyr to a new version")
	case "pr.merge":
		why = mergeWhy(e)
		url, _ := e.Args["pr"].(string)
		if m := prNumber.FindStringSubmatch(url); m != nil {
			return "Merge #" + m[1], or("Merge pull request #" + m[1])
		}
		return "Merge the pull request", or("Waits for your approval")
	}
	w := strings.TrimSpace(strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(e.Action))
	if w == "" {
		return "An action", or("Waits for your approval")
	}
	return strings.ToUpper(w[:1]) + w[1:], or("Waits for your approval")
}

// approvalDetail formats an approval decision as human-readable words matching
// web/src/approvals.ts describeApproval (V0.readable-approvals).
func approvalDetail(tool string, in map[string]any, cwd string) string {
	str := func(k string) string {
		if in == nil {
			return ""
		}
		s, _ := in[k].(string)
		return strings.TrimSpace(s)
	}
	firstLine := func(s string) string {
		for _, line := range strings.Split(s, "\n") {
			if t := strings.TrimSpace(line); t != "" {
				return t
			}
		}
		return ""
	}
	rel := func(p string) string {
		p = strings.TrimSpace(p)
		if p == "" {
			return ""
		}
		// As web/src/conversation.ts relPath: a file inside the thread's folder loses it ("web/src/a.tsx"), and
		// any other path keeps itself with the home folder as "~". The push clips the whole body at 180 runes.
		base := strings.TrimRight(cwd, "/")
		if base != "" && (p == base || strings.HasPrefix(p, base+"/")) {
			if r := strings.TrimPrefix(p, base); r != "" {
				return strings.TrimPrefix(r, "/")
			}
		}
		return homePrefix.ReplaceAllString(p, "~$2")
	}
	join := func(label, subject string) string {
		if subject == "" {
			return label
		}
		return label + ": " + subject
	}
	tool = strings.TrimSpace(tool)
	if tool == "" {
		return "Allow tool"
	}
	path := str("file_path")
	if path == "" {
		path = str("notebook_path")
	}
	if path == "" {
		path = str("path")
	}
	switch tool {
	case "Bash":
		s := firstLine(str("command"))
		if s == "" {
			s = firstLine(str("description"))
		}
		return join("Run command", s)
	case "Edit", "MultiEdit", "NotebookEdit":
		return join("Edit file", rel(path))
	case "Write":
		return join("Write file", rel(path))
	case "Read", "NotebookRead":
		return join("Read file", rel(path))
	case "Grep":
		return join("Search code", str("pattern"))
	case "Glob", "LS":
		s := str("pattern")
		if s == "" {
			s = rel(path)
		}
		return join("List files", s)
	case "WebSearch":
		return join("Search web", str("query"))
	case "WebFetch":
		u := str("url")
		if i := strings.Index(u, "://"); i >= 0 {
			u = u[i+3:]
		}
		if i := strings.Index(u, "/"); i >= 0 {
			u = u[:i]
		}
		return join("Fetch page", u)
	case "Task", "Agent":
		s := str("description")
		if s == "" {
			s = firstLine(str("prompt"))
		}
		return join("Start subagent", s)
	case "Skill":
		return join("Run skill", str("skill"))
	}
	if strings.HasPrefix(tool, toolname.Prefix) {
		switch strings.TrimPrefix(tool, toolname.Prefix) {
		case toolname.OfferAction:
			if rm, _ := in["remove"].(bool); rm {
				return join("Remove action", str("id"))
			}
			s := str("label")
			if s == "" {
				s = str("id")
			}
			return join("Offer action", s)
		case toolname.RunRequest:
			s := str("why")
			if s == "" {
				s = firstLine(str("command"))
			}
			return join("Request command", s)
		case toolname.Ask:
			return "Ask owner"
		case toolname.SettleRequest:
			return join("Settle thread", str("why"))
		case toolname.Watch:
			if rm := str("remove"); rm != "" {
				return join("Remove watch", rm)
			}
			if str("then") == "settle" {
				return join("Watch to settle", str("note"))
			}
			return join("Set watch", str("note"))
		case toolname.ChangeOpen:
			s := str("title")
			if s == "" {
				s = str("branch")
			}
			if s == "" {
				s = str("pr")
			}
			return join("Open change", s)
		case toolname.ChangeUpdate:
			return join("Update change", str("change"))
		case toolname.ChangeRequest:
			switch str("ask") {
			case "merge":
				return join("Ask to merge", str("reason"))
			case "fyr.deploy":
				return join("Ask to update Fyr", str("reason"))
			}
			return join("Request change", str("reason"))
		case toolname.Show:
			s := str("title")
			if s == "" {
				s = rel(str("path"))
			}
			if s == "" {
				s = str("url")
			}
			return join("Show preview", s)
		case toolname.ViewPublish, toolname.ViewState, toolname.ViewUnchanged:
			return join("Update live view", str("reason"))
		case toolname.ThreadNew:
			s := str("title")
			if s == "" {
				s = firstLine(str("text"))
			}
			return join("Start thread", s)
		case toolname.ThreadHold:
			if b, _ := in["resume"].(bool); b {
				return "Resume threads"
			}
			return join("Put on hold", str("why"))
		case toolname.ThreadSend:
			return join("Message thread", firstLine(str("text")))
		case toolname.ThreadRename:
			return join("Rename thread", str("title"))
		case toolname.IssueLink:
			if b, _ := in["unlink"].(bool); b {
				return join("Unlink issue", str("issue"))
			}
			return join("Link issue", str("issue"))
		case toolname.KeepProcess:
			s := str("why")
			if s == "" {
				s = str("match")
			}
			return join("Keep process", s)
		case toolname.ProjectSetup:
			return join("Update project", str("name"))
		case toolname.HostSetup:
			return join("Update host", str("name"))
		}
	}
	friendly := friendlyApprovalTool(tool)
	var subject string
	// The same order as describeApproval's fallback, so a row and its push say one thing: a path before a bare name.
	for _, k := range []string{"title", "label", "why", "query", "url"} {
		if s := firstLine(str(k)); s != "" {
			subject = s
			break
		}
	}
	if subject == "" {
		subject = rel(path)
	}
	if subject == "" {
		subject = str("name")
	}
	if subject == "" {
		subject = firstLine(str("command"))
	}
	if subject == "" {
		for _, k := range []string{"prompt", "message", "text"} {
			if s := firstLine(str(k)); s != "" {
				subject = s
				break
			}
		}
	}
	return join("Allow "+friendly, subject)
}

func friendlyApprovalTool(name string) string {
	if strings.HasPrefix(name, "mcp__") {
		parts := strings.SplitN(strings.TrimPrefix(name, "mcp__"), "__", 2)
		if len(parts) == 2 {
			srv := strings.ToLower(parts[0])
			var label string
			switch srv {
			case "github":
				label = "GitHub"
			case "gitlab":
				label = "GitLab"
			case "playwright":
				label = "Playwright"
			case "fyr":
				label = ""
			case "slack":
				label = "Slack"
			case "linear":
				label = "Linear"
			case "sentry":
				label = "Sentry"
			default:
				s := strings.NewReplacer("_", " ", "-", " ").Replace(parts[0])
				if s != "" {
					label = strings.ToUpper(s[:1]) + s[1:]
				}
			}
			words := strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(strings.ToLower(parts[1])))
			text := words
			if label != "" {
				text = label + " " + words
			}
			if text != "" {
				return strings.ToUpper(text[:1]) + text[1:]
			}
		}
	}
	return name
}
