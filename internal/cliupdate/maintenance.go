package cliupdate

import (
	"errors"
	"os/exec"
	"sync"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

var (
	ErrMaintenanceBusy        = errors.New("CLI maintenance lock is busy")
	ErrMaintenanceUnknown     = errors.New("CLI maintenance lock state is unknown")
	ErrMaintenanceUnsupported = errors.New("CLI maintenance locks are unsupported on this platform")
)

// MaintenanceLease fences cooperating Commandem launches and updates. Its root
// must be an existing physical, owner-only directory supplied by the caller.
// Files are permanent: Close unlocks/closes but never removes or replaces them.
// This advisory fence does not prevent external vendor launches or same-UID
// actors deliberately replacing the directory/lock files outside this API.
type MaintenanceLease struct {
	mu     sync.Mutex
	handle *maintenanceHandle
}

func maintenanceAgentValid(agent string) bool {
	target, ok := clitracking.Lookup(agent)
	return ok && target.ID == agent && target.Binary != ""
}

// AcquireLaunch obtains the selected agent's nonblocking shared lock. Keep the
// lease through the owned process lifetime, not merely through a liveness check.
func AcquireLaunch(root, agent string) (*MaintenanceLease, error) {
	if !maintenanceAgentValid(agent) {
		return nil, ErrMaintenanceUnknown
	}
	handle, err := acquireMaintenance(root, agent, false)
	if err != nil {
		return nil, err
	}
	return &MaintenanceLease{handle: handle}, nil
}

// AcquireUpdate serializes all updaters, then excludes launches of this agent.
// Both locks are nonblocking; contention never becomes an idle observation.
func AcquireUpdate(root, agent string) (*MaintenanceLease, error) {
	if !maintenanceAgentValid(agent) {
		return nil, ErrMaintenanceUnknown
	}
	handle, err := acquireMaintenance(root, agent, true)
	if err != nil {
		return nil, err
	}
	return &MaintenanceLease{handle: handle}, nil
}

func (lease *MaintenanceLease) Close() error {
	if lease == nil {
		return nil
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.handle == nil {
		return nil
	}
	err := lease.handle.close()
	lease.handle = nil
	return err
}

func (lease *MaintenanceLease) check() error {
	if lease == nil {
		return ErrMaintenanceUnknown
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if lease.handle == nil {
		return ErrMaintenanceUnknown
	}
	return lease.handle.check()
}

// Start holds a shared lease across the actual cmd.Start. On success the caller
// MUST Close the returned lease after cmd.Wait; it must not close it early.
// No background waiter or goroutine steals cmd.Wait from the caller.
func Start(root, agent string, cmd *exec.Cmd) (*MaintenanceLease, error) {
	if cmd == nil {
		return nil, ErrMaintenanceUnknown
	}
	lease, err := AcquireLaunch(root, agent)
	if err != nil {
		return nil, err
	}
	if err = lease.check(); err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return nil, maintenanceCommandResult(err, lease.Close())
	}
	return lease, nil
}

func Run(root, agent string, cmd *exec.Cmd) error {
	lease, err := Start(root, agent, cmd)
	if err != nil {
		return err
	}
	return maintenanceCommandResult(cmd.Wait(), lease.Close())
}

// Output and CombinedOutput preserve exec.Cmd's usual pipe/error behavior while
// retaining the shared lease for its complete synchronous execution.
func Output(root, agent string, cmd *exec.Cmd) ([]byte, error) {
	return maintenanceOutput(root, agent, cmd, false)
}

func CombinedOutput(root, agent string, cmd *exec.Cmd) ([]byte, error) {
	return maintenanceOutput(root, agent, cmd, true)
}

func maintenanceOutput(root, agent string, cmd *exec.Cmd, combined bool) ([]byte, error) {
	if cmd == nil {
		return nil, ErrMaintenanceUnknown
	}
	lease, err := AcquireLaunch(root, agent)
	if err != nil {
		return nil, err
	}
	if err := lease.check(); err != nil {
		return nil, maintenanceCommandResult(err, lease.Close())
	}
	var output []byte
	if combined {
		output, err = cmd.CombinedOutput()
	} else {
		output, err = cmd.Output()
	}
	return output, maintenanceCommandResult(err, lease.Close())
}

func maintenanceCommandResult(commandErr, closeErr error) error {
	if closeErr == nil {
		return commandErr
	}
	if commandErr == nil {
		return closeErr
	}
	return errors.Join(commandErr, closeErr)
}
