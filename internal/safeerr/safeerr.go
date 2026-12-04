// Package safeerr is the one place a remote-facing error is made safe.
//
// A response to a remote caller (HTTP, WebSocket, ACP, Outpost node, team
// server) carries a stable code and a fixed safe message, never an error
// string: Go errors name file paths, home directories, tokens and internals.
// The detail goes to the local log only, reduced to the operation, the
// concrete error type and the OS errno, because error text may contain
// credentials in formats a redactor does not recognize.
//
//	msg := safeerr.Report("start chat", err, "Could not start the chat.")
//
// Report is the only function a handler should use to turn an error into
// response text. Clean is for text that already comes from a lower layer
// meant for people (an agent's error event): it passes the text only when it
// carries no path, trace, token or raw Go error, else the fallback.
package safeerr

import (
	"errors"
	"syscall"

	"github.com/CommandemAI/commandem/internal/errleak"
	"github.com/CommandemAI/commandem/internal/log"
)

// Report logs err locally (operation, type and errno only) and returns the
// fixed safe message for the response. It never returns text derived from err.
func Report(operation string, err error, safe string) string {
	if err != nil {
		var errno syscall.Errno
		if errors.As(err, &errno) {
			log.Warnf("%s: cause=%T errno=%d", operation, err, uint64(errno))
		} else {
			log.Warnf("%s: cause=%T", operation, err)
		}
	}
	return safe
}

// Clean returns msg when it is safe to show a remote caller, else fallback.
func Clean(msg, fallback string) string {
	if msg == "" || len(errleak.Check(msg)) > 0 {
		return fallback
	}
	return msg
}
