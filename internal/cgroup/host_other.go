//go:build !darwin

package cgroup

import "context"

// HostMemory and HostLoadavg: Linux reads /proc instead.
func HostMemory() (total, avail uint64, stall Stall, ok bool) { return 0, 0, "", false }

func HostLoadavg() ([3]float64, bool) { return [3]float64{}, false }

// hostQueue: Linux has the probe and PSI.
func hostQueue(context.Context) (float64, bool) { return 0, false }
