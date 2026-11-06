package main

import "net/http"

// Apply before routing or authentication: the public PWA shell, share-target
// redirects and rejected requests must keep the same framing guard as data.
func setHTTPResponseGuards(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
}
