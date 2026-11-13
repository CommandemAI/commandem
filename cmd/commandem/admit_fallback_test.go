package main

import "testing"

// Audit H2: failover rows and Preadmitted worker turns must not skip the
// admission the primary route would have faced.
func TestAdmitFallbackRowsRefusesWhatThePrimaryWouldRefuse(t *testing.T) {
	primary := roleRow{Agent: "claude"}
	base := engineAdmission{Surface: engineSurfaceFanout, Phase: engineExecute}

	if err := admitFallbackRows(primary, []roleRow{{Agent: "goose"}}, base); err == nil {
		t.Error("failover to goose in a fan-out must be refused (no sandbox)")
	}
	if err := admitFallbackRows(primary, []roleRow{{Agent: "codex"}}, base); err == nil {
		t.Error("failover to codex with no verify gate must be refused")
	}
	withCap := base
	withCap.Verify, withCap.BudgetCapUSD = "go test ./...", 3
	if err := admitFallbackRows(primary, []roleRow{{Agent: "codex"}}, withCap); err == nil {
		t.Error("an explicit dollar cap with a cost-less failover engine must be refused")
	}
	withWeb := base
	withWeb.Verify, withWeb.AllowWeb = "go test ./...", true
	if err := admitFallbackRows(primary, []roleRow{{Agent: "codex"}}, withWeb); err == nil {
		t.Error("--allow-web is inert for a codex failover and must be refused")
	}
	ok := base
	ok.Verify = "go test ./..."
	if err := admitFallbackRows(primary, []roleRow{{Agent: "codex"}}, ok); err != nil {
		t.Errorf("a verified codex failover must pass: %v", err)
	}
}

func TestPreadmittedSkipsOnlyTheVerifyRequirement(t *testing.T) {
	if _, err := admitEngine(engineAdmission{Agent: "codex", Surface: engineSurfaceFanout, Phase: engineExecute, Preadmitted: true}); err != nil {
		t.Errorf("Preadmitted must waive the verify requirement: %v", err)
	}
	if _, err := admitEngine(engineAdmission{Agent: "local", Surface: engineSurfaceFanout, Phase: engineExecute, Preadmitted: true}); err == nil {
		t.Error("Preadmitted must not waive the tool-less local refusal")
	}
	if _, err := admitEngine(engineAdmission{Agent: "codex", Surface: engineSurfaceFanout, Phase: engineExecute, Preadmitted: true, AllowWeb: true}); err == nil {
		t.Error("Preadmitted must not waive the inert-flag refusal")
	}
}
