package main

import "testing"

func TestSquadronTabLabelHandlesMultiPartKeys(t *testing.T) {
	for in, want := range map[string]string{
		"tab:23":             "Tab 23",
		"secondary\x01tab:1": "Secondary Tab 1",
		"admiral":            "admiral",
	} {
		if got := squadronTabLabel(in); got != want {
			t.Errorf("squadronTabLabel(%q) = %q, want %q", in, got, want)
		}
	}
}
