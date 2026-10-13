package main

import (
	"github.com/spf13/pflag"
	"testing"
)

func TestAdapterPreviewStartupSelection(t *testing.T) {
	modes := []string{"preview-git-delivery", "preview-webdav-delivery", "preview-local-markdown-setup"}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			cases := []struct {
				args []string
				want bool
			}{
				{[]string{"sync", "collaboration", "--" + mode, "request", "--json"}, true},
				{[]string{"--json", "sync", "collaboration", "--" + mode + "="}, true},
				{[]string{"sync", "collaboration", "--" + mode, "--", "--json"}, true},
				{[]string{"sync", "collaboration", "--" + mode + "=request", "--dry-run"}, true},
				{[]string{"version", "--" + mode, "request"}, false},
				{[]string{"chat", "project", "--" + mode}, false},
				{[]string{"sync", "collaboration", "--", "--" + mode}, false},
				{[]string{"sync", "collaboration", "--apply-git-delivery", "plan", "--approve-digest", "digest"}, false},
				{[]string{"--github-login", "sync", "version", "--" + mode, "request"}, false},
			}
			for i, c := range cases {
				if got := adapterPreviewStartupRequested(c.args); got != c.want {
					t.Errorf("case %d: selected=%v, want %v", i, got, c.want)
				}
			}
			for name := range adapterPreviewSyncOperands {
				// The exact mode spelling is a value, even when it begins '--'.
				if adapterPreviewStartupRequested([]string{"sync", "collaboration", "--" + name, "--" + mode}) && name != mode && name != modes[0] && name != modes[1] && name != modes[2] {
					t.Errorf("operand of %s selected preview", name)
				}
			}
		})
	}
}

func TestAdapterPreviewStartupOperandInventory(t *testing.T) {
	root := newRootCmd()
	sync, _, err := root.Find([]string{"sync"})
	if err != nil {
		t.Fatal("sync declaration unavailable")
	}
	declared := map[string]bool{}
	sync.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.NoOptDefVal == "" {
			declared[flag.Name] = true
		}
	})
	for name := range declared {
		if _, ok := adapterPreviewSyncOperands[name]; !ok {
			t.Errorf("missing valued operand %s", name)
		}
	}
	for name := range adapterPreviewSyncOperands {
		if !declared[name] {
			t.Errorf("stale valued operand %s", name)
		}
	}
}
