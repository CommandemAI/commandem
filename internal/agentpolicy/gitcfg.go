package agentpolicy

import "strings"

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
		case "include", "includeif", "url", "http", "https":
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
