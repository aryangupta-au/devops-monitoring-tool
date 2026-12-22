.PHONY: build run test vet fmt check scripts docker

build: ## Build the monitor binary
	go build -o bin/monitor ./cmd/monitor

run: ## Run with the example configuration
	go run ./cmd/monitor -config config.example.json

test: ## Run all Go tests
	go test ./...

vet: ## Run go vet
	go vet ./...

fmt: ## Format Go source
	gofmt -w cmd internal web

check: vet test ## Vet plus tests (what CI runs)

scripts: ## Smoke-test the shell scripts
	bash -n scripts/collect.sh scripts/healthcheck.sh
	./scripts/collect.sh --sample-seconds 0
	./scripts/healthcheck.sh --help >/dev/null

docker: ## Build and start via Docker Compose
	docker compose up --build
