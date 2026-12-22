package tools

import (
	"context"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// project_setup (V0.116): an agent sets a project's icon, colour and name.

// ProjectSetupArgs are project_setup's arguments.
type ProjectSetupArgs struct {
	Project    string `json:"project" desc:"The project's id or name; default this thread's project."`
	Icon       string `json:"icon" desc:"A full path to an image file, or an https URL."`
	Name       string `json:"name" desc:"The project's real name, when it has only its folder's name, or the name the owner asked for."`
	Color      string `json:"color" desc:"A palette colour; default the icon's main colour."`
	OwnerAsked bool   `json:"ownerAsked" desc:"The owner's newest message in this thread asks for exactly this change. The values then replace the owner's and become theirs. Refused when the newest message is not the owner's own."`
}

type projectSetupHost interface {
	// SetupProject sets what a names on the thread's project, or on
	// a.Project, and says what it set and what it kept.
	SetupProject(ctx context.Context, thread string, a ProjectSetupArgs) (string, error)
}

// ProjectSetupDesc is project_setup's description.
const ProjectSetupDesc = "Set a Fyr project's identity from any thread: its icon image, colour and name. Use it when the owner asks (\"change the icon to this one\") and pass ownerAsked. Without ownerAsked Fyr fills only the fields the owner has not set and says which it kept. " +
	"icon is a full path to an image file (an attachment's path works) or an https URL (PNG, JPEG or GIF, at most 2 MB; Fyr makes it square, scales it and strips its metadata; local network addresses are refused). " +
	"Without color Fyr takes the colour from the icon, unless the owner chose one. project is the id or name of a project on this host; default this thread's project."

func projectSetupTool(h Host) mcp.Tool {
	return mcp.Typed(toolname.ProjectSetup, ProjectSetupDesc, h.SetupProject, mcp.Enum("color", core.Palette...))
}
