package core

// The data of a trans-host handover (decision 0039, V0.trans-host-handover),
// shared by the agent manager, the engine and the server (V0.engine-boundaries).

// HandoverGit summarizes the source checkout's git state so the handover
// dialog can inform the owner about uncommitted/unpushed work and the target
// host can inject host-move context (decision 0039, V0.trans-host-handover).
type HandoverGit struct {
	Repo     string `json:"repo,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Default  string `json:"default,omitempty"`
	Head     string `json:"head,omitempty"`
	Ahead    int    `json:"ahead,omitempty"`
	Unpushed int    `json:"unpushed,omitempty"`
	Dirty    int    `json:"dirty,omitempty"`
	Worktree bool   `json:"worktree,omitempty"`
}

// HandoverInReq asks the target host's agent manager to bring a newly imported
// thread live via the 3-rung ladder (decision 0039, V0.trans-host-handover).
type HandoverInReq struct {
	FromHostID     string
	FromHostName   string
	FromThreadID   string
	FromProfile    string
	FromCwd        string
	FromCLI        string
	ToHostID       string
	ToHostName     string
	Profile        string
	Model          string
	Effort         *string
	SessionID      string
	SessionArchive []byte
	SessionNote    string
	Conversation   string
	Brief          string
	Git            *HandoverGit
	WorktreeNote   string
	OpenChanges    string
}

// HandoverInResult reports which rung succeeded (or that a rung-3 Brief is
// needed from the source host).
type HandoverInResult struct {
	Rung      string `json:"rung,omitempty"`
	Path      string `json:"path,omitempty"`
	Note      string `json:"note,omitempty"`
	NeedBrief bool   `json:"needBrief,omitempty"`
}
