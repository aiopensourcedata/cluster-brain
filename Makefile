IMAGE_REPOSITORY ?= cluster-brain
IMAGE_TAG ?= $(shell git rev-parse --short HEAD)-$(shell date -u +%Y%m%d%H%M%S)

.PHONY: test bench build web image
test:
	go test -race ./...
bench:
	go test -bench=. -benchmem ./...
build:
	go build -o bin/cluster-brain ./cmd/api
	go build -o bin/investigation ./cmd/investigation
	go build -o bin/scenarios ./cmd/scenarios
web:
	cd apps/web && npm ci && npm run build
image:
	docker build --pull -t $(IMAGE_REPOSITORY):$(IMAGE_TAG) .
