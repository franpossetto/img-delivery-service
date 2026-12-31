IMAGE_NAME ?= img-delivery-service:dev

.PHONY: fmt vet test tidy docker-build docker-test dev-up dev-up-minio dev-down

fmt:
	gofmt -s -w .

vet:
	go vet ./...

test:
	go test -race ./...

tidy:
	go mod tidy

docker-build:
	docker build -t $(IMAGE_NAME) .

docker-test:
	docker build --target builder -t $(IMAGE_NAME)-builder .
	docker run --rm $(IMAGE_NAME)-builder sh -c "test -z \"\$$(gofmt -l .)\" && go vet ./... && go test -race ./..."

dev-up:
	docker compose up -d --build

dev-up-minio:
	OUTPUT_MODE=storage \
	STORAGE_BUCKET=media-assets \
	STORAGE_PREFIX=uploads \
	STORAGE_PUBLIC_URL=http://localhost:9000/media-assets \
	STORAGE_ENDPOINT=http://minio:9000 \
	STORAGE_REGION=us-east-1 \
	STORAGE_ACCESS_KEY_ID=minioadmin \
	STORAGE_SECRET_ACCESS_KEY=minioadmin \
	docker compose --profile minio up -d --build

dev-down:
	docker compose --profile minio down -v
