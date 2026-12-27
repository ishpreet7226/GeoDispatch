.PHONY: build test test-integration vet lint fmt up down logs ps tidy

BACKEND := ./backend

build:
	cd $(BACKEND) && go build ./...

test:
	cd $(BACKEND) && go test -race -count=1 ./...

# Runs the Kafka event-flow integration tests against docker-compose.test.yml.
# The test profile uses a separate Compose project and disposable database.
test-integration:
	@set -eu; \
	trap 'docker compose -p geodispatch-test -f docker-compose.test.yml down' EXIT; \
	docker compose -p geodispatch-test -f docker-compose.test.yml up -d --wait postgres redis kafka; \
	docker compose -p geodispatch-test -f docker-compose.test.yml run --rm migrate; \
	KAFKA_CONTAINER=$$(docker compose -p geodispatch-test -f docker-compose.test.yml ps -q kafka) bash ./scripts/kafka-setup.sh; \
	(cd $(BACKEND) && go test -tags=integration -count=1 -timeout=120s ./tests/integration/...)

vet:
	cd $(BACKEND) && go vet ./...

lint:
	cd $(BACKEND) && golangci-lint run --config ../.golangci.yml ./...

fmt:
	cd $(BACKEND) && gofmt -l .

tidy:
	cd $(BACKEND) && go mod tidy

up:
	docker compose up -d

down:
	docker compose down

logs:
	docker compose logs -f

ps:
	docker compose ps
