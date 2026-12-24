.PHONY: db web build run dev-web test

db:
	docker compose up -d --wait db

web:
	cd web && bun install && bun run build

build: web
	go build -o bin/siar ./cmd/siar

run: db
	go run ./cmd/siar

dev-web:
	cd web && bun run dev

# Tes integrasi memakai database terpisah siar_test.
test: db
	-docker compose exec -T db createdb -U siar siar_test 2>/dev/null
	TEST_DATABASE_URL="postgres://siar:siar@localhost:5433/siar_test?sslmode=disable" go test -race ./...
