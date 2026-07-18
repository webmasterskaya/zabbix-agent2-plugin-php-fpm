BINARY := phpfpm
BIN_DIR := bin

.PHONY: all build test vet fmt clean

all: test build

build:
	go build -trimpath -o $(BIN_DIR)/$(BINARY) ./

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w main.go template_test.go plugin/*.go

clean:
	go clean
	go clean -testcache
