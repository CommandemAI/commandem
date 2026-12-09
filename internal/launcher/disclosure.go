package launcher

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
)

// DisclosureSegments are the labeled segments of the spawn disclosure line, in
// order. They are wire vocabulary (contract/vocab.json
// launcher_disclosure_segments); Swift asserts the same list.
func DisclosureSegments() []string {
	return []string{"sandbox", "mode", "writes", "network", "denied_reads", "protected"}
}

// NetworkModes are the per-chat network postures a disclosure can name
// (contract/vocab.json launcher_network_modes).
func NetworkModes() []string { return []string{"off", "allowlist", "open"} }

// Disclose returns the spawn-time disclosure for one engine: the engine-neutral
// floor line first, then the engine's own fragment lines from
// EngineAdapter.Disclosure. When the owner lifted the floor the first line says
// OFF and names the setting source; it never claims a wall that is not there.
// A nil floor, or an adapter that reports the seatbelt unavailable, says
// "none" so the engine fragment carries the real posture.
func Disclose(a EngineAdapter, f *Floor, opts agents.ChatOpts) []string {
	lines := []string{floorLine(a, f)}
	return append(lines, a.Disclosure(f, opts)...)
}

// seatbeltReporter is implemented by adapters that know whether the seatbelt can
// be enforced on this machine; an adapter without it is assumed enforced.
type seatbeltReporter interface{ SeatbeltAvailable() bool }

func floorLine(a EngineAdapter, f *Floor) string {
	engine := a.Name()
	if f == nil {
		return "sandbox: none (no Commandem floor in this launch)"
	}
	if f.Lifted {
		src := f.Setting.Source
		if src == "" {
			src = "global policy"
		}
		return "sandbox: OFF (owner setting " + src + ")"
	}
	if s, ok := a.(seatbeltReporter); ok && !s.SeatbeltAvailable() {
		return "sandbox: none (seatbelt unavailable on this machine)"
	}
	net := f.Network.Mode
	if net == "" {
		net = "off"
	}
	mode := f.Mode
	if mode == "" {
		mode = "ask"
	}
	parts := []string{
		"sandbox: seatbelt (Commandem), " + engine + " native sandbox off inside it",
		"mode: " + mode,
		fmt.Sprintf("writes: %d %s", len(f.Roots), plural(len(f.Roots), "root", "roots")),
		"network: " + net,
		fmt.Sprintf("denied reads: %d", len(f.ReadDenials)),
		fmt.Sprintf("protected: %d", len(f.Protected)),
	}
	return strings.Join(parts, " | ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
