.PHONY: bindings typecheck frontend build run test clean

WAILS3 ?= wails3

bindings:
	$(WAILS3) generate bindings -ts -d frontend/bindings

typecheck:
	npm --prefix frontend run typecheck

frontend:
	npm --prefix frontend run build

build: frontend
	mkdir -p bin
	go build -o bin/goJPEGmini .

run: build
	./bin/goJPEGmini

test:
	go test ./...

clean:
	rm -rf bin/goJPEGmini frontend/dist
