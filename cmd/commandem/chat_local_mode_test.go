package main

import "testing"

func TestLocalApproveModeAsksBeforeEditsByDefault(t *testing.T) {
	cases := []struct {
		set      bool
		pref     string
		approve  bool
		mode     string
		want     string
		describe string
	}{
		{false, "", true, "bypassPermissions", "default", "bare --approve"},
		{true, "", true, "bypassPermissions", "bypassPermissions", "explicit mode kept"},
		{false, "bypassPermissions", true, "bypassPermissions", "bypassPermissions", "saved pref kept"},
		{false, "", false, "bypassPermissions", "bypassPermissions", "no approval gate"},
		{false, "", true, "plan", "plan", "other modes untouched"},
	}
	for _, c := range cases {
		if got := localApproveMode(c.set, c.pref, c.approve, c.mode); got != c.want {
			t.Errorf("%s: got %q want %q", c.describe, got, c.want)
		}
	}
}
