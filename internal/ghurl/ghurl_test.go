package ghurl

import "testing"

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"https://github.com/CommandemAI/commandem.git":   "CommandemAI/commandem",
		"https://github.com/CommandemAI/commandem":       "CommandemAI/commandem",
		"http://github.com/CommandemAI/commandem/":       "CommandemAI/commandem",
		"git@github.com:CommandemAI/commandem.git":       "CommandemAI/commandem",
		"git@github.com:CommandemAI/commandem":           "CommandemAI/commandem",
		"ssh://git@github.com/CommandemAI/commandem.git": "CommandemAI/commandem",
		// Not GitHub / malformed -> no slug (no link).
		"git@gitlab.com:CommandemAI/commandem.git": "",
		"https://example.com/a/b":               "",
		"https://github.com/onlyowner":          "",
		"https://github.com/a/b/c":              "",
		"":                                      "",
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCommitURL(t *testing.T) {
	got := CommitURL("git@github.com:CommandemAI/commandem.git", "abc123")
	want := "https://github.com/CommandemAI/commandem/commit/abc123"
	if got != want {
		t.Errorf("CommitURL = %q, want %q", got, want)
	}
	// A non-GitHub remote or empty sha yields no link, never a broken one.
	if u := CommitURL("git@gitlab.com:o/r.git", "abc"); u != "" {
		t.Errorf("non-github remote should yield no URL, got %q", u)
	}
	if u := CommitURL("git@github.com:o/r.git", ""); u != "" {
		t.Errorf("empty sha should yield no URL, got %q", u)
	}
}
