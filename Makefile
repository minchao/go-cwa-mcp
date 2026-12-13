BINARY := cwa-mcp
CMD := ./cmd/cwa-mcp
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build test test-race lint vet clean run

all: test build

build:
	go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) $(CMD)

test:
	go test -v ./...

test-race:
	go test -race -cover ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

clean:
	rm -rf bin dist coverage.txt

run:
	go run $(CMD)
