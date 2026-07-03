package main

import "testing"

func TestParseGitStatusV2(t *testing.T) {
	out := "# branch.oid abc123\n" +
		"# branch.head feature-x\n" +
		"# branch.upstream origin/feature-x\n" +
		"# branch.ab +3 -1\n" +
		"1 .M N... 100644 100644 100644 aa bb file1.go\n" +
		"1 M. N... 100644 100644 100644 cc dd file2.go\n" +
		"? untracked.txt\n"
	branch, ahead, behind, dirty := parseGitStatusV2(out)
	if branch != "feature-x" {
		t.Errorf("branch = %q, want feature-x", branch)
	}
	if ahead != 3 || behind != 1 {
		t.Errorf("ahead/behind = %d/%d, want 3/1", ahead, behind)
	}
	if dirty != 3 {
		t.Errorf("dirty = %d, want 3 (2 modified + 1 untracked)", dirty)
	}
}

func TestParseGitStatusV2CleanNoUpstream(t *testing.T) {
	// A clean repo with no upstream: no branch.ab line, no dirty entries.
	out := "# branch.oid abc123\n# branch.head main\n"
	branch, ahead, behind, dirty := parseGitStatusV2(out)
	if branch != "main" || ahead != 0 || behind != 0 || dirty != 0 {
		t.Errorf("clean repo parsed wrong: %q %d %d %d", branch, ahead, behind, dirty)
	}
}
