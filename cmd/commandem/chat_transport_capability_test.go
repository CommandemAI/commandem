package main

import "testing"

// These controls intentionally depend only on the preexisting Cobra command
// surface. The same source compiles before the opt-in transport is added:
// absence of its flags is an unsupported-capability assertion, not a missing
// Go symbol. Parsing never executes cmdChat or invokes a provider.
func TestChatTransportCapabilityOnActualChatLeaf(t *testing.T) {
	root := newRootCmd()
	chat, remaining, err := root.Find([]string{"chat"})
	if err != nil || chat == nil || chat.Name() != "chat" || len(remaining) != 0 {
		t.Fatalf("actual chat leaf discovery failed: command=%v remaining=%v err=%v", chat, remaining, err)
	}
	for _, name := range []string{"transport", "transport-dir", "transport-tab"} {
		if chat.Flags().Lookup(name) == nil {
			t.Fatalf("actual chat leaf lacks opt-in capability flag --%s", name)
		}
	}
	mode := chat.Flags().Lookup("transport")
	if mode.DefValue != "stdio" || mode.Value.String() != "stdio" || mode.Changed {
		t.Fatalf("default chat transport must remain implicit stdio: default=%q value=%q changed=%t", mode.DefValue, mode.Value.String(), mode.Changed)
	}
	for _, name := range []string{"transport-dir", "transport-tab"} {
		flag := chat.Flags().Lookup(name)
		if flag.DefValue != "" || flag.Value.String() != "" || flag.Changed {
			t.Fatalf("default --%s unexpectedly selects reconnect state: default=%q value=%q changed=%t", name, flag.DefValue, flag.Value.String(), flag.Changed)
		}
	}
	if err := chat.ParseFlags([]string{"--transport=unix-v1", "--transport-dir=/tmp/commandem-capability-fixture", "--transport-tab=fixture-tab"}); err != nil {
		t.Fatalf("actual chat leaf refused explicit opt-in options: %v", err)
	}
	for name, expected := range map[string]string{
		"transport":     "unix-v1",
		"transport-dir": "/tmp/commandem-capability-fixture",
		"transport-tab": "fixture-tab",
	} {
		flag := chat.Flags().Lookup(name)
		if flag.Value.String() != expected || !flag.Changed {
			t.Fatalf("actual --%s opt-in was not parsed: value=%q expected=%q changed=%t", name, flag.Value.String(), expected, flag.Changed)
		}
	}
}

// A healthy companion distinguishes absence of the new capability from a
// broken command-discovery/parsing instrument on the clean-main control.
func TestChatTransportCapabilityHealthyChatLeafCompanion(t *testing.T) {
	root := newRootCmd()
	chat, remaining, err := root.Find([]string{"chat"})
	if err != nil || chat == nil || chat.Name() != "chat" || len(remaining) != 0 {
		t.Fatalf("actual chat leaf discovery failed: command=%v remaining=%v err=%v", chat, remaining, err)
	}
	for _, name := range []string{"agent", "mode", "account", "no-seed"} {
		if chat.Flags().Lookup(name) == nil {
			t.Fatalf("preexisting chat flag --%s missing; capability instrument is invalid", name)
		}
	}
	if err := chat.ParseFlags([]string{"--agent=claude", "--mode=plan", "--account=default", "--no-seed"}); err != nil {
		t.Fatalf("preexisting chat options failed to parse: %v", err)
	}
	for name, expected := range map[string]string{
		"agent":   "claude",
		"mode":    "plan",
		"account": "default",
		"no-seed": "true",
	} {
		flag := chat.Flags().Lookup(name)
		if flag.Value.String() != expected || !flag.Changed {
			t.Fatalf("preexisting --%s parsing failed: value=%q expected=%q changed=%t", name, flag.Value.String(), expected, flag.Changed)
		}
	}
}
