.PHONY: build test vet lint fmt up down logs ps tidy

BACKEND := ./backend

build:
	cd $(BACKEND) && go build ./...

test:
	cd $(BACKEND) && go test -race -count=1 ./...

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
	docker compose down -v

logs:
	docker compose logs -f

ps:
	docker compose ps
