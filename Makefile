IMAGE_NAME ?= img-delivery-service:dev

.PHONY: fmt vet test tidy docker-build docker-build-studio docker-test docker-run dev-up dev-down gen-creds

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

docker-build-studio:
	docker build --build-arg WITH_STUDIO=true -t $(IMAGE_NAME)-studio .

docker-test:
	docker build --target builder -t $(IMAGE_NAME)-builder .
	docker run --rm $(IMAGE_NAME)-builder sh -c "test -z \"\$$(gofmt -l .)\" && go vet ./... && go test -race ./..."

dev-up:
	docker compose --profile minio up -d --build

dev-down:
	docker compose down -v

gen-creds:
	./scripts/gen-creds.sh
