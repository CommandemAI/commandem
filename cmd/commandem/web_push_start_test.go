package main

import (
	"context"
	"testing"
	"time"
)

// `commandem web` must start the Web Push attention watcher for the server it
// built. The server's handler is wrapped (gzip), so the watcher has to be
// found through the wrapper, not by a type assertion on the outer handler.
func TestWebStartsThePushWatcherForTheBuiltServer(t *testing.T) {
	isolateWebTransport(t)
	started := make(chan *pushManager, 1)
	old := webPushWatch
	webPushWatch = func(_ context.Context, p *pushManager) { started <- p }
	defer func() { webPushWatch = old }()

	srv, err := buildWebServer("127.0.0.1:0", tlsTestToken, "/nonexistent", time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if !startWebPushWatcher(ctx, srv) {
		t.Fatalf("no push watcher was started for the built web server (handler type %T)", srv.Handler)
	}
	select {
	case p := <-started:
		if ws := webServerFromHandler(srv.Handler); ws == nil || p != ws.push {
			t.Errorf("the watcher was started for a different push manager")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the push watcher never ran")
	}
}
