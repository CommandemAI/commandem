package main

import (
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// Inventory and git probes report the host load when they fail, so a timeout
// on a busy machine is told apart from a real refusal (task t-ead371b3).
func init() {
	squadron.ProbeLoad = buildslot.LoadAvg
	workbench.ProbeLoad = buildslot.LoadAvg
}
