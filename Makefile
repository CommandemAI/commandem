# Stamped build: `make install` injects `git describe` so the binary
# self-reports an honest version without a hand-maintained constant.
# Plain `go install ./cmd/polaris` still works — it falls back to Go
# build-info (module version when installed by tag, else dev+commit).
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -ldflags "-X main.version=$(VERSION)"

.PHONY: build install test vet
build:
	go build $(LDFLAGS) -o ./polaris ./cmd/polaris
install:
	go install $(LDFLAGS) ./cmd/polaris
test:
	go test ./...
vet:
	go vet ./...
