.PHONY: test vet build migrate-up migrate-down migrate-status compose-up compose-down node

test:
	go test -count=1 ./...

vet:
	go vet ./...

build:
	go build ./cmd/backend ./cmd/virtual-node

node:
	go run ./cmd/virtual-node

migrate-up:
	go run ./cmd/migrate up

migrate-down:
	go run ./cmd/migrate down

migrate-status:
	go run ./cmd/migrate status

compose-up:
	docker compose up --build -d

compose-down:
	docker compose down
