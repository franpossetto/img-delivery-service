IMAGE_NAME ?= img-delivery-service:dev

.PHONY: fmt vet test tidy docker-build docker-test docker-run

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
