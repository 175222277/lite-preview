.PHONY: build-web build-server build test docker-build docker-run buildx buildx-load clean

IMAGE_NAME ?= lite-preview:v1

build-web:
	cd web && pnpm install --frozen-lockfile && pnpm build

build-server:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/preview-server ./cmd/server

build: build-web build-server

test:
	go test -race -v ./...

docker-build:
	docker build -f docker/Dockerfile -t $(IMAGE_NAME) .

buildx:
	bash scripts/buildx.sh internal

buildx-load:
	bash scripts/buildx.sh load

docker-run:
	docker run -d \
		--name lite-preview \
		--memory=1g \
		-p 8080:8080 \
		-v preview-cache:/data/cache \
		$(IMAGE_NAME)

clean:
	rm -rf bin internal/api/dist/assets internal/api/dist/pdfjs internal/api/dist/index.html
