.PHONY: all build test lint ui ui-install run-ui clean

BIN := bin/relay
PORT ?= 7420

all: ui build

ui-install:
	cd web && npm install

ui: ui-install
	cd web && npm run build
	rm -rf internal/webui/dist
	mkdir -p internal/webui/dist
	cp -R web/dist/. internal/webui/dist/

build:
	mkdir -p bin
	go build -o $(BIN) ./cmd/relay

test:
	go test -race ./...

lint:
	go vet ./...
	cd web && ./node_modules/.bin/tsc --noEmit

run-ui: all
	./$(BIN) ui

clean:
	rm -rf bin web/dist internal/webui/dist
