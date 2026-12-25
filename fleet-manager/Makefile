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
RACE_PACKAGES := ./internal/cli ./internal/collect ./internal/evaluate ./schema ./tools/capture
RACE_CONTROLS := ^(TestCaseCoverageMatchesOPA|TestReplayDiscoveryWaitsForRecordedCRD)$$
RACE_CASE_TESTS := ^(TestRuleCases|TestRulePackUnavailableReads|TestRulePackOneDeniedRead)$$
RACE_CASES := ^(recording|hlt_001-rolling-out\.yaml|prf_ebpf_001-mounted-configs\.yaml)$$
RACE_SCENARIOS := $(RACE_CONTROLS)|$(RACE_CASE_TESTS)/^shared-lab$$/$(RACE_CASES)
ENVTEST_CASE_ADMISSION := TestCaseAdmission(ChecksKubernetesOperationsInOrder|UsesKubernetesDefaultingAndStatus)
ENVTEST_REPLAY_CONTROLS := TestReplay(ResetPreservesTrackingConfigMap|ResetRemovesExtraNamespace|LoadsSecretMetadata|FidelityProjectsDeniedPodFromAdminList)
ENVTEST_TESTS := ^(TestScenarios|$(ENVTEST_CASE_ADMISSION)|$(ENVTEST_REPLAY_CONTROLS))$$

.PHONY: build unit-test rego-test setup-envtest envtest denial-matrix-full scenario-race-full report report-test web-test web-browser

unit-test:
	go test -short -timeout 6m -count=1 ./...
	go test -short -race -timeout 3m -count=1 $(RACE_PACKAGES)
	go test -short -race -timeout 3m -count=1 ./internal/scenario -run '$(RACE_SCENARIOS)'

rego-test: $(OPA)
	"./$(OPA)" test rules/lib/ internal/scenario/denials_test.rego rules/checks/hlt_005/rule.rego \
		rules/checks/log_007/rule.rego rules/checks/mon_050/rule.rego

setup-envtest: $(SETUP_ENVTEST)

envtest: SCENARIO_TEST := -timeout 16m -count=1 ./internal/scenario -run '$(ENVTEST_TESTS)'
scenario-race-full: SCENARIO_TEST := -race -count=1 -timeout 120m ./internal/scenario/...

envtest scenario-race-full: setup-envtest
	@set -e; \
	kubebuilder_assets="$$( \
		XDG_CACHE_HOME="$(CURDIR)/$(LOCALBIN)/.cache" \
		"./$(SETUP_ENVTEST)" use --bin-dir "$(CURDIR)/$(LOCALBIN)/.data/kubebuilder-envtest" -p path \
			"$(ENVTEST_K8S_VERSION)" \
	)"; \
	KUBEBUILDER_ASSETS="$$kubebuilder_assets" go test $(SCENARIO_TEST)

denial-matrix-full:
	FLEET_FULL_DENIAL_MATRIX=1 go test -short -timeout 16m -count=1 -v \
		./internal/scenario -run '^TestRulePackOneDeniedRead$$'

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
