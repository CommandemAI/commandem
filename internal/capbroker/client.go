package capbroker

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"time"
)

// ErrNoBroker is returned by Call when the process is outside an unattended
// run (COMMANDEM_CAP_SOCK unset) or its run supervisor is gone. Every current
// autopilot run starts a zero-authority broker even without a --cap grant, so
// an in-run ungranted request reaches the pause-and-page path instead.
var ErrNoBroker = errors.New("capbroker: no broker for this process (run it under commandem autopilot)")

// Call dials the run's broker (from COMMANDEM_CAP_SOCK/TOKEN in the env),
// sends argv, and streams the response to out/errw, returning the exit code.
// A deny returns a non-nil error with the broker's reason. Used by `cap exec`.
func Call(argv []string, out, errw io.Writer) (int, error) {
	sock := os.Getenv("COMMANDEM_CAP_SOCK")
	token := os.Getenv("COMMANDEM_CAP_TOKEN")
	if sock == "" {
		return 1, ErrNoBroker
	}
	conn, err := net.DialTimeout("unix", sock, 5*time.Second)
	if err != nil {
		return 1, ErrNoBroker
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Minute))
	if err := json.NewEncoder(conn).Encode(request{Token: token, Argv: argv}); err != nil {
		return 1, err
	}
	dec := json.NewDecoder(bufio.NewReader(conn))
	for {
		var resp response
		if err := dec.Decode(&resp); err != nil {
			if err == io.EOF {
				return 1, errors.New("capbroker: connection closed before a terminal frame")
			}
			return 1, err
		}
		switch resp.Type {
		case "out":
			_, _ = io.WriteString(out, resp.Data)
		case "err":
			_, _ = io.WriteString(errw, resp.Data)
		case "deny":
			return 1, errors.New("denied: " + resp.Reason)
		case "done":
			return resp.Exit, nil
		}
	}
}
