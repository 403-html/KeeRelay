# Checks are deterministic. CI runs `make check`.

GOLANGCI_VERSION := v2.16.0
BIN := $(CURDIR)/bin
GOLANGCI := $(BIN)/golangci-lint

.PHONY: check vet tidy lint conventions test test-vendor commits branch hooks build

check: vet tidy lint conventions test test-vendor

build:
	go build ./...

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
