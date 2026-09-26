package agents

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBrowserVerificationReceiptAlwaysStatesVerdictAndNetworkScope(t *testing.T) {
	for _, receipt := range []BrowserVerificationReceipt{
		{Passed: true, NetworkScope: "loopback"},
		{Passed: false, NetworkScope: "remote"},
	} {
		b, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		wire := string(b)
		if !strings.Contains(wire, `"passed":`) || !strings.Contains(wire, `"network_scope":"`+receipt.NetworkScope+`"`) {
			t.Fatalf("receipt omitted verdict/scope: %s", wire)
		}
	}
}
