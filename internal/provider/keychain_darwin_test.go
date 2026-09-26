//go:build darwin

package provider

import "testing"

func TestBoundedSecretWriterCapsCredentialOutput(t *testing.T) {
	input := make([]byte, maxCredentialBytes+128)
	for i := range input {
		input[i] = 'x'
	}
	var out boundedSecretWriter
	if n, err := out.Write(input); err != nil || n != len(input) {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if !out.overflow || len(out.bytes) != maxCredentialBytes+1 {
		t.Fatalf("bounded writer overflow=%v bytes=%d", out.overflow, len(out.bytes))
	}
}
