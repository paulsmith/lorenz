.PHONY: build test vet smoke check

build:
	go build ./...

test:
	go test ./...

vet:
	go vet ./...

smoke:
	go run ./cmd/llm-smoke/

check: vet test
