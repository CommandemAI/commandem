package terminals

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// hardcopyLimit bounds how much of a holder's scrollback is read back. The
// holder keeps 10000 lines, so this is far above a normal buffer.
const hardcopyLimit = 8 << 20

// Meta is the additive, owner-visible description of a holder that lives in
// its reference file. Records written before these fields existed read as an
// owner tab with no label.
type Meta struct {
	Origin string `json:"origin"`
	Label  string `json:"label"`
	Agent  string `json:"agent"`
	Lane   string `json:"lane"`
}

// Meta reads the additive fields of a holder's reference. It never fails: a
// missing or unreadable extra field is the owner default.
func (m Manager) Meta(id string) Meta {
	meta := Meta{Origin: "owner"}
	p, err := m.record(id)
	if err != nil {
		return meta
	}
	b, err := os.ReadFile(p)
	if err != nil || len(b) > 16384 {
		return meta
	}
	var raw Meta
	if json.Unmarshal(b, &raw) != nil {
		return meta
	}
	if raw.Origin == "agent" {
		meta.Origin = "agent"
	}
	meta.Label, meta.Agent, meta.Lane = clip(raw.Label, 64), clip(raw.Agent, 64), clip(raw.Lane, 64)
	return meta
}

// Find returns the holder the id names inside this project and root, with its
// liveness probed. It is the one lookup the read path uses, so a tab id from
// another project is never served.
func (m Manager) Find(project, root, id string) (Session, error) {
	s, err := m.bound(project, root, id)
	if err != nil {
		return s, err
	}
	s.Socket = m.discover(s)
	s.State = m.probe(s)
	return s, nil
}

// Hardcopy returns the holder's visible screen plus scrollback as text, for
// the shared-tab read path. screen writes the file itself (the `-h` flag
// includes history), so the output lands in a private 0700 directory that is
// removed before this returns. Callers must redact and cap the text; this
// layer only fetches it.
func (m Manager) Hardcopy(ctx context.Context, project, root, id string) (string, error) {
	s, err := m.Find(project, root, id)
	if err != nil {
		return "", err
	}
	if s.State != "running" {
		return "", errors.New("terminal holder is gone or closed")
	}
	dir, err := os.MkdirTemp(m.Root, "cmterm-hc-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	out := filepath.Join(dir, "screen.txt")
	cmd := exec.CommandContext(ctx, m.Screen, "-c", "/dev/null", "-S", s.Socket, "-p", "0", "-X", "hardcopy", "-h", out)
	cmd.Env = m.env()
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return "", errors.New("terminal holder did not answer")
	}
	// The holder writes the file after the command returns: wait until it
	// exists and its size stops changing.
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	last, stable := int64(-1), 0
	for stable < 2 {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-deadline.C:
			return "", errors.New("terminal holder did not write its screen")
		case <-tick.C:
		}
		st, err := os.Stat(out)
		if err != nil {
			continue
		}
		if st.Size() > 0 && st.Size() == last {
			stable++
		} else {
			last, stable = st.Size(), 0
		}
	}
	f, err := os.Open(out)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, hardcopyLimit))
	return string(b), err
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
