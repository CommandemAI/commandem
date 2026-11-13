package runreview

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// FailureFacts is the subset of a run that decides its failure cause and
// grouping signature. It lives here (not in cmd/commandem) so the Inbox and
// the archived-failure summary in internal/agents share ONE classifier.
type FailureFacts struct {
	Err, Task, VerifyCmd, Agent, Account, Reason, QuotaWindow string
}

var failureLine = regexp.MustCompile(`(?i)\bline\s+([0-9]+)\b`)

// ClassifyRunFailure returns the reported Failure and the stable grouping
// signature (a sha256 hex digest; the raw signature bytes can embed task and
// error text, so only the digest is ever stored or shown).
func ClassifyRunFailure(r FailureFacts) (*Failure, string) {
	f := &Failure{Kind: RunFailed, Message: "The run failed. Open its Debrief for the recorded error.", Action: "debrief"}
	signature := r.Err + "\x00" + r.Task + "\x00" + r.VerifyCmd + "\x00" + r.Agent + "\x00" + r.Account
	lower := strings.ToLower(r.Err)
	if strings.Contains(lower, "commandem.toml") && strings.Contains(lower, "toml:") {
		if m := failureLine.FindStringSubmatch(r.Err); len(m) == 2 {
			line, _ := strconv.Atoi(m[1])
			if line > 0 && line <= 10000000 {
				f = &Failure{Kind: ManifestSyntax, Message: fmt.Sprintf("The run could not parse commandem.toml: syntax error on line %d.", line), File: "commandem.toml", Line: line, Action: "open-file"}
				signature = fmt.Sprintf("manifest-syntax:commandem.toml:%d", line)
			}
		}
	} else if r.Reason == "quota_exhausted" {
		f = &Failure{Kind: Quota, Message: "The provider reported a quota limit. Check usage before retrying.", Action: "usage"}
		signature = "quota:" + r.Agent + ":" + r.Account + ":" + r.QuotaWindow
	} else if strings.Contains(lower, "executable file not found") || strings.Contains(lower, "executable not found") {
		f = &Failure{Kind: AgentMissing, Message: "The agent executable could not be started. Check its installation in Settings.", Action: "settings-agents"}
		signature = "agent-missing:" + r.Agent
	} else if r.Reason == "verify" || r.Reason == "verify-failed" {
		f = &Failure{Kind: CheckFailed, Message: "The run's verification check failed. Open its Debrief for the result.", Action: "debrief"}
		signature = "verify:" + r.VerifyCmd + ":" + r.Err
	}
	h := sha256.New()
	_, _ = io.WriteString(h, signature)
	return f, hex.EncodeToString(h.Sum(nil))
}
