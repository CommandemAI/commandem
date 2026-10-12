//go:build !darwin && !linux

package platformimport

import "context"

func setupArchiveRootOnPlatform(context.Context, string, archiveSetupHooks) (ArchiveSetupReceipt, error) {
	return ArchiveSetupReceipt{Outcome: "not_created"}, storageError("platform")
}
