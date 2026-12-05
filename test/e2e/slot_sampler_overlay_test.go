package e2e

import (
	"fmt"
	"strings"
)

// Replace only the CLI's sampler seam. Slot admission and the child process
// lifecycle still go through the same code as an installed CLI.
func slotSamplerBuildOverlay(dir string) (string, error) {
	return writeCLIFixtureOverlay(dir, "cmd/commandem/slot.go", func(source string) (string, error) {
		const original = "var sampleSlotMachine = buildslot.SampleMachine"
		if strings.Count(source, original) != 1 {
			return "", fmt.Errorf("slot sampler fixture: expected exactly one sampler seam")
		}
		const replacement = `var sampleSlotMachine = func(context.Context) buildslot.MachineSample {
	idle := 100.0
	if raw := os.Getenv("COMMANDEM_E2E_SLOT_CPU_IDLE"); raw != "" {
		var err error
		idle, err = strconv.ParseFloat(raw, 64)
		if err != nil {
			panic("invalid E2E slot CPU idle fixture")
		}
	}
	return buildslot.MachineSample{CPUIdle: idle, CPUKnown: true, MemoryKnown: true}
}`
		return strings.Replace(source, original, replacement, 1), nil
	})
}
