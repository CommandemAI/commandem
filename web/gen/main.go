// Command gen bundles web/src into web/dist/app.js + web/dist/app.css using
// esbuild's Go API (github.com/evanw/esbuild/pkg/api) -- NOT the npm
// esbuild CLI, so this generator itself needs no Node at build time
// (docs/design-web-client.md section 1.3, mirroring the precedent
// internal/agentdef/gen/main.go already set for schema generation).
//
// It DOES need `web/node_modules/react` + `react-dom` on disk (installed
// via `npm install` in web/, a one-time dev step) because esbuild bundles
// their real source into app.js -- that's an npm-package dependency of the
// BUILD, not of `go install`, exactly like internal/agentdef/gen needs
// go.yaml.in/yaml/v3 without cmd/commandem ever importing it
// (TestGoInstallExcludesWebBuildTooling in cmd/commandem proves the
// exclusion empirically).
//
// Run via `go generate ./web/...` (see the //go:generate directive in
// web/assets.go) or directly: `go run ./web/gen` from the repo root.
// web.TestWebClientDistInSync fails the build when the checked-in
// web/dist/ drifts from this generator's output.
package main

import (
	"compress/gzip"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/evanw/esbuild/pkg/api"
)

func main() {
	outDir := flag.String("out", "", "output directory for the built bundle (default web/dist); "+
		"TestWebClientDistInSync uses this to rebuild into a scratch dir for a byte-compare against the committed copy")
	testsOut := flag.String("tests-out", "", "if set, transpile every src/**/*.test.ts file to this directory "+
		"(never committed) instead of building the app bundle, so `node --test` can run them (section 6.4)")
	flag.Parse()
	if *testsOut != "" {
		if err := runTests(*testsOut); err != nil {
			fmt.Fprintln(os.Stderr, "web client test build:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*outDir); err != nil {
		fmt.Fprintln(os.Stderr, "web client generator:", err)
		os.Exit(1)
	}
}

func run(outDir string) error {
	webDir, err := repoRelWebDir()
	if err != nil {
		return err
	}
	distDir := outDir
	if distDir == "" {
		distDir = filepath.Join(webDir, "dist")
	}
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		return err
	}

	jsResult := api.Build(api.BuildOptions{
		EntryPoints:   []string{filepath.Join(webDir, "src", "main.tsx")},
		Outfile:       filepath.Join(distDir, "app.js"),
		Bundle:        true,
		Write:         true,
		AbsWorkingDir: webDir,
		Platform:      api.PlatformBrowser,
		Format:        api.FormatIIFE,
		// Pinned target, never "latest" (a moving target across esbuild
		// versions, section 1.3's determinism knobs).
		Target:            api.ES2020,
		JSX:               api.JSXAutomatic,
		JSXImportSource:   "react",
		MinifyWhitespace:  true,
		MinifyIdentifiers: true,
		MinifySyntax:      true,
		// No sourcemap in P1: a linked .map is ~4.5x app.js's own size
		// (measured: 1.1MB for a 245KB bundle) and go:embed all:dist would
		// ship it inside the binary for every `go install`, which nothing
		// in this binary's hot path needs at runtime. Deferred, not
		// forgotten -- see the final report; re-enable with
		// api.SourceMapLinked + an assets.go exclusion (serve app.js/
		// app.css only, keep app.js.map out of the embed) if field
		// debugging of the web client ever needs it.
		Sourcemap: api.SourceMapNone,
		LogLevel:  api.LogLevelWarning,
	})
	if len(jsResult.Errors) > 0 {
		return buildError("app.js", jsResult.Errors)
	}

	cssResult := api.Build(api.BuildOptions{
		EntryPoints:       []string{filepath.Join(webDir, "src", "styles", "index.css")},
		Outfile:           filepath.Join(distDir, "app.css"),
		Bundle:            true,
		Write:             true,
		AbsWorkingDir:     webDir,
		MinifyWhitespace:  true,
		MinifyIdentifiers: true,
		MinifySyntax:      true,
		LogLevel:          api.LogLevelWarning,
	})
	if len(cssResult.Errors) > 0 {
		return buildError("app.css", cssResult.Errors)
	}

	for _, name := range []string{"app.js", "app.css"} {
		if err := gzipSibling(filepath.Join(distDir, name)); err != nil {
			return err
		}
	}
	return nil
}

// gzipSibling writes name+".gz" next to name, so web.go's handler can serve
// pre-compressed bytes directly to any gzip-capable client (effectively
// every browser) with zero per-request compression CPU -- the same
// discipline gzipAPIResponses already applies to /api/* JSON.
func gzipSibling(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, err := os.Create(path + ".gz")
	if err != nil {
		return err
	}
	defer out.Close()
	gz, err := gzip.NewWriterLevel(out, gzip.BestCompression)
	if err != nil {
		return err
	}
	if _, err := gz.Write(data); err != nil {
		return err
	}
	return gz.Close()
}

// runTests transpiles every src/**/*.test.ts file into outDir as a
// standalone ES module Node's built-in test runner can `node --test`
// directly. Each test file is its OWN esbuild entry point (not bundled
// into one file) so `node --test` can still report per-file results;
// relative imports (e.g. "../format/labels") ARE bundled in, since Node
// would otherwise need the original .ts sources on its module path. Node
// built-ins (node:test, node:assert/strict) are left external via
// Platform: PlatformNode -- esbuild never tries to bundle them, so they
// resolve to Node's real implementation at `node --test` time.
func runTests(outDir string) error {
	webDir, err := repoRelWebDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	testFiles, err := findTestFiles(filepath.Join(webDir, "src"))
	if err != nil {
		return err
	}
	if len(testFiles) == 0 {
		return fmt.Errorf("no *.test.ts files found under %s/src", webDir)
	}
	result := api.Build(api.BuildOptions{
		EntryPoints:   testFiles,
		Outdir:        outDir,
		Bundle:        true,
		Write:         true,
		AbsWorkingDir: webDir,
		Platform:      api.PlatformNode,
		Format:        api.FormatESModule,
		Target:        api.ESNext,
		// react-dom/server's CJS build (needed by Markdown.test.tsx's
		// renderToStaticMarkup, which asserts the XSS-safety property --
		// see its own doc comment) does a runtime `require("util")`
		// esbuild cannot statically resolve when BUNDLED into an ESM
		// output, throwing "Dynamic require of util is not supported" the
		// instant the test file is loaded. External here (test build
		// ONLY; the production build in `run` above still bundles react
		// for the browser, which has no node_modules to resolve from)
		// leaves the import as a real ESM import Node resolves from
		// web/node_modules at `node --test` time, same as any other real
		// npm dependency a Node test imports.
		External:        []string{"react", "react-dom", "react-dom/*"},
		JSX:             api.JSXAutomatic,
		JSXImportSource: "react",
		LogLevel:        api.LogLevelWarning,
	})
	if len(result.Errors) > 0 {
		return buildError("test build", result.Errors)
	}
	return nil
}

// testSuffixes covers plain TS test files AND .test.tsx -- added for the
// Markdown renderer's test (the first test file that needs JSX to build
// React elements directly, rather than asserting on string output).
var testSuffixes = []string{".test.ts", ".test.tsx"}

func findTestFiles(srcDir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(srcDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		for _, suffix := range testSuffixes {
			if len(path) > len(suffix) && path[len(path)-len(suffix):] == suffix {
				files = append(files, path)
				return nil
			}
		}
		return nil
	})
	return files, err
}

func buildError(file string, msgs []api.Message) error {
	err := fmt.Errorf("%s: %d error(s)", file, len(msgs))
	for _, m := range msgs {
		err = fmt.Errorf("%w\n  %s", err, m.Text)
	}
	return err
}

// repoRelWebDir resolves the web/ directory relative to this file's own
// location (not the process cwd), so `go run ./web/gen` works the same
// whether invoked from the repo root (go generate's convention) or
// directly from within web/.
func repoRelWebDir() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	// go run sets cwd to the caller's cwd, not the package dir; walk up
	// from cwd looking for a web/src/main.tsx the way go:generate's own
	// relative -out path precedent (schema.go) assumes repo-root-relative
	// invocation. Accept either "run from repo root" (web/gen -> web) or
	// "run from web/" (gen -> .) by checking both.
	candidates := []string{
		filepath.Join(wd, "web"),
		wd,
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, "src", "main.tsx")); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("could not locate web/src/main.tsx from cwd %s", wd)
}
