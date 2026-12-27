# deployments/docker/Dockerfile
# Generic Multi-stage build for GeoDispatch services

FROM golang:1.26-alpine AS builder
ARG SERVICE_NAME
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ENV CGO_ENABLED=0 GOOS=linux
RUN go build -trimpath -ldflags="-s -w" -o /healthcheck ./cmd/healthcheck && \
    go build -trimpath -ldflags="-s -w" -o /service ./cmd/${SERVICE_NAME}

FROM gcr.io/distroless/static:nonroot
COPY --from=builder /service /service
COPY --from=builder /healthcheck /healthcheck

USER nonroot:nonroot
ENTRYPOINT ["/service"]
