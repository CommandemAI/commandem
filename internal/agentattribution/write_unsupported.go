//go:build !darwin && !linux

package agentattribution

import "context"

type platformLocation struct{}

func openPlatformLocation(string) (*platformLocation, error) {
	return nil, SafeError{ApplyNotSupported}
}
func (*platformLocation) close() error { return nil }
func (*platformLocation) read(context.Context, string, int64) (fileImage, error) {
	return fileImage{}, SafeError{ApplyNotSupported}
}
func (*platformLocation) commit(context.Context, *FileStore, *fileLocation, EditPlan, fileImage) (ApplyOutcome, error) {
	return ApplyOutcome{State: Refused, ChangedKeys: []string{}, Reason: ApplyNotSupported}, SafeError{ApplyNotSupported}
}
