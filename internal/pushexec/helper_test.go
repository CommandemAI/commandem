package pushexec

import (
	"context"
	"testing"
)

// runExecute runs a request as the owner's own unconfined process would.
func runExecute(t *testing.T, home, dir string, req Request) Receipt {
	t.Helper()
	return Execute(context.Background(), home, dir, req, "test", ExecOpts{NoSandbox: true})
}
