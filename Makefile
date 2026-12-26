VERSION := $(shell tr -d '[:space:]' < VERSION)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build build-windows run test vet cover release release-linux release-windows clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/pharmacy-pos ./cmd/pharmacy-pos

build-windows:
	CGO_ENABLED=1 go build -trimpath -ldflags "$(LDFLAGS) -H=windowsgui" -o bin/pharmacy-pos.exe ./cmd/pharmacy-pos

run:
	go run ./cmd/pharmacy-pos

test:
	go test -count=1 ./...

vet:
	go vet ./...

cover:
	go test -count=1 -cover ./...

release-linux:
	./scripts/build-linux-release.sh

release-windows:
	powershell -NoProfile -ExecutionPolicy Bypass -File ./scripts/build-windows-release.ps1

release: release-linux

clean:
	rm -rf dist
