.PHONY: build test vet

build:
	go build -o bin/aictx ./cmd/aictx

vet:
	go vet ./...

test: vet
	go test ./...
