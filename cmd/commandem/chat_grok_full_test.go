package main

import "testing"

func TestKeepExplicitFullNeedsFlagModeAndApprovalClient(t *testing.T) {
	if !keepExplicitFull(true, "bypassPermissions", true) {
		t.Fatal("explicit bypass with a live approval client is the Full path")
	}
	for _, c := range []struct {
		changed  bool
		mode     string
		approval bool
	}{
		{false, "bypassPermissions", true}, // env/default fallback is not a request
		{true, "bypassPermissions", false}, // no one watching
		{true, "default", true},
		{true, "plan", true},
	} {
		if keepExplicitFull(c.changed, c.mode, c.approval) {
			t.Fatalf("%+v must not keep Full", c)
		}
	}
}
