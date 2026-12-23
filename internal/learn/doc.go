// Package learn is what fyrd measures and learns about the work on a host,
// apart from the mechanism that reads and controls it:
// internal/cgroup reads the files and sends the signals, and this package
// keeps what the readings teach. Here: the undeclared-work detector with its
// thresholds, episodes and the owner's settings, the owner's
// rerunnable classes, the services' learned peaks
//
//	and the learned cost of each job class (decision
//
// 0029 S3). It reads no file and no process; the sampler in internal/cgroup
// feeds it.
package learn

import "time"

// ProbeEvery is how often the sampler reads the threads (cgroup.ProbeEvery
// is this): the detector's windows and gaps count in its ticks.
const ProbeEvery = 5 * time.Second
