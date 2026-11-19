package main

import "testing"

func TestRemoteMCPTokenWithOnlyInvalidToolsFailsClosed(t *testing.T) {
	f := newRemoteFixture(t)
	st, _ := loadRemoteMCPTokens()
	for i := range st.Tokens {
		if st.Tokens[i].Name == "alpha-agent" {
			st.Tokens[i].Tools = []string{"commandem_open", "bogus", "plugin_x"}
		}
	}
	if err := saveRemoteMCPTokens(st); err != nil {
		t.Fatal(err)
	}
	rec := f.do("POST", f.alpha, toolCall("commandem_status", `{}`), nil)
	if rec.Code != 401 {
		t.Fatalf("a token whose tools are all invalid must be refused, got %d", rec.Code)
	}
}
