package landing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// GateOptions carries service-resolved paths. Only Filter is taken from
// a request. The service owns Workspace and resolves Go and caches from its
// own configuration before accepting work.
type GateOptions struct {
	Workspace, Go, Cache, ModuleCache string
	Packages                          []string
	Filter                            string
}

var gatePackage = regexp.MustCompile(`^\./[A-Za-z0-9_./-]+$`)

// RunGate runs only fixed Go commands inside an isolated filesystem profile.
// It does not stage, merge, push, or record outcomes on the service's behalf.
func RunGate(ctx context.Context, opts GateOptions, log io.Writer) error {
	if !sandbox.Available() {
		return errors.New("landing gate requires macOS Seatbelt")
	}
	if !filepath.IsAbs(opts.Go) || len(opts.Packages) == 0 {
		return errors.New("landing gate requires an absolute Go path and scoped packages")
	}
	for _, pkg := range opts.Packages {
		rel := strings.TrimPrefix(pkg, "./")
		if !gatePackage.MatchString(pkg) || !filepath.IsLocal(rel) || filepath.Clean(rel) != rel {
			return fmt.Errorf("invalid landing gate package %q", pkg)
		}
	}
	if len(opts.Filter) > 1024 {
		return errors.New("landing gate filter is too large")
	}
	if _, err := regexp.Compile(opts.Filter); err != nil {
		return fmt.Errorf("invalid landing gate filter: %w", err)
	}

	scratch, err := os.MkdirTemp("", "commandem-landing-gate-")
	if err != nil {
		return fmt.Errorf("create landing gate scratch: %w", err)
	}
	defer os.RemoveAll(scratch)
	scratchPath, err := filepath.EvalSymlinks(scratch)
	if err != nil {
		return fmt.Errorf("resolve landing gate scratch: %w", err)
	}
	home := filepath.Join(scratchPath, "home")
	temp := filepath.Join(scratchPath, "tmp")
	for _, path := range []string{home, temp} {
		if err := os.Mkdir(path, 0700); err != nil {
			return fmt.Errorf("create private gate directory: %w", err)
		}
	}
	roots := []string{opts.Workspace, opts.Cache, opts.ModuleCache, home, temp}
	env := []string{
		"PATH=" + strings.Join([]string{filepath.Dir(opts.Go), "/usr/bin", "/bin", "/usr/sbin", "/sbin"}, string(os.PathListSeparator)),
		"HOME=" + home, "TMPDIR=" + temp,
		"GOCACHE=" + opts.Cache, "GOMODCACHE=" + opts.ModuleCache,
		"GOENV=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOPROXY=off", "GOSUMDB=off",
		"GOFLAGS=-p=2 -mod=readonly",
	}
	run := func(args ...string) error {
		name, argv, err := sandbox.WrapWithApprovedRoots(opts.Go, args, nil, roots, nil, true)
		if err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, name, argv...)
		cmd.Dir = opts.Workspace
		cmd.Env = env
		cmd.Stdout, cmd.Stderr = log, log
		cmd.WaitDelay = 5 * time.Second
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("landing gate go %s: %w", args[0], err)
		}
		return nil
	}
	if err := run("build", "./..."); err != nil {
		return err
	}
	args := []string{"test", "-count=1", "-timeout", "30m"}
	if opts.Filter != "" {
		args = append(args, "-run", opts.Filter)
	}
	return run(append(args, opts.Packages...)...)
}
