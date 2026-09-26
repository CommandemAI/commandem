//go:build !darwin

package provider

import "fmt"

func readKeychainCredential(item string) (string, error) {
	return "", fmt.Errorf("Keychain credential %q is unsupported on this platform", item)
}
