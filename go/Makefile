.PHONY: run help version test vet build release-matrix clean

BINARY ?= bin/sc-go
ARGS ?=

run:
	go run ./cmd/sc $(ARGS)

help:
	go run ./cmd/sc --help

version:
	go run ./cmd/sc --version

test:
	go test ./...

vet:
	go vet ./...

build:
	mkdir -p $(dir $(BINARY))
	go build -o $(BINARY) ./cmd/sc

release-matrix:
	mkdir -p dist
	@set -eu; for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64; do \
		GOOS=$${target%/*}; GOARCH=$${target#*/}; name="sc-go-$$GOOS-$$GOARCH"; \
		if [ "$$GOOS" = windows ]; then name="$$name.exe"; fi; \
		GOOS=$$GOOS GOARCH=$$GOARCH CGO_ENABLED=0 go build -trimpath -o "dist/$$name" ./cmd/sc; \
		shasum -a 256 "dist/$$name" > "dist/$$name.sha256"; \
	done

clean:
	rm -rf bin
