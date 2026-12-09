package main

import (
	"fmt"
	"os"
	"strings"
)

// chatLaneMarkerEnv is set by `commandem chat` in its own environment, so every
// process its agent spawns carries it. The app sets COMMANDEM_CHAT_ADDRESS on
// the proxy itself, so that variable cannot tell a nested launch from the
// app's own; this marker can. Outside the COMMANDEM_CHAT_ prefix on purpose:
// childenv.WithoutChatLauncherControls strips unknown COMMANDEM_CHAT_* names.
const chatLaneMarkerEnv = "COMMANDEM_IN_CHAT_LANE"

// inheritedChatLane is whether this process STARTED with the marker, read once
// at load. Only an inherited marker means "spawned by a chat's agent": the
// proxy sets the marker in its own environment for its children afterwards,
// and that must not refuse the proxy itself or, in a test binary, every later
// in-process chat, ask or autopilot (2026-12-08: 20 cmd/commandem failures).
var inheritedChatLane = strings.TrimSpace(os.Getenv(chatLaneMarkerEnv)) != ""

// refusedInsideChatLane refuses verb when it runs under a chat proxy's agent
// (Fable B1, 2026-12-08: a nested `commandem chat` read a YOLO arm line on its
// stdin, so an agent could arm YOLO for itself). The gate's floor also names
// these verbs; this is the layer an agent cannot route around through a
// wrapper the gate does not parse. It reports whether it refused.
func refusedInsideChatLane(verb string) bool {
	if !inheritedChatLane {
		return false
	}
	fmt.Fprintf(os.Stderr, "commandem: %s is refused inside a chat lane: an agent cannot start a nested chat or agent run. Ask the owner, or use announce to reach another lane.\n", verb)
	return true
}
