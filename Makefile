.PHONY: test build web image
test:
	go test -race ./...
build:
	go build -buildvcs=false -o bin/cluster-brain ./cmd/api
web:
	cd apps/web && npm ci && npm run build
image:
	docker build -t cluster-brain:0.1.0 .
