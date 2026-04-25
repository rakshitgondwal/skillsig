VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X github.com/rakshitgondwal/skillsig/internal/cli.Version=$(VERSION)

.PHONY: build test vet tidy clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/skillsig ./cmd/skillsig

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

tidy:
	go mod tidy

clean:
	rm -rf bin/ dist/
