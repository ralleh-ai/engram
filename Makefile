.PHONY: build test run fmt vet tidy clean

build:
	@mkdir -p bin
	go build -o ./bin/rmemd ./cmd/rmemd
	go build -o ./bin/rmemctl ./cmd/rmemctl

test:
	go test ./...

run:
	go run ./cmd/rmemd --config ./configs/example.yaml

fmt:
	go fmt ./...

vet:
	go vet ./...

tidy:
	go mod tidy

clean:
	rm -rf ./bin
