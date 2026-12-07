BINARY ?= kubectl-netdoctor

.PHONY: build test

build:
	go build -o $(BINARY) ./cmd/kubectl-netdoctor

test:
	go vet ./...
	go test -race ./...
