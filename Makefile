-include .env
export

DATABASE_URL      ?= postgres://mtg:mtg@localhost:5432/mtg_chaos_draft
DATABASE_TEST_URL ?= postgres://mtg:mtg@localhost:5432/mtg_chaos_draft_test
HIVEMIND := $(HOME)/go/bin/hivemind
AIR      := $(HOME)/go/bin/air
GREMLINS := $(shell command -v gremlins 2>/dev/null || echo $(HOME)/go/bin/gremlins)
MUTATION_WORKERS ?= 6
MUTATION_ARGS    ?=

COVERAGE_THRESHOLD := 93

.PHONY: dev db db-test api frontend check ci-local deploy-local install test test-api test-frontend mutation mutation-api mutation-frontend mutation-changed

dev: ## Start everything for local development (requires hivemind)
	$(HIVEMIND)

db: ## Start postgres in Docker (standalone)
	docker compose up postgres -d

db-test: db ## Create the test database (run once after `make db`)
	until docker compose exec postgres pg_isready -U mtg -q; do true; done
	docker compose exec postgres psql -U mtg -d postgres -c "CREATE DATABASE mtg_chaos_draft_test;" 2>/dev/null || true

api: ## Start Go API with hot reload
	cd api && $(AIR)

frontend: ## Start Astro dev server
	cd frontend && npm run dev

install: ## Install all dev dependencies and git hooks
	cd frontend && npm install
	go install github.com/air-verse/air@latest
	go install github.com/DarthSim/hivemind@latest
	go install honnef.co/go/tools/cmd/staticcheck@latest
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
	go install golang.org/x/vuln/cmd/govulncheck@latest
	go install github.com/go-gremlins/gremlins/cmd/gremlins@v0.6.0
	pre-commit install

check: ## Run pre-commit checks (fmt, vet, astro check) and tests
	pre-commit run --all-files

ci-local: ## Everything CI checks before a deploy, on this machine
	cd frontend && npm ci --no-audit --no-fund
	SKIP=unit-tests $(MAKE) check
	$(MAKE) test

deploy-local: ## Deploy from this machine instead of GitHub Actions (after ci-local, commit and push)
	scripts/deploy-local.sh

# pipefail: without it the filters below hide go test's exit code, and failing
# tests pass.
test-api: SHELL := /bin/bash
test-api: .SHELLFLAGS := -o pipefail -c
test-api: ## Run Go tests with coverage (fails under COVERAGE_THRESHOLD)
	@cd api && DATABASE_URL=$(DATABASE_TEST_URL) go test -count=1 -p 1 ./... -coverprofile=coverage.out -covermode=atomic \
		-coverpkg=mtg-chaos-draft,mtg-chaos-draft/db,mtg-chaos-draft/handlers,mtg-chaos-draft/middleware \
		| grep -E "^(ok|FAIL)\b|^--- (FAIL|PASS):|panic:" | sed 's/ of statements in.*//' \
		| sed -E 's/^(ok|FAIL)(\s+)mtg-chaos-draft(\s)/\1\2mtg-chaos-draft\/main.go\3/' \
		| column -t
	@cd api && go tool cover -func=coverage.out | \
		awk '/^total:/ { pct=$$3; sub(/%/,"",pct); printf "Coverage: %s%%\n", pct; \
		if (pct+0 < $(COVERAGE_THRESHOLD)) { printf "FAIL: %s%% < %d%%\n", pct, $(COVERAGE_THRESHOLD); exit 1 } }'

coverage: ## Open HTML coverage report in browser (run make test-api first)
	cd api && go tool cover -html=coverage.out -o coverage.html && explorer.exe coverage.html

test-frontend: ## Run frontend tests with coverage
	cd frontend && npm test

test: test-api test-frontend ## Run all tests with coverage thresholds

# ── Mutation testing (slow; not part of `make test` or CI) ────────────────────
# Each test process gets its own throwaway database (TEST_DB_ISOLATE), so mutants
# run in parallel. The test cache is cleared first: gremlins times each mutant
# against the coverage run, and a cached run would make every mutant time out.
# Never pass --test-cpu: gremlins v0.6.0 sends it as one "-cpu N" argument, go test
# rejects it, and every mutant is reported KILLED.
mutation-api: ## Mutation-test the Go API with gremlins (report: api/mutation/gremlins.json)
	@mkdir -p api/mutation
	@cd api && go clean -testcache && TEST_DB_ISOLATE=1 DATABASE_URL=$(DATABASE_TEST_URL) \
		$(GREMLINS) unleash --workers $(MUTATION_WORKERS) --timeout-coefficient 5 --output-statuses lctkv $(MUTATION_ARGS) -o mutation/gremlins.json . ; \
		status=$$?; \
		echo "SELECT format('DROP DATABASE %I WITH (FORCE)', datname) FROM pg_database WHERE starts_with(datname, 'mtg_chaos_draft_test_iso_') \\gexec" \
			| docker compose exec -T postgres psql -q -U mtg -d postgres >/dev/null 2>&1 || true; \
		exit $$status

mutation-frontend: ## Mutation-test the frontend with Stryker (report: frontend/reports/mutation/)
	cd frontend && npm run test:mutation

mutation: mutation-api mutation-frontend ## Run all mutation tests

mutation-changed: ## Mutation-test only lines changed since BASE (default origin/main)
	scripts/mutation-changed.sh $(or $(BASE),origin/main)
