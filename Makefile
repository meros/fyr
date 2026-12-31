# Fyr. CGO is off: the SQLite driver is pure Go and NixOS has no global gcc.
export CGO_ENABLED := 0
# #167: these name the live install (its runner and ready file). A make run from an agent's shell never passes them on.
unexport FYR_RUNNER FYR_LAUNCHER FYR_READY_FILE FYR_LAUNCHER_PID
# A Go test (neutrality, internal/testkit/authtest) fails when its environment carries any FYR_ variable, and make
# exports a variable set on its command line: this one reaches the layout test only, through its recipe.
unexport FYR_LAYOUT_TIMING
OUT ?= bin
BUILD_ID ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null)$(shell git diff --quiet 2>/dev/null || echo -dirty-$$(date +%s))

.PHONY: build web web-deps node-lts go test test-ci test-go go-vet-darwin test-race test-web test-timing install run go-vet go-fmt go-test web-typecheck web-lint web-unit web-layout web-auth

build: web go

# The web client builds and tests on a Node LTS only, on every OS: .nvmrc
# says lts/* for fnm and nvm, and the flake's dev shell has nixpkgs' nodejs.
node-lts:
	@node -e 'process.release.lts || (console.error("Node " + process.version + " is not an LTS release: run `fnm use` or `nvm use` (.nvmrc)"), process.exit(1))'

web: web-deps
	cd web && npm run build

go:
	mkdir -p $(OUT)
	go build -ldflags "-X main.buildID=$(BUILD_ID)" -o $(OUT)/ ./cmd/fyrd ./cmd/fyr

# The phases run side by side (-j): the build of web/dist first, because the Go packages embed it and the layout test
# serves it; then go vet (for this host and for macOS), gofmt, go test, the typecheck, the hooks lint, the web unit tests and the layout test at once.
# Output stays grouped per phase. `make test-go` and `make test-web` run one side, in series.
# GNU make before 4.0 (macOS's /usr/bin/make is 3.81) has no --output-sync; its output then interleaves.
SYNC := $(if $(filter 3.%,$(MAKE_VERSION)),,--output-sync=target)

# V0.make-test-speed: make test is the quick local check. The web checks and the e2e tests skip when their inputs match a
# run that passed (scripts/testcache.sh, like go test's cache; NOCACHE=1 runs them all), and the layout test runs the
# phone screens at 390 x 844 only, in 4 tabs (half the memory of 8). make test-ci, the gate, caches nothing and runs
# every size.
test: web-deps
	cd web && npm run build
	$(MAKE) -j8 $(SYNC) go-vet go-vet-darwin go-fmt go-test web-typecheck web-lint web-unit web-layout CACHED=1 LAYOUT_SIZES=390x844 LAYOUT_TABS=4
	$(MAKE) web-auth CACHED=1 # alone: beside the layout test its Chrome and Go build break the long-task budget and raise the memory peak

# The CI gate (pr.yml, test.yml, scripts/ci-local.sh): run all Go checks, web checks and web-auth in parallel first,
# then the full layout test (with its V0.32 timing budget alone at the end) on an otherwise idle machine so neither
# saturates the other's cores or memory.
test-ci: web-deps
	cd web && npm run build
	$(MAKE) -j8 $(SYNC) go-vet go-vet-darwin go-fmt go-test web-typecheck web-lint web-unit web-auth
	$(MAKE) web-layout FYR_LAYOUT_TIMING=1

test-go: go-vet go-vet-darwin go-fmt go-test

go-vet:
	go vet ./...
	@if command -v pkg-config >/dev/null 2>&1 && pkg-config --exists gtk+-3.0 gtk-layer-shell-0 ayatana-appindicator3-0.1; then \
		CGO_ENABLED=1 go vet ./cmd/fyr-desktop; \
	fi

# V0.darwin-gate: the Mac build, compiled on Linux, tests included: the release ships darwin, and no other step of the
# gate reads a _darwin.go file. CGO off and -trimpath as in scripts/release.sh, so both use the same build cache.
go-vet-darwin:
	GOOS=darwin GOARCH=arm64 go vet -trimpath ./...
	GOOS=darwin GOARCH=amd64 go vet -trimpath ./...

# V0.lint-gates: gofmt's layout is the only one; the gate fails and names every tracked file gofmt would change.
go-fmt:
	@out="$$(gofmt -l $$(git ls-files '*.go'))"; if [ -n "$$out" ]; then echo "gofmt -w these files:"; echo "$$out"; exit 1; fi

go-test:
	go test ./...

# V0.engine-tests-race-free: concurrent packages under the race detector. Not in the gate (about 3 min and 2 GB on
# the runner); run it after a change to goroutines or test helpers. -race needs cgo.
test-race:
	CGO_ENABLED=1 go test -race ./internal/engine/... ./internal/front/... ./internal/peerlink/... ./internal/desktop/... ./internal/runner/... ./internal/server/... ./internal/cgroup/...

# CACHED=1 (make test) runs a target through scripts/testcache.sh with the inputs named; otherwise the command runs as is.
cached = $(if $(CACHED),scripts/testcache.sh $(1) $(2) --,)
CHROME_VERSION := 'cmd:"$${FYR_CHROME:-google-chrome}" --version || true'
WEB_INPUTS := web 'cmd:node --version'
LAYOUT_SIZES ?=
LAYOUT_TABS ?=

# A fresh checkout (CI) has no web/node_modules; install them when missing or when package-lock.json changed.
web-deps: node-lts
	@cd web && if [ ! -d node_modules ] || [ ! -f node_modules/.fyr-lock ] || ! cmp -s package-lock.json node_modules/.fyr-lock; then \
		npm ci --no-audit --no-fund --silent && cp package-lock.json node_modules/.fyr-lock; \
	fi

# The layout test's timing budgets (V0.38, V0.32) measure wall time and fail on a busy machine (#50), so the deploy
# gate skips them by default. CI runs them (`make test-ci`); `make test-timing` runs them on their own.
FYR_LAYOUT_TIMING ?= 0

test-web: web-deps
	cd web && npm run build
	$(MAKE) web-typecheck web-lint web-unit web-layout web-auth

web-typecheck: web-deps
	$(call cached,web-typecheck,$(WEB_INPUTS)) sh -c 'cd web && npm run typecheck'

# V0.lint-gates: the rules of hooks and exhaustive deps (web/.oxlintrc.json); a warning fails too.
web-lint: web-deps
	$(call cached,web-lint,$(WEB_INPUTS)) sh -c 'cd web && npm run lint'

web-unit: web-deps
	$(call cached,web-unit,$(WEB_INPUTS)) sh -c 'cd web && npm test'

# Runs against the web/dist already built (make test builds it first).
web-layout: web-deps
	$(call cached,web-layout,web/dist web/test/layout.e2e.mjs web/test/chrome-debug.mjs web/test/fixtures $(CHROME_VERSION) 'cmd:node --version' env:FYR_CHROME) sh -c 'cd web && FYR_LAYOUT_TIMING=$(FYR_LAYOUT_TIMING) FYR_LAYOUT_SIZES=$(LAYOUT_SIZES) FYR_LAYOUT_TABS=$(LAYOUT_TABS) npm run test:layout'

# Decision 0030 (4.5): sign-in in a real browser, against scratch fyrds and a fake tailscaled (internal/testkit/authtest).
# Needs web/dist built (the fyrd it builds embeds it) and Go on the PATH.
web-auth: web-deps
	$(call cached,web-auth,web/dist web/test/auth.e2e.mjs web/test/chrome-debug.mjs go 'cmd:go version' $(CHROME_VERSION) 'cmd:node --version' env:FYR_CHROME) sh -c 'cd web && npm run test:auth'

test-timing: web-deps
	cd web && npm run build
	$(MAKE) web-layout FYR_LAYOUT_TIMING=1

# First install: put the build under ~/.local/share/fyr; then run `bin/fyr`.
install: build
	$(OUT)/fyr install $(OUT)

# Development without the launcher: serves the client from web/dist on disk.
run: go
	$(OUT)/fyrd serve -web web/dist
