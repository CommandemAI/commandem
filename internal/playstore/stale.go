package playstore

import (
	"fmt"
	"os/exec"
	"strings"
)

// StalePaths are the app paths whose change makes a capture out of date:
// screens, resources, bundled assets and the demo data the capture drives.
var StalePaths = []string{
	"android/app/src/main/kotlin/app/commandem/android/ui",
	"android/app/src/main/kotlin/app/commandem/android/data/Demo*.kt",
	"android/app/src/main/res",
	"android/app/src/main/assets",
}

// StaleResult is the verdict of CheckStale.
type StaleResult struct {
	Stale   bool     `json:"stale"`
	Reason  string   `json:"reason"`
	Commit  string   `json:"manifest_commit"`
	Changes []string `json:"changes,omitempty"`
}

// CheckStale reports whether the app UI changed after the commit a manifest
// was captured from (commits reachable from HEAD but not from that commit).
func CheckStale(repo, commit string) StaleResult {
	r := StaleResult{Commit: commit}
	if commit == "" {
		r.Stale, r.Reason = true, "manifest records no git commit"
		return r
	}
	if err := exec.Command("git", "-C", repo, "cat-file", "-e", commit+"^{commit}").Run(); err != nil {
		r.Stale, r.Reason = true, "manifest commit "+short(commit)+" is not in this repository"
		return r
	}
	args := append([]string{"-C", repo, "log", "--format=%h %s", commit + "..HEAD", "--"}, StalePaths...)
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		r.Stale, r.Reason = true, "git log failed: "+err.Error()
		return r
	}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l != "" {
			r.Changes = append(r.Changes, l)
		}
	}
	if len(r.Changes) > 0 {
		r.Stale = true
		pl := "s"
		if len(r.Changes) == 1 {
			pl = ""
		}
		r.Reason = fmt.Sprintf("%d commit%s changed the app UI since the capture at %s", len(r.Changes), pl, short(commit))
		return r
	}
	r.Reason = "no UI change since the capture at " + short(commit)
	return r
}

func short(c string) string {
	if len(c) > 9 {
		return c[:9]
	}
	return c
}
