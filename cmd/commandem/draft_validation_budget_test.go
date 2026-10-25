package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDraftValidationRejectsOversizeInput(t *testing.T) {
	home, _ := s3PrefsPrivate(t)
	input := strings.Repeat("#", maxDraftValidationBytes+128)
	result := s3DraftStartupRun(t, home, input, []string{"prefs", "--validate-stdin", "--json"})
	var got struct {
		Validation struct {
			Code string `json:"code"`
		} `json:"validation"`
	}
	if !result.handled || result.code != 1 || result.stdinOffset != maxDraftValidationBytes+1 || json.Unmarshal([]byte(result.stdout), &got) != nil || got.Validation.Code != "draft_too_large" {
		t.Fatalf("oversize input was not bounded: status=%d consumed=%d", result.code, result.stdinOffset)
	}
}

func TestDraftValidationReadFailureIsCategorical(t *testing.T) {
	home, _ := s3PrefsPrivate(t)
	directory, err := os.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer directory.Close()
	code, out, errs := s3PrefsIO(t, "not used", func() int {
		prior := os.Stdin
		os.Stdin = directory
		defer func() { os.Stdin = prior }()
		_, code := tryDraftValidation([]string{"prefs", "--validate-stdin", "--json"})
		return code
	})
	var got struct {
		Validation struct {
			Code string `json:"code"`
		} `json:"validation"`
	}
	if code != 1 || json.Unmarshal([]byte(out), &got) != nil || got.Validation.Code != "read_failed" || strings.Contains(out+errs, filepath.Base(home)) {
		t.Fatal("input read failure leaked a path or lost its category")
	}
}
