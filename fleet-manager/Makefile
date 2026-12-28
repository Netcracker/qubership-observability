# Targets and prerequisites are module-relative: Make splits names at spaces, so an absolute path breaks in a
# checkout whose directory name has one. Recipes pass absolute, quoted paths where a tool needs them.
LOCALBIN := bin
OPA_VERSION := v1.23.0
OPA := $(LOCALBIN)/opa-$(OPA_VERSION)
SETUP_ENVTEST_VERSION := v0.25.3
SETUP_ENVTEST := $(LOCALBIN)/setup-envtest-$(SETUP_ENVTEST_VERSION)
ENVTEST_K8S_VERSION := 1.35.0
VERSION ?=
VERSION_SYMBOL := github.com/Netcracker/qubership-observability/fleet-manager/internal/buildversion.release

.PHONY: build unit-test rego-test setup-envtest envtest report report-test web-test web-browser

unit-test:
	go test -short -race -count=1 ./...

rego-test: $(OPA)
	"./$(OPA)" test rules/lib/

setup-envtest: $(SETUP_ENVTEST)

envtest: setup-envtest
	@set -e; \
	kubebuilder_assets="$$( \
		XDG_CACHE_HOME="$(CURDIR)/$(LOCALBIN)/.cache" \
		"./$(SETUP_ENVTEST)" use --bin-dir "$(CURDIR)/$(LOCALBIN)/.data/kubebuilder-envtest" -p path \
			"$(ENVTEST_K8S_VERSION)" \
	)"; \
	KUBEBUILDER_ASSETS="$$kubebuilder_assets" go test -count=1 ./internal/scenario

build:
	mkdir -p "$(LOCALBIN)"
	go build $(if $(VERSION),-ldflags "-X $(VERSION_SYMBOL)=$(VERSION)") -o "$(LOCALBIN)/fleet-manager" ./cmd/fleet-manager

report: build
	"./$(LOCALBIN)/fleet-manager" render testdata/scenarios/vm-backend/result.json -o "$(LOCALBIN)/vm-backend.html"

# Runs the report template's tests in web/: the model unit tests in Node and the browser tests against the fixtures.
# Locally they use the Chromium build of the pinned Playwright; run web-browser once to download it. With CI set, they
# use the Google Chrome installed on the runner (see web/playwright.config.mjs). The test of the report the program
# renders is skipped here, since it needs the program built; report-test runs it.
web-test:
	cd web && npm ci --no-audit --no-fund && FLEET_REPORT= npm test

# Renders the vm-backend report with the program, as the report target does, and opens it in a browser with
# web/test/cli-report.spec.mjs: no error, no request but its own file, and the card of every check with its sections.
report-test: report
	cd web && npm ci --no-audit --no-fund && \
		FLEET_REPORT="$(CURDIR)/$(LOCALBIN)/vm-backend.html" npx playwright test cli-report.spec.mjs

web-browser:
	cd web && npm ci --no-audit --no-fund && npx playwright install chromium

$(OPA):
	@set -e; \
	mkdir -p "$(LOCALBIN)"; \
	temporary_dir="$$(mktemp -d "$(CURDIR)/$(LOCALBIN)/.opa.XXXXXX")"; \
	trap 'rm -rf "$$temporary_dir"' EXIT; \
	GOBIN="$$temporary_dir" go install github.com/open-policy-agent/opa@$(OPA_VERSION); \
	mv "$$temporary_dir/opa" "$@"

$(SETUP_ENVTEST):
	@set -e; \
	mkdir -p "$(LOCALBIN)"; \
	temporary_dir="$$(mktemp -d "$(CURDIR)/$(LOCALBIN)/.setup-envtest.XXXXXX")"; \
	trap 'rm -rf "$$temporary_dir"' EXIT; \
	GOBIN="$$temporary_dir" go install sigs.k8s.io/controller-runtime/tools/setup-envtest@$(SETUP_ENVTEST_VERSION); \
	mv "$$temporary_dir/setup-envtest" "$@"
