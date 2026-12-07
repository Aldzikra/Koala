.PHONY: install uninstall coverage-check all build test lint run fmt tidy clean cover golden golden-update

GO        ?= go
BIN_DIR   := bin
PREFIX    ?= $(HOME)/.local
VERSION   ?= 1.1.0
LDFLAGS   := -s -w -X github.com/aldzikra/koala/internal/version.Version=$(VERSION)

all: test build

build:
	@mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/koala ./cmd/koala
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/koala-api ./cmd/api

# install puts koala on PATH so it can be used from any project.
install: build
	@mkdir -p "$(PREFIX)/bin"
	install -m755 $(BIN_DIR)/koala "$(PREFIX)/bin/koala"
	@echo "installed $(PREFIX)/bin/koala"

uninstall:
	rm -f "$(PREFIX)/bin/koala"

test:
	$(GO) test ./... -race -cover
	@echo "--- assistant service coverage ---"
	$(GO) test ./internal/assistant/test -coverpkg=./internal/assistant -cover

cover:
	$(GO) test ./... -coverprofile=coverage.out
	$(GO) tool cover -func=coverage.out | tail -1

golden:
	$(GO) test ./internal/cli/test -run Golden -count=1

golden-update:
	$(GO) test ./internal/cli/test -run Golden -count=1 -update

coverage-check:
	@for p in assistant session repository tool prompt; do \
		pct=$$($(GO) test ./internal/$$p/test -coverpkg=./internal/$$p | sed -n 's/.*coverage: \([0-9.]*\)%.*/\1/p'); \
		echo "$$p: $${pct:-0}%"; \
		awk -v p="$${pct:-0}" 'BEGIN { exit !(p >= 70) }' || { echo "$$p is below 70%"; exit 1; }; \
	done

lint:
	@command -v golangci-lint >/dev/null 2>&1 || { \
		echo "golangci-lint is not installed."; \
		echo "Install it with: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest"; \
		exit 1; \
	}
	golangci-lint run ./...

run:
	KOALA_ENV_FILE=.env $(GO) run ./cmd/api

fmt:
	gofmt -w .

tidy:
	$(GO) mod tidy

clean:
	rm -rf $(BIN_DIR) coverage.out
