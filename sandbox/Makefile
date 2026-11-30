GOARCH ?= $(shell go env GOARCH)

.PHONY: build test workload
build:
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=$(GOARCH) go build -trimpath -o bin/ ./cmd/...

workload:
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=$(GOARCH) go build -trimpath -o bin/lksb-workload ./tests/workload

test:
	go test ./...

# The macOS release is built from pinned sources on an Apple Silicon build machine.
BUILD_PYTHON ?= python3
MAC_BUILD := bin/macos-build
MAC_STAMPS := $(MAC_BUILD)/built
MAC_TOOLS := openssl python bash coreutils curl git node
MAC_RELEASE := bin/likedocker-sandbox-darwin-arm64.tar.gz
MAC_SOURCES := $(wildcard cmd/likedocker-sandbox/*.go internal/*/*.go) internal/native/task.sb
MAC_S3_TEST_SERVER := $(MAC_BUILD)/test-s3/node_modules/.bin/s3rver

.PHONY: macos-release macos-e2e
macos-release: $(MAC_RELEASE).sha256

$(MAC_RELEASE): $(addprefix $(MAC_STAMPS)/,$(MAC_TOOLS)) $(MAC_SOURCES) go.mod go.sum README.md scripts/package-macos.py scripts/go_notices.py
	PYTHONDONTWRITEBYTECODE=1 $(BUILD_PYTHON) scripts/package-macos.py

$(MAC_RELEASE).sha256: $(MAC_RELEASE)
	cd bin && /usr/bin/shasum -a 256 $(notdir $(MAC_RELEASE)) > $(notdir $@)

$(MAC_BUILD)/downloaded: scripts/macos-sources.lock scripts/fetch-macos-sources.py
	$(BUILD_PYTHON) scripts/fetch-macos-sources.py
	touch $@

$(MAC_STAMPS)/%: scripts/build-macos-tool.py $(MAC_BUILD)/downloaded
	$(BUILD_PYTHON) scripts/build-macos-tool.py $*
	mkdir -p $(MAC_STAMPS)
	touch $@

$(MAC_STAMPS)/python $(MAC_STAMPS)/curl: $(MAC_STAMPS)/openssl
$(MAC_STAMPS)/git: $(MAC_STAMPS)/curl

$(MAC_S3_TEST_SERVER): | $(MAC_STAMPS)/node
	PATH="$(abspath $(MAC_BUILD)/stage/node/bin):$$PATH" $(MAC_BUILD)/stage/node/bin/npm install --ignore-scripts --no-audit --no-fund --prefix $(MAC_BUILD)/test-s3 s3rver@3.7.1

macos-e2e: macos-release $(MAC_S3_TEST_SERVER)
	PATH="$(abspath $(MAC_BUILD)/stage/node/bin):$$PATH" $(BUILD_PYTHON) tests/macos-e2e.py $(MAC_RELEASE) $(MAC_S3_TEST_SERVER)

.PHONY: linux-release linux-e2e
linux-release:
	PYTHONDONTWRITEBYTECODE=1 $(BUILD_PYTHON) scripts/package-linux.py $(GOARCH)

S3RVER ?= $(shell command -v s3rver)
linux-e2e:
	@test -x "$(S3RVER)" || { echo "set S3RVER to the test s3rver executable" >&2; exit 1; }
	$(BUILD_PYTHON) tests/native-e2e.py bin/likedocker-sandbox-linux-$(GOARCH).tar.gz "$(S3RVER)"
