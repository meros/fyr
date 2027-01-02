package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// The agent's work with other threads: thread_send, thread_rename
// and thread_new.

// threadWorkHost is what those tools do on the engine.
type threadWorkHost interface {
	// SendToThread delivers a message from self to thread id, or keeps it
	// until the owner answers id's open card, and returns
	// id's title.
	SendToThread(self, id, text string) (title string, kept bool, err error)
	// MakeTitle writes a thread's title from its conversation with a small
	// model.
	MakeTitle(id string) (string, error)
	// StartThread starts a child thread of self from args, in self's goal
	// on point when joinGoal, within the limit of new threads an hour.
	StartThread(self string, args core.Args, joinGoal bool, point string) (id string, err error)
}

func threadSendTool(h Host) mcp.Tool {
	type args struct {
		ID   string `json:"id" mcp:"required,raw" desc:"The thread id."`
		Text string `json:"text" mcp:"required,raw" desc:"The message."`
	}
	return mcp.Typed(toolname.ThreadSend, "Send a message to another Fyr thread's agent; it starts or steers that thread's run, and the receiver sees which thread wrote it. You cannot answer another thread's questions or approvals: those belong to the user. A message to a thread with an open question or approval is kept and delivered after the owner answers it.",
		func(_ context.Context, self string, a args) (string, error) {
			title, kept, err := h.SendToThread(self, a.ID, a.Text)
			if err != nil {
				return "", err
			}
			if kept {
				return fmt.Sprintf("Kept for %q (%s): it has an open question or approval for the owner, so your message is delivered after the owner answers or it is withdrawn, marked as having waited. Do not send it again.", title, a.ID), nil
			}
			return fmt.Sprintf("Sent to %q (%s).", title, a.ID), nil
		})
}

func threadRenameTool(h Host) mcp.Tool {
	type args struct {
		Title      string `json:"title" desc:"The new title."`
		ID         string `json:"id" desc:"Optional: a thread this thread started; default this thread."`
		Regenerate bool   `json:"regenerate" desc:"Fyr writes the title from the conversation so far; give no title."`
	}
	return mcp.Typed(toolname.ThreadRename, "Rename this Fyr thread, or a thread this thread started (id), so the owner's list says what the work is. Fyr titles a thread by itself after its first run and when its goal is clear; rename it when that title is wrong. Give a short, specific title (3 to 8 words, at most 50 characters, in the language the owner writes in): the goal of the work, like an issue title (\"Header overlaps the menu on phones\"), not the step you are at now. Your title stops Fyr's own. Or pass regenerate: true instead of a title, and Fyr writes one from the thread's conversation so far with a small model. A name the owner gave is kept.",
		func(_ context.Context, self string, a args) (string, error) {
			id := a.ID
			if id == "" {
				id = self
			}
			t, ok := h.Thread(id)
			if !ok {
				return "", fmt.Errorf("no thread %q", id)
			}
			if id != self && t.Parent != self {
				return "", errors.New("you can rename this thread or a thread it started")
			}
			title := a.Title
			if a.Regenerate {
				// no call for a name the owner keeps.
				if err := core.CanWrite(core.FieldThreadTitle, core.ByAgent, t.TitleBy, "this thread"); err != nil {
					return "", err
				}
				made, err := h.MakeTitle(id)
				if err != nil {
					return "", errors.New(core.TitleFailed(err.Error()))
				}
				title = made
			}
			if _, err := h.Apply(core.Input{Source: core.FromAgent, Kind: core.KindThreadRetitle, Thread: id, Args: map[string]any{"title": title}}); err != nil {
				return "", err
			}
			t, _ = h.Thread(id)
			return fmt.Sprintf("The thread is now %q.", t.Title), nil
		})
}

func threadNewTool(h Host) mcp.Tool {
	type args struct {
		Cwd      string `json:"cwd" mcp:"raw" desc:"The folder to work in (absolute path). Default: the project's folder, else this thread's."`
		Project  string `json:"project" desc:"Optional: a project name or id on this host; resolves cwd from its folder and applies its provider policy and playbook."`
		Text     string `json:"text" mcp:"required,raw" desc:"The first message: a full brief (the goal, what you found, links, what is done and what is left). In a workspace the new thread already knows its workspace, its point, its lead and to report to it: leave those out."`
		Title    string `json:"title" mcp:"raw" desc:"A short title."`
		Model    string `json:"model" mcp:"raw" desc:"Optional model id."`
		Point    string `json:"point" desc:"When this thread is in a goal: the id of the point the new thread works on."`
		Separate bool   `json:"separate" desc:"The work does not belong to this thread's goal. Without it the new thread joins the goal."`
	}
	return mcp.Typed(toolname.ThreadNew, "Start a new Fyr thread (a separate agent session) in a folder or project with a first message, for work that should run on its own. The user sees it in the inbox, marked as started by this thread. When it continues this thread's work, give its changes this work's change group or after. At most 12 an hour.",
		func(_ context.Context, self string, a args) (string, error) {
			if strings.TrimSpace(a.Text) == "" { // empty-thread start is the owner's only; an agent's thread carries its brief
				return "", errors.New("text is required: the new thread's first message, a full brief")
			}
			args := core.Args{}
			for k, v := range map[string]string{"cwd": a.Cwd, "project": a.Project, "text": a.Text, "title": a.Title, "model": a.Model} {
				if v != "" {
					args[k] = v
				}
			}
			id, err := h.StartThread(self, args, !a.Separate, a.Point)
			if err != nil {
				return "", err
			}
			if t, ok := h.Thread(id); ok && a.Cwd == "" && a.Project == "" {
				return fmt.Sprintf("Started thread %s in %s.", id, t.Cwd), nil
			}
			return fmt.Sprintf("Started thread %s.", id), nil
		})
}
