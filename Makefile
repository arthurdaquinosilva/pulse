BINARY  := pulse
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
PREFIX  ?= /usr/local

MANDIR  ?= $(PREFIX)/share/man/man1

FUZZTIME ?= 30s

# The oldest macOS the release binaries run on: what Go supports. Without it,
# cgo asks for the version of the Mac that builds them. The formula says the
# same (scripts/formula.sh).
MACOS_MIN := 13.0
# A flag and not MACOSX_DEPLOYMENT_TARGET: Go's build cache does not look at
# that, and would reuse C code compiled for a newer macOS.
MACOS_FLAG := -mmacosx-version-min=$(MACOS_MIN)

.PHONY: all build run test race vet fmt lint vuln check fuzz bench overhead probe-check frames screenshots hero dist tap test-linux install uninstall clean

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

lint: ## staticcheck (go install honnef.co/go/tools/cmd/staticcheck@latest)
	staticcheck ./...

vuln: ## Known vulnerabilities in reachable code (go install golang.org/x/vuln/cmd/govulncheck@latest)
	govulncheck ./...

check: vet test ## gofmt + vet + tests (what CI runs)
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)

fuzz: ## Run every fuzz target for FUZZTIME each (default 30s)
	@for pkg in ./internal/linux $$( [ "$$(go env GOOS)" = darwin ] && echo ./internal/darwin ); do \
		for t in $$(go test -list '^Fuzz' $$pkg | grep '^Fuzz'); do \
			echo "== $$pkg $$t"; go test $$pkg -run '^$$' -fuzz "^$$t\$$" -fuzztime $(FUZZTIME) || exit 1; \
		done; \
	done

bench: ## Sampler and UI benchmarks at 800 and 5000 processes
	go test ./internal/metrics ./internal/ui -run '^$$' -bench . -benchmem

overhead: ## pulse's own CPU cost of sampling the live system
	go test ./internal/platform -run '^$$' -bench LiveSample -benchtime 5s

probe-check: ## macOS: stress probe.c under ASan/UBSan, count Mach ports, then run leaks(1)
	@mkdir -p bin
	clang -g -O1 -Wall -Wextra -fsanitize=address,undefined -fno-omit-frame-pointer -fno-sanitize-recover=undefined \
		-o bin/probe-check internal/darwin/testdata/probe_check.c internal/darwin/probe.c \
		-framework IOKit -framework CoreFoundation -lIOReport
	./bin/probe-check 300
	clang -g -O1 -o bin/probe-leaks internal/darwin/testdata/probe_check.c internal/darwin/probe.c \
		-framework IOKit -framework CoreFoundation -lIOReport
	leaks --atExit -- ./bin/probe-leaks 100

frames: ## Print UI frames rendered from the live system (no colours)
	PULSE_REAL=1 PULSE_DUMP=1 go test ./internal/ui -run TestRealFrames -count=1 -v

screenshots: ## Regenerate docs/*.svg from the built-in demo data
	PULSE_SCREENSHOTS=$(CURDIR)/docs go test ./internal/ui -run TestScreenshots -count=1 -v | grep wrote

hero: screenshots ## Render docs/hero.png for the README (needs Chrome)
	./scripts/hero.sh

dist: ## Release binaries: static Linux, and on a Mac also macOS, each for amd64 and arm64
	rm -rf dist && mkdir -p dist
	@for arch in amd64 arm64; do \
		echo "dist/$(BINARY)-linux-$$arch"; \
		GOWORK=off GOOS=linux GOARCH=$$arch CGO_ENABLED=0 \
			go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-linux-$$arch ./cmd/pulse || exit 1; \
	done
	@if [ "$$(uname)" != Darwin ]; then echo "no macOS binaries: they need a Mac"; exit 0; fi; \
	for arch in amd64 arm64; do \
		echo "dist/$(BINARY)-darwin-$$arch"; \
		cc=$$arch; [ $$arch = amd64 ] && cc=x86_64; \
		GOWORK=off GOOS=darwin GOARCH=$$arch CGO_ENABLED=1 CC="clang -arch $$cc" \
			CGO_CFLAGS="-O2 -g $(MACOS_FLAG)" CGO_LDFLAGS="-O2 -g $(MACOS_FLAG)" \
			go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-darwin-$$arch ./cmd/pulse || exit 1; \
		otool -l dist/$(BINARY)-darwin-$$arch | grep -q "minos $(MACOS_MIN)$$" || \
			{ echo "dist/$(BINARY)-darwin-$$arch does not start on macOS $(MACOS_MIN)"; exit 1; }; \
	done
	cd dist && shasum -a 256 $(BINARY)-* > SHA256SUMS
	@ls -lh dist

tap: ## Point the Homebrew formula at this tag's release, and push it (needs gh)
	./scripts/tap.sh $(VERSION)

test-linux: ## Full suite + live frames on a Linux kernel, then cgroup limits in a capped container (Docker)
	go mod download
	docker run --rm -v "$(CURDIR)":/src -v "$$(go env GOMODCACHE)":/go/pkg/mod:ro -w /src \
		-e GOFLAGS=-buildvcs=false -e GOPROXY=off -e GOCACHE=/tmp/gocache -e GOWORK=off golang:1.26-bookworm \
		sh -c 'go vet ./... && go test -race ./... && PULSE_REAL=1 go test ./internal/ui -run TestRealFrames -count=1'
	docker run --rm --memory 512m --cpus 1.5 --cpuset-cpus 0 -e PULSE_EXPECT_LIMITS=mem=536870912,cpu=1.5,cpus=1 \
		-v "$(CURDIR)":/src -v "$$(go env GOMODCACHE)":/go/pkg/mod:ro -w /src \
		-e GOFLAGS=-buildvcs=false -e GOPROXY=off -e GOCACHE=/tmp/gocache -e GOWORK=off golang:1.26-bookworm \
		go test ./internal/linux -run TestLiveLimits -count=1 -v

install: build ## Install the binary and man page under $(PREFIX)
	install -d $(PREFIX)/bin $(MANDIR)
	install -m 0755 bin/$(BINARY) $(PREFIX)/bin/$(BINARY)
	install -m 0644 docs/pulse.1 $(MANDIR)/pulse.1

uninstall:
	rm -f $(PREFIX)/bin/$(BINARY) $(MANDIR)/pulse.1

clean:
	rm -rf bin dist
