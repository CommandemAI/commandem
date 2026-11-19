package main

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditRollbackWithoutHistoricalSHARefusesBeforeDeploy(t *testing.T) {
	dir := roleFixture(t, "")
	marker := filepath.Join(dir, "would-deploy")
	writeDeployReceipt(deployReceipt{Project: "role-fixture", Version: "old", OK: true})
	writeDeployReceipt(deployReceipt{Project: "role-fixture", Version: "current", CommitSHA: "new-sha", OK: true})
	cfg := registry.ProjectConfig{Name: "role-fixture", WorkingDir: dir}
	env := registry.Environment{Name: "production", DeployCommand: "touch '" + marker + "'"}
	code := cmdRollback(&cfg, env, true, true)
	if code == 0 {
		t.Error("rollback falsely reports success without a historical commit")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("deployed current HEAD under the old version label: %v", err)
	}
}

func TestAuditExplicitRollbackCommandPreservesOwnerCapabilityWithoutSHA(t *testing.T) {
	dir := roleFixture(t, "")
	marker := filepath.Join(dir, "explicit-rollback")
	writeDeployReceipt(deployReceipt{Project: "role-fixture", Version: "old", OK: true})
	writeDeployReceipt(deployReceipt{Project: "role-fixture", Version: "current", OK: true})
	cfg := registry.ProjectConfig{Name: "role-fixture", WorkingDir: dir}
	env := registry.Environment{Name: "production", RollbackCommand: "touch '" + marker + "'"}
	if code := cmdRollback(&cfg, env, true, true); code != 0 {
		t.Fatalf("explicit owner rollback refused: %d", code)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("explicit rollback not delivered: %v", err)
	}
}
