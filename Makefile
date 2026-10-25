.PHONY: test build web image
test:
	go test -race ./...
build:
	go build -o bin/cluster-brain ./cmd/api
	go build -o bin/investigation ./cmd/investigation
	go build -o bin/scenarios ./cmd/scenarios
web:
	cd apps/web && npm ci && npm run build
image:
	docker build -t cluster-brain:0.3.1 .
