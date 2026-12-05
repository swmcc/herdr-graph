VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

.DEFAULT_GOAL := build

.PHONY: tools build test check serve demo link unlink clean

# Pinned so `make check` runs the same versions everywhere.
STATICCHECK_VERSION := v0.8.2
GOVULNCHECK_VERSION := v1.9.0

# The tools `make check` needs, built with the toolchain go.mod pins.
tools:
	go install honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION)
	go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

# Build bin/herdr-graph, the binary herdr calls.
build:
	@mkdir -p bin
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/herdr-graph ./cmd/herdr-graph

test:
	go test -race ./...

# Everything that must pass before a push.
check: test
	go vet ./...
	@command -v staticcheck >/dev/null && staticcheck ./... || echo "staticcheck not installed, skipped"
	@command -v govulncheck >/dev/null && govulncheck ./... || echo "govulncheck not installed, skipped"

# Run the server in the foreground against your real herdr.
serve: build
	bin/herdr-graph serve

# Made-up agents, for trying it out or taking screenshots without herdr.
demo: build
	bin/herdr-graph demo

# Build and link into your local herdr. Linking doesn't run build steps, hence the build.
link: build
	herdr plugin link .

unlink:
	herdr plugin unlink swmcc.graph

clean:
	rm -rf bin
