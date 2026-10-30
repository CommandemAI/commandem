package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// This control compiles against the untreated command surface. An absent
// opt-in flag is a capability failure, never a compiler or provider failure.
func TestChatTransportConsumerCapabilityOnActualChatLeaf(t *testing.T) {
	root := newRootCmd()
	chat, remaining, err := root.Find([]string{"chat"})
	if err != nil || chat == nil || chat.Name() != "chat" || len(remaining) != 0 {
		t.Fatalf("CONSUMER_INSTRUMENT_INVALID: actual chat discovery: remaining=%v err=%v", remaining, err)
	}
	directory := filepath.Join(t.TempDir(), "transport")
	err = chat.ParseFlags([]string{"--transport=unix-v1", "--transport-attach",
		"--transport-dir=" + directory, "--transport-generation=7", "--transport-offset=11",
		"--transport-consumer=checkpoint-v1"})
	if err != nil {
		if err.Error() != "unknown flag: --transport-consumer" {
			t.Fatalf("CONSUMER_INSTRUMENT_INVALID: unexpected parse refusal: %v", err)
		}
		facts, _ := json.Marshal(map[string]any{"case": "checkpoint-v1", "parse": "unsupported-capability", "dispatch_executed": false})
		t.Log("CONSUMER_CAPABILITY_FACTS " + string(facts))
		t.Fatal("CONSUMER_CAPABILITY_ABSENT: actual chat leaf rejects --transport-consumer")
	}
	flag := chat.Flags().Lookup("transport-consumer")
	if flag == nil || flag.DefValue != "" || flag.Value.String() != "checkpoint-v1" || !flag.Changed {
		t.Fatal("CONSUMER_CAPABILITY_INVALID: expected explicit checkpoint-v1 with an empty default")
	}
	attach, options, err := readChatTransportAttachOptions(chat)
	if err != nil || !attach || options.Directory != directory || options.Generation != 7 || options.Offset != 11 {
		t.Fatalf("CONSUMER_CAPABILITY_INVALID: actual attach args changed: attach=%t options=%+v err=%v", attach, options, err)
	}
	facts, _ := json.Marshal(map[string]any{"case": "checkpoint-v1", "parse": "accepted", "dispatch_executed": false})
	t.Log("CONSUMER_CAPABILITY_FACTS " + string(facts))
}

// The opposed control verifies actual existing default/attach parsing while
// making no provider, socket or command dispatch. Runtime byte parity is
// additionally covered by the existing transport/attach controls.
func TestChatTransportConsumerLegacyDefaultAndAttachArgs(t *testing.T) {
	root := newRootCmd()
	chat, remaining, err := root.Find([]string{"chat"})
	if err != nil || chat == nil || chat.Name() != "chat" || len(remaining) != 0 {
		t.Fatalf("CONSUMER_INSTRUMENT_INVALID: actual legacy chat discovery: remaining=%v err=%v", remaining, err)
	}
	options, err := readChatTransportOptions(chat)
	if err != nil || options.Mode != "stdio" || options.Directory != "" || options.Tab != "" {
		t.Fatalf("CONSUMER_LEGACY_CHANGED: default options=%+v err=%v", options, err)
	}
	if flag := chat.Flags().Lookup("transport-consumer"); flag != nil && (flag.DefValue != "" || flag.Value.String() != "" || flag.Changed) {
		t.Fatal("CONSUMER_LEGACY_CHANGED: durable consumer must remain unselected by default")
	}
	directory := filepath.Join(t.TempDir(), "transport")
	if err := chat.ParseFlags([]string{"--transport=unix-v1", "--transport-attach",
		"--transport-dir=" + directory, "--transport-generation=7", "--transport-offset=11"}); err != nil {
		t.Fatalf("CONSUMER_INSTRUMENT_INVALID: existing attach args rejected: %v", err)
	}
	attach, actual, err := readChatTransportAttachOptions(chat)
	if err != nil || !attach || actual.Directory != directory || actual.Generation != 7 || actual.Offset != 11 {
		t.Fatalf("CONSUMER_LEGACY_CHANGED: attach=%t options=%+v err=%v", attach, actual, err)
	}
	facts, _ := json.Marshal(map[string]any{"case": "legacy", "parse": "accepted", "default": "stdio", "dispatch_executed": false})
	t.Log("CONSUMER_CAPABILITY_FACTS " + string(facts))
}
