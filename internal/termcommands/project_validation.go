package termcommands

import (
	"fmt"
	"regexp"
	"strings"
)

var projectCredentialRules = []struct {
	reason string
	match  *regexp.Regexp
}{
	{"URL password", regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s/@:]+:[^\s/@]+@`)},
	{"curl credentials", regexp.MustCompile(`(?i)\bcurl\b[^;|\n]*[[:space:]'"](?:-u[[:space:]'"]*|--user[=[:space:]'"]+)\S+:[^[:space:]'"]+`)},
	{"mysql password", regexp.MustCompile(`(?i)\bmysql\b[^;|\n]*[[:space:]'"](?:-p[^[:space:]'"]+|--password=['"]?[^[:space:]'"]+)`)},
	{"authorization header", regexp.MustCompile(`(?i)\bauthorization[[:space:]]*:`)},
}

var encodedToken = regexp.MustCompile(`[A-Za-z0-9+/_-]{32,}={0,2}`)
var awsSecretShape = regexp.MustCompile(`^[A-Za-z0-9+/]{40}$`)
var hexToken = regexp.MustCompile(`(?i)^[a-f0-9]+$`)

// ValidateForProject applies stricter checks to commands placed in a shared,
// commit-ready manifest. Refusals name the pattern without echoing the value.
func ValidateForProject(name, command string) error {
	if err := Validate(name, command); err != nil {
		return err
	}
	for _, value := range []string{name, command} {
		for _, rule := range projectCredentialRules {
			if rule.match.MatchString(value) {
				return fmt.Errorf("project command refused: %s", rule.reason)
			}
		}
		for _, token := range encodedToken.FindAllString(value, -1) {
			if hexToken.MatchString(token) {
				continue
			}
			if awsSecretShape.MatchString(token) && distinctTokenBytes(token) >= 18 {
				return fmt.Errorf("project command refused: possible AWS secret")
			}
			if distinctTokenBytes(token) >= 16 && strings.ContainsAny(token, "0123456789=+/_-") {
				return fmt.Errorf("project command refused: possible encoded credential")
			}
		}
	}
	return nil
}

func distinctTokenBytes(token string) int {
	var seen [128]bool
	distinct := 0
	for i := range len(token) {
		if !seen[token[i]] {
			seen[token[i]] = true
			distinct++
		}
	}
	return distinct
}
