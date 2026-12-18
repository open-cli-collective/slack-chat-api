BINARY := slck
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
DATE := $(shell date -u '+%Y-%m-%dT%H:%M:%SZ')
LDFLAGS := -ldflags "-s -w \
	-X github.com/open-cli-collective/slack-chat-api/internal/version.Version=$(VERSION) \
	-X github.com/open-cli-collective/slack-chat-api/internal/version.Commit=$(COMMIT) \
	-X github.com/open-cli-collective/slack-chat-api/internal/version.Date=$(DATE)"

DIST_DIR = dist

# Standard keyring opt-out tags (cli-common working-with-secrets.md §1.10):
# exclude the 1Password and passage backends credstore never exposes.
export GOFLAGS := -tags=keyring_no1password,keyring_nopassage

.PHONY: all check build test test-cover test-short lint fmt deps verify clean release checksums install uninstall

all: build

# sign-local(path,binary): on macOS outside CI, sign a local build with the
# developer's Apple Development certificate under the release identifier, so
# Keychain access by the binary itself keeps its grant across rebuilds.
# Skipped silently in CI, off macOS, or with LOCAL_CODESIGN=0; warns and keeps
# the build with no certificate or when codesign fails; fails on a missing
# binary. LOCAL_CODESIGN_IDENTITY picks a certificate by name or SHA-1.
# A signed build inherits earlier Keychain grants: build unreviewed code with
# `go build` and only the keyring tags the repo guide names, never flags taken
# from that branch's Makefile, which may also ignore LOCAL_CODESIGN=0.
# See cli-common docs/distribution.md.
define sign-local
@[ -f "$(1)" ] || { echo "error: $(1) not found; fix the path passed to sign-local" >&2; exit 1; }; \
if [ "$$(uname -s)" = Darwin ] && [ -z "$${CI:-}" ] && [ "$${LOCAL_CODESIGN:-1}" != 0 ]; then \
	id="$${LOCAL_CODESIGN_IDENTITY:-$$(security find-identity -v -p codesigning 2>/dev/null | awk '/"Apple Development: /{print $$2; exit}')}"; \
	if [ -z "$$id" ]; then echo "note: $(2) left ad-hoc signed (no Apple Development certificate)" >&2; \
	elif out=$$(codesign --force --timestamp=none --sign "$$id" --identifier "org.open-cli-collective.$(2)" "$(1)" 2>&1); then echo "signed $(2) as org.open-cli-collective.$(2)"; \
	else printf 'warning: could not sign %s, so macOS will ask for Keychain access again:\n%s\n' "$(2)" "$$out" >&2; fi; \
fi
endef

build:
	go build $(LDFLAGS) -o bin/$(BINARY) ./cmd/slck
	$(call sign-local,bin/$(BINARY),$(BINARY))

test:
	go test -v -race ./...

test-cover:
	go test -v -race -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

test-short:
	go test -v -short ./...

# check is what CI's go-test and go-lint jobs run, plus go.mod tidiness.
# check also lints as Linux and Windows: CI lints on Linux, where files
# built only for macOS are absent.
check:
	go mod tidy -diff
	$(MAKE) lint
	GOOS=linux golangci-lint run
	GOOS=windows golangci-lint run
	$(MAKE) test

lint:
	golangci-lint run

fmt:
	go fmt ./...
	goimports -local github.com/open-cli-collective/slack-chat-api -w .

deps:
	go mod download
	go mod tidy

verify:
	go mod verify

clean:
	rm -rf bin/ $(DIST_DIR)/ coverage.out coverage.html $(BINARY)

# Build for all platforms
release: clean
	mkdir -p $(DIST_DIR)

	# macOS ARM64
	GOOS=darwin GOARCH=arm64 go build $(LDFLAGS) -o $(DIST_DIR)/$(BINARY) ./cmd/slck
	tar -czvf $(DIST_DIR)/$(BINARY)_$(VERSION)_darwin_arm64.tar.gz -C $(DIST_DIR) $(BINARY)
	rm $(DIST_DIR)/$(BINARY)

	# macOS AMD64
	GOOS=darwin GOARCH=amd64 go build $(LDFLAGS) -o $(DIST_DIR)/$(BINARY) ./cmd/slck
	tar -czvf $(DIST_DIR)/$(BINARY)_$(VERSION)_darwin_amd64.tar.gz -C $(DIST_DIR) $(BINARY)
	rm $(DIST_DIR)/$(BINARY)

	# Linux ARM64
	GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o $(DIST_DIR)/$(BINARY) ./cmd/slck
	tar -czvf $(DIST_DIR)/$(BINARY)_$(VERSION)_linux_arm64.tar.gz -C $(DIST_DIR) $(BINARY)
	rm $(DIST_DIR)/$(BINARY)

	# Linux AMD64
	GOOS=linux GOARCH=amd64 go build $(LDFLAGS) -o $(DIST_DIR)/$(BINARY) ./cmd/slck
	tar -czvf $(DIST_DIR)/$(BINARY)_$(VERSION)_linux_amd64.tar.gz -C $(DIST_DIR) $(BINARY)
	rm $(DIST_DIR)/$(BINARY)

	@echo "Release archives created in $(DIST_DIR)/"
	@ls -la $(DIST_DIR)/

# Generate SHA256 checksums for Homebrew formula
checksums:
	@echo "SHA256 checksums for Homebrew formula:"
	@for f in $(DIST_DIR)/*.tar.gz; do \
		echo "$$(shasum -a 256 $$f | cut -d' ' -f1)  $$(basename $$f)"; \
	done

install: build
	install -m 755 bin/$(BINARY) /usr/local/bin/

uninstall:
	rm -f /usr/local/bin/$(BINARY)
