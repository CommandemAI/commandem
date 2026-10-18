//go:build !darwin && !linux

package agentaccount

func inspectionOpenFlags() (int, bool) { return 0, false }
