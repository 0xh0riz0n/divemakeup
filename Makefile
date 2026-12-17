GO ?= $(shell if [ -x "$$HOME/.local/go1.27.5/bin/go" ]; then echo "$$HOME/.local/go1.27.5/bin/go"; else command -v go 2>/dev/null || echo go; fi)
VERSION ?= 0.2.0

.PHONY: gates test race vet build-all icons package-macos package-windows package-linux tidy fmt

tidy:
	GOTOOLCHAIN=local $(GO) mod tidy

fmt:
	$$(dirname $(GO))/gofmt -w .

gates:
	GO_BIN="$(GO)" ./scripts/check_gates.sh

test:
	GOTOOLCHAIN=local CGO_ENABLED=0 $(GO) test -v -count=1 ./...

race:
	GOTOOLCHAIN=local CGO_ENABLED=1 $(GO) test -race -count=1 ./...

vet:
	GOTOOLCHAIN=local $(GO) vet ./...

icons:
	GOTOOLCHAIN=local $(GO) run ./scripts/gen_icons.go

build-all:
	rm -rf bin/darwin-arm64 bin/darwin-amd64 bin/windows-amd64 bin/windows-arm64
	mkdir -p bin/darwin-arm64 bin/darwin-amd64 bin/windows-amd64 bin/windows-arm64
	GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build -o bin/darwin-arm64/ ./cmd/...
	GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build -o bin/darwin-amd64/ ./cmd/...
	GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -ldflags="-H=windowsgui" -o bin/windows-amd64/ ./cmd/dive ./cmd/dive-approval ./cmd/dive-launcher
	GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -o bin/windows-amd64/ ./cmd/dive-broker ./cmd/dive-supervisor ./cmd/dive-runtime ./cmd/dive-mcp
	GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=windows GOARCH=arm64 $(GO) build -ldflags="-H=windowsgui" -o bin/windows-arm64/ ./cmd/dive ./cmd/dive-approval ./cmd/dive-launcher
	GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=windows GOARCH=arm64 $(GO) build -o bin/windows-arm64/ ./cmd/dive-broker ./cmd/dive-supervisor ./cmd/dive-runtime ./cmd/dive-mcp

package-macos:
	GO_BIN="$(GO)" VERSION="$(VERSION)" ARCH=arm64 ./scripts/package_macos.sh
	GO_BIN="$(GO)" VERSION="$(VERSION)" ARCH=amd64 ./scripts/package_macos.sh

package-windows:
	GO_BIN="$(GO)" VERSION="$(VERSION)" ARCH=amd64 ./scripts/package_windows.sh
	GO_BIN="$(GO)" VERSION="$(VERSION)" ARCH=arm64 ./scripts/package_windows.sh

package-linux:
	GO_BIN="$(GO)" VERSION="$(VERSION)" ARCH=amd64 ./scripts/package_linux.sh
	GO_BIN="$(GO)" VERSION="$(VERSION)" ARCH=arm64 ./scripts/package_linux.sh
