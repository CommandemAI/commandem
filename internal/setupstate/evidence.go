package setupstate

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/runhistory"
)

// UseEvidence is content-free, normalized terminal evidence. An empty account
// is legacy/unbound, never an implicit default-account assignment.
type UseEvidence struct {
	Agent, Account, AccountSource string
	At                            time.Time
	Success, AuthFailed           bool
}
type LastUseEvidence struct {
	State    string
	LastOKAt *time.Time
}

func LastUse(agent, account string, evidence []UseEvidence, now time.Time) LastUseEvidence {
	result := LastUseEvidence{State: "unknown"}
	var newest time.Time
	for _, e := range evidence {
		if e.Agent != agent || e.Account != account || !attributedAccount(e.Account, e.AccountSource) || e.At.IsZero() || e.At.After(now) || (!e.Success && !e.AuthFailed) {
			continue
		}
		if e.Success && !e.AuthFailed && (result.LastOKAt == nil || e.At.After(*result.LastOKAt)) {
			at := e.At
			result.LastOKAt = &at
		}
		state := "ok"
		if e.AuthFailed {
			state = "auth_failed"
		}
		if e.Success && e.AuthFailed {
			state = "ambiguous"
		}
		if e.At.After(newest) {
			newest = e.At
			result.State = state
		} else if e.At.Equal(newest) && result.State != state {
			result.State = "ambiguous"
		}
	}
	return result
}

func attributedAccount(account, source string) bool {
	if account == "" {
		return false
	}
	switch source {
	case "flag", "role", "stored":
		return true
	case "default":
		return account == "default"
	case "env":
		return account != "default" && account != "env"
	}
	return false
}

// ReadReceiptEvidence reads only a bounded local journal, never mutating or
// repairing it. Malformed lines are ignored like agents.RecentReceipts. Native
// reasons and tasks are discarded; missing/oversized/unreadable files give no
// usable last-use evidence. No paths or errors are projected.
func ReadReceiptEvidence(path string) []UseEvidence {
	result := readLiveReceiptEvidence(path)
	// Archived segments hold older terminal runs; last-use evidence must not
	// vanish when history rolls over. Read-only, bounded, corrupt-tolerant.
	archives := runhistory.ReceiptPaths(path)[1:]
	type line struct {
		Agent         string    `json:"agent"`
		Account       string    `json:"account"`
		AccountSource string    `json:"account_source"`
		Reason        string    `json:"reason"`
		BlockedNote   string    `json:"blocked_note"`
		FinishedAt    time.Time `json:"finished_at"`
	}
	older, _ := runhistory.Read[line](archives, runhistory.Bounds{})
	var prefix []UseEvidence
	for i := len(older) - 1; i >= 0; i-- { // oldest first, like the live file
		r := older[i]
		e := UseEvidence{Agent: r.Agent, Account: r.Account, AccountSource: r.AccountSource, At: r.FinishedAt, AuthFailed: agents.IsAuthFailure(r.Reason + " " + r.BlockedNote)}
		switch r.Reason {
		case "done", "verified", "sentinel", "goal met", "until":
			e.Success = true
		}
		if e.Success || e.AuthFailed {
			prefix = append(prefix, e)
		}
	}
	return append(prefix, result...)
}

func readLiveReceiptEvidence(path string) []UseEvidence {
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() > 4<<20 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) || info.Size() > 4<<20 {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil || len(data) > 4<<20 {
		return nil
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), 256<<10)
	var result []UseEvidence
	for scanner.Scan() {
		var r struct {
			Agent         string    `json:"agent"`
			Account       string    `json:"account"`
			AccountSource string    `json:"account_source"`
			Reason        string    `json:"reason"`
			BlockedNote   string    `json:"blocked_note"`
			FinishedAt    time.Time `json:"finished_at"`
		}
		if json.Unmarshal(scanner.Bytes(), &r) != nil {
			continue
		}
		e := UseEvidence{Agent: r.Agent, Account: r.Account, AccountSource: r.AccountSource, At: r.FinishedAt, AuthFailed: agents.IsAuthFailure(r.Reason + " " + r.BlockedNote)}
		switch r.Reason {
		case "done", "verified", "sentinel", "goal met", "until":
			e.Success = true
		}
		if e.Success || e.AuthFailed {
			result = append(result, e)
		}
	}
	if scanner.Err() != nil {
		return nil
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return nil
	}
	return result
}
