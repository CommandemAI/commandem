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

// AWSStatusEvidence records an admitted response shape, not cloud readiness.
// No native identity or diagnostic crosses this in-memory boundary.
type AWSStatusEvidence struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
}

func awsUnknown(reason string) AWSStatusEvidence {
	return AWSStatusEvidence{State: "unknown", Reason: reason}
}

// ParseAWSIdentity admits a minimal documented string shape, not all AWS ARN
// rules, endpoint authenticity, account attribution or service permission.
func ParseAWSIdentity(data []byte) AWSStatusEvidence {
	invalid := awsUnknown("aws_status_invalid")
	if len(data) > maxProbeOutput || !utf8.Valid(data) {
		return invalid
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if first, err := d.Token(); err != nil || first != json.Delim('{') {
		return invalid
	}
	seen := map[string]bool{}
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return invalid
		}
		key, ok := token.(string)
		if !ok {
			return invalid
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil {
			return invalid
		}
		for _, core := range []string{"UserId", "Account", "Arn"} {
			if !strings.EqualFold(key, core) {
				continue
			}
			var value string
			if seen[core] || json.Unmarshal(raw, &value) != nil || strings.TrimSpace(value) == "" {
				return invalid
			}
			seen[core] = true
			break
		}
	}
	if last, err := d.Token(); err != nil || last != json.Delim('}') {
		return invalid
	}
	if _, err := d.Token(); err != io.EOF || len(seen) != 3 {
		return invalid
	}
	return AWSStatusEvidence{State: "observed", Reason: "aws_identity_response_observed"}
}

// AWSProbeRunner has no collector or implicit binary/environment resolution.
// ExplicitVerify is admission intent, not proof of a real user's credentials.
type AWSProbeRunner struct {
	ExplicitVerify bool
	Binary         string
	Env            []string
	Timeout        time.Duration
}

func (r AWSProbeRunner) Probe(parent context.Context) AWSStatusEvidence {
	if !r.ExplicitVerify {
		return awsUnknown("aws_verify_not_requested")
	}
	if parent.Err() != nil {
		return awsUnknown("aws_probe_cancelled")
	}
	if !filepath.IsAbs(r.Binary) || r.Env == nil {
		return awsUnknown("aws_probe_unavailable")
	}
	deadline := r.Timeout
	if deadline <= 0 || deadline > DefaultProbeTimeout {
		deadline = DefaultProbeTimeout
	}
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	command := exec.CommandContext(ctx, r.Binary, "sts", "get-caller-identity", "--output", "json", "--no-cli-pager", "--no-cli-auto-prompt")
	command.Env = r.Env
	var output boundedProbeOutput
	command.Stdout = &output
	command.Stderr = io.Discard
	command.WaitDelay = 100 * time.Millisecond
	err := command.Run()
	if ctx.Err() != nil {
		if parent.Err() != nil {
			return awsUnknown("aws_probe_cancelled")
		}
		return awsUnknown("aws_probe_timeout")
	}
	// See internal/setupstate/probe.go's matching comment: ErrWaitDelay only
	// ever fires after a successful exit, so under load it is a scheduling
	// delay signaling "done", not a real AWS failure.
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if err != nil {
		return awsUnknown("aws_probe_failed")
	}
	if output.overflow {
		return awsUnknown("aws_status_invalid")
	}
	return ParseAWSIdentity(output.data)
}
