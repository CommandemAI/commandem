package floor

import (
	"fmt"
	"strings"
)

// Disclosure returns the engine-neutral spawn disclosure line for one engine.
// A lifted floor says OFF and names the setting source; a nil floor says none.
// It never claims a wall that is not there.
func (f *Floor) Disclosure(engine string) []string {
	if f == nil {
		return []string{"sandbox: none (no Commandem floor in this launch)"}
	}
	if f.Lifted {
		src := f.Setting.Source
		if src == "" {
			src = "global policy"
		}
		return []string{"sandbox: OFF (owner setting " + src + ")"}
	}
	net := f.Network.Mode
	if net == "" {
		net = "off"
	}
	mode := f.Mode
	if mode == "" {
		mode = "ask"
	}
	n := len(f.Roots)
	word := "roots"
	if n == 1 {
		word = "root"
	}
	return []string{strings.Join([]string{
		"sandbox: seatbelt (Commandem), " + engine + " native sandbox off inside it",
		"mode: " + mode,
		fmt.Sprintf("writes: %d %s", n, word),
		"network: " + net,
		fmt.Sprintf("denied reads: %d", len(f.ReadDenials)),
		fmt.Sprintf("protected: %d", len(f.Protected)),
	}, " | ")}
}
