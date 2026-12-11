package agentpolicy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// cfgEntry is one key of a git config file: lowercased section and key, the
// subsection as written, and the raw value.
type cfgEntry struct {
	section, sub, key, val string
}

// parseGitConfig is the one case-insensitive git config reader the
// own-workbench checks share. It understands [Section "sub"], the deprecated
// [section.sub] form, and a key on the header line ([core] worktree = x). It
// reports ok=false for anything it cannot read with certainty (an unterminated
// header or quote), so callers fail closed.
func parseGitConfig(text string) (entries []cfgEntry, ok bool) {
	section, sub := "", ""
	for _, line := range strings.Split(text, "\n") {
		l := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if strings.HasSuffix(l, `\`) {
			return nil, false // a continuation line: not parsed, so fail closed
		}
		if l == "" || l[0] == '#' || l[0] == ';' {
			continue
		}
		if l[0] == '[' {
			// Scan to the closing bracket, honoring a quoted subsection.
			inQ, end := false, -1
			for i := 1; i < len(l) && end < 0; i++ {
				switch {
				case l[i] == '\\' && inQ:
					i++
				case l[i] == '"':
					inQ = !inQ
				case l[i] == ']' && !inQ:
					end = i
				}
			}
			if end < 0 {
				return nil, false
			}
			hdr := strings.TrimSpace(l[1:end])
			rest := strings.TrimSpace(l[end+1:])
			if q := strings.IndexByte(hdr, '"'); q >= 0 {
				section = strings.ToLower(strings.TrimSpace(hdr[:q]))
				sub = strings.Trim(hdr[q:], `"`)
			} else if dot := strings.IndexByte(hdr, '.'); dot >= 0 {
				section = strings.ToLower(hdr[:dot])
				sub = hdr[dot+1:]
			} else {
				section, sub = strings.ToLower(hdr), ""
			}
			if section == "" {
				return nil, false
			}
			entries = append(entries, cfgEntry{section: section, sub: sub})
			if rest == "" || rest[0] == '#' || rest[0] == ';' {
				continue
			}
			l = rest
		}
		if section == "" {
			return nil, false
		}
		k, v, _ := strings.Cut(l, "=")
		entries = append(entries, cfgEntry{section: section, sub: sub, key: strings.ToLower(strings.TrimSpace(k)), val: strings.Trim(strings.TrimSpace(v), `"`)})
	}
	return entries, true
}

// cfgRisky reports a config that can pull in more configuration, rewrite or
// redirect a push, or make a push run other code or reach another place. It
// applies to every file git reads. remotesOK is true only for the repository's
// common config, the one place a [remote] section may live.
func cfgRisky(entries []cfgEntry, remotesOK bool) bool {
	for _, e := range entries {
		switch e.section {
		case "url", "http", "https", "push":
			return true // includes, insteadOf rules, proxy/ssl/header knobs
		case "remote":
			if !remotesOK {
				return true
			}
			switch e.key {
			case "mirror", "push", "vcs", "receivepack", "pushurl", "proxy", "proxyauthmethod", "uploadpack":
				return true
			}
		case "branch":
			if e.key == "pushremote" {
				return true
			}
		case "core":
			switch e.key {
			case "sshcommand", "hookspath", "gitproxy", "askpass", "worktree", "fsmonitor", "pager", "editor":
				return true
			}
		case "credential":
			if e.key == "helper" && e.val != "" && !safeCredentialHelper(e.val) {
				return true
			}

		case "pushurl":
			return true
		}
		if e.key == "pushdefault" || e.key == "pushremote" {
			return true
		}
	}
	return false
}

// walkCfg reads a git config file and every file it includes (include and
// includeIf paths; their conditions cannot be evaluated, so every included file
// counts), handing each file's entries to check. It returns false when a file
// is unreadable, unparseable, missing, too deep, or check refuses it.
func walkCfg(path, home string, depth int, check func(entries []cfgEntry, top bool) bool) bool {
	if depth > 3 {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) > 1<<20 {
		return false
	}
	entries, ok := parseGitConfig(string(b))
	if !ok || !check(entries, depth == 0) {
		return false
	}
	for _, e := range entries {
		if (e.section == "include" || e.section == "includeif") && e.key == "path" {
			inc := e.val
			switch {
			case strings.HasPrefix(inc, "~/") && home != "":
				inc = filepath.Join(home, inc[2:])
			case !filepath.IsAbs(inc):
				inc = filepath.Join(filepath.Dir(path), inc)
			}
			if !walkCfg(inc, home, depth+1, check) {
				return false
			}
		}
	}
	return true
}

// readCfgTree is walkCfg with cfgRisky as the check ([remote] allowed only when
// remotesOK, and then only in the top-level file). It returns the top-level
// file's entries.
func readCfgTree(path, home string, remotesOK bool) (top []cfgEntry, ok bool) {
	ok = walkCfg(path, home, 0, func(es []cfgEntry, isTop bool) bool {
		if isTop {
			top = es
		}
		return !cfgRisky(es, remotesOK && isTop)
	})
	return top, ok
}

// cfgFilesGitReads lists the config files git reads for a workbench: the common
// config, the worktree config, the user's, the XDG one, and the system files
// (found from git itself, since Homebrew keeps them outside /etc). ok is false
// when the system config cannot be determined.
func cfgFilesGitReads(admin, common, home string) (files []string, ok bool) {
	files = []string{filepath.Join(common, "config"), filepath.Join(admin, "config.worktree")}
	if home != "" {
		files = append(files, filepath.Join(home, ".gitconfig"))
	}
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" && home != "" {
		xdg = filepath.Join(home, ".config")
	}
	if xdg != "" {
		files = append(files, filepath.Join(xdg, "git", "config"))
	}
	sys, ok := systemConfigFiles()
	if !ok {
		return nil, false
	}
	return append(files, sys...), true
}

// systemConfigRun runs `git config --system --show-origin --list` with a clean
// environment. A test replaces it.
var systemConfigRun = runSystemConfig

func runSystemConfig() (stdout, stderr string, err error) {
	cmd := exec.Command("git", "config", "--system", "--show-origin", "--list")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "GIT_TERMINAL_PROMPT=0"}
	var so, se strings.Builder
	cmd.Stdout, cmd.Stderr = &so, &se
	if err = cmd.Start(); err != nil {
		return "", "", err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		return "", "", os.ErrDeadlineExceeded
	}
	return so.String(), se.String(), err
}

// sysCache holds the probe result for the life of the process: the probe starts
// git, and the gate classifies every Bash call.
var sysCache struct {
	sync.Mutex
	done  bool
	files []string
	ok    bool
}

// SetSystemConfigProbe replaces the probe (a test seam for other packages'
// fixtures) and clears the cache. The returned function restores the real one.
func SetSystemConfigProbe(run func() (stdout, stderr string, err error)) (restore func()) {
	old := systemConfigRun
	systemConfigRun = run
	resetSystemConfigCache()
	return func() { systemConfigRun = old; resetSystemConfigCache() }
}

func resetSystemConfigCache() {
	sysCache.Lock()
	sysCache.done = false
	sysCache.Unlock()
}

// systemConfigFiles returns the files git reads as its system config: the ones
// git reports (Homebrew keeps them outside /etc) plus /etc/gitconfig and the
// Homebrew paths when present. ok is false when git's answer cannot be
// determined; no system config at all is (nil, true). Cached per process.
func systemConfigFiles() (files []string, ok bool) {
	sysCache.Lock()
	defer sysCache.Unlock()
	if !sysCache.done {
		sysCache.files, sysCache.ok = probeSystemConfig()
		sysCache.done = true
	}
	return sysCache.files, sysCache.ok
}

// knownSystemConfigPaths are scanned whenever present, whatever git reports.
var knownSystemConfigPaths = []string{"/etc/gitconfig", "/opt/homebrew/etc/gitconfig", "/usr/local/etc/gitconfig"}

func probeSystemConfig() (files []string, ok bool) {
	files, ok = gitReportedSystemConfig()
	if !ok {
		return nil, false
	}
	seen := map[string]bool{}
	for _, f := range files {
		seen[f] = true
	}
	for _, f := range knownSystemConfigPaths {
		if _, err := os.Stat(f); err == nil && !seen[f] {
			files = append(files, f)
		}
	}
	return files, true
}

func gitReportedSystemConfig() (files []string, ok bool) {
	so, se, err := systemConfigRun()
	if err != nil {
		if strings.Contains(se, "No such file or directory") && !strings.Contains(se, "not found") {
			return nil, true
		}
		return nil, false
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(so, "\n") {
		origin, _, found := strings.Cut(line, "\t")
		f, isFile := strings.CutPrefix(origin, "file:")
		if !found || !isFile {
			if found {
				return nil, false // a non-file origin (command line, blob)
			}
			continue
		}
		if !seen[f] {
			seen[f] = true
			files = append(files, f)
		}
	}
	return files, true
}
