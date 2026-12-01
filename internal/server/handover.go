package server

import (
	"errors"
	"net/http"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/engine"
)

// Trans-host handover host-protocol endpoints (decision 0039, V0.trans-host-handover).

type handoverExportRequest struct {
	WantBrief     bool   `json:"wantBrief,omitempty"`
	TargetHost    string `json:"targetHost,omitempty"`
	TargetProfile string `json:"targetProfile,omitempty"`
}

type handoverExportResponse struct {
	Thread         *engine.ThreadExport `json:"thread,omitempty"`
	CLI            string               `json:"cli,omitempty"`
	Git            *agent.HandoverGit   `json:"git,omitempty"`
	Conversation   string               `json:"conversation,omitempty"`
	SessionArchive []byte               `json:"sessionArchive,omitempty"`
	SessionNote    string               `json:"sessionNote,omitempty"`
	OpenChanges    string               `json:"openChanges,omitempty"`
	Brief          string               `json:"brief,omitempty"`
}

func (s *Server) handoverExport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req handoverExportRequest
	if r.Body != nil {
		if !api.DecodeOptional(w, r, &req, 1<<20) {
			return
		}
	}
	if s.HandoverExport == nil {
		api.WriteJSON(w, 501, map[string]any{"ok": false, "error": "this host does not support trans-host handover export"})
		return
	}
	if req.WantBrief {
		if _, err := s.Engine.CanHandover(id); err != nil {
			writeHandoverErr(w, err)
			return
		}
		targetLabel := req.TargetProfile
		if req.TargetHost != "" {
			if targetLabel != "" {
				targetLabel += " on " + req.TargetHost
			} else {
				targetLabel = req.TargetHost
			}
		}
		ag, err := s.HandoverExport(id, true, targetLabel)
		if err != nil {
			api.WriteJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		api.WriteJSON(w, 200, handoverExportResponse{Brief: ag.Brief})
		return
	}
	th, err := s.Engine.ExportThread(id)
	if err != nil {
		writeHandoverErr(w, err)
		return
	}
	ag, err := s.HandoverExport(id, false, "")
	if err != nil {
		api.WriteJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	api.WriteJSON(w, 200, handoverExportResponse{
		Thread:         &th,
		CLI:            ag.CLI,
		Git:            ag.Git,
		Conversation:   ag.Conversation,
		SessionArchive: ag.SessionArchive,
		SessionNote:    ag.SessionNote,
		OpenChanges:    ag.OpenChanges,
	})
}

type handoverImportRequest struct {
	FromHostID     string                 `json:"fromHostId"`
	FromHostName   string                 `json:"fromHostName,omitempty"`
	FromThreadID   string                 `json:"fromThreadId"`
	FromProfile    string                 `json:"fromProfile,omitempty"`
	FromCwd        string                 `json:"fromCwd,omitempty"`
	FromCLI        string                 `json:"fromCli,omitempty"`
	Title          string                 `json:"title,omitempty"`
	TitleBy        string                 `json:"titleBy,omitempty"`
	Cwd            string                 `json:"cwd,omitempty"`
	ProjectID      string                 `json:"projectId,omitempty"`
	UseWorktree    bool                   `json:"useWorktree,omitempty"`
	Profile        string                 `json:"profile"`
	Model          string                 `json:"model,omitempty"`
	Effort         *string                `json:"effort,omitempty"`
	SessionID      string                 `json:"sessionId,omitempty"`
	SessionArchive []byte                 `json:"sessionArchive,omitempty"`
	SessionNote    string                 `json:"sessionNote,omitempty"`
	Conversation   string                 `json:"conversation,omitempty"`
	Brief          string                 `json:"brief,omitempty"`
	OpenChanges    string                 `json:"openChanges,omitempty"`
	Summary        string                 `json:"summary,omitempty"`
	LiveView       bool                   `json:"liveView,omitempty"`
	PR             *engine.ExportedPR     `json:"pr,omitempty"`
	Git            *agent.HandoverGit     `json:"git,omitempty"`
	Events         []engine.ExportedEvent `json:"events,omitempty"`
}

// handoverStatus is the HTTP status of an engine handover error
// (V0.engine-handin): the engine names the kind, the server the code.
func handoverStatus(err error) int {
	switch {
	case errors.Is(err, engine.ErrHandoverNoThread):
		return 404
	case errors.Is(err, engine.ErrHandoverUnavailable), errors.Is(err, engine.ErrHandInRefused):
		return 409
	case errors.Is(err, engine.ErrHandInInvalid):
		return 400
	case errors.Is(err, engine.ErrHandInUnsupported):
		return 501
	}
	return 500
}

func writeHandoverErr(w http.ResponseWriter, err error) {
	api.WriteJSON(w, handoverStatus(err), map[string]any{"ok": false, "error": err.Error()})
}

func (s *Server) handoverImport(w http.ResponseWriter, r *http.Request) {
	if s.Engine.HandoverIn == nil {
		writeHandoverErr(w, engine.ErrHandInUnsupported)
		return
	}
	// Allow up to 36 MB JSON body (covers 20 MB base64-encoded session archive + events).
	var req handoverImportRequest
	if !api.DecodeBody(w, r, &req, 36<<20) {
		return
	}
	if req.FromHostID == "" || req.FromThreadID == "" || req.Profile == "" {
		api.WriteJSON(w, 400, map[string]any{"ok": false, "error": "fromHostId, fromThreadId and profile are required"})
		return
	}
	effort := ""
	if req.Effort != nil {
		effort = *req.Effort
	}
	res, err := s.Engine.HandIn(r.Context(), engine.HandInSpec{
		FromHostID:   req.FromHostID,
		FromHostName: req.FromHostName,
		FromThreadID: req.FromThreadID,
		Title:        req.Title,
		TitleBy:      req.TitleBy,
		Cwd:          req.Cwd,
		ProjectID:    req.ProjectID,
		UseWorktree:  req.UseWorktree,
		Profile:      req.Profile,
		Model:        req.Model,
		Effort:       effort,
		Summary:      req.Summary,
		LiveView:     req.LiveView,
		PR:           req.PR,
		Git:          req.Git,
		Events:       req.Events,
	}, agent.HandoverInReq{
		FromHostID:     req.FromHostID,
		FromHostName:   req.FromHostName,
		FromThreadID:   req.FromThreadID,
		FromProfile:    req.FromProfile,
		FromCwd:        req.FromCwd,
		FromCLI:        req.FromCLI,
		ToHostID:       s.ID,
		ToHostName:     s.hostName(),
		Profile:        req.Profile,
		Model:          req.Model,
		Effort:         req.Effort,
		SessionID:      req.SessionID,
		SessionArchive: req.SessionArchive,
		SessionNote:    req.SessionNote,
		Conversation:   req.Conversation,
		Brief:          req.Brief,
		Git:            req.Git,
		OpenChanges:    req.OpenChanges,
	})
	if err != nil {
		writeHandoverErr(w, err)
		return
	}
	if res.NeedBrief {
		api.WriteJSON(w, 200, map[string]any{"ok": false, "needBrief": true, "note": res.Note})
		return
	}
	api.WriteJSON(w, 200, map[string]any{
		"ok":        true,
		"threadId":  res.ThreadID,
		"rung":      res.Rung,
		"note":      res.Note,
		"cwd":       res.Cwd,
		"projectId": res.ProjectID,
	})
}
