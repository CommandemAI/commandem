// Package ghurl derives GitHub web URLs (repo, commit) from a git remote URL.
// It is deliberately string-only and network-free: given a remote and a SHA it
// builds the https://github.com/... URL, so the local-first activity feed can
// offer "view this commit" without any API call. Non-GitHub or unparseable
// remotes yield "" (no link), never an error.
package ghurl

import "strings"

// Slug extracts (owner request) from a git remote URL, handling both the SSH
// (git@github.com:Owner/Repo.git) and HTTPS (https://github.com/Owner/Repo.git)
// forms. Returns "" for anything that isn't a recognizable GitHub remote.
func Slug(remote string) string {
	remote = strings.TrimSpace(remote)
	// HTTPS: https://github.com/Owner/Repo(.git)
	for _, prefix := range []string{"https://github.com/", "http://github.com/"} {
		if strings.HasPrefix(remote, prefix) {
			return cleanSlug(remote[len(prefix):])
		}
	}
	// SSH: git@github.com:Owner/Repo(.git) -- the host segment before ':' must
	// contain no '/', so an HTTPS URL's "://" can't be misread as SSH.
	if strings.HasPrefix(remote, "git@github.com:") {
		return cleanSlug(remote[len("git@github.com:"):])
	}
	// ssh://git@github.com/Owner/Repo(.git)
	if strings.HasPrefix(remote, "ssh://git@github.com/") {
		return cleanSlug(remote[len("ssh://git@github.com/"):])
	}
	return ""
}

func cleanSlug(s string) string {
	s = strings.TrimSuffix(strings.TrimSuffix(strings.Trim(s, "/"), ".git"), "/")
	// A valid slug is exactly owner/repo -- reject deeper paths / empties so a
	// malformed remote can't produce a bogus link.
	if parts := strings.Split(s, "/"); len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		return s
	}
	return ""
}

// CommitURL builds the web URL for a commit, or "" when the remote isn't
// GitHub or the sha is empty.
func CommitURL(remote, sha string) string {
	sha = strings.TrimSpace(sha)
	slug := Slug(remote)
	if slug == "" || sha == "" {
		return ""
	}
	return "https://github.com/" + slug + "/commit/" + sha
}
