package main

import (
	"context"
	"net/http"
)

// webPushWatch runs the Web Push attention watcher. A test replaces it to
// observe that the watcher is started.
var webPushWatch = func(ctx context.Context, p *pushManager) { p.Watch(ctx) }

// webRootHandler is the handler buildWebServer installs: the response
// wrappers around the web server, plus the server itself. Before this type
// the root was a bare http.HandlerFunc (the gzip wrapper), and cmdWeb's
// `httpSrv.Handler.(*webServer)` assertion always failed, so the Web Push
// watcher never started and a subscribed browser was never notified.
type webRootHandler struct {
	http.Handler
	server *webServer
}

// webServerFromHandler recovers the web server from the handler
// buildWebServer installed, or nil for any other handler.
func webServerFromHandler(h http.Handler) *webServer {
	switch v := h.(type) {
	case webRootHandler:
		return v.server
	case *webServer:
		return v
	}
	return nil
}

// startWebPushWatcher starts the Web Push attention watcher for the server
// behind httpSrv, tied to ctx. It reports whether a watcher was started.
func startWebPushWatcher(ctx context.Context, httpSrv *http.Server) bool {
	ws := webServerFromHandler(httpSrv.Handler)
	if ws == nil || ws.push == nil {
		return false
	}
	go webPushWatch(ctx, ws.push)
	return true
}
