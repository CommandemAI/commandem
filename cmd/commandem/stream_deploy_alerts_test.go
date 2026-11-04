package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// A plain `commandem stream` (for example `stream | jq` in a terminal) must not
// take the desktop deploy-alert claim: that would steal the failure from the
// app, which is the only stream consumer that banners it. Only a connection
// opened with deployAlerts=true (the app passes --deploy-alerts) claims.
func runStreamBriefly(t *testing.T, deployAlerts bool) {
	t.Helper()
	w := newChanWriter()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- streamConnOptionsAlerts(ctx, w, time.Hour, false, false, deployAlerts) }()
	readLine(t, w) // hello
	readLine(t, w) // snapshot (setup complete before the first tick)
	time.Sleep(200 * time.Millisecond)
	cancel()
	<-done
}

func TestPlainStreamDoesNotClaimDeployAlerts(t *testing.T) {
	setupStreamFixture(t)
	runStreamBriefly(t, false)
	if _, err := os.Stat(support.Path("deploy_alerts.json")); err == nil {
		t.Fatal("a plain stream must not create or touch the desktop deploy-alert cursor")
	}
}

func TestAppStreamClaimsDeployAlerts(t *testing.T) {
	setupStreamFixture(t)
	runStreamBriefly(t, true)
	if _, err := os.Stat(support.Path("deploy_alerts.json")); err != nil {
		t.Fatalf("the app's stream (--deploy-alerts) must hold the desktop claim: %v", err)
	}
}
