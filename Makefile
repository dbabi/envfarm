GO ?= go
# bash, so recipes can use pipefail. GNU make 3.81 (macOS) ignores .SHELLFLAGS, so piped recipes set it themselves.
SHELL := /bin/bash

.PHONY: build test lint vm-test
build:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build -o bin/envfarm-linux-arm64 ./cmd/envfarm

test:
	$(GO) vet ./...
	GOOS=linux GOARCH=arm64 $(GO) vet ./...
	$(GO) test -race -count=1 ./...

# The same checks as the CI lint job, for this platform and for linux/arm64.
lint:
	set -o pipefail; test -z "$$(gofmt -l . | tee /dev/stderr)"
	$(GO) vet ./...
	GOOS=linux GOARCH=arm64 $(GO) vet ./...
	GOBIN=$$PWD/bin $(GO) install honnef.co/go/tools/cmd/staticcheck@v0.8.2
	bin/staticcheck ./...
	GOOS=linux GOARCH=arm64 bin/staticcheck ./...
	shellcheck hack/*.sh
	hack/docs-links.sh
	$(GO) run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...

# The real-runtime tests, as root inside the VM (hack/vm.sh up, then hack/build-snapshot.sh in the VM).
vm-test:
	GOOS=linux GOARCH=arm64 $(GO) test -c -o bin/runtime.test ./internal/runtime
	set -o pipefail; limactl shell envfarm -- sudo sh -c 'cd internal/runtime && ENVFARM_SNAPSHOT=/var/lib/envfarm/snapshots/fixtest/rootfs ../../bin/runtime.test -test.count=1 -test.v' | grep -E '^(=== RUN|--- |PASS|FAIL|ok)|_test.go'
