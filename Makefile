.PHONY: help lint test pre-push fix build vendor e2e e2e-native e2e-local
.DEFAULT_GOAL := help

help:
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-30s\033[0m %s\n", $$1, $$2}'

pre-push: lint test ## Run golang lint and test

# Single source of truth for the golangci-lint version, shared with .github/workflows/lint.yml.
GOLANGCI_VERSION := $(shell cat .golangci-lint-version)

lint: ## Run golang lint using docker
	go mod download
	docker run --rm \
		-v $(shell go env GOPATH)/pkg/mod:/go/pkg/mod \
 		-v ${PWD}:/app \
 		-w /app \
	    golangci/golangci-lint:$(GOLANGCI_VERSION) \
	    golangci-lint run --fix -v --modules-download-mode=readonly --timeout=5m

test: ## Run unit tests (excludes e2e build tag)
	go test ./...

fix: ## Run go fix
	go fix ./...

build: ## Build fotorefile binary
	go build -o bin/fotorefile ./cmd/fotorefile

vendor: ## Vendor modules for the Docker e2e image (host cache; no in-image download)
	GOPROXY=off go mod vendor

e2e: vendor ## Run e2e in Docker with exiftool (isolated; needs Docker)
	@status=0; \
	docker build -f e2e/Dockerfile --target exiftool -t fotorefile-e2e:exiftool . || status=$$?; \
	if [ $$status -eq 0 ]; then \
		docker run --rm --network none --read-only \
			--tmpfs /tmp \
			--tmpfs /small:size=1m,uid=1000 \
			fotorefile-e2e:exiftool || status=$$?; \
	fi; \
	rm -rf vendor; \
	exit $$status

e2e-native: vendor ## Run e2e in Docker without exiftool
	@status=0; \
	docker build -f e2e/Dockerfile --target native -t fotorefile-e2e:native . || status=$$?; \
	if [ $$status -eq 0 ]; then \
		docker run --rm --network none --read-only \
			--tmpfs /tmp \
			--tmpfs /small:size=1m,uid=1000 \
			fotorefile-e2e:native || status=$$?; \
	fi; \
	rm -rf vendor; \
	exit $$status

e2e-local: ## Run e2e natively (no Docker; used by CI)
	GODOG_TAGS='$(or $(GODOG_TAGS),~@small-disk)' go test -tags e2e ./e2e -count=1
