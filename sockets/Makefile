GO ?= go
# This workspace may expose a read-only synthetic .git directory.
GOFLAGS ?= -buildvcs=false
export GOFLAGS

.PHONY: build test race vet run
build:
	$(GO) build -o sockets ./cmd/sockets
test:
	$(GO) test ./...
race:
	$(GO) test -race ./...
vet:
	$(GO) vet ./...
run:
	$(GO) run ./cmd/sockets
