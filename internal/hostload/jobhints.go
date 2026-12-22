package hostload

import (
	"strings"

	"github.com/meros/fyr/internal/services"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
)

// JobHints are the shares of the agents' capacity that the tools of a job
// read (V0.job-limits): the environment of an agent CLI (JobEnv), and the
// hint the gate hook gives a heavy command (its runner's workers, and the
// thread's services). Worker names a runner's workers flag for a command
// (heavy.WorkerHint); hostload does not import the patterns' package.
type JobHints struct {
	Sampler  *Sampler
	Services *services.Services
	Worker   func(command string, workers int) string
}

// capacity is the agents' capacity as the sampler reads it now.
func (h JobHints) capacity() resource.Capacity {
	sig := h.Sampler.Signals()
	return resource.Capacity{CPU: sig.CPU, Memory: sig.Memory}
}

// Env is JobEnv of the agents' capacity now.
func (h JobHints) Env() []string { return cgroup.JobEnv(h.capacity()) }

// Hint is the hint for thread's heavy command.
func (h JobHints) Hint(thread, command string) string {
	return strings.TrimSpace(h.Worker(command, cgroup.Workers(h.capacity())) + "\n" + h.Services.Notice(thread, h.capacity()))
}
