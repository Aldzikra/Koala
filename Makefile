.PHONY: all build test lint run fmt tidy clean cover

GO        ?= go
BIN_DIR   := bin
VERSION   ?= 0.1.0
LDFLAGS   := -s -w -X github.com/aldzikra/koala/internal/version.Version=$(VERSION)

all: test build

build:
	@mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/koala ./cmd/koala
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/koala-api ./cmd/api

test:
	$(GO) test ./... -race -cover
	@echo "--- assistant service coverage ---"
	$(GO) test ./internal/assistant/test -coverpkg=./internal/assistant -cover

cover:
	$(GO) test ./... -coverprofile=coverage.out
	$(GO) tool cover -func=coverage.out | tail -1

lint:
	@command -v golangci-lint >/dev/null 2>&1 || { \
		echo "golangci-lint is not installed."; \
		echo "Install it with: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest"; \
		exit 1; \
	}
	golangci-lint run ./...

run:
	$(GO) run ./cmd/api

fmt:
	gofmt -w .

tidy:
	$(GO) mod tidy

clean:
	rm -rf $(BIN_DIR) coverage.out
