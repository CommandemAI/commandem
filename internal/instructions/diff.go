package instructions

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// redact masks credentials unconditionally (secrets.Redact, not Apply), so
// COMMANDEM_NO_REDACT cannot turn it off for stored or logged data.
func redact(s string) string {
	out, _ := secrets.Redact(s)
	// Private key blocks: Redact matches known token shapes; also mask any
	// PEM private-key line so a stored diff never carries key material.
	if strings.Contains(out, "PRIVATE KEY") {
		lines := strings.Split(out, "\n")
		for i, l := range lines {
			if strings.Contains(l, "PRIVATE KEY") {
				lines[i] = "[redacted:private-key]"
			}
		}
		out = strings.Join(lines, "\n")
	}
	return out
}

// Markers of the Commandem-managed block (kept equal to brief's by a test).
const (
	managedStart = "<!-- commandem:managed:start -->"
	managedEnd   = "<!-- commandem:managed:end -->"
)

func stripManaged(s string) (rest, block string, ok bool) {
	i := strings.Index(s, managedStart)
	j := strings.Index(s, managedEnd)
	if i < 0 || j < i {
		return s, "", false
	}
	return s[:i] + s[j+len(managedEnd):], s[i : j+len(managedEnd)], true
}

const (
	diffMaxLines = 40
	diffMaxBytes = 4 << 10
	lcsMaxSide   = 2000
)

// Diff is a stdlib line diff of two texts, already redacted.
type Diff struct {
	Added, Removed int
	Text           string // capped at 40 lines and 4 KiB
	ManagedSame    bool
}

// ComputeDiff diffs old against new. Both are redacted first. When the
// managed block is identical on both sides it is excluded and noted.
func ComputeDiff(oldText, newText string) Diff {
	oldText, newText = redact(oldText), redact(newText)
	var d Diff
	oRest, oBlock, oOK := stripManaged(oldText)
	nRest, nBlock, nOK := stripManaged(newText)
	if oOK && nOK && oBlock == nBlock {
		oldText, newText, d.ManagedSame = oRest, nRest, true
	}
	ops := diffLines(splitKeep(oldText), splitKeep(newText))
	var lines []string
	for _, op := range ops {
		switch op[0] {
		case '+':
			d.Added++
		case '-':
			d.Removed++
		}
		if op[0] != ' ' {
			lines = append(lines, op)
		}
	}
	var out []string
	if d.ManagedSame {
		out = append(out, "managed block unchanged")
	}
	size := 0
	for i, l := range lines {
		if len(out)-b2i(d.ManagedSame) >= diffMaxLines || size+len(l)+1 > diffMaxBytes {
			out = append(out, fmt.Sprintf("%d more lines", len(lines)-i))
			break
		}
		size += len(l) + 1
		out = append(out, l)
	}
	d.Text = strings.Join(out, "\n")
	return d
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func splitKeep(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// diffLines returns "+ x" / "- x" / "  x" ops via LCS, trimming the common
// prefix and suffix first. Beyond lcsMaxSide the middle is shown as a block
// replacement rather than allocating a quadratic table.
func diffLines(a, b []string) []string {
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	s := 0
	for s < len(a)-p && s < len(b)-p && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	am, bm := a[p:len(a)-s], b[p:len(b)-s]
	var ops []string
	for _, l := range a[:p] {
		ops = append(ops, "  "+l)
	}
	if len(am) > lcsMaxSide || len(bm) > lcsMaxSide {
		for _, l := range am {
			ops = append(ops, "- "+l)
		}
		for _, l := range bm {
			ops = append(ops, "+ "+l)
		}
	} else {
		ops = append(ops, lcs(am, bm)...)
	}
	for _, l := range a[len(a)-s:] {
		ops = append(ops, "  "+l)
	}
	return ops
}

func lcs(a, b []string) []string {
	n, m := len(a), len(b)
	t := make([][]int, n+1)
	for i := range t {
		t[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				t[i][j] = t[i+1][j+1] + 1
			} else if t[i+1][j] >= t[i][j+1] {
				t[i][j] = t[i+1][j]
			} else {
				t[i][j] = t[i][j+1]
			}
		}
	}
	var ops []string
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, "  "+a[i])
			i++
			j++
		case t[i+1][j] >= t[i][j+1]:
			ops = append(ops, "- "+a[i])
			i++
		default:
			ops = append(ops, "+ "+b[j])
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, "- "+a[i])
	}
	for ; j < m; j++ {
		ops = append(ops, "+ "+b[j])
	}
	return ops
}
