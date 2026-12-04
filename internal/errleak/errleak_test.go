package errleak

import "testing"

// The checker must be able to fail: each forbidden shape is caught, and the
// safe messages the product uses are not.
func TestCheckCatchesEachLeakShapeAndPassesSafeCopy(t *testing.T) {
	t.Setenv("HOME", "/Users/someone")
	bad := []string{
		`{"error":"open /Users/someone/.config/x.json: no such file or directory"}`,
		`{"error":"read /var/folders/ab/cd: permission denied"}`,
		"goroutine 12 [running]:\nmain.go:44",
		`{"error":"invalid character '}' looking for beginning of value"}`,
		`{"error":"unexpected end of JSON input"}`,
		`{"error":"exit status 1"}`,
		`Authorization: Bearer abcdefgh12345678`,
		`{"error":"dial tcp 127.0.0.1:1: connect: connection refused"}`,
		`C:\Users\x\file.txt`,
		`{"error":"fixture-secret-value leaked"}`,
	}
	for _, body := range bad {
		if len(Check(body, "fixture-secret-value")) == 0 {
			t.Errorf("not caught: %s", body)
		}
	}
	good := []string{
		`{"error":"Commandem hit an error while answering.","code":"server"}`,
		`{"error":"unknown action"}`,
		`request body exceeds the 2097152-byte limit`,
		`{"error":"This device is not signed in. Pair it again.","code":"unauthorized"}`,
	}
	for _, body := range good {
		if f := Check(body); len(f) != 0 {
			t.Errorf("false positive on %q: %v", body, f)
		}
	}
}
