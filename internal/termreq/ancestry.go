package termreq

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Proc is one row of the process table.
type Proc struct {
	PID     int
	PPID    int
	Lstart  string // `ps lstart`, whitespace-normalized
	Command string // argv joined by ps
}

// Table is a one-shot snapshot keyed by pid.
type Table map[int]Proc

// unattendedVerbs are the commandem verbs whose descendants run without the
// owner present. Matching is on argv[0]'s basename plus the next token.
var unattendedVerbs = map[string]bool{
	"runner": true, "autopilot": true, "orchestrate": true, "conduct": true, "swarm": true,
}

// ReadTable snapshots the process table with one `ps` call.
func ReadTable() (Table, error) {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,lstart=,command=").Output()
	if err != nil {
		return nil, err
	}
	t := ParseTable(string(out))
	if len(t) == 0 {
		return nil, errors.New("empty process table")
	}
	return t, nil
}

// ParseTable parses `ps -axo pid=,ppid=,lstart=,command=`: pid, ppid, a
// five-token lstart (weekday month day time year), then the command.
func ParseTable(out string) Table {
	t := Table{}
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Fields(ln)
		if len(f) < 7 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		if e1 != nil || e2 != nil {
			continue
		}
		t[pid] = Proc{PID: pid, PPID: ppid, Lstart: strings.Join(f[2:7], " "), Command: strings.Join(f[7:], " ")}
	}
	return t
}

// Lineage is what the caller's ancestry says about who is asking.
type Lineage struct {
	// Unattended is true when a runner, autopilot, orchestrate, conduct or
	// swarm process is an ancestor.
	Unattended     bool
	UnattendedVerb string
	// Proxy is the nearest `commandem chat` ancestor, nil when none.
	Proxy *Proc
	// AccessMode is the proxy's --mode argv value ("none" with no proxy).
	AccessMode string
}

// Analyze walks the parent chain from start (exclusive of start itself is the
// caller's choice: pass os.Getppid()). Limit: a process that detaches from the
// tree (double fork, reparent to init) is not seen; an argv the requester
// controls cannot make an unattended ancestor disappear, and a forged chat
// proxy is caught later by the chat_processes.json match.
func Analyze(t Table, start int) Lineage {
	l := Lineage{AccessMode: "none"}
	pid := start
	seen := map[int]bool{}
	for hops := 0; hops < 64 && pid > 1 && !seen[pid]; hops++ {
		seen[pid] = true
		p, ok := t[pid]
		if !ok {
			break
		}
		toks := strings.Fields(p.Command)
		if len(toks) >= 2 && filepath.Base(toks[0]) == "commandem" {
			verb := toks[1]
			if unattendedVerbs[verb] && !l.Unattended {
				l.Unattended, l.UnattendedVerb = true, verb
			}
			if verb == "chat" && l.Proxy == nil {
				cp := p
				l.Proxy = &cp
				l.AccessMode = modeFromArgv(toks[2:])
			}
		}
		pid = p.PPID
	}
	return l
}

func modeFromArgv(args []string) string {
	for i, a := range args {
		v := ""
		switch {
		case a == "--mode" && i+1 < len(args):
			v = args[i+1]
		case strings.HasPrefix(a, "--mode="):
			v = strings.TrimPrefix(a, "--mode=")
		default:
			continue
		}
		v = strings.ToLower(v)
		if v == "" || len(v) > 24 {
			return "unknown"
		}
		for _, r := range v {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return "unknown"
			}
		}
		return v
	}
	return "default"
}

// LedgerRow is the part of a chat_processes.json row needed to verify a proxy.
type LedgerRow struct {
	PID     int64
	Lstart  string
	Project string
}

// Verified reports whether the proxy's pid and start time match a ledger row
// for the same project. The owner's app keeps that ledger; a forged argv or
// environment cannot produce a matching row.
func Verified(proxy *Proc, project string, rows []LedgerRow) bool {
	if proxy == nil || project == "" {
		return false
	}
	want := strings.Join(strings.Fields(proxy.Lstart), " ")
	for _, r := range rows {
		if r.PID == int64(proxy.PID) && r.Project == project && strings.Join(strings.Fields(r.Lstart), " ") == want && want != "" {
			return true
		}
	}
	return false
}
