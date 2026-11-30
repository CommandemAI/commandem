package main

import (
	"strings"
	"testing"
)

func TestAnnounceNamedRefusalCauses(t *testing.T) {
	cases := []struct {
		name         string
		flags        []string
		to, from     string
		wantCode     string
		wantContains string
	}{
		{"draft", []string{"draft"}, "@fixture", "claude", "flag_not_allowed", "--draft"},
		{"bad name", nil, "@Bad Name!", "claude", "invalid_name", "name"},
		{"bad from", nil, "@fixture", "@admiral", "invalid_sender", "@admiral"},
		{"ok", nil, "@fixture", "claude", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, _, ferr := newRootCmd().Find([]string{"announce"})
			if ferr != nil {
				t.Fatal(ferr)
			}
			for _, f := range tc.flags {
				if err := cmd.Flags().Set(f, "true"); err != nil {
					t.Fatal(err)
				}
			}
			code, cause := announceNamedRefusal(cmd, tc.to, tc.from)
			if code != tc.wantCode || !strings.Contains(cause, tc.wantContains) {
				t.Fatalf("code=%q cause=%q", code, cause)
			}
		})
	}
}
