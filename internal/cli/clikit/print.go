package clikit

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/meros/fyr/internal/cli"
)

// DenyTools answers every permission request of a Print session: a one-shot
// answer runs no tools.
var DenyTools = cli.Handlers{Permission: func(cli.PermissionRequest) cli.PermissionReply {
	return cli.Deny("Tools are disabled for this call.")
}}

// PrintOpts says how PrintVia reads a session's answer.
type PrintOpts struct {
	// Name prefixes errors ("agy: ...").
	Name string
	// OnResult hears how the turn ended, with its usage (cli.Launch.Result).
	OnResult func(cli.TurnEnded)
	// AssistantText: when the turn's result has no text, or the stream ends
	// before it, the answer is what the assistant's messages said.
	AssistantText bool
}

// errNoAnswer is a Print that ran out of time.
var errNoAnswer = errors.New("no answer in time")

// PrintVia answers one prompt on a started session (cli.Printer over a
// session protocol): initialize with no checkpoints, send the prompt, and
// wait for the end of the turn. It kills the session before it returns.
func PrintVia(ctx context.Context, sess cli.Session, prompt string, o PrintOpts) (string, error) {
	defer func() {
		sess.Kill()
		<-sess.Done()
	}()
	if _, err := sess.Initialize(ctx, cli.Checkpoints{}); err != nil {
		if ctx.Err() != nil {
			return "", errNoAnswer
		}
		return "", fmt.Errorf("%s: %v", o.Name, err)
	}
	if err := sess.SendUser([]cli.Msg{{"type": "text", "text": prompt}}, "print"); err != nil {
		return "", fmt.Errorf("%s: %v", o.Name, err)
	}
	var said string
	for {
		select {
		case b, ok := <-sess.Events():
			if !ok {
				if o.AssistantText {
					if ctx.Err() != nil {
						return "", errNoAnswer
					}
					if said != "" {
						return strings.TrimSpace(said), nil
					}
				}
				if serr := sess.Err(); serr != nil {
					return "", fmt.Errorf("%s: %s", o.Name, cli.ErrText(serr.Error(), "unknown error"))
				}
				return "", fmt.Errorf("%s: ended without a response", o.Name)
			}
			for _, ev := range b.Events {
				switch e := ev.(type) {
				case cli.Message:
					if o.AssistantText && e.Role == cli.Assistant {
						said += e.PlainText()
					}
				case cli.TurnEnded:
					if o.OnResult != nil {
						o.OnResult(e) // V0.usage-jobs
					}
					if e.IsError {
						return "", fmt.Errorf("%s: %s", o.Name, cli.ErrText(e.Text, "unknown error"))
					}
					if e.Text == "" && o.AssistantText {
						return strings.TrimSpace(said), nil
					}
					return strings.TrimSpace(e.Text), nil
				}
			}
		case <-ctx.Done():
			return "", errNoAnswer
		}
	}
}
