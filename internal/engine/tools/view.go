package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// The live view's tools (SPEC 0.5 V0.37): view_publish, view_state and
// view_unchanged.

// viewHost is what the view tools need beyond Apply.
type viewHost interface {
	// ViewOff refuses a view tool while the thread's live view is off. Every
	// thread lists the view tools (V0.107): the CLI reads the tool list once,
	// when the process starts, so a process that started before the owner
	// turned the view on could otherwise never fill it.
	ViewOff(thread string) error
	// PublishView stores the page once by content, publishes it with state
	// as the thread's live view and returns the page's id.
	PublishView(thread, html string, state map[string]any) (string, error)
}

// objectArg is the JSON object argument key: nil when it is absent or null,
// an error when it is not an object.
func objectArg(raw json.RawMessage, key string) (map[string]any, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil, fmt.Errorf("%s must be a JSON object", key)
	}
	return m, nil
}

func viewPublishTool(h Host) mcp.Tool {
	type args struct {
		HTML  string          `json:"html" mcp:"raw" desc:"A self-contained HTML page or fragment (at most 512 kB). It reads window.fyr.state."`
		Path  string          `json:"path" mcp:"raw" desc:"A local HTML file to publish instead of html."`
		State json.RawMessage `json:"state" desc:"The full state (at most 16 kB as JSON); \"headline\" is the one-line status."`
	}
	return mcp.Typed(toolname.ViewPublish, "Publish this thread's live view: a self-contained HTML page (or fragment) pinned above the conversation, plus its full JSON state. Give html or path (an .html file), and state. Republish only when the layout must change; use view_state for new data. Identical pages are stored once.",
		func(_ context.Context, th string, a args) (string, error) {
			if err := h.ViewOff(th); err != nil {
				return "", err
			}
			html, path := a.HTML, a.Path
			if (html == "") == (path == "") {
				return "", errors.New("give exactly one of html or path")
			}
			if path != "" {
				st, err := os.Stat(path)
				if err != nil || !st.Mode().IsRegular() {
					return "", fmt.Errorf("%s is not a readable file", path)
				}
				if st.Size() > 512<<10 {
					return "", errors.New("HTML over 512 kB is not published")
				}
				b, err := os.ReadFile(path)
				if err != nil {
					return "", err
				}
				html = string(b)
			}
			if len(html) > 512<<10 {
				return "", errors.New("HTML over 512 kB is not published")
			}
			state, err := objectArg(a.State, "state")
			if err != nil {
				return "", err
			}
			if state == nil {
				state = map[string]any{}
			}
			if err := core.CheckViewState(state); err != nil {
				return "", err
			}
			id, err := h.PublishView(th, html, state)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Published the live view (page %s). Update it with view_state from now on.", id), nil
		})
}

func viewStateTool(h Host) mcp.Tool {
	type args struct {
		Patch json.RawMessage `json:"patch" mcp:"required" desc:"The merge patch, e.g. {\"headline\": \"Tests pass; PR open\", \"blockers\": null}."`
	}
	return mcp.Typed(toolname.ViewState, "Update this thread's live view state with a JSON Merge Patch (RFC 7396): keys merge, null deletes a key, arrays are replaced whole. The page gets the full new state at once.",
		func(_ context.Context, th string, a args) (string, error) {
			if err := h.ViewOff(th); err != nil {
				return "", err
			}
			patch, err := objectArg(a.Patch, "patch")
			if err != nil {
				return "", err
			}
			if patch == nil {
				return "", errors.New("patch must be a JSON object")
			}
			if _, err := h.Apply(core.Input{Source: core.FromAgent, Kind: core.KindViewState, Thread: th, Args: patch}); err != nil {
				return "", err
			}
			return "Updated the live view.", nil
		})
}

func viewUnchangedTool(h Host) mcp.Tool {
	type args struct {
		Reason string `json:"reason" mcp:"required,raw" desc:"Why the view is still current, in a few words."`
	}
	return mcp.Typed(toolname.ViewUnchanged, "Say that this thread's live view is still current after this turn, with a short reason. Call it instead of view_state when nothing the view shows changed.",
		func(_ context.Context, th string, a args) (string, error) {
			if err := h.ViewOff(th); err != nil {
				return "", err
			}
			if _, err := h.Apply(core.Input{Source: core.FromAgent, Kind: core.KindViewUnchanged, Thread: th, Args: a.Reason}); err != nil {
				return "", err
			}
			return "Noted; the view stays as it is.", nil
		})
}
