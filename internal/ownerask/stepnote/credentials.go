package stepnote

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// A password explicitly identified by the author also needs protection when
// its value is too short to match the shared credential assignment heuristic.
var passwordAssignment = regexp.MustCompile(`(?im)^[ \t]*(?:[-*][ \t]+)?(?:password|passwd|pwd|passphrase)[ \t]*[:=][ \t]*(?:"[^"\r\n]+"|'[^'\r\n]+'|[^\s"']+)[ \t]*\r?$`)

func checkCredentials(note StepNote) error {
	for i, field := range note.Fields {
		if secrets.LooksLikeCredential(field.Label) || secrets.LooksLikeCredential(field.Value) ||
			(strings.TrimSpace(field.Value) != "" && passwordLabel(field.Label)) {
			return credentialRefusal(fmt.Sprintf("field %d", i+1))
		}
	}
	if containsCredential(note.WhatHappensNext) {
		return credentialRefusal("what_happens_next")
	}
	if containsCredential(note.Text) {
		return credentialRefusal("note prose")
	}
	return nil
}

func passwordLabel(label string) bool {
	words := strings.FieldsFunc(strings.ToLower(label), func(r rune) bool { return !unicode.IsLetter(r) })
	if len(words) == 0 {
		return false
	}
	switch words[len(words)-1] {
	case "password", "passwd", "pwd", "passphrase":
		return true
	default:
		return false
	}
}

func containsCredential(text string) bool {
	return secrets.LooksLikeCredential(text) || passwordAssignment.MatchString(text)
}

func credentialRefusal(location string) error {
	return fmt.Errorf("owner-step %s appears to contain a credential. Store it in a password manager or a 0600 file, then reference the entry or file path", location)
}
