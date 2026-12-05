//go:build !darwin

package buildslot

import "context"

// The macOS CPU and memory-pressure policy has no sampler on this platform.
// Leave both signals unknown so callers can apply their platform policy.
func sampleMachineResources(context.Context) MachineSample { return MachineSample{} }
