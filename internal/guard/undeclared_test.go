// A flagged thread's undeclared use is one more Need in admission, beside the admitted jobs and not among them; a
// thread's own undeclared use does not count against its own request.
package guard

import (
	"strings"
	"testing"

	"github.com/meros/fyr/internal/guard/resource"
)

func extra(name string, cpu float64, mem uint64) resource.Extra {
	return resource.Extra{Owner: name, Name: name, Need: resource.Need{CPU: cpu, Mem: mem}}
}

func TestB1AFlaggedThreadsCPUMakesTheHeadWait(t *testing.T) {
	held := []resource.Need{{CPU: 2.4, Mem: gb}}          // 40 % of 6 cores
	flagged := []resource.Extra{extra("Map perf", 3, gb)} // 50 %
	head := resource.Need{CPU: 1.8, Mem: gb}              // 30 %
	ok, why, res := DecideWith(resource.DefaultPolicy, host6, resource.Full, 2, held, flagged, "t_head", head)
	if ok || res != resource.ResCPU || why != "needs ≈ 30 % CPU, 10 % free (Map perf uses 50 % undeclared)" {
		t.Fatalf("%v %q %q", ok, why, res)
	}
}

func TestB2WithoutTheFlaggedThreadItIsAdmitted(t *testing.T) {
	if ok, why, _ := DecideWith(resource.DefaultPolicy, host6, resource.Full, 2, []resource.Need{{CPU: 2.4, Mem: gb}}, nil, "t_head", resource.Need{CPU: 1.8, Mem: gb}); !ok {
		t.Fatal(why)
	}
	// Decide is DecideWith without extras.
	if ok, _, _ := Decide(resource.DefaultPolicy, host6, resource.Full, 2, []resource.Need{{CPU: 2.4, Mem: gb}}, resource.Need{CPU: 1.8, Mem: gb}); !ok {
		t.Fatal("Decide changed")
	}
}

func TestB3MemoryOfAFlaggedThreadBinds(t *testing.T) {
	held := []resource.Need{{CPU: 0.5, Mem: 4 * gb}}
	flagged := []resource.Extra{extra("Map perf", 0.2, 5*gb)}
	ok, why, res := DecideWith(resource.DefaultPolicy, host6, resource.Full, 2, held, flagged, "t_head", resource.Need{CPU: 0.5, Mem: 6 * gb})
	if ok || res != resource.ResMem || !strings.Contains(why, "needs ≈ 6.4 GB memory") || !strings.Contains(why, "Map perf uses") || !strings.Contains(why, "undeclared") {
		t.Fatalf("%v %q %q", ok, why, res)
	}
}

func TestB4TheDimensionsAreApart(t *testing.T) {
	held := []resource.Need{{CPU: 0.1, Mem: gb / 2}}
	flagged := []resource.Extra{extra("Map perf", 5, gb)} // CPU-heavy
	if ok, why, _ := DecideWith(resource.DefaultPolicy, host6, resource.Full, 2, held, flagged, "t_head", resource.Need{CPU: 0.6, Mem: 6 * gb}); !ok {
		t.Fatalf("a memory-heavy head beside a CPU-heavy flagged thread: %q", why)
	}
}

func TestB5OneJobThatAskedAlwaysRuns(t *testing.T) {
	flagged := []resource.Extra{extra("Map perf", 5.4, gb)} // 90 %
	if ok, why, _ := DecideWith(resource.DefaultPolicy, host6, resource.Full, 2, nil, flagged, "t_head", resource.Need{CPU: 3, Mem: gb}); !ok {
		t.Fatalf("nothing admitted, so the head starts: %q", why)
	}
	// The memory rules can still hold it.
	low := host6
	low.Headroom = f(0.05)
	if ok, _, res := DecideWith(resource.DefaultPolicy, low, resource.Full, 2, nil, flagged, "t_head", resource.Need{CPU: 3, Mem: gb}); ok || res != resource.ResHeadroom {
		t.Fatal("the memory reserve did not hold")
	}
}

func TestB6AThreadsOwnUseDoesNotCountAgainstItsOwnRequest(t *testing.T) {
	held := []resource.Need{{CPU: 1, Mem: gb}}
	flagged := []resource.Extra{extra("t_me", 3, gb)} // 50 %, its own
	flagged[0].Owner = "t_me"
	if ok, why, _ := DecideWith(resource.DefaultPolicy, host6, resource.Full, 2, held, flagged, "t_me", resource.Need{CPU: 3, Mem: gb}); !ok {
		t.Fatalf("its own use was counted: %q", why)
	}
	if ok, _, _ := DecideWith(resource.DefaultPolicy, host6, resource.Full, 2, held, flagged, "t_other", resource.Need{CPU: 3, Mem: gb}); ok {
		t.Fatal("another thread's request ignored the flagged use")
	}
}
