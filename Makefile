.PHONY: build build-ui build-go run test test-race lint fmt hooks openapi clean

ifeq ($(OS),Windows_NT)
BINARY := bin/watchpost.exe
else
BINARY := bin/watchpost
endif

build:
	node scripts/build.mjs

build-ui:
	node scripts/build.mjs --ui-only

build-go:
	node scripts/build.mjs --go-only --output $(BINARY)

openapi:
	pnpm --dir web openapi:gen

run:
	go run ./cmd/watchpost serve

test:
	go test -count=1 ./...

test-race:
	CGO_ENABLED=1 go test -race -count=1 ./...

lint:
	golangci-lint run ./...
	pnpm --dir web check

fmt:
	gofmt -w .
	pnpm --dir web fmt

hooks:
	lefthook install

clean:
	node -e "const fs=require('node:fs');for(const p of ['bin','dist','web/dist']){fs.rmSync(p,{recursive:true,force:true})}"
