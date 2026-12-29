package peer

// Two members that hold the same statements say so with a hash; two that differ
// send each other only what the other lacks (V0.roster-diff). The whole list went
// both ways each minute before, and on a slow link it took the road from the
// threads and often did not arrive in time.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/roster"
)

const rosterDiffPath = "/roster/diff"

// rosterAsk is one step: what the asker holds (Sum), statements for the answerer
// (Add) and, once the sums are known to differ, the ids the asker holds (Have).
type rosterAsk struct {
	Sum  string             `json:"sum"`
	Add  []roster.Statement `json:"add,omitempty"`
	Have []string           `json:"have,omitempty"`
}

// rosterAnswer: Same, or the answerer's own Sum and, to an ask with Have, what
// the asker lacks (Add) and the ids the answerer lacks (Want).
type rosterAnswer struct {
	Fyr  int                `json:"fyr"` // 1: an answer of this call, not of another handler
	Same bool               `json:"same,omitempty"`
	Sum  string             `json:"sum,omitempty"`
	Add  []roster.Statement `json:"add,omitempty"`
	Want []string           `json:"want,omitempty"`
}

// rosterSeen is what the last exchange with a peer left: the ids both held, and
// the two sums when a peer keeps one of our statements out (or we one of theirs),
// so the same difference is not sent again each minute.
type rosterSeen struct {
	both         map[string]bool
	ours, theirs string
}

func (e *Env) rosterDiff(w http.ResponseWriter, r *http.Request, _ roster.Member) {
	var ask rosterAsk
	if !httpguard.DecodeJSON(w, r, &ask, 8<<20, "bad JSON") {
		return
	}
	e.Roster.Merge(ask.Add)
	held, sum := e.Roster.Held()
	out := rosterAnswer{Fyr: 1, Sum: sum, Same: sum == ask.Sum}
	if !out.Same && ask.Have != nil {
		theirs := map[string]bool{}
		for _, id := range ask.Have {
			theirs[id] = true
			if _, ok := held[id]; !ok {
				out.Want = append(out.Want, id)
			}
		}
		out.Add = lacking(held, theirs)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// lacking are the statements of held that are not in have.
func lacking(held map[string]roster.Statement, have map[string]bool) []roster.Statement {
	var out []roster.Statement
	for id, s := range held {
		if !have[id] {
			out = append(out, s)
		}
	}
	return out
}

// errOldPeer: the peer has no such call; the whole lists are exchanged.
var errOldPeer = errors.New("the peer runs an older build")

// diffWith brings this install and m to the same statements in one request when
// they agree or only this side has something new, else in two or three.
func (e *Env) diffWith(ctx context.Context, m roster.Member) error {
	e.seenMu.Lock()
	seen := e.seen[m.ID]
	e.seenMu.Unlock()

	held, sum := e.Roster.Held()
	ask := rosterAsk{Sum: sum}
	if seen.both != nil { // a revoke reaches the peer with the first request
		ask.Add = lacking(held, seen.both)
	}
	a, err := e.askDiff(ctx, m, ask)
	if err != nil {
		return err
	}
	if !a.Same && seen.ours == sum && seen.theirs == a.Sum {
		return nil // the difference that stayed last time
	}
	both := make(map[string]bool, len(held))
	for id := range held {
		both[id] = true
	}
	if !a.Same {
		have := make([]string, 0, len(held))
		for id := range held {
			have = append(have, id)
		}
		if a, err = e.askDiff(ctx, m, rosterAsk{Sum: sum, Have: have}); err != nil {
			return err
		}
		e.Roster.Merge(a.Add)
		for _, s := range a.Add {
			both[s.ID()] = true
		}
		if len(a.Want) > 0 {
			var add []roster.Statement
			for _, id := range a.Want {
				if s, ok := held[id]; ok {
					add = append(add, s)
				}
			}
			_, sum = e.Roster.Held()
			if a, err = e.askDiff(ctx, m, rosterAsk{Sum: sum, Add: add}); err != nil {
				return err
			}
		}
	}
	// both is what was held when this began, offered now or there already, and what
	// came. A statement made meanwhile is not in it and goes with the next round.
	_, now := e.Roster.Held()
	e.seenMu.Lock()
	if e.seen == nil {
		e.seen = map[string]rosterSeen{}
	}
	e.seen[m.ID] = rosterSeen{both: both, ours: now, theirs: a.Sum}
	e.seenMu.Unlock()
	return nil
}

func (e *Env) askDiff(ctx context.Context, m roster.Member, ask rosterAsk) (rosterAnswer, error) {
	body, _ := json.Marshal(ask)
	req, _ := http.NewRequestWithContext(ctx, "POST", "http://peer.link"+rosterDiffPath, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Transport: e.Mesh.Transport(m.ID, 0)}).Do(req)
	if err != nil {
		return rosterAnswer{}, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return rosterAnswer{}, errOldPeer
	default:
		return rosterAnswer{}, fmt.Errorf("%s", resp.Status)
	}
	var a rosterAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&a); err != nil {
		if ctx.Err() != nil {
			return a, ctx.Err()
		}
		return a, errOldPeer
	}
	if a.Fyr != 1 {
		return a, errOldPeer
	}
	return a, nil
}
