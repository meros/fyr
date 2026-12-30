package jobs

import "testing"

// V0.sleep-hold: a class learns the time its job could run, not the hours it
// stood frozen over a sleep.
func TestClassWallLeavesOutFrozenTime(t *testing.T) {
	recs := []JobRecord{
		{Class: "go test", Wall: 120, Frozen: 0},
		{Class: "go test", Wall: 36120, Frozen: 36000}, // frozen over the night
		{Class: "go test", Wall: 130, Frozen: 0},
	}
	cs := classes(recs)
	if len(cs) != 1 || cs[0].Wall != 120 {
		t.Fatalf("class %+v, want its median wall 120 s", cs)
	}
	if w := (JobRecord{Wall: 10, Frozen: 12}).ranWall(); w != 10 {
		t.Fatalf("a frozen time above the wall: %v, want the wall", w)
	}
}
