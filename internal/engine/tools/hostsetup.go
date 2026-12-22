package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// host_setup (SPEC 0.5 V0.208): an agent run on the host picks the icon
// and colour of the host's mark that the owner has not set.

// hostSetupHost is what host_setup does on the engine.
type hostSetupHost interface {
	// SetHostMark sets the fields of this host's mark the owner has not
	// set, and names those it set and those it kept.
	SetHostMark(icon, color string) (set, kept []string, err error)
}

func hostSetupTool(h Host) mcp.Tool {
	type args struct {
		Icon  string `json:"icon"`
		Color string `json:"color" desc:"A palette colour."`
	}
	return mcp.Typed(toolname.HostSetup, "Set this host's mark in Fyr: its icon and colour. Fyr fills only the fields the owner has not set and says which it kept. "+
		"icon is a glyph name or one emoji.",
		func(_ context.Context, _ string, a args) (string, error) {
			icon, color := a.Icon, a.Color
			if icon == "" && color == "" {
				return "", errors.New("give icon or color")
			}
			if icon != "" && !hostkinds.HostIconOK(icon) {
				return "", fmt.Errorf("icon must be one of %s, or one emoji", strings.Join(hostkinds.HostIcons, ", "))
			}
			if color != "" && !core.ValidColor(color) {
				return "", fmt.Errorf("color must be one of %v", core.Palette)
			}
			set, kept, err := h.SetHostMark(icon, color)
			if err != nil {
				return "", err
			}
			out := ""
			if len(set) > 0 {
				out = "Set the " + strings.Join(set, ", ") + "."
			}
			if len(kept) > 0 {
				out = strings.TrimSpace(out + " Kept the " + strings.Join(kept, ", ") + ": the owner set it.")
			}
			return out, nil
		},
		mcp.Describe("icon", "One of "+strings.Join(hostkinds.HostIcons, ", ")+", or one emoji."),
		mcp.Enum("color", core.Palette...))
}
