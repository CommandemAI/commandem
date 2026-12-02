// Package gen holds the generated protobuf and Connect code.
//
// The schema lives in contract/proto. Regenerate with:
//
//	go generate ./internal/gen
//
// The directive pins buf, protoc-gen-go and protoc-gen-connect-go by version
// through `go run <module>@<version>`, so nothing is installed globally and
// the generated files are reproducible. The output is committed; a normal
// build never runs the generator.
package gen

//go:generate sh -c "cd ../../contract/proto && go run github.com/bufbuild/buf/cmd/buf@v1.75.0 generate"
