//go:build darwin || linux

package e2e

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/platformimport"
)

type archiveReadCLIResponse struct {
	Format        string                         `json:"format"`
	SchemaVersion int                            `json:"schema_version"`
	Mode          string                         `json:"mode"`
	Item          platformimport.ArchiveItemRead `json:"item"`
}

func archiveReadCLIArgs(root, operation, index string) []string {
	return []string{"import", "--read-archive", root, "--operation-id", operation, "--item-index", index, "--json"}
}

func archiveReadCLIRefusal(c *portablePreviewCLI, status int, args ...string) {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	out, diagnostics, code := portableApplyRun(c, []byte("private-unread-stdin-canary"), nil, args...)
	// Effects before output parsing: this is the real-main omission oracle.
	c.assertUnchanged(before)
	c.assertPrivateOutput(out + diagnostics)
	if code != status || out != "" || !strings.HasPrefix(diagnostics, "commandem: archive_read ") || strings.Count(diagnostics, "\n") != 1 {
		c.t.Fatalf("archive read refusal lost fixed empty-output contract: exit=%d stdout_empty=%v", code, out == "")
	}
	category := strings.TrimSuffix(strings.TrimPrefix(diagnostics, "commandem: archive_read "), "\n")
	if category == "" {
		c.t.Fatal("missing categorical read refusal")
	}
	for _, char := range category {
		if !(char >= 'a' && char <= 'z') && !(char >= '0' && char <= '9') && char != '_' {
			c.t.Fatal("raw diagnostics instead of category")
		}
	}
}

func archiveReadCLIRecord(c *portablePreviewCLI, env []string, receipt platformimport.ArchiveApplyReceipt, plan platformimport.Plan, index int, args ...string) {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	out, diagnostics, code := portableApplyRun(c, []byte("private-unread-stdin-canary"), env, args...)
	c.assertUnchanged(before)
	if code != 0 || diagnostics != "" {
		c.t.Fatal("genuine selected external read failed")
	}
	decoder := json.NewDecoder(strings.NewReader(out))
	decoder.DisallowUnknownFields()
	var response archiveReadCLIResponse
	if decoder.Decode(&response) != nil {
		c.t.Fatal("read response is not strict typed JSON")
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		c.t.Fatal("trailing/partial archive output")
	}
	var expected platformimport.ExternalArchiveRecord
	if json.Unmarshal(plan.Entries()[index].Bytes, &expected) != nil {
		c.t.Fatal("genuine writer payload cannot calibrate exact read")
	}
	if response.Format != "commandem.external-archive-read" || response.SchemaVersion != 1 || response.Mode != "read_only" || response.Item.OperationID != receipt.OperationID || response.Item.Index != index || response.Item.OwnershipOperationID != receipt.OperationID || !reflect.DeepEqual(response.Item.Record, expected) {
		c.t.Fatal("archive read invented labels/content/representation or returned another item")
	}
}

func TestImportArchiveReadExactRecords(t *testing.T) {
	t.Parallel()
	c := newPortablePreviewCLI(t, "canonical")
	c.calibrateDetectors()
	_, plan, receipt := archiveInspectCLIApply(c)
	// Remove original selected files only in this synthetic fixture; archive read
	// must retain inert source declarations without rereading those paths.
	for _, source := range c.sources {
		if err := os.Rename(filepath.Join(c.source, source.Path), filepath.Join(c.source, source.Path)+".retained-fixture-original"); err != nil {
			t.Fatal(err)
		}
	}
	for index := range receipt.Items {
		archiveReadCLIRecord(c, nil, receipt, plan, index, archiveReadCLIArgs(c.store, receipt.OperationID, strconv.Itoa(index))...)
	}
	for _, mode := range []string{"standard", "strict", "incognito"} {
		archiveReadCLIRecord(c, []string{"COMMANDEM_PRIVACY_MODE=" + mode}, receipt, plan, 0, archiveReadCLIArgs(c.store, receipt.OperationID, "0")...)
	}
	t.Log("delivery: exact genuine conversation/rule payload, origin/parser/fidelity, no source reread/startup/provider effects; output is explicitly private content")
}

func TestImportArchiveReadStartupBoundaryControls(t *testing.T) {
	t.Parallel()
	for _, startup := range []string{"canonical", "legacy"} {
		t.Run(startup, func(t *testing.T) {
			c := newPortablePreviewCLI(t, startup)
			c.calibrateDetectors()
			_, plan, receipt := archiveInspectCLIApply(c)
			// Deliberately no operation flag: inspector's operation-only boundary
			// would mask a removed reader main route. No fallback boundary remains.
			archiveReadCLIRefusal(c, 2, "import", "--read-archive=", "--item-index=0", "--json")
			archiveReadCLIRefusal(c, 2, "--item-index", "--", "--read-archive=", "--json", "import")
			archiveReadCLIRecord(c, nil, receipt, plan, 0, archiveReadCLIArgs(c.store, receipt.OperationID, "0")...)
		})
	}
}

func TestImportArchiveReadRefusals(t *testing.T) {
	t.Parallel()
	c := newPortablePreviewCLI(t, "canonical")
	review, plan, receipt := archiveInspectCLIApply(c)
	for _, index := range []string{"", "-1", "+0", "00", " 0", "256", "0.0", "import"} {
		archiveReadCLIRefusal(c, 2, archiveReadCLIArgs(c.store, receipt.OperationID, index)...)
	}
	archiveReadCLIRefusal(c, 1, archiveReadCLIArgs(c.store, receipt.OperationID, "2")...)
	archiveReadCLIRefusal(c, 1, archiveReadCLIArgs(c.store, review.ReviewDigest, "0")...)
	archiveReadCLIRefusal(c, 2, append(archiveReadCLIArgs(c.store, receipt.OperationID, "0"), "--privacy=standard")...)
	archiveReadCLIRefusal(c, 2, append(archiveReadCLIArgs(c.store, receipt.OperationID, "0"), "--apply")...)
	name := filepath.Join(c.store, plan.Entries()[0].Destination)
	if err := os.WriteFile(name, append(append([]byte{}, plan.Entries()[0].Bytes...), ' '), 0o600); err != nil {
		t.Fatal(err)
	}
	archiveReadCLIRefusal(c, 1, archiveReadCLIArgs(c.store, receipt.OperationID, "0")...)
	if err := os.Rename(name, name+".retained-fixture-original"); err != nil {
		t.Fatal(err)
	}
	archiveReadCLIRefusal(c, 1, archiveReadCLIArgs(c.store, receipt.OperationID, "0")...)
	t.Log("delivery: actual review token differs from operation; invalid/mixed/stale/absent reads emit no content, retain originals and perform no startup writes")
}
