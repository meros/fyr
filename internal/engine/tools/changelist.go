package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
)

// ChangeListDesc is change_list's description (decision 0024 section 7,
// SPEC V0.101).
const ChangeListDesc = "Fyr's facts, one line per change, open changes only by default, at most 4,000 characters. id gives one change of this thread in full."

// changeListTool is change_list: Fyr's facts on the changes, one line each
// (SPEC V0.96 (2)).
func changeListTool(s *mcp.Server, h Host) {
	s.Add(mcp.Tool{Name: "change_list",
		Description: ChangeListDesc,
		Schema: Obj(map[string]any{
			"scope": map[string]any{"type": "string", "enum": []string{"thread", "project"}},
			"id":    Str("One change, by id or key (this thread only), in full."),
			"done":  map[string]any{"type": "boolean", "description": "Also list done changes: landed, live, abandoned or reverted."},
		}),
		Call: func(_ context.Context, th string, a map[string]any) (string, error) {
			t, ok := h.Shown(th)
			if !ok {
				return "", errors.New("no such thread")
			}
			type row struct {
				Thread string `json:"thread,omitempty"`
				core.Change
				// V0.84: the owner parked it (Not now).
				Note string `json:"note,omitempty"`
			}
			if id := SArg(a, "id"); id != "" {
				c := core.FindChange(&t, id)
				if c == nil {
					return "", noChange(map[string]any{"change": id})
				}
				rows := []row{{Change: *c, Note: core.ParkedText(c)}}
				b, _ := json.MarshalIndent(rows, "", " ")
				return string(b), nil
			}
			var rows []row
			if SArg(a, "scope") == "project" && t.ProjectID != "" {
				seen := map[string]bool{}
				for _, d := range h.Snapshot() {
					if d.ProjectID != t.ProjectID || d.ArchivedAt != nil {
						continue
					}
					for _, c := range d.Changes {
						if c.Threads != nil { // a host record: once (#35)
							if seen[c.ID] {
								continue
							}
							seen[c.ID] = true
						}
						r := row{Change: c}
						if d.ID != th {
							r.Thread = d.ID + " " + d.Title
						}
						rows = append(rows, r)
					}
				}
			} else {
				for _, c := range t.Changes {
					rows = append(rows, row{Change: c})
				}
			}
			if len(rows) == 0 {
				return "No changes yet.", nil
			}
			// SPEC V0.96 (2): open changes, one line each, within 4,000
			// characters.
			all, _ := a["done"].(bool)
			var lines []string
			hidden := 0
			for i := range rows {
				c := &rows[i].Change
				if !all && !core.ListedOpen(c) {
					hidden++
					continue
				}
				l := core.ChangeLine(c)
				if rows[i].Thread != "" {
					l += " · thread " + core.TruncHead(rows[i].Thread, 60)
				}
				lines = append(lines, l)
			}
			head := fmt.Sprintf("%d open", len(lines))
			if all {
				head = fmt.Sprintf("%d changes", len(lines))
			} else if hidden > 0 {
				head += fmt.Sprintf("; %d done not shown (done: true lists them)", hidden)
			}
			return core.CapLines(head+".", lines), nil
		}})
}

func noChange(a map[string]any) error { return core.NoChange(SArg(a, "change")) }
