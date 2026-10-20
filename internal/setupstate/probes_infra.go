package setupstate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// GHStatusEvidence is content-free in-memory evidence, not a persisted schema.
// Error status is unknown: gh can combine connectivity and auth failures.
type GHStatusEvidence struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
}

func ghUnknown(reason string) GHStatusEvidence {
	return GHStatusEvidence{State: "unknown", Reason: reason}
}

// ghFields rejects duplicate recognized decoded keys, including case aliases.
// With no recognized names it retains exact keys, for the host-keyed object.
func ghFields(data []byte, names ...string) (map[string]json.RawMessage, bool) {
	d := json.NewDecoder(bytes.NewReader(data))
	first, err := d.Token()
	if err != nil || first != json.Delim('{') {
		return nil, false
	}
	fields := map[string]json.RawMessage{}
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return nil, false
		}
		key, ok := token.(string)
		if !ok {
			return nil, false
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil {
			return nil, false
		}
		canonical := key
		if len(names) > 0 {
			canonical = ""
			for _, name := range names {
				if strings.EqualFold(key, name) {
					canonical = name
					break
				}
			}
			if canonical == "" {
				continue
			}
		}
		if _, exists := fields[canonical]; exists {
			return nil, false
		}
		fields[canonical] = raw
	}
	if last, err := d.Token(); err != nil || last != json.Delim('}') {
		return nil, false
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, false
	}
	return fields, true
}

// ParseGHStatus accepts only the gh 2.85 machine status shape documented in
// design-777-gh-free-status.md. Exit success alone is never readiness evidence.
func ParseGHStatus(data []byte) GHStatusEvidence {
	invalid := ghUnknown("gh_status_invalid")
	if len(data) > maxProbeOutput || !utf8.Valid(data) {
		return invalid
	}
	root, ok := ghFields(data, "hosts")
	if !ok {
		return invalid
	}
	hosts, ok := ghFields(root["hosts"])
	if !ok {
		return invalid
	}
	if len(hosts) == 0 {
		return GHStatusEvidence{State: "needs_setup", Reason: "gh_no_configured_hosts"}
	}
	failed, timedout := false, false
	for hostname, raw := range hosts {
		if strings.TrimSpace(hostname) == "" {
			return invalid
		}
		var entries []json.RawMessage
		if json.Unmarshal(raw, &entries) != nil || len(entries) == 0 {
			return invalid
		}
		activeCount := 0
		for _, entry := range entries {
			f, ok := ghFields(entry, "active", "host", "state")
			if !ok {
				return invalid
			}
			var active bool
			if len(f["active"]) == 0 || bytes.Equal(f["active"], []byte("null")) || json.Unmarshal(f["active"], &active) != nil {
				return invalid
			}
			if !active {
				continue
			}
			activeCount++
			var host, state string
			if json.Unmarshal(f["host"], &host) != nil || host != hostname || json.Unmarshal(f["state"], &state) != nil {
				return invalid
			}
			switch state {
			case "success":
			case "error":
				failed = true
			case "timeout":
				timedout = true
			default:
				return invalid
			}
		}
		if activeCount != 1 {
			return invalid
		}
	}
	if failed {
		return ghUnknown("gh_active_status_error")
	}
	if timedout {
		return ghUnknown("gh_active_status_timeout")
	}
	return GHStatusEvidence{State: "ok", Reason: "gh_active_status_success"}
}

// GHProbeRunner has no implicit PATH lookup or inherited environment. Callers
// must supply both; this foundation does not wire a live account collector.
type GHProbeRunner struct {
	Binary  string
	Env     []string
	Timeout time.Duration
}

func (r GHProbeRunner) Probe(parent context.Context) GHStatusEvidence {
	if parent.Err() != nil {
		return ghUnknown("gh_probe_cancelled")
	}
	if !filepath.IsAbs(r.Binary) || r.Env == nil {
		return ghUnknown("gh_probe_unavailable")
	}
	deadline := r.Timeout
	if deadline <= 0 || deadline > DefaultProbeTimeout {
		deadline = DefaultProbeTimeout
	}
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	command := exec.CommandContext(ctx, r.Binary, "auth", "status", "--json", "hosts", "--active")
	command.Env = r.Env
	var output boundedProbeOutput
	command.Stdout = &output
	command.Stderr = io.Discard
	command.WaitDelay = 100 * time.Millisecond
	err := command.Run()
	if ctx.Err() != nil {
		if parent.Err() != nil {
			return ghUnknown("gh_probe_cancelled")
		}
		return ghUnknown("gh_probe_timeout")
	}
	// See internal/setupstate/probe.go's matching comment: ErrWaitDelay only
	// ever fires after a successful exit, so under load it is a scheduling
	// delay signaling "done", not a real gh failure.
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if err != nil {
		return ghUnknown("gh_probe_failed")
	}
	if output.overflow {
		return ghUnknown("gh_status_invalid")
	}
	return ParseGHStatus(output.data)
}
