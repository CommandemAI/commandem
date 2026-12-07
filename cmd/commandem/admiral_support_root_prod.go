//go:build !commandem_testsupport

package main

// admiralLaneControlRootOverride is deliberately inert in every production
// build. The lane-control authority root comes from the account database, not
// from the environment: any process that controls its environment could
// otherwise forge the ledger and the Admiral binding.
func admiralLaneControlRootOverride() (string, bool) { return "", false }
