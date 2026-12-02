package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/CommandemAI/commandem/internal/codexbin"
)

// Quota windows come from Codex, never from a token-to-quota estimate.
type CodexQuotaWindow struct {
	UsedPercent        float64 `json:"usedPercent"`
	WindowDurationMins *int    `json:"windowDurationMins,omitempty"`
	ResetsAt           *int64  `json:"resetsAt,omitempty"`
}
type CodexQuotaSnapshot struct {
	LimitID   string            `json:"limitId,omitempty"`
	LimitName string            `json:"limitName,omitempty"`
	Primary   *CodexQuotaWindow `json:"primary,omitempty"`
	Secondary *CodexQuotaWindow `json:"secondary,omitempty"`
}
type CodexQuotaReport struct {
	Account             string                        `json:"account,omitempty"`
	RateLimits          *CodexQuotaSnapshot           `json:"rateLimits,omitempty"`
	RateLimitsByLimitID map[string]CodexQuotaSnapshot `json:"rateLimitsByLimitId,omitempty"`
	CheckedAt           time.Time                     `json:"checkedAt"`
}

// ReadCodexQuota opens only an account RPC connection: no thread or model turn.
// A separate read works during idle chat and in noninteractive execution modes.
func ReadCodexQuota(ctx context.Context) (CodexQuotaReport, error) {
	return ReadCodexQuotaAt(ctx, "")
}

func ReadCodexQuotaAt(ctx context.Context, home string) (CodexQuotaReport, error) {
	releaseMaintenance, maintenanceErr := cliupdate.BeginAgentUse("codex")
	if maintenanceErr != nil {
		return CodexQuotaReport{}, maintenanceErr
	}
	defer releaseMaintenance()

	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := codexbin.CommandAt(ctx, home, "app-server", "--listen", "stdio://")
	reapProcessGroup(cmd)
	cmd.Stderr = io.Discard // account diagnostics must not leak authentication data
	in, err := cmd.StdinPipe()
	if err != nil {
		return CodexQuotaReport{}, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return CodexQuotaReport{}, err
	}
	if err = startReapedProcess(ctx, cmd); err != nil {
		return CodexQuotaReport{}, err
	}
	defer func() { _ = in.Close(); _ = cmd.Cancel(); _ = out.Close(); _ = cmd.Wait() }()
	stopClose := context.AfterFunc(ctx, func() { _ = out.Close() })
	defer stopClose()
	enc := json.NewEncoder(in)
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 4096), 1024*1024)
	rpc := func(id int, method string, params any) (json.RawMessage, error) {
		if err := enc.Encode(map[string]any{"id": id, "method": method, "params": params}); err != nil {
			return nil, err
		}
		for sc.Scan() {
			var msg codexRPC
			if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
				return nil, fmt.Errorf("invalid Codex quota response")
			}
			if msg.Method != "" { // No interactive requests are authorized by a quota read.
				if len(msg.ID) > 0 {
					if err := enc.Encode(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32601, "message": "Read-only quota connection"}}); err != nil {
						return nil, err
					}
				}
				continue
			}
			if string(msg.ID) != fmt.Sprint(id) {
				continue
			}
			if msg.Error != nil {
				return nil, fmt.Errorf("Codex %s unavailable; check Codex login and account support", method)
			}
			return msg.Result, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if sc.Err() != nil {
			return nil, sc.Err()
		}
		return nil, fmt.Errorf("Codex quota connection closed")
	}
	if _, err = rpc(1, "initialize", map[string]any{"clientInfo": map[string]string{"name": "commandem_usage", "version": "1"}}); err != nil {
		return CodexQuotaReport{}, err
	}
	if err = enc.Encode(map[string]any{"method": "initialized"}); err != nil {
		return CodexQuotaReport{}, err
	}
	raw, err := rpc(2, "account/rateLimits/read", map[string]any{})
	if err != nil {
		return CodexQuotaReport{}, err
	}
	var report CodexQuotaReport
	if err = json.Unmarshal(raw, &report); err != nil {
		return report, fmt.Errorf("invalid Codex quota snapshot")
	}
	report.CheckedAt = time.Now().UTC()
	return report, nil
}
