package tools

import (
	"context"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// project_learn: an agent reads or writes its
// project's playbook.

// ProjectLearnArgs are project_learn's arguments.
type ProjectLearnArgs struct {
	Project     string `json:"project" desc:"The project's id or name; default this thread's project."`
	Slot        string `json:"slot" desc:"The slot to write. Leave it out to read the playbook."`
	Name        string `json:"name" desc:"A stage's environment in lower case: dev, staging, prod. A lesson's short name: e2e-before-done."`
	How         string `json:"how" desc:"The entry in a sentence or two. For a stage: how a merged change gets there and roughly how long it takes."`
	URL         string `json:"url" desc:"A stage's address, where a change is looked at."`
	Probe       string `json:"probe" desc:"A stage's check: a shell command with {sha} (and {repo} if it needs the repository); exit 0 says the stage holds that commit. It answers at once and does not wait."`
	Live        bool   `json:"live" desc:"A stage only: a change that reaches it is live (production)."`
	DeployCmd   string `json:"deployCmd" desc:"A stage reached by hand only: the shell command that puts a merged change there ({sha} is the merge commit). Fyr puts it on a Run card for the owner when the stage before holds the change."`
	OwnerChecks bool   `json:"ownerChecks" desc:"A stage only: the owner looks at each change there. Fyr asks them on a question card when a change reaches it, and you hear the answer."`
	Evidence    string `json:"evidence" desc:"What the entry rests on: a file, a workflow, what the owner said."`
	Remove      bool   `json:"remove" desc:"Remove the entry, or suggest removing an owner-written or cross-thread entry (pass evidence explaining why it is obsolete)."`
	OwnerAsked  bool   `json:"ownerAsked" desc:"The owner's newest message in this thread asks for exactly this entry. It becomes theirs and its probe is allowed. Refused when the newest message is not the owner's own."`
}

type projectLearnHost interface {
	// LearnProject reads the playbook of the thread's project, or of
	// a.Project, or writes the entry a names, and says what it did.
	LearnProject(thread string, a ProjectLearnArgs) (string, error)
}

// ProjectLearnDesc is project_learn's description.
const ProjectLearnDesc = "Read or write the playbook of a Fyr project: what the project does around and after a change lands (a PR merges, a branch is pushed), kept for every later thread. Without slot it returns the playbook. " +
	"Slots: stage (an environment a merged change reaches; name it: dev, prod), verify (where and how a change is looked at, and who checks), promote (the manual step to the next stage), issue (where issues live and how one is filed), run (how the app is started locally), rollback (how a deploy is undone), lesson (what every later agent here should do differently—prefer owner preferences and cross-repo/host habits; put repo-specific build/test rules in CLAUDE.md; name it in a few words with dashes, up to 12 active lessons per project). " +
	"A lesson you write is a suggestion: it reaches later agents only once the owner takes it, unless the owner's newest message asks you to remember it (ownerAsked). Unreviewed suggestions expire after 30 days. Make a lesson a thing to do, not a warning (\"run make e2e before saying done: unit tests miss the web client\"), and do not repeat what CLAUDE.md says. " +
	"Keep single-entry slots (verify, run, promote, issue, rollback) general: overwriting a filled single-entry slot from another thread stores your update as a suggestion beside the existing text instead of replacing it (put narrow tips in a lesson or CLAUDE.md). " +
	"Write an entry when the owner tells you how the project works or corrects you, or when you had to work it out; how is a sentence or two, evidence what it rests on. " +
	"A stage may carry url (where to look at it), live: true (reaching it makes a change live) and probe: a shell command Fyr runs by itself after each merge, in the project's folder, where {sha} is the merge commit, {repo} the pull request's repository (owner/name, for a project of several repositories) and exit 0 means the stage holds that commit. A probe only reads, needs no input and answers at once: it never waits for a deploy, because Fyr runs it again each minute and stops it after 30 s. Fyr runs it only once the owner allowed it. " +
	"A stage may also carry deployCmd (the command that puts a change there by hand: Fyr shows it to the owner on a Run card when the stage before holds the change) and ownerChecks (Fyr asks the owner to look at each change there). " +
	"An entry the owner wrote is kept: what you write there—or remove: true with evidence to retire an obsolete entry—is stored beside it as a suggestion the owner takes or dismisses. Pass ownerAsked when the owner's newest message asks for exactly this entry; it is then theirs, its probe allowed. A linked project's playbook is shared by all its hosts."

func projectLearnTool(h Host) mcp.Tool {
	return mcp.Typed(toolname.ProjectLearn, ProjectLearnDesc, func(_ context.Context, th string, a ProjectLearnArgs) (string, error) {
		return h.LearnProject(th, a)
	}, mcp.Enum("slot", core.PlaybookSlots...))
}
