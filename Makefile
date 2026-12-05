BINARY := timeserver
DOCKER_IMAGE ?= timeserver:latest

.PHONY: all wasm build-wasm verify-repro web build test run clean docker

all: web build

wasm:
	./scripts/build-wasm.sh

build-wasm: wasm

verify-repro:
	./scripts/verify-reproducible-wasm.sh

web:
	./scripts/build-web.sh

build: web
	CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o $(BINARY) .

test:
	go test -race -count=1 ./...

run: web
	go run .

clean:
	rm -f $(BINARY)
	find web/dist -mindepth 1 ! -name '.gitkeep' -exec rm -rf {} + 2>/dev/null || true

docker:
	docker build -t $(DOCKER_IMAGE) .
