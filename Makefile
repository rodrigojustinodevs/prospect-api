.PHONY: deps test test-integration lint build run-api run-worker migrate docker

deps:            ## resolve dependências e gera go.sum
	go mod tidy

test:
	go test -race -count=1 ./...

test-integration:
	docker compose -f docker-compose.test.yml up -d --wait
	DATABASE_URL=postgres://test:test@localhost:55432/test?sslmode=disable go test -tags=integration -count=1 ./internal/adapter/postgres/...
	docker compose -f docker-compose.test.yml down -v

lint:
	go vet ./...
	test -z "$$(gofmt -l .)"

build:
	CGO_ENABLED=0 go build -trimpath -o bin/ ./cmd/...

run-api:    ; set -a; . ./.env; set +a; go run ./cmd/api
run-worker: ; set -a; . ./.env; set +a; go run ./cmd/worker
migrate:    ; set -a; . ./.env; set +a; go run ./cmd/migrate

docker:
	docker build -t chowpet/prospect-api:dev .
