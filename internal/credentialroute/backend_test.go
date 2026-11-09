package credentialroute

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReferenceCommandsHaveNoShellAndNoInteractiveUnlock(t *testing.T) {
	cases := []struct {
		ref, bin string
		args     []string
	}{
		{"keychain:fixture", "/usr/bin/security", []string{"find-generic-password", "-s", "com.commandem.provider", "-a", "fixture", "-w"}},
		{"bitwarden:11111111-1111-1111-1111-111111111111", "bw", []string{"get", "password", "11111111-1111-1111-1111-111111111111", "--nointeraction"}},
		{"op://vault/item/password", "op", []string{"read", "--no-newline", "op://vault/item/password"}},
	}
	for _, c := range cases {
		b, a, e := ReferenceCommand(c.ref)
		if e != nil || b != c.bin || !reflect.DeepEqual(a, c.args) {
			t.Fatal("wrong reference command")
		}
	}
}
func TestPrivateReaderBoundsOutputAndDiscardsDiagnostics(t *testing.T) {
	r := t.TempDir()
	binary := filepath.Join(r, "reader")
	run := func(body string) (string, error) {
		if err := os.WriteFile(binary, []byte("#!/bin/sh\n"+body), 0700); err != nil {
			t.Fatal(err)
		}
		return readWith(context.Background(), "keychain:fixture", func(string) (string, error) { return binary, nil })
	}
	value, e := run("printf 'fixture-value\\n'; printf 'fixture-private-diagnostic' >&2\n")
	if e != nil || value != "fixture-value" {
		t.Fatal("healthy reader failed")
	}
	value, e = run("printf 'fixture-private-value'; printf 'fixture-private-diagnostic' >&2; exit 7\n")
	if e == nil || value != "" || strings.Contains(e.Error(), "fixture-private") {
		t.Fatal("reader error/value escaped")
	}
	value, e = run("exit 0\n")
	var empty *ReaderError
	if e == nil || value != "" || !errors.As(e, &empty) || empty.Code != "empty_response" {
		t.Fatal("empty read became available")
	}
	value, e = run("/usr/bin/head -c 70000 /dev/zero\n")
	if e == nil || value != "" {
		t.Fatal("oversize read admitted")
	}
	_, e = readWith(context.Background(), "op://vault/item/password", func(string) (string, error) { return "", errors.New("fixture-private") })
	if e == nil || strings.Contains(e.Error(), "fixture-private") {
		t.Fatal("lookup diagnostic escaped")
	}
}
func TestTrustedConsumerErrorAndRevocationDuringReadStayPrivate(t *testing.T) {
	work := t.TempDir()
	s := Store{Root: filepath.Join(t.TempDir(), "state"), Read: func(context.Context, string) (string, error) { return "fixture-private", nil }}
	if e := s.Add("fixture", "keychain:fixture"); e != nil {
		t.Fatal(e)
	}
	if e := s.Grant("fixture", "P", work, true); e != nil {
		t.Fatal(e)
	}
	a, e := s.WithCredential(context.Background(), "fixture", "P", work, func(v string) error {
		if v != "fixture-private" {
			t.Fatal("wrong consumer input")
		}
		return errors.New(v)
	})
	if e == nil || strings.Contains(e.Error(), "fixture-private") || a.Status != "consumer_failed" {
		t.Fatal("consumer error escaped or became success")
	}
	s.Read = func(context.Context, string) (string, error) {
		if e := s.Grant("fixture", "P", work, false); e != nil {
			t.Fatal(e)
		}
		return "fixture-private", nil
	}
	called := false
	a, e = s.WithCredential(context.Background(), "fixture", "P", work, func(string) error { called = true; return nil })
	if e == nil || called || a.Status != "denied" {
		t.Fatal("revocation during reader did not block consumer")
	}
}

func TestReaderRemovesOnlyItsProtocolNewline(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "reader")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf 'fixture-value\\r\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	value, err := readWith(context.Background(), "keychain:fixture", func(string) (string, error) { return binary, nil })
	if err != nil || value != "fixture-value\r" {
		t.Fatal("credential content was changed beyond the reader's one output newline")
	}
	value, err = readWith(context.Background(), "op://vault/item/password", func(string) (string, error) { return binary, nil })
	if err != nil || value != "fixture-value\r\n" {
		t.Fatal("no-newline reader content was trimmed")
	}
}
