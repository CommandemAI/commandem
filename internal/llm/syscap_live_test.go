package llm

import (
	"fmt"
	"testing"
)

// TestSyscapLiveReadout is a diagnostic: prints this machine's readings.
func TestSyscapLiveReadout(t *testing.T) {
	fmt.Printf("RAM: %.0f GB   load/core: %.2f\n", SystemRAMGB(), LoadPerCore())
	for _, m := range []string{"qwen3:30b-a3b", "llama3.3:70b", "qwen2.5-coder:32b-q8_0", "llama3.2:3b"} {
		fmt.Printf("%-24s ~%4.0fGB  fit=%-8q note=%q\n", m,
			EstimateWeightsGB(m), FitVerdict(m, SystemRAMGB()), SystemNote(m))
	}
}
