# Build helpers for Unix-like systems (Windows: scripts/build.ps1).
#   make          build bin/tsumiki with the web editor embedded
#   make test     run the Go and web tests
#   make web      build only the web editor (into internal/webui/ui/dist)

VERSION ?= dev
GO ?= go
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build web test check clean

all: build

web:
	cd web && npm ci && npm run build

build: web
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/tsumiki ./cmd/tsumiki

test:
	$(GO) vet ./...
	$(GO) test ./...
	cd web && npm run check && npm test

clean:
	rm -rf bin dist internal/webui/ui/dist
