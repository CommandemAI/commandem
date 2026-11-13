package journal

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestHelperOwnDeadlineDoesNotDependOnParentCancellation(t *testing.T) {
	j := fixture(t)
	if err := os.MkdirAll(j.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := child(ctx, "hold", j, 1, "JOURNAL_TEST_SELF_LIMIT=40ms")
	pipe, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pipe.Close()
	err = cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 29 || ctx.Err() != nil {
		t.Errorf("helper must end itself before the parent's2s fence, err=%v exit=%v parent=%v", err, cmd.ProcessState, ctx.Err())
	}
}
