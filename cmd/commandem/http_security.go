package main

import "net/http"

// Apply before routing or authentication: the public PWA shell, share-target
// redirects and rejected requests must keep the same framing guard as data.
func setHTTPResponseGuards(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
}

// webClientCSP is the policy for the served web client, from
// docs/design-web-client.md section 4.4. The shell and the embedded React
// bundle use no inline script, inline style or style attribute (checked by
// TestWebClientShellHasNoInlineCode), so no unsafe-inline or nonce is needed.
const webClientCSP = "default-src 'self'; script-src 'self'; style-src 'self'; " +
	"img-src 'self' data:; connect-src 'self'; base-uri 'none'; " +
	"frame-ancestors 'none'; object-src 'none'; form-action 'self'"

// setWebClientGuards applies the full policy to the web server only; the
// control server is a JSON API and keeps the framing guard alone.
func setWebClientGuards(w http.ResponseWriter) {
	setHTTPResponseGuards(w)
	w.Header().Set("Content-Security-Policy", webClientCSP)
}
