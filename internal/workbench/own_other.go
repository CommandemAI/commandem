//go:build !darwin && !linux

package workbench

func RecordOwnWorkbench(supportDir, home, baseDir, benchDir string) error { return nil }

func OwnWorkbenchWriteOK(supportDir, home, projectRoot, target string) bool { return false }

func BackfillOwnWorkbenches(supportDir, home, baseDir string, benches []State) int { return 0 }
