//go:build !unix

package account

// Account mode requires the Unix server storage implementation.
func readWriteDir(string) bool { return false }
