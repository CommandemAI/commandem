package main

import (
	"errors"
	"net/http"
	"syscall"

	"github.com/CommandemAI/commandem/internal/log"
)

// webReadFailure keeps backend diagnostics local. Status and error retain
// their existing types while code uses the shared read-failure vocabulary.
func webReadFailure(w http.ResponseWriter, status int, operation string, cause error) {
	logWebReadFailure(operation, cause)
	code, message := webReadFailureCopy(status)
	webJSON(w, status, struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}{Error: message, Code: code})
}

func webReadFailureCopy(status int) (code, message string) {
	switch {
	case status == http.StatusUnauthorized:
		return "unauthorized", "This device is not signed in. Pair it again."
	case status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout:
		return "timeout", "Commandem took too long to answer."
	case status >= 500 && status < 600:
		return "server", "Commandem hit an error while answering."
	default:
		return "unknown", "Something went wrong."
	}
}

func logWebReadFailure(operation string, cause error) {
	if cause == nil {
		return
	}
	// Error text may contain credentials in formats the redactor does not
	// recognize. Keep the operation, concrete type and OS reason in the log.
	var errno syscall.Errno
	if errors.As(cause, &errno) {
		log.Warnf("web %s: cause=%T errno=%d", operation, cause, uint64(errno))
		return
	}
	log.Warnf("web %s: cause=%T", operation, cause)
}
