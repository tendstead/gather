TOOLS = docker compose -p gather-tools -f compose.tools.yaml
export LOCAL_UID := $(shell id -u)
export LOCAL_GID := $(shell id -g)
.PHONY: help deps fmt fmt-check lint types vet vuln test race service-test e2e build check app-check recovery-test workflow-lint operations-test up down logs hooks notices tool-test
help:
	@echo "Gather: deps fmt check-local check docker-deps docker-fmt fmt-check lint types vet vuln test race service-test e2e build recovery-test workflow-lint app-check up down logs hooks"
.PHONY: check-local docker-deps docker-fmt docker-check
deps:
	go mod download
	npm --prefix web ci --prefer-offline --no-audit --no-fund

fmt:
	gofmt -w cmd internal
	npm --prefix web run format

# Keep the host suite sequential and independent of any configured database.
check-local: export GOMAXPROCS = 2
check-local:
	@files=$$(gofmt -l cmd internal) && { test -z "$$files" || { echo "$$files"; exit 1; }; }
	go vet ./cmd/... ./internal/...
	TEST_DATABASE_URL= go test -p 1 ./cmd/... ./internal/...
	node --test --test-isolation=none scripts/operations.test.mjs
	npm --prefix web run check
	npm --prefix web run format:check
	npm --prefix web run lint
	npm --prefix web test -- --maxWorkers=1

check: docker-deps
	$(MAKE) docker-check

docker-deps:
	$(TOOLS) build go
	$(TOOLS) run --rm go go mod download
	$(TOOLS) run --rm frontend npm ci
docker-fmt:
	$(TOOLS) run --rm go gofmt -w cmd internal
	$(TOOLS) run --rm frontend npm run format
fmt-check:
	$(TOOLS) run --rm go sh -ec 'files=$$(gofmt -l cmd internal); test -z "$$files" || { echo "$$files"; exit 1; }'
	$(TOOLS) run --rm frontend npm run format:check
lint:
	$(TOOLS) run --rm lint golangci-lint run
	$(TOOLS) run --rm frontend npm run lint
	$(MAKE) types
types:
	$(TOOLS) run --rm frontend npm run check
vet:
	$(TOOLS) run --rm go go vet ./cmd/... ./internal/...
vuln:
	$(TOOLS) run --rm go go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./cmd/... ./internal/...
	$(TOOLS) run --rm frontend npm audit --audit-level=high
test: race operations-test
	$(TOOLS) run --rm frontend npm test
race:
	$(TOOLS) run --rm go go test -race -count=1 ./cmd/... ./internal/...
service-test:
	sh scripts/test-containers.sh service
e2e:
	sh scripts/test-containers.sh e2e
build:
	docker build --platform linux/amd64 -t gather:local .
notices:
	$(TOOLS) run --rm frontend node /app/scripts/licenses.mjs
tool-test:
	docker run --rm -i --network none -v "$(CURDIR)/scripts/fixtures:/fixtures:ro" --entrypoint sh gather:local /dev/stdin < scripts/tool-test.sh
recovery-test:
	sh scripts/recovery-test.sh
operations-test:
	$(TOOLS) run --rm frontend node --test --test-isolation=none /app/scripts/operations.test.mjs
workflow-lint:
	docker run --rm --cpus 1 --memory 128m -v "$(CURDIR):/repo:ro" -w /repo rhysd/actionlint:1.7.12 -no-color .github/workflows/checks.yml .github/workflows/release.yml
docker-check: fmt-check lint vet vuln test service-test e2e build recovery-test workflow-lint
	$(MAKE) tool-test
app-check: check
up:
	docker compose -p gather up -d --build --wait
down:
	docker compose -p gather down
logs:
	docker compose -p gather logs -f --tail=100
hooks:
	pre-commit install
