package buildslot

import "context"

// MachineSample reports the machine signals at the head of a build queue.
// CPUKnown and MemoryKnown distinguish an unavailable reading from a busy CPU
// or a healthy memory reading.
type MachineSample struct {
	CPUIdle        float64
	CPUKnown       bool
	MemoryCritical bool
	MemoryKnown    bool
	Load           float64
}

// SampleMachine collects a bounded platform sample for build admission.
func SampleMachine(ctx context.Context) MachineSample {
	sample := sampleMachineResources(ctx)
	sample.Load = LoadAvg()
	return sample
}
