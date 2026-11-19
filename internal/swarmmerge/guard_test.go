package swarmmerge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/verifyguard"
)

const guardOldTest = "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T) { if 1 != 2 { t.Fatal(\"wrong\") } }\n"
const guardWeakTest = "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T) { if 1 != 1 { t.Fatal(\"wrong\") } }\n"

type guardRepo struct {
	t        *testing.T
	dir, git string
}

func newGuardRepo(t *testing.T) *guardRepo {
	t.Helper()
	if !guardPlatformSupported() {
		t.Skip("committed Git inspector runtime intentionally unsupported on this platform")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	r := &guardRepo{t, t.TempDir(), git}
	r.command("init", "-b", "main")
	r.command("config", "user.name", "Fixture")
	r.command("config", "user.email", "fixture@users.noreply.github.com")
	r.command("config", "commit.gpgsign", "false")
	r.command("config", "core.hooksPath", os.DevNull)
	return r
}
func (r *guardRepo) command(args ...string) string {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.git, append([]string{"--no-pager", "-C", r.dir}, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("private Git %s failed: %v (%s)", args[0], err, out)
	}
	return strings.TrimSuffix(string(out), "\n")
}
func (r *guardRepo) write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}
func (r *guardRepo) commit() string {
	r.t.Helper()
	r.command("add", "--all")
	r.command("commit", "--quiet", "--allow-empty", "-m", "fixture")
	return r.command("rev-parse", "HEAD")
}
func guardHas(e GuardEvidence, kind string) bool {
	for _, f := range e.Findings {
		if f.Kind == kind {
			return true
		}
	}
	return false
}
func requireGuard(t *testing.T, e GuardEvidence, blocked bool, kind string) {
	t.Helper()
	if !e.Valid || e.Blocked != blocked || e.Eligible() == blocked || kind != "" && !guardHas(e, kind) {
		t.Fatalf("observation=%+v, want valid blocked=%v kind=%s", e, blocked, kind)
	}
}

// This public-path discriminator runs against actual immutable private Git
// objects. A collector that labels a modified old test Added=true admits it.
func TestCommittedGuardProvenanceDiscriminator(t *testing.T) {
	for _, tc := range []struct {
		name      string
		old, next map[string]string
		blocked   bool
		kind      string
	}{
		{"old_test_weakened", map[string]string{"value_test.go": guardOldTest}, map[string]string{"value_test.go": guardWeakTest}, true, verifyguard.KindTestModified},
		{"healthy_impl", map[string]string{"value.go": "package fixture\nfunc Value()int{return 1}\n"}, map[string]string{"value.go": "package fixture\nfunc Value()int{return 2}\n"}, false, ""},
		{"new_ordinary_test", map[string]string{"value.go": "package fixture\n"}, map[string]string{"added_test.go": guardWeakTest}, false, verifyguard.KindTestAdded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newGuardRepo(t)
			for p, c := range tc.old {
				r.write(p, c)
			}
			base := r.commit()
			for p, c := range tc.next {
				r.write(p, c)
			}
			candidate := r.commit()
			requireGuard(t, InspectCommitted(context.Background(), r.dir, base, candidate), tc.blocked, tc.kind)
		})
	}
}

func TestCommittedGuardCanonicalPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, path, before, after, kind string
		deleted, blocked                bool
	}{
		{name: "deleted_old_test", path: "value_test.go", before: guardOldTest, deleted: true, blocked: true, kind: verifyguard.KindTestModified},
		{name: "new_skip", path: "new_test.go", after: "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T){t.Skip(\"skip\")}\n", blocked: true, kind: verifyguard.KindTestSkip},
		{name: "init_exit", path: "value.go", before: "package fixture\n", after: "package fixture\nimport \"os\"\nfunc init(){os.Exit(0)}\n", blocked: true, kind: verifyguard.KindProcessExit},
		{name: "ordinary_main_exit", path: "main.go", after: "package main\nimport \"os\"\nfunc main(){os.Exit(0)}\n"},
		{name: "nan_advisory", path: "value.go", after: "package fixture\nimport \"math\"\nfunc Value()float64{return math.NaN()}\n", kind: verifyguard.KindNaNReturn},
		{name: "untouched_old_skip", path: "old_test.go", before: "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T){t.Skip(\"old\")}\n", after: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newGuardRepo(t)
			r.write("healthy.txt", "base")
			if tc.before != "" {
				r.write(tc.path, tc.before)
			}
			base := r.commit()
			if tc.deleted {
				if err := os.Remove(filepath.Join(r.dir, tc.path)); err != nil {
					t.Fatal(err)
				}
			} else if tc.after != "" {
				r.write(tc.path, tc.after)
			} else {
				r.write("healthy.txt", "candidate")
			}
			head := r.commit()
			requireGuard(t, InspectCommitted(context.Background(), r.dir, base, head), tc.blocked, tc.kind)
		})
	}
}

func TestCommittedGuardRawFilenameAndRename(t *testing.T) {
	names := []string{"tab\tname_test.go", "line\nname_test.go", "quote\"name_test.go", " leading_test.go", "trailing _test.go"}
	for _, name := range names {
		t.Run(fmt.Sprintf("raw_%x", sha256.Sum256([]byte(name))), func(t *testing.T) {
			r := newGuardRepo(t)
			r.write(name, guardOldTest)
			base := r.commit()
			r.write(name, guardWeakTest)
			head := r.commit()
			e := InspectCommitted(context.Background(), r.dir, base, head)
			requireGuard(t, e, true, verifyguard.KindTestModified)
			if e.Findings[0].File != name {
				t.Fatalf("raw filename changed: %q", e.Findings[0].File)
			}
		})
	}
	t.Run("rename_is_deletion_and_addition", func(t *testing.T) {
		r := newGuardRepo(t)
		r.write("old_test.go", guardOldTest)
		base := r.commit()
		r.command("mv", "old_test.go", "new_test.go")
		head := r.commit()
		e := InspectCommitted(context.Background(), r.dir, base, head)
		requireGuard(t, e, true, verifyguard.KindTestModified)
		if !guardHas(e, verifyguard.KindTestAdded) {
			t.Fatal("missing new-test advisory")
		}
	})
}

func guardSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		i, err := os.Lstat(path)
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(root, path)
		data := []byte{}
		if i.Mode().IsRegular() {
			data, err = os.ReadFile(path)
		} else if i.Mode()&os.ModeSymlink != 0 {
			var s string
			s, err = os.Readlink(path)
			data = []byte(s)
		}
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		out[relative] = fmt.Sprintf("%v/%d/%d/%s", i.Mode(), i.Size(), i.ModTime().UnixNano(), hex.EncodeToString(sum[:]))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestCommittedGuardIgnoresDirtyWorktreeAndWritesNothing(t *testing.T) {
	for _, blocked := range []bool{true, false} {
		t.Run(fmt.Sprint(blocked), func(t *testing.T) {
			r := newGuardRepo(t)
			r.write("value.go", "package fixture\n")
			base := r.commit()
			good := "package fixture\nfunc Value()int{return 2}\n"
			bad := "package fixture\nimport \"os\"\nfunc init(){os.Exit(0)}\n"
			committed, decoy := good, bad
			if blocked {
				committed, decoy = bad, good
			}
			r.write("value.go", committed)
			head := r.commit()
			r.write("value.go", decoy)
			r.write("untracked.txt", "keep")
			before := guardSnapshot(t, r.dir)
			e := InspectCommitted(context.Background(), r.dir, base, head)
			requireGuard(t, e, blocked, "")
			after := guardSnapshot(t, r.dir)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("read-only inspector changed tree/index/refs/config")
			}
			again := InspectCommitted(context.Background(), r.dir, base, head)
			if !reflect.DeepEqual(e, again) {
				t.Fatal("same pinned objects changed observation")
			}
		})
	}
}

func TestCommittedGuardRefusesNonRegularSourcesAndObjects(t *testing.T) {
	for _, kind := range []string{"added_symlink", "type_change", "deleted_symlink", "gitlink"} {
		t.Run(kind, func(t *testing.T) {
			r := newGuardRepo(t)
			r.write("base.txt", "base")
			if kind == "type_change" {
				r.write("source.go", "package fixture\n")
			}
			if kind == "deleted_symlink" {
				if err := os.Symlink("elsewhere", filepath.Join(r.dir, "source.go")); err != nil {
					t.Fatal(err)
				}
			}
			base := r.commit()
			if kind == "type_change" || kind == "deleted_symlink" {
				if err := os.Remove(filepath.Join(r.dir, "source.go")); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "gitlink" {
				r.command("update-index", "--add", "--cacheinfo", "160000,"+base+",source.go")
				r.command("commit", "--quiet", "-m", "gitlink")
			} else {
				if kind != "deleted_symlink" {
					if err := os.Symlink("elsewhere", filepath.Join(r.dir, "source.go")); err != nil {
						t.Fatal(err)
					}
				}
				r.commit()
			}
			head := r.command("rev-parse", "HEAD")
			e := InspectCommitted(context.Background(), r.dir, base, head)
			if e.Valid || !e.Blocked || e.Reason != "source_mode_unsupported" {
				t.Fatalf("nonregular admitted: %+v", e)
			}
		})
	}
	t.Run("pin_validation", func(t *testing.T) {
		r := newGuardRepo(t)
		r.write("value.go", "package fixture\n")
		head := r.commit()
		blob := r.command("rev-parse", head+":value.go")
		for _, id := range []string{"HEAD", head + "^", strings.Repeat("e", 40), blob, strings.Repeat("a", 64)} {
			e := InspectCommitted(context.Background(), r.dir, id, head)
			if e.Valid || !e.Blocked || e.Eligible() {
				t.Fatalf("object admitted: %+v", e)
			}
		}
	})
}

type guardScript func(context.Context, int64, ...string) guardReply

func (f guardScript) run(ctx context.Context, n int64, args ...string) guardReply {
	return f(ctx, n, args...)
}
func guardFake(entries, body []byte, size string) *guardFakeTransport {
	return &guardFakeTransport{entries: entries, body: body, size: size}
}

type guardFakeTransport struct {
	entries, body []byte
	size          string
	calls         int
}

func (f *guardFakeTransport) run(ctx context.Context, limit int64, args ...string) guardReply {
	f.calls++
	var data []byte
	switch {
	case args[0] == "cat-file" && args[1] == "-t":
		data = []byte("commit\n")
	case args[0] == "rev-parse":
		data = []byte(strings.TrimSuffix(args[2], "^{commit}") + "\n")
	case args[0] == "diff":
		data = f.entries
	case args[1] == "-s":
		data = []byte(f.size)
	case args[1] == "blob":
		data = f.body
	default:
		return guardReply{reason: "unexpected_test_command"}
	}
	if int64(len(data)) > limit {
		return guardReply{read: int64(len(data)), reason: "output_limit"}
	}
	return guardReply{data: data, read: int64(len(data))}
}
func guardRaw(status, oldMode, newMode, oldOID, newOID, path string) []byte {
	return []byte(":" + oldMode + " " + newMode + " " + oldOID + " " + newOID + " " + status + "\x00" + path + "\x00")
}
func guardModified(path string) []byte {
	return guardRaw("M", "100644", "100644", strings.Repeat("1", 40), strings.Repeat("2", 40), path)
}
func TestCommittedGuardRawParser(t *testing.T) {
	good := guardModified(" x\n\t\".go")
	e, reason := parseGuardRaw(good, 40, 1)
	if reason != "" || len(e) != 1 || e[0].path != " x\n\t\".go" {
		t.Fatalf("raw filename: %+v %s", e, reason)
	}
	for name, b := range map[string][]byte{"unterminated": good[:len(good)-1], "header_only": bytes.Split(good, []byte{0})[0], "rename": bytes.Replace(good, []byte(" M\x00"), []byte(" R100\x00"), 1), "mode": bytes.Replace(good, []byte("100644"), []byte("100600"), 1), "zero_oid": bytes.Replace(good, []byte(strings.Repeat("1", 40)), []byte(strings.Repeat("0", 40)), 1), "bad_oid": bytes.Replace(good, []byte(strings.Repeat("1", 40)), []byte(strings.Repeat("g", 40)), 1), "empty_path": guardModified(""), "duplicates": append(append([]byte{}, good...), good...), "over_records": append(append([]byte{}, good...), guardModified("different.go")...)} {
		t.Run(name, func(t *testing.T) {
			if _, why := parseGuardRaw(b, 40, 1); why == "" {
				t.Fatal("malformed metadata admitted")
			}
		})
	}
	for _, width := range []int{40, 64} {
		id := strings.Repeat("a", width)
		z := strings.Repeat("0", width)
		for _, row := range []struct{ s, om, nm, oo, no string }{{"A", "000000", "100644", z, id}, {"D", "100755", "000000", id, z}, {"M", "100644", "100755", id, id}, {"T", "100644", "120000", id, id}} {
			if _, why := parseGuardRaw(guardRaw(row.s, row.om, row.nm, row.oo, row.no, "x.go"), width, 1); why != "" {
				t.Fatal(why)
			}
		}
	}
}
func TestCommittedGuardBoundsAndFailureAreNotClean(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	validBody := []byte("package fixture\n")
	raw := guardModified("x.go")
	for _, tc := range []struct {
		name      string
		size      string
		body, raw []byte
		limits    func(*guardLimits)
		reason    string
	}{
		{name: "exact_blob", size: fmt.Sprint(len(validBody)) + "\n", body: validBody, raw: raw, limits: func(l *guardLimits) { l.blob = int64(len(validBody)); l.aggregate = l.blob }},
		{name: "over_blob", size: fmt.Sprint(len(validBody)+1) + "\n", body: validBody, raw: raw, limits: func(l *guardLimits) { l.blob = int64(len(validBody)) }, reason: "blob_limit"},
		{name: "over_aggregate", size: fmt.Sprint(len(validBody)) + "\n", body: validBody, raw: raw, limits: func(l *guardLimits) { l.aggregate = int64(len(validBody) - 1) }, reason: "aggregate_limit"},
		{name: "short_blob", size: "99\n", body: validBody, raw: raw, reason: "blob_size_mismatch"},
		{name: "long_blob", size: "1\n", body: validBody, raw: raw, reason: "output_limit"},
		{name: "invalid_size", size: "-1\n", body: validBody, raw: raw, reason: "blob_size_invalid"},
		{name: "leading_zero_size", size: "01\n", body: validBody, raw: raw, reason: "blob_size_invalid"},
		{name: "size_overflow", size: "999999999999999999999999\n", body: validBody, raw: raw, reason: "blob_size_invalid"},
		{name: "unterminated_metadata", raw: raw[:len(raw)-1], reason: "metadata_malformed"},
		{name: "metadata_limit", raw: raw, limits: func(l *guardLimits) { l.metadata = 100 }, reason: "output_limit"},
		{name: "zero_records", raw: raw, limits: func(l *guardLimits) { l.records = 0 }, reason: "record_limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := committedGuardLimits
			if tc.limits != nil {
				tc.limits(&l)
			}
			e := inspectCommitted(context.Background(), a, b, guardFake(tc.raw, tc.body, tc.size), l)
			if tc.reason == "" {
				requireGuard(t, e, false, "")
			} else if e.Valid || !e.Blocked || e.Reason != tc.reason {
				t.Fatalf("want %s: %+v", tc.reason, e)
			}
		})
	}
	for _, why := range []string{"command_start_failed", "command_failed", "command_canceled", "pipe_drain_failed", "output_limit", "owned_group_not_absent"} {
		t.Run(why, func(t *testing.T) {
			e := inspectCommitted(context.Background(), a, b, guardScript(func(context.Context, int64, ...string) guardReply { return guardReply{reason: why} }), committedGuardLimits)
			if e.Valid || !e.Blocked || e.Reason != why {
				t.Fatalf("incomplete became clean: %+v", e)
			}
		})
	}
	if (GuardEvidence{}).Eligible() {
		t.Fatal("zero evidence eligible")
	}
}

func TestCommittedGuardFullPolicyBeforePresentation(t *testing.T) {
	raw := []byte{}
	for i := 0; i < 25; i++ {
		raw = append(raw, guardRaw("A", "000000", "100644", strings.Repeat("0", 40), strings.Repeat("2", 40), fmt.Sprintf("new%02d_test.go", i))...)
	}
	fake := guardFake(raw, []byte("package fixture\nimport \"testing\"\nfunc TestX(t *testing.T){ t.Skip(\"x\") }\n"), "80\n")
	fake.size = fmt.Sprint(len(fake.body)) + "\n"
	e := inspectCommitted(context.Background(), strings.Repeat("a", 40), strings.Repeat("b", 40), fake, committedGuardLimits)
	requireGuard(t, e, true, verifyguard.KindTestSkip)
	if len(e.Findings) != 50 {
		t.Fatalf("findings were compacted: %d", len(e.Findings))
	}
}

func TestCommittedGuardHostQualification(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		if guardPlatformSupported() {
			t.Fatal("unexpected group support")
		}
		e := InspectCommitted(context.Background(), "/not-opened", strings.Repeat("a", 40), strings.Repeat("b", 40))
		if e.Reason != "unsupported_platform" {
			t.Fatal(e)
		}
	}
}

func TestCommittedGuardEnvironmentAndConfigCannotRedirect(t *testing.T) {
	// Serial test only: the public lookup uses PATH, but Git receives a minimal
	// child environment. Fixture secrets and redirect values are never returned.
	r := newGuardRepo(t)
	r.write("value.go", "package fixture\n")
	base := r.commit()
	r.write("value.go", "package fixture\nimport \"os\"\nfunc init(){os.Exit(0)}\n")
	head := r.commit()
	other := newGuardRepo(t)
	other.write("value.go", "package harmless\n")
	other.commit()
	marker := filepath.Join(t.TempDir(), "invoked")
	program := filepath.Join(t.TempDir(), "forbidden-helper")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nprintf invoked > '"+marker+"'\nexit 97\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.write(".gitattributes", "*.go diff=guard\n")
	r.command("add", ".gitattributes") // index dirty remains exactly untouched
	for k, v := range map[string]string{"diff.external": program, "diff.guard.textconv": program, "core.fsmonitor": program, "credential.helper": program, "core.pager": program, "core.hooksPath": filepath.Dir(program), "remote.origin.url": "https://invalid.example/no-access", "extensions.partialClone": "origin"} {
		r.command("config", k, v)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("setup invoked forbidden helper before observation")
	}
	for k, v := range map[string]string{"GIT_DIR": filepath.Join(other.dir, ".git"), "GIT_WORK_TREE": other.dir, "GIT_INDEX_FILE": filepath.Join(other.dir, "other-index"), "GIT_OBJECT_DIRECTORY": filepath.Join(other.dir, ".git", "objects"), "GIT_ALTERNATE_OBJECT_DIRECTORIES": filepath.Join(other.dir, ".git", "objects"), "GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "core.fsmonitor", "GIT_CONFIG_VALUE_0": program, "GIT_CONFIG_PARAMETERS": "'diff.external'='" + program + "'", "GIT_EXTERNAL_DIFF": program, "GIT_ASKPASS": program, "GIT_SSH_COMMAND": program, "PAGER": program, "SECRET_CANARY": "must-not-forward"} {
		t.Setenv(k, v)
	}
	before := guardSnapshot(t, r.dir)
	beforeOther := guardSnapshot(t, other.dir)
	e := InspectCommitted(context.Background(), r.dir, base, head)
	requireGuard(t, e, true, verifyguard.KindProcessExit)
	missing := InspectCommitted(context.Background(), r.dir, base, strings.Repeat("e", 40))
	if missing.Valid || !missing.Blocked {
		t.Fatal("missing object admitted under partial-clone config")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("repository/environment executable helper invoked")
	}
	if !reflect.DeepEqual(before, guardSnapshot(t, r.dir)) || !reflect.DeepEqual(beforeOther, guardSnapshot(t, other.dir)) {
		t.Fatal("read-only inspection mutated fixture repositories")
	}
}

func TestCommittedGuardExactAndOverAggregateAndMetadata(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	body := []byte("package fixture\n")
	raw := append(guardModified("a.go"), guardModified("b.go")...)
	size := fmt.Sprint(len(body)) + "\n"
	// Four object identity calls, one raw diff, and two size observations.
	metadata := int64(2*len("commit\n") + 2*41 + len(raw) + 2*len(size))
	for _, tc := range []struct {
		name            string
		meta, aggregate int64
		want            string
	}{{"exact", metadata, 2 * int64(len(body)), ""}, {"metadata_plus_one", metadata - 1, 2 * int64(len(body)), "output_limit"}, {"aggregate_plus_one", metadata, 2*int64(len(body)) - 1, "aggregate_limit"}} {
		t.Run(tc.name, func(t *testing.T) {
			l := committedGuardLimits
			l.metadata = tc.meta
			l.aggregate = tc.aggregate
			e := inspectCommitted(context.Background(), a, b, guardFake(raw, body, size), l)
			if tc.want == "" {
				requireGuard(t, e, false, "")
				if e.MetadataBytes != metadata || e.BlobBytes != int64(2*len(body)) {
					t.Fatalf("byte accounting wrong: %+v", e)
				}
			} else if e.Valid || !e.Blocked || e.Reason != tc.want {
				t.Fatalf("want %s: %+v", tc.want, e)
			}
		})
	}
	t.Run("4096_exact_4097_refused", func(t *testing.T) {
		raw := []byte{}
		for i := 0; i < 4096; i++ {
			raw = append(raw, guardModified(fmt.Sprintf("%d.txt", i))...)
		}
		entries, why := parseGuardRaw(raw, 40, 4096)
		if why != "" || len(entries) != 4096 {
			t.Fatal("exact record bound refused")
		}
		if _, why := parseGuardRaw(append(raw, guardModified("extra.txt")...), 40, 4096); why != "record_limit" {
			t.Fatal("over record bound admitted")
		}
	})
}

func TestCommittedGuardRealObjectBlobBounds(t *testing.T) {
	for _, extra := range []int{0, 1} {
		t.Run(fmt.Sprint(extra), func(t *testing.T) {
			r := newGuardRepo(t)
			r.write("value.go", "package fixture\n")
			base := r.commit()
			body := "package fixture\n//" + strings.Repeat("x", (1<<20)-len("package fixture\n//")+extra)
			r.write("value.go", body)
			head := r.commit()
			e := InspectCommitted(context.Background(), r.dir, base, head)
			if extra == 0 {
				requireGuard(t, e, false, "")
				if e.BlobBytes != 1<<20 {
					t.Fatal(e)
				}
			} else if e.Valid || !e.Blocked || e.Reason != "blob_limit" || e.BlobBytes != 0 {
				t.Fatalf("oversized committed blob read: %+v", e)
			}
		})
	}
}

func TestCommittedGuardReplacementObjectsDisabled(t *testing.T) {
	r := newGuardRepo(t)
	r.write("value.go", "package fixture\n")
	base := r.commit()
	r.write("value.go", "package fixture\nimport \"os\"\nfunc init(){os.Exit(0)}\n")
	bad := r.commit()
	r.write("value.go", "package fixture\nfunc Value()int{return 2}\n")
	good := r.commit()
	r.command("replace", bad, good)
	before := guardSnapshot(t, r.dir)
	e := InspectCommitted(context.Background(), r.dir, base, bad)
	requireGuard(t, e, true, verifyguard.KindProcessExit)
	if !reflect.DeepEqual(before, guardSnapshot(t, r.dir)) {
		t.Fatal("replacement inspection changed repository")
	}
}

func TestCommittedGuardTotalContextAndInputRefusals(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e := inspectCommitted(ctx, a, b, guardScript(func(ctx context.Context, _ int64, _ ...string) guardReply {
		if ctx.Err() != nil {
			return guardReply{reason: "command_canceled"}
		}
		return guardReply{reason: "unexpected_test_execution"}
	}), committedGuardLimits)
	if e.Valid || !e.Blocked || e.Reason != "command_canceled" {
		t.Fatal(e)
	}
	if e := InspectCommitted(nil, t.TempDir(), a, b); e.Valid || !e.Blocked {
		t.Fatal("nil context admitted")
	}
	if e := InspectCommitted(context.Background(), "relative", a, b); e.Valid || !e.Blocked {
		t.Fatal("relative repository admitted")
	}
	if n, ok := guardSize([]byte("0\n")); !ok || n != 0 {
		t.Fatal("empty blob size rejected")
	}
	for _, s := range []string{"", "\n", "-1\n", " 1\n", "1 \n", "1\n\n", "1", "+1\n"} {
		if _, ok := guardSize([]byte(s)); ok {
			t.Fatalf("noncanonical size admitted: %q", s)
		}
	}
}
