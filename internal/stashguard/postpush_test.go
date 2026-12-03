package stashguard

import (
	"errors"
	"strings"
	"testing"
)

func cleanFacts() postPushFacts {
	return postPushFacts{Ref: "main", Pushed: "bbb", RemoteMain: "bbb", PrimaryDir: "/p",
		PrimaryBranch: "main", PrimaryHead: "aaa", CanFastFwd: true, Installed: "old"}
}

func TestDecidePostPush(t *testing.T) {
	cases := []struct {
		name   string
		mut    func(*postPushFacts)
		action string
		reason string
	}{
		{"fast-forward clean", func(f *postPushFacts) {}, postPushFFInstall, "fast-forwards"},
		{"primary at pushed", func(f *postPushFacts) { f.PrimaryHead = "bbb" }, postPushInstall, "at the pushed"},
		{"dirty primary", func(f *postPushFacts) { f.PrimaryDirty = true }, postPushSkip, "uncommitted"},
		{"remote moved on", func(f *postPushFacts) { f.RemoteMain = "ccc" }, postPushSkip, "not the remote main tip"},
		{"not main", func(f *postPushFacts) { f.Ref = "feature" }, postPushSkip, "not main"},
		{"primary on branch", func(f *postPushFacts) { f.PrimaryBranch = "x" }, postPushSkip, "not main"},
		{"diverged", func(f *postPushFacts) { f.CanFastFwd = false }, postPushSkip, "cannot fast-forward"},
		{"already installed", func(f *postPushFacts) { f.Installed = "bbb" }, postPushSkip, "already"},
	}
	for _, c := range cases {
		f := cleanFacts()
		c.mut(&f)
		a, r := decidePostPush(f)
		if a != c.action || !strings.Contains(r, c.reason) {
			t.Errorf("%s: got %q %q", c.name, a, r)
		}
	}
}

func TestRunPostPushActsOnlyWhenDecided(t *testing.T) {
	var sb strings.Builder
	var calls []string
	ff := func(string) error { calls = append(calls, "ff"); return nil }
	in := func(string) error { calls = append(calls, "install"); return nil }
	runPostPush(&sb, cleanFacts(), ff, in)
	if strings.Join(calls, ",") != "ff,install" || !strings.Contains(sb.String(), "post-push install: fast-forward then install") {
		t.Fatalf("calls %v out %s", calls, sb.String())
	}
	calls, sb = nil, strings.Builder{}
	f := cleanFacts()
	f.PrimaryDirty = true
	runPostPush(&sb, f, ff, in)
	if len(calls) != 0 || !strings.Contains(sb.String(), "skipped, primary checkout has uncommitted changes") {
		t.Fatalf("dirty: calls %v out %s", calls, sb.String())
	}
	calls, sb = nil, strings.Builder{}
	runPostPush(&sb, cleanFacts(), func(string) error { return errors.New("diverged") }, in)
	if len(calls) != 0 || !strings.Contains(sb.String(), "fast-forward failed") {
		t.Fatalf("ff fail: %v %s", calls, sb.String())
	}
}
