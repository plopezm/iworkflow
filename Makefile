GOFLAGS ?= -p=2
export GOFLAGS
# Go-installed tools (templ, sqlc, goose) live in GOPATH/bin, which may not be in PATH.
export PATH := $(shell go env GOPATH)/bin:$(PATH)

# Release package (binary + site/) and run settings. Override on the command line, e.g. `make dist DIST_DIR=/opt/iworkflow`.
DIST_DIR ?= dist
GOEXE := $(shell go env GOEXE)
BIN_FILE := iworkflow$(GOEXE)
# Headless server (cmd/iworkflow-server): the same web server without the desktop shell, never opens a browser.
SERVER_BIN_FILE := iworkflow-server$(GOEXE)
ELECTRON_PLATFORM := $(strip $(if $(filter linux,$(shell go env GOOS)),--linux,$(if $(filter darwin,$(shell go env GOOS)),--mac,--win)))
SITE_ADDR ?= 0.0.0.0:9000
ARGS ?=
# SKIP_SERVER_BUILD=1 makes electron-build reuse the server already in $(DIST_DIR).
SKIP_SERVER_BUILD ?=
# Single source of truth for the release version: electron/package.json (set by `make bump-version`).
APP_VERSION ?= $(shell sed -n 's/^  "version": "\(.*\)",/\1/p' electron/package.json | head -n1)

# Stamps the electron/package.json version into main.version, so dev and local builds show the same version as the release.
VERSION_LDFLAGS := $(if $(APP_VERSION),-ldflags="-X main.version=$(APP_VERSION)",)

# Audio transcription (sherpa-onnx, Qwen3-ASR). The cgo adapter sits behind the `sherpa` build tag; the default
# GO_TAGS enable it, `make build GO_TAGS=` gives a CGO-free binary where transcription reports "unavailable".
GO_TAGS ?= sherpa
GO_BUILD_TAGS := $(if $(strip $(GO_TAGS)),-tags $(GO_TAGS),)
ASR_MODEL_NAME ?= sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25
# Forward slashes only: on Windows HOME is C:\Users\x and the recipe shell would eat the backslashes.
IWF_HOME ?= $(subst \,/,$(HOME))/.iworkflow
ASR_MODELS_DIR ?= $(IWF_HOME)/models
comma := ,
# Where the packaged binary looks for the sherpa-onnx libraries: next to it (Windows needs no rpath).
SHERPA_RPATH := $(if $(filter darwin,$(shell go env GOOS)),-Wl$(comma)-rpath$(comma)@loader_path/lib,$(if $(filter linux,$(shell go env GOOS)),-Wl$(comma)-rpath$(comma)$$ORIGIN/lib,))

.PHONY: model tools generate templ sqlc css codemirror build server dist irelay irelay-cross run run-https prod dev dev-https test lint fmt vet bump-version electron electron-build electron-dev electron-dev-https electron-test e2e e2e-plan e2e-smoke

# Installs the generators that are missing. templ follows the version of the library in go.mod (generated code must match
# it); sqlc and goose take the latest release. Tailwind is a standalone binary: it is downloaded from the pinned release
# (TAILWIND_VERSION) and checked against that release's sha256sums.txt before it lands in GOPATH/bin.
TEMPL_VERSION ?= $(shell go list -m -f '{{.Version}}' github.com/a-h/templ 2>/dev/null)
# Keep in sync with TAILWIND_VERSION in .github/workflows/release.yml (CI fails when they differ).
TAILWIND_VERSION ?= v4.3.5
TOOLS_BIN := $(shell go env GOPATH)/bin
TAILWIND_OS := $(or $(filter-out darwin,$(shell go env GOOS)),macos)
TAILWIND_ARCH := $(if $(filter amd64,$(shell go env GOARCH)),x64,$(shell go env GOARCH))
TAILWIND_ASSET := tailwindcss-$(TAILWIND_OS)-$(TAILWIND_ARCH)$(GOEXE)
TAILWIND_URL := https://github.com/tailwindlabs/tailwindcss/releases/download/$(TAILWIND_VERSION)

tools:
	@command -v templ >/dev/null 2>&1 || { echo "Installing templ@$(TEMPL_VERSION)"; go install github.com/a-h/templ/cmd/templ@$(TEMPL_VERSION); }
	@command -v sqlc >/dev/null 2>&1 || { echo "Installing sqlc"; go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest; }
	@command -v goose >/dev/null 2>&1 || { echo "Installing goose"; go install github.com/pressly/goose/v3/cmd/goose@latest; }
	@command -v golangci-lint >/dev/null 2>&1 || { echo "Installing golangci-lint (v2)"; go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest; }
	@command -v tailwindcss >/dev/null 2>&1 || { \
		echo "Installing tailwindcss $(TAILWIND_VERSION)"; \
		tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && \
		curl -fsSL --retry 3 -o "$$tmp/$(TAILWIND_ASSET)" $(TAILWIND_URL)/$(TAILWIND_ASSET) && \
		curl -fsSL --retry 3 -o "$$tmp/sha256sums.txt" $(TAILWIND_URL)/sha256sums.txt && \
		(cd "$$tmp" && grep "/$(TAILWIND_ASSET)$$" sha256sums.txt | $(SHA256) -c - >/dev/null) && \
		mkdir -p $(TOOLS_BIN) && install -m 755 "$$tmp/$(TAILWIND_ASSET)" $(TOOLS_BIN)/tailwindcss$(GOEXE); }
	@go mod download github.com/k2-fsa/sherpa-onnx-go github.com/k2-fsa/sherpa-onnx-go-linux github.com/k2-fsa/sherpa-onnx-go-macos github.com/k2-fsa/sherpa-onnx-go-windows
	@test -f $(ASR_MODELS_DIR)/$(ASR_MODEL_NAME)/decoder.int8.onnx || $(MAKE) --no-print-directory model

generate: tools templ sqlc css

# Transcription model. `make tools` runs this automatically when the model is missing (it also downloads the sherpa-onnx
# libraries through the Go modules). Download the pre-converted Qwen3-ASR model (about 840 MB) once. The files are
# checked against the pinned sha256 sums in asr-model.sha256; a download that does not match is removed.
SHA256 := $(shell command -v sha256sum >/dev/null 2>&1 && echo sha256sum || echo "shasum -a 256")

model:
	@test -f $(ASR_MODELS_DIR)/$(ASR_MODEL_NAME)/decoder.int8.onnx || { \
		mkdir -p $(ASR_MODELS_DIR) && \
		curl -fL --retry 3 -o $(ASR_MODELS_DIR)/$(ASR_MODEL_NAME).tar.bz2 https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/$(ASR_MODEL_NAME).tar.bz2 && \
		(cd $(ASR_MODELS_DIR) && tar xjf $(ASR_MODEL_NAME).tar.bz2 && rm $(ASR_MODEL_NAME).tar.bz2); }
	@cd $(ASR_MODELS_DIR)/$(ASR_MODEL_NAME) && $(SHA256) -c $(CURDIR)/asr-model.sha256 >/dev/null || { \
		echo "The model in $(ASR_MODELS_DIR)/$(ASR_MODEL_NAME) does not match asr-model.sha256; delete it and run 'make model' again." >&2; exit 1; }
	@echo "Model verified in $(ASR_MODELS_DIR)/$(ASR_MODEL_NAME)"

# One generation per .templ file, run from the root: `-f` keeps the file names recorded in the generated code
# relative to the root, as they are committed. A root-level `templ generate` (or `-path <dir>`) records them
# relative to the directory it reads and rewrites the *_templ.go files of every module.
templ:
	@for f in $$(find . \( -name .git -o -name .atl -o -name node_modules -o -name dist \) -prune -o -name '*.templ' -print | sed 's|^\./||' | sort); do templ generate -f $$f || exit 1; done

# Each module owns its sqlc.yaml (internal/modules/<x>/infrastructure/adapters/outbound/persistence/sqlc.yaml).
sqlc:
	@for f in $$(find internal -name sqlc.yaml); do (cd $$(dirname $$f) && sqlc generate) || exit 1; done

css:
	tailwindcss -i web/tailwind.css -o web/static/app.css --minify

# The CodeMirror bundle of the file editor, loaded on demand from web/static/vendor/codemirror. It is built from the pinned
# sources in web/vendor-src/codemirror: `npm ci` installs exactly the versions of its package-lock.json, and the output
# is committed with the sources. Not part of `generate`: a build needs the npm registry, the committed bundle does not.
codemirror:
	cd web/vendor-src/codemirror && npm ci --ignore-scripts --no-audit --no-fund && npm run build

build: generate
	go build $(GO_BUILD_TAGS) $(VERSION_LDFLAGS) -o bin/$(BIN_FILE) ./cmd/iworkflow

# Headless server into bin/: the same web server as build, without Electron. Reach it from other devices with --addr.
server: generate
	mkdir -p bin
	go build $(GO_BUILD_TAGS) $(VERSION_LDFLAGS) -o bin/$(SERVER_BIN_FILE) ./cmd/iworkflow-server

dev: generate
	go run $(GO_BUILD_TAGS) $(VERSION_LDFLAGS) ./cmd/iworkflow $(ARGS)

# The server always serves HTTPS on its port (self-signed certificate in $IWF_HOME/tls, created on first use). Browsers ask
# to accept it once. dev-https is kept as an alias of dev for existing scripts.
dev-https: dev

# Release package in $(DIST_DIR): the stripped desktop binary (iworkflow, wrapped by the installer), the headless server
# (iworkflow-server) and the static site they share.
dist: generate
	@test -n "$(APP_VERSION)" || { echo "Cannot read the version from electron/package.json; pass APP_VERSION=X.Y.Z" >&2; exit 1; }
	rm -rf $(DIST_DIR)
	mkdir -p $(DIST_DIR)
	CGO_LDFLAGS='$(SHERPA_RPATH)' go build $(GO_BUILD_TAGS) -ldflags="-s -w -X main.version=$(APP_VERSION)" -o $(DIST_DIR)/$(BIN_FILE) ./cmd/iworkflow
	CGO_LDFLAGS='$(SHERPA_RPATH)' go build $(GO_BUILD_TAGS) -ldflags="-s -w -X main.version=$(APP_VERSION)" -o $(DIST_DIR)/$(SERVER_BIN_FILE) ./cmd/iworkflow-server
	cp -r web/static $(DIST_DIR)/site
	@$(if $(findstring sherpa,$(GO_TAGS)),./scripts/copy_sherpa_libs.sh $(DIST_DIR),true)
	@echo "Packaged into $(DIST_DIR)"

# Relay node (irelay): a host build into bin/, and cross builds into $(DIST_DIR)/irelay/ for the supported targets.
# Static (CGO_ENABLED=0) so each binary runs on its target without a toolchain. IRELAY_TARGETS overrides the list.
IRELAY_BIN := irelay$(GOEXE)
IRELAY_TARGETS ?= linux/amd64 darwin/arm64 darwin/amd64 windows/amd64

irelay:
	mkdir -p bin
	go build -o bin/$(IRELAY_BIN) ./cmd/irelay

irelay-cross:
	@for target in $(IRELAY_TARGETS); do \
		goos=$${target%/*}; goarch=$${target#*/}; ext=; \
		if [ "$$goos" = windows ]; then ext=.exe; fi; \
		out=$(DIST_DIR)/irelay/irelay-$$goos-$$goarch$$ext; \
		mkdir -p $(DIST_DIR)/irelay && \
		CGO_ENABLED=0 GOOS=$$goos GOARCH=$$goarch go build -o $$out ./cmd/irelay || exit 1; \
		echo "Built $$out"; \
	done

# Start what `make dist` packaged. Pass flags with ARGS="--no-open"; listen address with SITE_ADDR.
run:
	@test -x $(DIST_DIR)/$(BIN_FILE) && test -d $(DIST_DIR)/site || { echo "No complete build in $(DIST_DIR); run 'make dist' first." >&2; exit 1; }
	@echo "Serving on https://$(SITE_ADDR)"
	$(DIST_DIR)/$(BIN_FILE) --addr $(SITE_ADDR) --site-root $(abspath $(DIST_DIR))/site $(ARGS)

# Alias of run: the server always serves HTTPS (see dev-https).
run-https: run

prod: dist run

test:
	go test -p 2 ./...
	./scripts/copy_sherpa_libs_test.sh
	./scripts/stage_server_test.sh

vet:
	go vet ./...

fmt:
	gofmt -l .

lint: tools
	golangci-lint run

electron: electron-build

# Installer for the current platform, written to $(DIST_DIR)/electron.
electron-build: $(if $(SKIP_SERVER_BUILD),,dist)
	rm -rf electron/resources/server
	./scripts/stage_server.sh $(DIST_DIR) electron/resources/server $(BIN_FILE)
	cd electron && npm ci && npx electron-builder $(ELECTRON_PLATFORM) --publish never --config.directories.output="$(abspath $(DIST_DIR))/electron"
	@echo "Installer written to $(DIST_DIR)/electron"

# Electron window over the development binary (bin/) staged into $(DIST_DIR).
electron-dev: build
	mkdir -p $(DIST_DIR)/site
	cp bin/$(BIN_FILE) $(DIST_DIR)/$(BIN_FILE)
	cp -r web/static/* $(DIST_DIR)/site/
	cd electron && npm ci && IWF_SERVER_DIR="$(abspath $(DIST_DIR))" npx electron .

# Alias of electron-dev: the server always serves HTTPS, so the window and other devices use the same origin (see dev-https).
electron-dev-https: electron-dev

electron-test:
	npm --prefix electron test

# The Go suite in parallel shards, one area file per area (end2end/go/README.md): IWF_E2E_SHARDS=<n> sets the number of shards
# (default: 3, or fewer when the load is high, see end2end/go/shards.cjs default-shards), 1 runs one server, FILTER=<area> runs
# the areas whose name contains it.
e2e:
	IWF_E2E_SHARDS="$(IWF_E2E_SHARDS)" ./end2end/go/run_go.sh $(FILTER)

# The split of `make e2e` over the shards, printed without running anything (the plan the run makes).
e2e-plan:
	node end2end/go/shards.cjs plan $(if $(IWF_E2E_SHARDS),$(IWF_E2E_SHARDS),$(shell node end2end/go/shards.cjs default-shards 2>/dev/null || echo 3)) $(FILTER)

e2e-smoke:
	IWF_E2E_SCRIPTS="end2end/dock_smoke.cjs end2end/tab_state_smoke.cjs end2end/diff_tab_state_smoke.cjs end2end/ui_smoke.cjs end2end/dock_loading_smoke.cjs" ./end2end/go/run_go.sh

# Set the app version in electron/package.json and its lock file: `make bump-version VERSION=0.18.0`.
bump-version:
	@test -n "$(VERSION)" || { echo "Usage: make bump-version VERSION=MAJOR.MINOR.PATCH" >&2; exit 1; }
	@echo "$(VERSION)" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$$' || { echo "Invalid version '$(VERSION)' (expected MAJOR.MINOR.PATCH)" >&2; exit 1; }
	cd electron && npm version $(VERSION) --no-git-tag-version --allow-same-version
	git diff --stat -- electron/package.json electron/package-lock.json
