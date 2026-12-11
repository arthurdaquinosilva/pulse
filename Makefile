BINARY  := pulse
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PREFIX  ?= /usr/local

.PHONY: all build run test race vet fmt check frames screenshots hero dist test-linux install uninstall clean

all: check build

build: ## Build bin/pulse
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/pulse

run: build ## Build and run
	./bin/$(BINARY)

test: ## Run unit tests
	go test ./...

race: ## Run tests with the race detector
	go test -race ./...

vet: ## Static analysis
	go vet ./...

fmt: ## Format sources
	gofmt -w .

check: vet test ## vet + tests (what CI runs)
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)

frames: ## Print UI frames rendered from the live system (no colours)
	PULSE_REAL=1 PULSE_DUMP=1 go test ./internal/ui -run TestRealFrames -count=1 -v

screenshots: ## Regenerate docs/*.svg from the built-in demo data
	PULSE_SCREENSHOTS=$(CURDIR)/docs go test ./internal/ui -run TestScreenshots -count=1 -v | grep wrote

hero: screenshots ## Render docs/hero.png for the README (needs Chrome)
	./scripts/hero.sh

dist: ## Release binaries: static Linux amd64/arm64 + native macOS
	mkdir -p dist
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-linux-amd64 ./cmd/pulse
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-linux-arm64 ./cmd/pulse
	@if [ "$$(go env GOOS)" = darwin ]; then \
		go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-darwin-$$(go env GOARCH) ./cmd/pulse; fi
	@ls -lh dist

test-linux: ## Run the full test suite + live frames on Linux, in Docker
	docker run --rm -v "$(CURDIR)":/src -v pulse-gomod:/go/pkg/mod -w /src -e GOFLAGS=-buildvcs=false \
		golang:1.26-bookworm sh -c 'go vet ./... && go test -race ./... && PULSE_REAL=1 go test ./internal/ui -run TestRealFrames -count=1'

install: build ## Install to $(PREFIX)/bin
	install -d $(PREFIX)/bin
	install -m 0755 bin/$(BINARY) $(PREFIX)/bin/$(BINARY)

uninstall:
	rm -f $(PREFIX)/bin/$(BINARY)

clean:
	rm -rf bin dist
