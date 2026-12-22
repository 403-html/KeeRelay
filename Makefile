# Checks are deterministic. CI runs `make check`.

GOLANGCI_VERSION := v2.16.0
BIN := $(CURDIR)/bin
GOLANGCI := $(BIN)/golangci-lint
GREMLINS_VERSION := v0.9.2
GREMLINS := $(BIN)/gremlins
MUTATION_THRESHOLD := 100

.PHONY: check vet tidy lint conventions test test-vendor mutation commits branch hooks build cross dist

check: vet tidy lint conventions test test-vendor cross

build:
	go build ./...

# Archive of the client programs for one platform, for example:
# make dist DIST_OS=windows DIST_ARCH=amd64. The tray on macOS needs cgo.
DIST_OS ?= $(shell go env GOOS)
DIST_ARCH ?= $(shell go env GOARCH)
DIST_CGO ?= $(if $(filter darwin,$(DIST_OS)),1,0)
VERSION ?= $(shell git describe --tags --always --dirty)
# RELEASE is the version that the program shows, for example v1.2.3.
RELEASE ?=
DIST_NAME := keerelay-$(VERSION)-$(DIST_OS)-$(DIST_ARCH)
DIST_DIR := $(CURDIR)/dist/$(DIST_NAME)
# keerelay-ui has the GTK windows, so it is only for Linux.
DIST_PROGRAMS := ./cmd/keerelay $(if $(filter linux,$(DIST_OS)),./cmd/keerelay-ui)
dist:
	rm -rf $(DIST_DIR) && mkdir -p $(DIST_DIR)
	CGO_ENABLED=$(DIST_CGO) GOOS=$(DIST_OS) GOARCH=$(DIST_ARCH) go build -trimpath \
		-ldflags="-s -w -X main.releaseVersion=$(RELEASE)" -o $(DIST_DIR)/ $(DIST_PROGRAMS)
	cp LICENSE README.md $(DIST_DIR)/
	cd dist && if [ "$(DIST_OS)" = windows ]; then \
		zip -qr $(DIST_NAME).zip $(DIST_NAME); \
	else \
		tar -czf $(DIST_NAME).tar.gz $(DIST_NAME); \
	fi

# Check that all code and tests compile for each client platform.
CLIENT_PLATFORMS := linux windows darwin
cross:
	@for platform in $(CLIENT_PLATFORMS); do \
		echo "cross: $$platform"; \
		CGO_ENABLED=0 GOOS=$$platform go vet ./... || exit 1; \
	done

vet:
	go vet ./...

tidy:
	go mod tidy -diff

$(GOLANGCI):
	GOBIN=$(BIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION)

# golangci-lint also checks gofmt.
lint: $(GOLANGCI)
	$(GOLANGCI) run ./...

conventions:
	go run ./tools/conventions code .

test:
	go test -race -count=1 ./...

# The patched gokeepasslib copy has its own module and tests.
test-vendor:
	cd third_party/gokeepasslib && go test -race -count=1 ./...

$(GREMLINS):
	GOBIN=$(BIN) go install github.com/go-gremlins/gremlins/cmd/gremlins@$(GREMLINS_VERSION)

# Packages with the merge rules, the sync rules and the sync use cases.
MUTATION_PKGS := ./core/merge ./core/vault ./core/retention ./core/replica \
	./core/status ./core/setup ./app/relay ./app/client ./app/daemon
# A mutant can make a loop endless and fill the memory. On Linux, the run
# stops at this limit. Normal runs need less than 2G.
MUTATION_MEMORY := 8G
MUTATION_GUARD = $(shell systemd-run --user --scope --quiet true >/dev/null 2>&1 && \
	echo systemd-run --user --scope --quiet -p MemoryMax=$(MUTATION_MEMORY) -p MemorySwapMax=0)

# Mutation tests. They are slow, so check does not run them.
mutation: $(GREMLINS)
	@guard="$(MUTATION_GUARD)"; \
	if [ -z "$$guard" ]; then echo "mutation: warning: no memory limit, systemd-run is missing"; fi; \
	for pkg in $(MUTATION_PKGS); do \
		echo "mutation: $$pkg"; \
		$$guard $(GREMLINS) unleash --cross-package --coverpkg $$pkg --workers 3 \
			--timeout-min 120s --threshold-efficacy $(MUTATION_THRESHOLD) \
			--threshold-mcover $(MUTATION_THRESHOLD) --fail-on timed-out $$pkg \
			|| exit 1; \
	done

# Use the git hooks in .githooks. Run this once after you clone.
hooks:
	git config core.hooksPath .githooks

# Check the name of the current branch.
branch:
	go run ./tools/conventions branch "$$(git rev-parse --abbrev-ref HEAD)"

# Check commit messages, for example: make commits RANGE=origin/main..HEAD
RANGE ?= origin/main..HEAD
commits:
	go run ./tools/conventions commits $(RANGE)
