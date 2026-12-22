// EASY backfill: a cheap job always passes the head; another passes only when its wall time ends before the earliest end of what is held.
package guard

import (
	"testing"
	"time"
)

func TestS3EASYPromise(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	end := now.Add(5 * time.Minute)
	for _, c := range []struct {
		name  string
		cheap bool
		wall  float64
		ends  []time.Time
		ok    bool
	}{
		{"cheap: always", true, 0, nil, true},
		{"ends before the earliest end", false, 120, []time.Time{end, end.Add(time.Hour)}, true},
		{"would end after it", false, 600, []time.Time{end}, false},
		{"no estimate of its own", false, 0, []time.Time{end}, false},
		{"a holder without an estimate", false, 60, []time.Time{end, {}}, false},
		{"nothing held", false, 60, nil, false},
	} {
		if got := EASY(now, c.cheap, c.wall, c.ends); got != c.ok {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}
