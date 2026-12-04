// Package web embeds the built mobile-first web client (web/dist/) for
// `commandem web` to serve in place of the old webDashboardHTML string.
// The build itself is a dev-time step (`go generate ./web/...`, or `make
// web-client-build`); web/dist/ is COMMITTED, so `go install
// github.com/CommandemAI/commandem/cmd/commandem@latest` never runs it and
// never needs Node or the esbuild Go API -- it just embeds the already-
// built bytes (docs/design-web-client.md section 1.3).
package web

//go:generate go run ./gen

import "embed"

//go:embed all:dist
var FS embed.FS

// Icons holds the PWA and favicon PNGs (192, 512 and the 180px apple-touch
// icon), derived ONCE from the brand master ios/Sources/Assets.xcassets/
// AppIcon.appiconset/icon-1024.png with `sips -z`, and committed so the web
// app shows the Commandem robot. They live outside dist/ because `go generate`
// rebuilds dist/ from scratch.
//
//go:embed icons
var Icons embed.FS
