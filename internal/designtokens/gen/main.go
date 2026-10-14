// Command gen regenerates the per-language design-token artifacts from
// contract/tokens.json. Run via `go generate ./internal/designtokens/...`
// (see the //go:generate directive in internal/designtokens/tokens.go) or
// directly, from the internal/designtokens directory:
//
//	go run ./gen -tokens ../../contract/tokens.json \
//	  -swift-menubar ../../menubar/Sources/CommandemMenuBar/DesignTokens.generated.swift \
//	  -swift-ios ../../ios/Sources/DesignTokens.generated.swift \
//	  -css ../../contract/gen/tokens.css \
//	  -kotlin ../../contract/gen/DesignTokens.kt \
//	  -csharp ../../contract/gen/DesignTokens.cs
//
// internal/designtokens.TestGeneratedArtifactsInSync fails the build when
// any checked-in output drifts from this generator's current output.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/designtokens"
)

func main() {
	tokens := flag.String("tokens", "../../contract/tokens.json", "path to the source contract/tokens.json")
	swiftMenubar := flag.String("swift-menubar", "../../menubar/Sources/CommandemMenuBar/DesignTokens.generated.swift", "output path for the menubar Swift artifact")
	swiftIOS := flag.String("swift-ios", "../../ios/Sources/DesignTokens.generated.swift", "output path for the iOS Swift artifact")
	css := flag.String("css", "../../contract/gen/tokens.css", "output path for the CSS artifact")
	kotlin := flag.String("kotlin", "../../contract/gen/DesignTokens.kt", "output path for the Kotlin artifact")
	csharp := flag.String("csharp", "../../contract/gen/DesignTokens.cs", "output path for the C# artifact")
	flag.Parse()

	ts, err := designtokens.Load(*tokens)
	if err != nil {
		fail(err)
	}

	writeOut(*swiftMenubar, ts.GenerateSwift())
	writeOut(*swiftIOS, ts.GenerateSwift())
	writeOut(*css, ts.GenerateCSS())
	writeOut(*kotlin, ts.GenerateKotlin())
	writeOut(*csharp, ts.GenerateCSharp())
}

func writeOut(path string, data []byte) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fail(fmt.Errorf("mkdir for %s: %w", path, err))
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		fail(fmt.Errorf("write %s: %w", path, err))
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "designtokens gen:", err)
	os.Exit(1)
}
