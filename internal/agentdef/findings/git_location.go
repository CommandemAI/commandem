package findings

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"os/exec"
	"path"
	"strings"
	"time"
)

// classifyHEADLocation distinguishes an observed absence from unavailable
// evidence. It does not read the working tree, follow symlinks or parse Git's
// localized diagnostics. Output capture/process bounds remain separate work.
func classifyHEADLocation(ctx context.Context, dir, revision, file string) (string, error) {
	if file == "" || strings.ContainsRune(file, 0) || path.IsAbs(file) || path.Clean(file) != file || file == "." || file == ".." || strings.HasPrefix(file, "../") {
		return "is not a canonical repository-relative path at HEAD", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "--literal-pathspecs", "ls-tree", "-z", "--full-tree", revision, "--", file)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("observe committed finding location: %w", err)
	}
	return parseHEADLocation(out, file)
}

func parseHEADLocation(data []byte, file string) (string, error) {
	if len(data) == 0 {
		return "does not exist at HEAD", nil
	}
	invalid := func() (string, error) {
		return "", fmt.Errorf("observe committed finding location: invalid or incomplete Git tree entry")
	}
	// One complete exact record, not prefix/basename matching or a human listing.
	if data[len(data)-1] != 0 || bytes.Count(data, []byte{0}) != 1 {
		return invalid()
	}
	header, name, ok := bytes.Cut(data[:len(data)-1], []byte{'\t'})
	if !ok || string(name) != file {
		return invalid()
	}
	fields := strings.Split(string(header), " ")
	if len(fields) != 3 || (len(fields[2]) != 40 && len(fields[2]) != 64) {
		return invalid()
	}
	if _, err := hex.DecodeString(fields[2]); err != nil {
		return invalid()
	}
	switch fields[0] + " " + fields[1] {
	case "100644 blob", "100755 blob":
		return "", nil
	case "040000 tree", "120000 blob", "160000 commit":
		return "is not a regular file at HEAD", nil
	default:
		return invalid()
	}
}
