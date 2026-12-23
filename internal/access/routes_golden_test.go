package access

import (
	"flag"
	"os"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite routes.golden")

func routes(m map[string]Class) []Route {
	var out []Route
	for p, c := range m {
		out = append(out, Route{p, c})
	}
	return out
}

// routes.golden is the class of every route as the table gives it.
func TestRoutesGolden(t *testing.T) {
	got := Listing(routes(hostRoutes), routes(frontRoutes))
	if *updateGolden {
		if err := os.WriteFile("routes.golden", []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("routes.golden")
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Errorf("routes.golden differs from the table: review the change and run go test ./internal/access -run TestRoutesGolden -update")
	}
}
