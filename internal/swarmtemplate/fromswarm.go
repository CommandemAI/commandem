package swarmtemplate

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// FromSwarm captures the surviving roster verbatim, without run state. A
// worker's recorded Loadout label is carried by name, not expanded into its fields; a re-run resolves the name again against the current Loadouts, and the Loadout is not recorded on the AgentRun receipt. The owner can parameterize the saved TOML later.
func FromSwarm(s *swarm.Swarm, name string) ([]byte, error) {
	if s == nil {
		return nil, fmt.Errorf("source swarm is nil")
	}
	if err := validateName(name); err != nil {
		return nil, err
	}
	// A dedicated wire struct omits the targets/task tables entirely, even when
	// their zero-valued Go structs would otherwise be emitted by the TOML encoder.
	wire := struct {
		Name    string   `toml:"name"`
		Caps    Caps     `toml:"caps"`
		Workers []Worker `toml:"worker"`
	}{Name: name, Caps: Caps{MaxTurns: s.Caps.MaxTurns, MaxBudgetUSD: s.Caps.MaxBudgetUSD, Fanout: s.Caps.Fanout, Verify: s.Verify}}
	for _, w := range s.Workers {
		if w.State == swarm.WorkerRemoved {
			continue
		}
		wire.Workers = append(wire.Workers, Worker{Project: w.Project, Task: w.Task, Role: w.Role, Agent: w.Agent, Model: w.Model, Effort: w.Effort, Account: w.Account, Loadout: w.Loadout, Verify: w.Verify})
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "# Saved from swarm %s\n", strings.NewReplacer("\n", " ", "\r", " ").Replace(s.ID))
	if err := toml.NewEncoder(&b).Encode(wire); err != nil {
		return nil, fmt.Errorf("encode swarm template: %w", err)
	}
	data := b.Bytes()
	if _, err := Parse(data); err != nil {
		return nil, fmt.Errorf("capture swarm template: %w", err)
	}
	return data, nil
}
