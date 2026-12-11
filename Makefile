.PHONY: build test test-web build-web build-go clean

build-web:
	cd web && npm install && npm run build

test-web:
	cd web && npm run typecheck && npm test

test-go:
	go test -race -timeout 20m ./pkg/... ./server/... ./relay/... ./supervisor/... ./edgecache/...

build-go:
	CGO_ENABLED=0 go build -o bin/whysignage-server ./server/cmd/whysignage-server
	CGO_ENABLED=0 go build -o bin/whysignage-mcp ./server/cmd/whysignage-mcp
	CGO_ENABLED=0 go build -o bin/whysignage-relay ./relay/cmd/whysignage-relay
	CGO_ENABLED=0 go build -o bin/whysignage-helper ./supervisor/cmd/whysignage-helper
	CGO_ENABLED=0 go build -o bin/whysignage-edge-cache ./edgecache/cmd/whysignage-edge-cache

build: build-web build-go

test: test-web test-go

clean:
	rm -rf bin/
