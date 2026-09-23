package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestClassifyClaudeProbe(t *testing.T) {
	cases := []struct {
		name   string
		out    string
		runErr error
		ctxErr error
		want   string
	}{
		{"healthy", `{"type":"result","subtype":"success","is_error":false,"result":"ok"}`, nil, nil, ""},
		{"expired oauth on success subtype", `{"type":"result","subtype":"success","is_error":true,"result":"Failed to authenticate: OAuth session expired and could not be refreshed"}`, errors.New("exit status 1"), nil, "sign-in expired"},
		{"other error", `{"type":"result","is_error":true,"result":"API Error: 529 overloaded"}`, nil, nil, "live probe failed"},
		{"timeout", ``, errors.New("killed"), context.DeadlineExceeded, "timed out"},
		{"garbage", `not json`, nil, nil, "live probe failed"},
	}
	for _, c := range cases {
		got := classifyClaudeProbe([]byte(c.out), c.runErr, c.ctxErr)
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want containing %q", c.name, got, c.want)
		}
	}
}
