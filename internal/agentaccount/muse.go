package agentaccount

import (
	"bytes"
	"encoding/json"
	"strings"
)

const maxMuseStatusBytes = 64 * 1024

// MuseStatus classifies one `muse usage --json` run. That command shows the
// subscription allowance without a model turn; signed out it exits 1 and
// prints "muse usage: not logged in: run `muse login` first" (verified
// against the installed 1.4.15). The signed-in output shape is UNVERIFIED, so
// only the weakest reading is trusted: exit 0 with one JSON object on stdout
// means signed in. The body is discarded, never stored or displayed, because
// it carries account data. A key in META_API_KEY takes priority over a login
// per Muse's own help, so a "not logged in" reply with the key present stays
// unknown. Anything else is unknown, never a guess. No credential file is read.
func MuseStatus(exitCode int, stdout, stderr []byte, apiKeyEnvPresent bool) StatusEvidence {
	status := StatusEvidence{BillingKind: "unknown", Evidence: "usage_unrecognized"}
	if len(stdout) > maxMuseStatusBytes || len(stderr) > maxMuseStatusBytes {
		return status
	}
	if exitCode == 0 {
		var object map[string]json.RawMessage
		if json.Unmarshal(bytes.TrimSpace(stdout), &object) == nil && object != nil {
			yes := true
			status.LoggedIn, status.Evidence = &yes, "usage_json_object"
		}
		return status
	}
	combined := strings.ToLower(string(stdout) + string(stderr))
	if strings.Contains(combined, "not logged in") {
		if apiKeyEnvPresent {
			status.Method, status.Evidence = "api_key_env", "usage_not_logged_in_api_key_env_present"
			return status
		}
		no := false
		status.LoggedIn, status.Evidence = &no, "usage_not_logged_in"
	}
	return status
}
