package front

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/meros/fyr/internal/api"
)

const (
	// KindProjectOrder sets the owner's project order (V0.121). It is the
	// front's own command: no host has the kind, so no agent tool or MCP
	// call can send it; the browser guard asks for X-Fyr.
	KindProjectOrder = "front.projectOrder"
	projectOrderKey  = "front.projectOrder"
	maxOrderIDs      = 5000
	maxReceipts      = 256
)

// loadOrder reads the stored order.
func (f *Front) loadOrder() {
	if f.opt.Store == nil {
		return
	}
	raw, err := f.opt.Store.GetKV(projectOrderKey)
	if err != nil || raw == "" {
		return
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		f.opt.Logf("front: project order: %v", err)
		return
	}
	f.order = ids
}

type receiptEntry struct {
	code int
	rep  api.Reply
}

type inflightCmd struct {
	done chan struct{}
	code int
	rep  api.Reply
}

func (f *Front) putReceiptLocked(id string, code int, rep api.Reply) {
	if f.receipts == nil {
		f.receipts = map[string]receiptEntry{}
	}
	if _, exists := f.receipts[id]; exists {
		f.receipts[id] = receiptEntry{code: code, rep: rep}
		return
	}
	if len(f.receiptOrder) < maxReceipts {
		f.receiptOrder = append(f.receiptOrder, id)
	} else {
		evict := f.receiptOrder[f.receiptHead]
		delete(f.receipts, evict)
		f.receiptOrder[f.receiptHead] = id
		f.receiptHead = (f.receiptHead + 1) % maxReceipts
	}
	f.receipts[id] = receiptEntry{code: code, rep: rep}
}

func receiptCode(code int, rep api.Reply) int {
	if code != 0 {
		return code
	}
	if rep.Status != 0 {
		return rep.Status
	}
	return http.StatusOK
}

// frontCommand runs one of the front's own commands (V0.121, V0.124). A
// commandId that already ran answers its first reply (with its HTTP status)
// and changes nothing; a retry while the first call is still in flight waits
// for that execution instead of running the command a second time.
func (f *Front) frontCommand(w http.ResponseWriter, r *http.Request, commandID string, run func() (int, api.Reply)) {
	var call *inflightCmd
	if commandID != "" {
		f.mu.Lock()
		if entry, ok := f.receipts[commandID]; ok {
			f.mu.Unlock()
			api.WriteJSON(w, receiptCode(entry.code, entry.rep), entry.rep)
			return
		}
		if existing := f.inflight[commandID]; existing != nil {
			f.mu.Unlock()
			if r != nil {
				select {
				case <-existing.done:
				case <-r.Context().Done():
					return
				}
			} else {
				<-existing.done
			}
			api.WriteJSON(w, receiptCode(existing.code, existing.rep), existing.rep)
			return
		}
		if f.inflight == nil {
			f.inflight = map[string]*inflightCmd{}
		}
		call = &inflightCmd{done: make(chan struct{})}
		f.inflight[commandID] = call
		f.mu.Unlock()
	}

	completed := false
	if call != nil {
		defer func() {
			if !completed {
				call.code = http.StatusInternalServerError
				call.rep = api.Reply{Error: "internal error", Status: http.StatusInternalServerError}
				f.mu.Lock()
				delete(f.inflight, commandID)
				f.mu.Unlock()
				close(call.done)
			}
		}()
	}

	code, rep := run()
	if call != nil {
		call.code, call.rep = code, rep
		f.mu.Lock()
		delete(f.inflight, commandID)
		if code < 500 {
			f.putReceiptLocked(commandID, code, rep)
		}
		f.mu.Unlock()
		completed = true
		close(call.done)
	}
	api.WriteJSON(w, code, rep)
}

// orderCommand runs front.projectOrder {ids}: one list of project ids across
// all hosts, the owner's; blanks and repeats are dropped.
func (f *Front) orderCommand(w http.ResponseWriter, r *http.Request, commandID string, args map[string]any) {
	f.frontCommand(w, r, commandID, func() (int, api.Reply) {
		raw, ok := args["ids"].([]any)
		if !ok {
			return 400, api.Reply{Error: "ids must be a list of project ids", Status: 400}
		}
		if len(raw) > maxOrderIDs {
			return 400, api.Reply{Error: fmt.Sprintf("at most %d projects", maxOrderIDs), Status: 400}
		}
		ids := make([]string, 0, len(raw))
		seen := map[string]bool{}
		for _, x := range raw {
			s, _ := x.(string)
			s = strings.TrimSpace(s)
			if s == "" || len(s) > 200 || seen[s] {
				continue
			}
			seen[s] = true
			ids = append(ids, s)
		}
		if f.opt.Store == nil {
			return 500, api.Reply{Error: "This front keeps no settings", Status: 500}
		}
		b, _ := json.Marshal(ids)
		if err := f.opt.Store.SetKV(projectOrderKey, string(b)); err != nil {
			return 500, api.Reply{Error: "Could not save the project order: " + err.Error(), Status: 500}
		}
		f.mu.Lock()
		f.order = ids
		f.mu.Unlock()
		ev, _ := json.Marshal(map[string]any{"ids": ids})
		f.publishFront("projectOrder", ev)
		return 200, api.Reply{OK: true, Status: 200, Result: map[string]any{"ids": ids}}
	})
}
