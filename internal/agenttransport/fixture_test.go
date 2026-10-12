package agenttransport

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

type fixturePin struct{ name, binary, source, sourceSHA, binarySHA string }

var fixturePins []fixturePin

// Fixtures are two separate, standalone executables. Go is absolute, the build
// is serial/std-library-only with no downloads, and fixture children receive no
// inherited environment or executable fallback. Root schedules this TestMain
// with the same bounded compiler slot as package qualification.
func TestMain(m *testing.M) {
	code := func() int {
		buildDir, err := os.MkdirTemp("", "commandem-753-wire-binaries-")
		if err != nil {
			fmt.Fprintln(os.Stderr, "fixture private build directory failed")
			return 1
		}
		defer os.RemoveAll(buildDir)
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintln(os.Stderr, "fixture source directory failed")
			return 1
		}
		cacheDir, err := os.UserCacheDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, "fixture compiler cache directory failed")
			return 1
		}
		tool := filepath.Join(runtime.GOROOT(), "bin", "go")
		for _, name := range []string{"alpha", "beta"} {
			p := fixturePin{name: name, source: filepath.Join(cwd, "testdata", name, "main.go"), binary: filepath.Join(buildDir, name+"-v1")}
			p.sourceSHA, err = fileSHA(p.source)
			if err != nil {
				fmt.Fprintln(os.Stderr, "fixture source pin failed")
				return 1
			}
			cmd := exec.Command(tool, "build", "-p", "2", "-o", p.binary, p.source)
			cmd.Dir = buildDir
			cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + buildDir, "TMPDIR=" + buildDir, "GOROOT=" + runtime.GOROOT(), "GOCACHE=" + filepath.Join(cacheDir, "go-build"), "GOMAXPROCS=2", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOENV=off", "GOFLAGS="}
			if output, err := cmd.CombinedOutput(); err != nil {
				fmt.Fprintf(os.Stderr, "fixture %s compilation failed: %v\n%s", name, err, output)
				return 1
			}
			p.binarySHA, err = fileSHA(p.binary)
			if err != nil {
				fmt.Fprintln(os.Stderr, "fixture executable pin failed")
				return 1
			}
			fixturePins = append(fixturePins, p)
			fmt.Printf("transport_fixture_pin revision=%s-v1 source_sha256=%s executable_sha256=%s\n", name, p.sourceSHA, p.binarySHA)
		}
		return m.Run()
	}()
	os.Exit(code)
}

func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type fixtureRecord struct {
	Revision   string   `json:"revision"`
	Direction  string   `json:"direction"`
	Wire       []byte   `json:"wire"`
	Executable string   `json:"executable"`
	CWD        string   `json:"cwd"`
	Mode       string   `json:"mode"`
	EnvKeys    []string `json:"env_keys"`
	SearchPath string   `json:"search_path"`
}

type runningFixture struct {
	conn     *Conn
	log, cwd string
	pin      fixturePin
}

func startFixture(t *testing.T, p fixturePin, ctx context.Context, l Limits, mode string) runningFixture {
	t.Helper()
	dir := t.TempDir()
	if root := os.Getenv("COMMANDEM_TRANSPORT_EVIDENCE_DIR"); root != "" {
		if !filepath.IsAbs(root) {
			t.Fatal("evidence root must be absolute")
		}
		var err error
		dir, err = os.MkdirTemp(root, strings.ReplaceAll(t.Name(), "/", "-")+"-")
		if err != nil {
			t.Fatal(err)
		}
	}
	var err error
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "wire.jsonl")
	cmd := exec.Command(p.binary, log, mode)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir, "LANG=C.UTF-8"}
	c, err := Start(ctx, cmd, l)
	if err != nil {
		t.Fatal(err)
	}
	f := runningFixture{c, log, dir, p}
	t.Cleanup(func() {
		_ = c.Close()
		records := readFixtureRecords(t, log)
		if len(records) == 0 {
			t.Error("fixture never recorded startup")
			return
		}
		start := records[0]
		keys := append([]string(nil), start.EnvKeys...)
		sort.Strings(keys)
		if start.Direction != "start" || start.Revision != p.name+"-v1" || start.Executable != p.binary || start.CWD != dir || start.Mode != mode || start.SearchPath != "/usr/bin:/bin" || strings.Join(keys, ",") != "HOME,LANG,PATH,TMPDIR" {
			t.Error("fixture command/cwd/minimal-env delivery mismatch")
		}
		digest, err := fileSHA(log)
		if err != nil {
			t.Error(err)
			return
		}
		info, err := os.Stat(log)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Error("fixture log is not private 0600")
		}
		t.Logf("fixture=%s-v1 source_sha256=%s executable_sha256=%s transcript=%s transcript_sha256=%s records=%d", p.name, p.sourceSHA, p.binarySHA, log, digest, len(records))
		for _, r := range records {
			if len(r.Wire) <= 1024 {
				t.Logf("peer_%s wire=%q", r.Direction, r.Wire)
			} else {
				h := sha256.Sum256(r.Wire)
				t.Logf("peer_%s bytes=%d sha256=%x", r.Direction, len(r.Wire), h)
			}
		}
	})
	return f
}

func readFixtureRecords(t *testing.T, path string) []fixtureRecord {
	t.Helper()
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Error(err)
		return nil
	}
	defer f.Close()
	var records []fixtureRecord
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Error(err)
			break
		}
		var record fixtureRecord
		if json.Unmarshal(line, &record) != nil {
			t.Error("invalid fixture transcript record")
			break
		}
		records = append(records, record)
	}
	return records
}

func awaitFixture(t *testing.T, f runningFixture, predicate func([]fixtureRecord) bool) []fixtureRecord {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		records := readFixtureRecords(t, f.log)
		if predicate(records) {
			return records
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("fixture delivery evidence was not recorded")
	return nil
}

func hasFixtureMethod(records []fixtureRecord, direction, method string) bool {
	for _, record := range records {
		var fields struct {
			Method string `json:"method"`
		}
		if record.Direction == direction && json.Unmarshal(record.Wire, &fields) == nil && fields.Method == method {
			return true
		}
	}
	return false
}

func awaitDone(t *testing.T, c *Conn) {
	t.Helper()
	select {
	case <-c.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("transport workers/direct child did not close")
	}
	if c.cmd.ProcessState == nil {
		t.Fatal("direct child not reaped")
	}
	if _, err := c.stdin.Write([]byte("x")); err == nil {
		t.Fatal("stdin remained open")
	}
	if _, err := c.stdout.Read(make([]byte, 1)); err == nil {
		t.Fatal("stdout remained open")
	}
}
