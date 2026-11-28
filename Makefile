BINARY_NAME=taskforge
BUILD_DIR=bin

.PHONY: all build test clean help

## all: Build the project
all: build

## build: Build the project
build:
	@echo "Building $(BINARY_NAME)..."
	mkdir -p $(BUILD_DIR)
	go build -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/api

## test: Run tests
test:
	@echo "Running tests..."
	go test ./...

## clean: Clean up build artifacts
clean:
	@echo "Cleaning up..."
	rm -rf $(BUILD_DIR)

## help: Show this help message
help:
	@echo "Makefile commands:"
	@fgrep -h "##" $(MAKEFILE_LIST) | fgrep -v fgrep | sed -e 's/\\$$//' | sed -e 's/##/  /'