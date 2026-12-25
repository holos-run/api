# The versions of the code generators. The generated code in gen/ names the
# version that made it, so CI installs these same versions to check that
# gen/ is up to date.
BUF_VERSION ?= v1.62.1
PROTOC_GEN_GO_VERSION ?= v1.36.11
PROTOC_GEN_CONNECT_GO_VERSION ?= v1.19.1
API_LINTER_VERSION ?= v1.72.0

# The googleapis module at the commit buf.lock pins, the input of the Connect
# code of google.longrunning.Operations.
GOOGLEAPIS ?= buf.build/googleapis/googleapis:$(shell awk '/commit:/ {print $$2}' buf.lock)

# The git ref that `make breaking` compares the protos against.
BREAKING_AGAINST ?= .git\#branch=main

.PHONY: all
all: lint generate test ## Lint, generate and test.

.PHONY: tools
tools: ## Install buf, the code generators and api-linter into GOBIN.
	go install github.com/bufbuild/buf/cmd/buf@$(BUF_VERSION)
	go install google.golang.org/protobuf/cmd/protoc-gen-go@$(PROTOC_GEN_GO_VERSION)
	go install connectrpc.com/connect/cmd/protoc-gen-connect-go@$(PROTOC_GEN_CONNECT_GO_VERSION)
	go install github.com/googleapis/api-linter/cmd/api-linter@$(API_LINTER_VERSION)

.PHONY: generate
generate: ## Generate the Go and Connect code in gen/.
	buf format -w
	buf generate
	buf generate --template buf.gen.longrunning.yaml '$(GOOGLEAPIS)' --path google/longrunning/operations.proto

.PHONY: lint
lint: ## Run buf lint and Google's api-linter.
	buf lint
	./scripts/api-linter

.PHONY: breaking
breaking: ## Check for breaking changes against main.
	buf breaking --against '$(BREAKING_AGAINST)'

.PHONY: test
test: ## Build, vet and test the Go code.
	go build ./...
	go vet ./...
	go test ./...
	cd stops && go build ./... && go vet ./... && go test ./...

.PHONY: help
help: ## Show this help.
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "%-10s %s\n", $$1, $$2}'

# print-VAR prints the value of a variable, so CI installs the same versions.
print-%:
	@echo $($*)
