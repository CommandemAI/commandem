//go:build !darwin

package provider

import (
	"context"
	"fmt"
)

func KeychainItemPresent(_ context.Context, _ string) bool { return false }

func readKeychainCredential(item string) (string, error) {
	return "", fmt.Errorf("Keychain credential %q is unsupported on this platform", item)
}
