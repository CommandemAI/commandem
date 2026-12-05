package main

// cliUpdateProcessResult separates a fixed user-facing failure from the
// original process group's observed closure. PGID zero with verified closure
// means no process was started. It never certifies escaped descendants.
type cliUpdateProcessResult struct {
	Reason          string
	Diagnostic      string
	PGID            int
	ClosureVerified bool
}
