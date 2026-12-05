package main

// testBackupKeyStore is the test seam for the backup key store. The shipped
// binary returns nil, so the key always lives in the login Keychain and no
// environment variable can redirect it. The e2e suite builds a separate CLI
// with a build overlay that replaces this file (the same pattern as the org
// test CA in org_roots.go); unit tests pass a store explicitly instead.
func testBackupKeyStore() backupKeyStore {
	return nil
}
