package workbench

import "testing"

func TestListOwnerLabelShowsSession(t *testing.T) {
	for _, tc := range []struct {
		o    *listOwner
		want string
	}{
		{nil, "unknown"},
		{&listOwner{Agent: "claude"}, "claude"},
		{&listOwner{Agent: "claude", Account: "a"}, "claude (a)"},
		{&listOwner{Agent: "claude", Session: "s1"}, "claude session s1"},
		{&listOwner{Account: "a", Session: "s1"}, "a session s1"},
	} {
		if got := tc.o.label(); got != tc.want {
			t.Errorf("label(%+v) = %q, want %q", tc.o, got, tc.want)
		}
	}
}
