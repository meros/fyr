package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// ChangeListDesc is change_list's description (decision 0024 section 7).
const ChangeListDesc = "Fyr's facts, one line per change, open changes only by default, at most 4,000 characters. id gives one change of this thread in full."

// changeListTool is change_list: Fyr's facts on the changes, one line each.
type changeListArgs struct {
	Scope string `json:"scope" enum:"thread|project"`
	ID    string `json:"id" desc:"One change, by id or key (this thread only), in full."`
	Done  bool   `json:"done" desc:"Also list done changes: landed, live, abandoned or reverted."`
}

func changeListTool(h Host) mcp.Tool {
	return mcp.Typed(toolname.ChangeList, ChangeListDesc, func(_ context.Context, th string, a changeListArgs) (string, error) {
		t, views, ok := h.Shown(th)
		if !ok {
			return "", errors.New("no such thread")
		}
		type row struct {
			Thread string `json:"thread,omitempty"`
			core.Change
			// the owner parked it (Not now).
			Note string `json:"note,omitempty"`
			// in is the thread whose merge asks the line reads.
			in *core.Thread
			// rest: every thread that shows it is settled.
			rest bool
		}
		if id := a.ID; id != "" {
			c := core.FindChange(&t, id)
			if c == nil {
				return "", core.NoChange(id)
			}
			// The change as a view (a host record with its threads), then the note, as one row of JSON.
			v := api.ChangeView{Change: *c}
			for i := range t.Changes {
				if &t.Changes[i] == c {
					v = views[i]
				}
			}
			obj, _ := json.Marshal(v)
			if note := core.ParkedText(c); note != "" {
				n, _ := json.Marshal(note)
				obj = append(append(append(obj[:len(obj)-1:len(obj)-1], `,"note":`...), n...), '}')
			}
			var b bytes.Buffer
			json.Indent(&b, append(append([]byte{'['}, obj...), ']'), "", " ")
			return b.String(), nil
		}
		var rows []row
		if a.Scope == "project" && t.ProjectID != "" {
			seen := map[string]bool{}
			// build the project's threads only.
			ds := h.SnapshotWhere(func(x *core.Thread) bool { return x.ProjectID == t.ProjectID && x.ArchivedAt == nil })
			settled := map[string]bool{}
			for _, d := range ds {
				settled[d.ID] = d.Thread.Settle.At != nil
			}
			for _, d := range ds {
				for _, c := range d.Changes {
					if c.Threads != nil { // a host record: once (#35)
						if seen[c.ID] {
							continue
						}
						seen[c.ID] = true
					}
					r := row{Change: c.Change, in: d.Thread, rest: core.AtRest(d.Thread, &c.Change)}
					if c.Threads != nil {
						r.rest = c.Phase.InFlight() && !slices.ContainsFunc(c.Threads, func(id string) bool { return !settled[id] })
					}
					if d.ID != th {
						r.Thread = d.ID + " " + d.Title
					}
					rows = append(rows, r)
				}
			}
		} else {
			for _, c := range t.Changes {
				rows = append(rows, row{Change: c, in: &t, rest: core.AtRest(&t, &c)})
			}
		}
		if len(rows) == 0 {
			return "No changes yet.", nil
		}
		// open changes, one line each, within 4,000
		// characters.
		all := a.Done
		var lines []string
		hidden := 0
		for i := range rows {
			c := &rows[i].Change
			if !all && !core.ListedOpen(c) {
				hidden++
				continue
			}
			l := core.ChangeLineAt(rows[i].in, c, rows[i].rest)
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
	})
}
