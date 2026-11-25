package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/serverteam"
)

func TestTeamStartupRefusesWindowsBeforePreparingStorage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "server")
	handler, tls, err := buildTeam(teamOptions{dataDir: dir})
	if handler != nil || tls != nil || err == nil || !errors.Is(err, serverteam.CheckStorageSupport()) {
		t.Fatalf("buildTeam = %v, %v, %v; want unsupported storage", handler, tls, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("storage directory was touched: %v", err)
	}
}
