.PHONY: run help version test vet build clean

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

clean:
	rm -rf bin
