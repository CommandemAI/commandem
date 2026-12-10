package agents

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// TraceApprovalSocketDialFailure connects a failed hook dial to the proxy
// that created the socket without writing the socket path or hook payload.
func TraceApprovalSocketDialFailure(socket string, private bool, err error) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		traceApprovalSocket(socket, private, "dial_failed", "path_missing")
	case errors.Is(err, syscall.ECONNREFUSED):
		traceApprovalSocket(socket, private, "dial_failed", "connection_refused")
	}
}

func traceApprovalSocket(socket string, private bool, stage, state string) {
	if private || socket == "" {
		return
	}
	digest := sha256.Sum256([]byte(filepath.Clean(socket)))
	caller := "unknown"
	if _, file, line, ok := runtime.Caller(2); ok {
		caller = fmt.Sprintf("%s:%d", filepath.Base(file), line)
	}
	entry := fmt.Sprintf("%s APPROVAL-SOCKET socket=%x stage=%s state=%s pid=%d ppid=%d caller=%s",
		time.Now().UTC().Format(time.RFC3339Nano), digest[:12], stage, state, os.Getpid(), os.Getppid(), caller)
	_ = store.AppendLine(support.Path("approval_socket_events.log"), []byte(entry), 0600)
}
